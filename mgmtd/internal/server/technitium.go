package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/technitium"
)

const technitiumStoreSection = "technitium"
const technitiumStoreKey = "config"

// DefaultLocalBaseURL 是本机 Technitium 实例的默认 API 地址（install.sh 默认 5380）。
const DefaultLocalBaseURL = "http://127.0.0.1:5380"

func applyTechnitiumDefaults(cfg technitium.Config) technitium.Config {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultLocalBaseURL
	}
	if cfg.Username == "" {
		cfg.Username = "admin"
	}
	if cfg.TimeoutSec <= 0 {
		cfg.TimeoutSec = 8
	}
	return cfg
}

// loadTechnitiumE 读取持久化配置并区分"键不存在"与"存储/JSON 损坏"。
// 损坏时返回错误，调用方必须 fail closed，不能把 SystemDNSEnabled 当 false 后
// 在启动 reconciler 里擅自改系统 DNS。
func (s *Server) loadTechnitiumE() (technitium.Config, error) {
	cfg := technitium.Default()
	raw, err := s.store.Get(technitiumStoreSection, technitiumStoreKey)
	if err != nil {
		return cfg, fmt.Errorf("读取 Technitium 配置失败: %w", err)
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return applyTechnitiumDefaults(technitium.Default()), fmt.Errorf("Technitium 配置 JSON 损坏: %w", err)
		}
	}
	return applyTechnitiumDefaults(cfg), nil
}

// loadTechnitium 是非关键只读路径的便捷包装；失败时记录日志并返回禁用默认值。
func (s *Server) loadTechnitium() technitium.Config {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		log.Printf("technitium: %v", err)
		return applyTechnitiumDefaults(technitium.Default())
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

// technitiumForwarderIP 复用 technitium 包同一套解析规则，避免两处校验漂移。
func technitiumForwarderIP(raw string) net.IP {
	return technitium.ParseForwarderIP(raw)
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
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	resp := map[string]interface{}{
		"config": cfg.Redacted(),
		"status": technitium.ServerStatus{Reachable: false, Error: "disabled"},
	}
	if cfg.Enabled && cfg.BaseURL != "" {
		client := technitium.NewClient(cfg)
		st, statusErr := client.Status() // 错误已写进 st.Error，同时记录服务端日志
		if statusErr != nil {
			log.Printf("technitium: 状态探测失败: %v", statusErr)
		}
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody)).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10240, "invalid body", err.Error()))
		return
	}
	if req.TimeoutSec < 0 || req.TimeoutSec > 300 {
		writeJSON(w, 422, errBody(10261, "invalid timeout", "timeout_sec 必须在 0-300 之间（0 使用默认 8 秒）"))
		return
	}
	if req.Enabled || req.BaseURL != "" {
		if err := validateTechnitiumBaseURL(req.BaseURL); err != nil {
			writeJSON(w, 422, errBody(10241, "invalid base_url", err.Error()))
			return
		}
	}
	prev, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	if prev.SystemDNSEnabled && !req.Enabled {
		writeJSON(w, 409, errBody(10257, "system dns takeover active", "请先关闭「接管系统主 DNS」开关，再停用模块"))
		return
	}
	if prev.SystemDNSEnabled && !technitium.IsLocalBaseURL(req.BaseURL) {
		writeJSON(w, 422, errBody(10258, "remote instance not allowed", "系统主 DNS 接管期间只能使用本机 Technitium 实例"))
		return
	}
	cfg := technitium.Config{
		Enabled:          req.Enabled,
		SystemDNSEnabled: prev.SystemDNSEnabled, // 接管只能走 /system-dns，连接配置保存不能绕过
		BaseURL:          strings.TrimRight(req.BaseURL, "/"),
		Username:         req.Username,
		TimeoutSec:       req.TimeoutSec,
	}
	// 密码留空 = 沿用旧密码（前端不会拿到明文，不会误清空）。
	// 本模块没有“清空密码”语义；要改密码必须提交非空新值。
	if req.Password != "" {
		cfg.Password = req.Password
	} else {
		cfg.Password = prev.Password
	}
	if err := s.saveTechnitium(cfg); err != nil {
		writeJSON(w, 500, errBody(10242, "save failed", sanitizeErrDetail(err)))
		return
	}
	// 保存后立即探测一次，回报 applied/可达性，避免"存了但连不上"无感知。
	st := technitium.ServerStatus{Reachable: false}
	if cfg.Enabled {
		client := technitium.NewClient(cfg)
		var statusErr error
		st, statusErr = client.Status()
		if statusErr != nil {
			log.Printf("technitium: 保存后状态探测失败: %v", statusErr)
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"saved":  true,
		"config": cfg.Redacted(),
		"status": st,
	})
}

