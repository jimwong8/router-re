package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/technitium"
)

const technitiumStoreSection = "technitium"
const technitiumStoreKey = "config"

// loadTechnitium 读取持久化的 Technitium 配置（未配置时返回默认）。
func (s *Server) loadTechnitium() technitium.Config {
	cfg := technitium.Default()
	if raw, _ := s.store.Get(technitiumStoreSection, technitiumStoreKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

// saveTechnitium 持久化配置（密码只在服务端保存）。
func (s *Server) saveTechnitium(cfg technitium.Config) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.store.Set(technitiumStoreSection, technitiumStoreKey, string(b))
}

// validateTechnitiumBaseURL 只放行 http/https 且必须有 host，防 SSRF 到 file:// 之类。
func validateTechnitiumBaseURL(raw string) error {
	if raw == "" {
		return errStr("base_url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errStr("invalid base_url: " + err.Error())
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errStr("base_url scheme must be http or https")
	}
	if u.Host == "" {
		return errStr("base_url must include host")
	}
	return nil
}

// handleGetTechnitium 返回脱敏配置 + 当前实例状态（含 zone 数、版本）。
func (s *Server) handleGetTechnitium(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
	resp := map[string]interface{}{
		"config": cfg.Redacted(),
		"status": technitium.ServerStatus{Reachable: false, Error: "disabled"},
	}
	if cfg.Enabled && cfg.BaseURL != "" {
		client := technitium.NewClient(cfg)
		st, _ := client.Status() // 错误已写进 st.Error，不在这里 500
		resp["status"] = st
	}
	writeJSON(w, 200, resp)
}

// handleSetTechnitium 校验、持久化配置。密码留空表示"保持不变"。
func (s *Server) handleSetTechnitium(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled    bool   `json:"enabled"`
		BaseURL    string `json:"base_url"`
		Username   string `json:"username"`
		Password   string `json:"password"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10240, "invalid body", err.Error()))
		return
	}
	if req.Enabled || req.BaseURL != "" {
		if err := validateTechnitiumBaseURL(req.BaseURL); err != nil {
			writeJSON(w, 422, errBody(10241, "invalid base_url", err.Error()))
			return
		}
	}
	prev := s.loadTechnitium()
	cfg := technitium.Config{
		Enabled:    req.Enabled,
		BaseURL:    strings.TrimRight(req.BaseURL, "/"),
		Username:   req.Username,
		TimeoutSec: req.TimeoutSec,
	}
	// 密码留空 = 沿用旧密码（前端不会拿到明文，不会误清空）。
	if req.Password != "" {
		cfg.Password = req.Password
	} else {
		cfg.Password = prev.Password
	}
	if err := s.saveTechnitium(cfg); err != nil {
		writeJSON(w, 500, errBody(10242, "save failed", err.Error()))
		return
	}
	// 保存后立即探测一次，回报 applied/可达性，避免"存了但连不上"无感知。
	st := technitium.ServerStatus{Reachable: false}
	if cfg.Enabled {
		client := technitium.NewClient(cfg)
		st, _ = client.Status()
	}
	writeJSON(w, 200, map[string]interface{}{
		"saved":  true,
		"config": cfg.Redacted(),
		"status": st,
	})
}

// handleTechnitiumRefresh 强制重登并刷新状态（供前端"刷新"按钮）。
func (s *Server) handleTechnitiumRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
	if !cfg.Enabled || cfg.BaseURL == "" {
		writeJSON(w, 409, errBody(10243, "technitium not enabled", "configure base_url first"))
		return
	}
	client := technitium.NewClient(cfg)
	st, err := client.Status()
	resp := map[string]interface{}{"status": st}
	if err != nil {
		writeJSON(w, 502, resp)
		return
	}
	writeJSON(w, 200, resp)
}

// handleTechnitiumZones 返回权威区列表（纯递归实例为 0 个属正常）。
func (s *Server) handleTechnitiumZones(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
	if !cfg.Enabled || cfg.BaseURL == "" {
		writeJSON(w, 409, errBody(10244, "technitium not enabled", "configure base_url first"))
		return
	}
	client := technitium.NewClient(cfg)
	zones, err := client.Zones()
	if err != nil {
		writeJSON(w, 502, errBody(10245, "zones/list failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"zones": zones, "count": len(zones)})
}

// handleTechnitiumQueryLogs 返回最近查询日志（只读）。
func (s *Server) handleTechnitiumQueryLogs(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
	if !cfg.Enabled || cfg.BaseURL == "" {
		writeJSON(w, 409, errBody(10246, "technitium not enabled", "configure base_url first"))
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	per, _ := strconv.Atoi(r.URL.Query().Get("per"))
	client := technitium.NewClient(cfg)
	logs, err := client.QueryLogs("QueryLogsApp", page, per)
	if err != nil {
		writeJSON(w, 502, errBody(10247, "logs/query failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"response": json.RawMessage(logs)})
}
