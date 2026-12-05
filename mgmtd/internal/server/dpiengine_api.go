package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
	"github.com/jimwong/router-re/mgmtd/internal/dpiengine"
	"github.com/jimwong/router-re/mgmtd/internal/dpiflow"
)

const dpiEngineStoreKey = "dpi/engine"

// loadDPIEngineConfig 读取持久化配置。没有配置时返回安全默认值（关闭）。
func loadDPIEngineConfig(s *Server) (dpiengine.Config, error) {
	cfg := dpiengine.DefaultConfig()
	raw, err := s.store.Get("dpi", dpiEngineStoreKey)
	if err != nil {
		return cfg, err
	}
	if raw == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return dpiengine.DefaultConfig(), fmt.Errorf("dpi engine 配置损坏: %w", err)
	}
	if cfg.QueueNum == 0 {
		cfg.QueueNum = 200
	}
	if cfg.MaxQueueLen == 0 {
		cfg.MaxQueueLen = 1024
	}
	return cfg, nil
}

func saveDPIEngineConfig(s *Server, cfg dpiengine.Config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.store.Set("dpi", dpiEngineStoreKey, string(raw))
}

func loadDPIMarkRuleList(s *Server) []dpi.MarkRule {
	var rules []dpi.MarkRule
	if raw, err := s.store.Get("dpi", "marks"); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &rules)
	}
	return rules
}

func (s *Server) applyDPIQueueRule(queueNum int) (string, error) {
	if s.aclApplier == nil {
		return "", fmt.Errorf("exec runner not initialized")
	}
	text := dpiflow.RenderNfqueueRule("classify", queueNum)
	// 先删旧表（不存在时忽略），再一次性下发；任何失败都返回给调用方回滚。
	_, _ = s.aclApplier.Run("nft", "delete", "table", "inet", "router_nfq")
	if _, err := s.aclApplier.RunWithInput(text, "nft", "-f", "-"); err != nil {
		_, _ = s.aclApplier.Run("nft", "delete", "table", "inet", "router_nfq")
		return text, err
	}
	out, _ := s.aclApplier.Run("nft", "list", "table", "inet", "router_nfq")
	return out, nil
}

func (s *Server) removeDPIQueueRule() {
	if s.aclApplier == nil {
		return
	}
	_, _ = s.aclApplier.Run("nft", "delete", "table", "inet", "router_nfq")
}

// reconcileDPIEngine 在进程启动时恢复数据面。默认关闭必须清理崩溃残留的
// queue 规则，否则内核会一直把包送进一个没人消费的队列（虽然有 bypass，
// 但规则应保持与配置一致）。
func (s *Server) reconcileDPIEngine() {
	raw, err := s.store.Get("dpi", dpiEngineStoreKey)
	if err != nil || raw == "" {
		return
	}
	cfg, err := loadDPIEngineConfig(s)
	if err != nil {
		log.Printf("dpi engine: %v", err)
		s.removeDPIQueueRule()
		return
	}
	if !cfg.Enabled {
		s.removeDPIQueueRule()
		return
	}
	if err := s.dpiEngine.Start(context.Background(), cfg, loadDPIMarkRuleList(s)); err != nil {
		log.Printf("dpi engine: 启动失败: %v", err)
		s.removeDPIQueueRule()
		return
	}
	if _, err := s.applyDPIQueueRule(cfg.QueueNum); err != nil {
		log.Printf("dpi engine: 下发 queue 规则失败: %v", err)
		_ = s.dpiEngine.Stop()
		s.removeDPIQueueRule()
	}
}