// handleTechnitiumRefresh 强制重登并刷新状态（供前端"刷新"按钮）。
func (s *Server) handleTechnitiumRefresh(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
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
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	if !cfg.Enabled || cfg.BaseURL == "" {
		writeJSON(w, 409, errBody(10244, "technitium not enabled", "configure base_url first"))
		return
	}
	client := technitium.NewClient(cfg)
	zones, err := client.Zones()
	if err != nil {
		writeJSON(w, 502, errBody(10245, "zones/list failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"zones": zones, "count": len(zones)})
}

// handleTechnitiumQueryLogs 返回最近查询日志（只读）。
func (s *Server) handleTechnitiumQueryLogs(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	if !cfg.Enabled || cfg.BaseURL == "" {
		writeJSON(w, 409, errBody(10246, "technitium not enabled", "configure base_url first"))
		return
	}
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	if page > 1000 {
		page = 1000
	}
	per, err := strconv.Atoi(r.URL.Query().Get("per"))
	if err != nil || per < 1 {
		per = 25
	}
	if per > 100 {
		per = 100
	}
	client := technitium.NewClient(cfg)
	logs, err := client.QueryLogs("QueryLogsSqlite.App", page, per)
	if err != nil {
		// 服务器没装 Query Logs 应用不是上游故障：返回空日志 + available=false，
		// 让 UI/巡检能区分“没有日志”与“DNS 服务挂了”。
		if errors.Is(err, technitium.ErrQueryLogsAppMissing) {
			writeJSON(w, 200, map[string]interface{}{
				"response": map[string]interface{}{
					"pageNumber": page, "totalPages": 0, "totalEntries": 0,
					"entries": []interface{}{},
				},
				"available": false,
				"detail":    sanitizeErrDetail(err),
			})
			return
		}
		writeJSON(w, 502, errBody(10247, "logs/query failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"response": json.RawMessage(logs)})
}

// handleTechnitiumSettings 读取本机 Technitium 的 DNS 参数（转发器/缓存/拦截）。
func (s *Server) handleTechnitiumSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	if !cfg.Enabled {
		writeJSON(w, 409, errBody(10248, "technitium not enabled", "enable the module first"))
		return
	}
	client := technitium.NewClient(cfg)
	st, err := client.GetSettings()
	if err != nil {
		writeJSON(w, 502, errBody(10249, "settings/get failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"settings": st})
}

// handleSetTechnitiumSettings 直接修改本机 Technitium 的 DNS 参数并生效。
// 只下发前端提交的字段，不覆盖服务端其它 100+ 项设置。
func (s *Server) handleSetTechnitiumSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	if !cfg.Enabled {
		writeJSON(w, 409, errBody(10250, "technitium not enabled", "enable the module first"))
		return
	}
	var req struct {
		technitium.Settings
		// 显式开关：前端是否本次要改转发器 / 拦截（避免误清空）
		SetForwarders bool `json:"set_forwarders"`
		SetBlocking   bool `json:"set_blocking"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody)).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10251, "invalid body", err.Error()))
		return
	}
	// 转发器格式校验：每项必须是合法 IP 或 IP:port（含裸 IPv6 / [IPv6]:port）
	for _, f := range req.Settings.Forwarders {
		if f == "" {
			continue
		}
		if technitiumForwarderIP(f) == nil {
			writeJSON(w, 422, errBody(10252, "invalid forwarder", f+" 不是合法 IP"))
			return
		}
	}
	client := technitium.NewClient(cfg)
	if cfg.SystemDNSEnabled && req.SetForwarders {
		localIPs, err := technitium.LocalIPs()
		if err != nil {
			writeJSON(w, 500, errBody(10259, "local ip detection failed", sanitizeErrDetail(err)))
			return
		}
		if err := technitium.ValidateNoLocalForwarders(req.Settings.Forwarders, localIPs); err != nil {
			writeJSON(w, 422, errBody(10259, "local forwarder blocked", sanitizeErrDetail(err)))
			return
		}
	}
	if err := client.UpdateSettings(req.Settings, req.SetForwarders, req.SetBlocking); err != nil {
		writeJSON(w, 502, errBody(10253, "settings/set failed", sanitizeErrDetail(err)))
		return
	}
	// 回读确认真正生效
	got, gerr := client.GetSettings()
	resp := map[string]interface{}{"saved": true}
	if gerr == nil {
		resp["settings"] = got
	} else {
		log.Printf("technitium: 设置写入后回读失败: %v", gerr)
		resp["verify_error"] = sanitizeErrDetail(gerr)
	}
	writeJSON(w, 200, resp)
}

func (s *Server) technitiumSystemDNSManager() *technitium.SystemDNSManager {
	s.techSystemDNSOnce.Do(func() {
		if s.techSystemDNS == nil {
			s.techSystemDNS = technitium.NewSystemDNSManager(nil)
		}
	})
	return s.techSystemDNS
}

// technitiumSystemDNSPreflight 证明本机 Technitium 的 DNS 数据面可用，并拒绝
// 把本机自己配成上游。HTTP API 可达不等于 53 端口能解析，必须单独探针。
func (s *Server) technitiumSystemDNSPreflight(cfg technitium.Config) func(context.Context) error {
	return func(ctx context.Context) error {
		if !cfg.Enabled {
			return fmt.Errorf("请先启用 Technitium 模块")
		}
		if !technitium.IsLocalBaseURL(cfg.BaseURL) {
			return fmt.Errorf("接管系统主 DNS 只允许本机实例（127.0.0.1/localhost）")
		}
		client := technitium.NewClient(cfg)
		st, err := client.Status()
		if err != nil || !st.Reachable {
			if err != nil {
				return fmt.Errorf("本机 Technitium API 不可达: %w", err)
			}
			return fmt.Errorf("本机 Technitium API 不可达: %s", st.Error)
		}
		settings, err := client.GetSettings()
		if err != nil {
			return fmt.Errorf("读取 Technitium 转发器失败: %w", err)
		}
		localIPs, err := technitium.LocalIPs()
		if err != nil {
			return fmt.Errorf("读取本机 IP 失败: %w", err)
		}
		if err := technitium.ValidateNoLocalForwarders(settings.Forwarders, localIPs); err != nil {
			return err
		}
		if err := client.ProbeLocalDNS(ctx, "example.com"); err != nil {
			return err
		}
		return nil
	}
}

// handleGetTechnitiumSystemDNS 返回持久化开关 + 真实系统状态。
func (s *Server) handleGetTechnitiumSystemDNS(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	st, err := s.technitiumSystemDNSManager().Status()
	if err != nil {
		st.Message = sanitizeErrDetail(err)
	}
	st.Drift = cfg.SystemDNSEnabled != st.Active
	writeJSON(w, 200, map[string]interface{}{
		"enabled": cfg.SystemDNSEnabled,
		"status":  st,
	})
}

// handleSetTechnitiumSystemDNS 是唯一能修改接管开关的入口。开启/关闭都要求
// confirm=true；开启前预检、写入后系统解析器探针、失败自动回滚。
func (s *Server) handleSetTechnitiumSystemDNS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody)).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10254, "invalid body", err.Error()))
		return
	}
	if !req.Confirm {
		writeJSON(w, 422, errBody(10254, "confirmation required", "接管系统主 DNS 需要 confirm=true"))
		return
	}

	cfg, err := s.loadTechnitiumE()
	if err != nil {
		writeJSON(w, 500, errBody(10260, "config load failed", sanitizeErrDetail(err)))
		return
	}
	mgr := s.technitiumSystemDNSManager()
	var preflight func(context.Context) error
	if req.Enabled {
		preflight = s.technitiumSystemDNSPreflight(cfg)
	}
	st, err := mgr.SetEnabled(r.Context(), req.Enabled, preflight)
	if err != nil {
		var pe *technitium.PreflightError
		if errors.As(err, &pe) {
			writeJSON(w, 422, errBody(10255, "system dns preflight failed", sanitizeErrDetail(err)))
			return
		}
		writeJSON(w, 502, errBody(10255, "system dns apply failed", sanitizeErrDetail(err)))
		return
	}

	cfg.SystemDNSEnabled = req.Enabled
	if err := s.saveTechnitium(cfg); err != nil {
		// 系统已改但配置没存上：立即反向恢复，避免 UI 与真实系统状态分裂。
		rbCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var rbErr error
		if req.Enabled {
			_, rbErr = mgr.SetEnabled(rbCtx, false, nil)
		} else {
			// 关闭后落盘失败要把系统重新接管回去，必须同样走预检，
			// 否则可能把系统 DNS 指向一个已经不可用的 Technitium。
			rbPreflight := s.technitiumSystemDNSPreflight(cfg)
			_, rbErr = mgr.SetEnabled(rbCtx, true, rbPreflight)
		}
		if rbErr != nil {
			writeJSON(w, 500, errBody(10256, "save failed and rollback failed", sanitizeErrDetail(err)+"；"+sanitizeErrDetail(rbErr)))
			return
		}
		writeJSON(w, 500, errBody(10256, "save failed; system dns rolled back", sanitizeErrDetail(err)))
		return
	}

	st, statusErr := mgr.Status()
	if statusErr != nil {
		st.Message = statusErr.Error()
	}
	st.Drift = cfg.SystemDNSEnabled != st.Active
	writeJSON(w, 200, map[string]interface{}{
		"saved":   true,
		"enabled": cfg.SystemDNSEnabled,
		"status":  st,
	})
}

// reconcileTechnitiumSystemDNS 在 mgmtd 启动后恢复持久化的接管状态：
// true 时重新应用接管；false 时清理安装脚本/历史版本遗留的意外接管。
// Technitium 服务可能比 mgmtd 晚就绪，因此 true 分支做有限重试；失败只记日志，不阻断面板启动。
func (s *Server) reconcileTechnitiumSystemDNS() {
	cfg, err := s.loadTechnitiumE()
	if err != nil {
		log.Printf("technitium: 启动恢复中止（配置不可信）: %v", err)
		return
	}
	mgr := s.technitiumSystemDNSManager()
	if !cfg.SystemDNSEnabled {
		// 默认关闭语义：如果官方安装脚本或历史版本已把系统 DNS 指向 127.0.0.1，
		// 启动时自动恢复原配置；找不到可靠备份则只记日志，绝不猜测覆盖。
		st, err := mgr.Status()
		if err == nil && st.Active {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			_, restoreErr := mgr.SetEnabled(ctx, false, nil)
			cancel()
			if restoreErr != nil {
				log.Printf("technitium: 默认关闭但检测到系统 DNS 已接管，自动恢复失败: %v", restoreErr)
			}
		}
		return
	}
	preflight := s.technitiumSystemDNSPreflight(cfg)
	for attempt := 1; attempt <= 5; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err := s.technitiumSystemDNSManager().SetEnabled(ctx, true, preflight)
		cancel()
		if err == nil {
			return
		}
		log.Printf("technitium: 恢复系统 DNS 接管失败（第 %d/5 次）: %v", attempt, err)
		if attempt < 5 {
			time.Sleep(5 * time.Second)
		}
	}
}