func (s *Server) handleGetDPIEngine(w http.ResponseWriter, r *http.Request) {
	cfg, cfgErr := loadDPIEngineConfig(s)
	st := s.dpiEngine.Status()
	// 已经在跑就一定可用；否则用真实 open/close 探测（模块可自动加载）。
	kernelAvailable := st.Running || s.dpiEngine.Probe()
	resp := map[string]interface{}{
		"config":           cfg,
		"status":           st,
		"kernel_available": kernelAvailable,
	}
	if cfgErr != nil {
		resp["config_error"] = cfgErr.Error()
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleSetDPIEngine(w http.ResponseWriter, r *http.Request) {
	if s.aclApplier == nil || s.dpiEngine == nil {
		writeJSON(w, 500, errBody(10604, "dpi engine not initialized", ""))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	var req struct {
		Enabled     bool `json:"enabled"`
		QueueNum    int  `json:"queue_num"`
		MaxQueueLen int  `json:"max_queue_len"`
		Confirm     bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10601, "invalid body", err.Error()))
		return
	}
	if !req.Confirm {
		writeJSON(w, 422, errBody(10602, "confirmation required", "confirm=true required for dpi engine change"))
		return
	}
	cfg := dpiengine.Config{Enabled: req.Enabled, QueueNum: req.QueueNum, MaxQueueLen: req.MaxQueueLen}
	if cfg.QueueNum == 0 {
		cfg.QueueNum = 200
	}
	if cfg.MaxQueueLen == 0 {
		cfg.MaxQueueLen = 1024
	}
	if err := cfg.Validate(); err != nil {
		writeJSON(w, 422, errBody(10603, "invalid dpi engine config", err.Error()))
		return
	}

	if !req.Enabled {
		// 先摘掉队列规则，再停消费者：顺序反过来会有一小段“规则在、没人收”。
		s.removeDPIQueueRule()
		stopErr := s.dpiEngine.Stop()
		if err := saveDPIEngineConfig(s, cfg); err != nil {
			writeJSON(w, 500, errBody(10605, "dpi engine config save failed", err.Error()))
			return
		}
		detail := ""
		if stopErr != nil {
			// 停止失败不能报 applied:true。队列可能没关掉、数据面还在收包，
			// 界面却说"已停止"，等于把运行中的引擎藏起来。
			detail = stopErr.Error()
			s.logAudit(r, "dpi.engine.set", "", "fail", "stop: "+detail)
			writeJSON(w, 500, map[string]interface{}{
				"enabled": false, "applied": false, "error": detail,
				"config": cfg, "status": s.dpiEngine.Status(),
			})
			return
		}
		writeJSON(w, 200, map[string]interface{}{
			"enabled": false, "applied": true, "detail": detail,
			"config": cfg, "status": s.dpiEngine.Status(),
		})
		return
	}

	if st := s.dpiEngine.Status(); st.Running {
		// 已运行：热更新 mark 映射并重下发 queue 规则，避免无谓停启造成瞬时断流。
		s.dpiEngine.UpdateMarks(loadDPIMarkRuleList(s))
		listing, err := s.applyDPIQueueRule(cfg.QueueNum)
		if err != nil {
			writeJSON(w, 500, errBody(10606, "dpi queue rule apply failed", err.Error()))
			return
		}
		if err := saveDPIEngineConfig(s, cfg); err != nil {
			writeJSON(w, 500, errBody(10605, "dpi engine config save failed", err.Error()))
			return
		}
		writeJSON(w, 200, map[string]interface{}{
			"enabled": true, "applied": true, "listing": listing,
			"config": cfg, "status": s.dpiEngine.Status(),
		})
		return
	}

	if err := s.dpiEngine.Start(context.Background(), cfg, loadDPIMarkRuleList(s)); err != nil {
		writeJSON(w, 422, errBody(10607, "dpi engine start failed", err.Error()))
		return
	}
	listing, err := s.applyDPIQueueRule(cfg.QueueNum)
	if err != nil {
		_ = s.dpiEngine.Stop()
		s.removeDPIQueueRule()
		writeJSON(w, 500, errBody(10606, "dpi queue rule apply failed", err.Error()))
		return
	}
	if err := saveDPIEngineConfig(s, cfg); err != nil {
		s.removeDPIQueueRule()
		_ = s.dpiEngine.Stop()
		writeJSON(w, 500, errBody(10605, "dpi engine config save failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"enabled": true, "applied": true, "listing": listing,
		"config": cfg, "status": s.dpiEngine.Status(),
	})
}
