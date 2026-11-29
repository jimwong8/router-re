package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/technitium"
)

const technitiumStoreSection = "technitium"
const technitiumStoreKey = "config"

// DefaultLocalBaseURL 是本机 Technitium 实例的默认 API 地址（install.sh 默认 5380）。
const DefaultLocalBaseURL = "http://127.0.0.1:5380"

// loadTechnitium 读取持久化的 Technitium 配置（未配置时返回默认）。
//
// 关键：默认值指向本机 127.0.0.1:5380 —— 这个模块是"路由系统里的本地 DNS"，
// 不是远程桥接。除非运维显式改 base_url 指向别处，否则管的永远是本机实例。
func (s *Server) loadTechnitium() technitium.Config {
	cfg := technitium.Default()
	if raw, _ := s.store.Get(technitiumStoreSection, technitiumStoreKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultLocalBaseURL
	}
	if cfg.Username == "" {
		cfg.Username = "admin"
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

// handleTechnitiumSettings 读取本机 Technitium 的 DNS 参数（转发器/缓存/拦截）。
func (s *Server) handleTechnitiumSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
	if !cfg.Enabled {
		writeJSON(w, 409, errBody(10248, "technitium not enabled", "enable the module first"))
		return
	}
	client := technitium.NewClient(cfg)
	st, err := client.GetSettings()
	if err != nil {
		writeJSON(w, 502, errBody(10249, "settings/get failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"settings": st})
}

// handleSetTechnitiumSettings 直接修改本机 Technitium 的 DNS 参数并生效。
// 只下发前端提交的字段，不覆盖服务端其它 100+ 项设置。
func (s *Server) handleSetTechnitiumSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadTechnitium()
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10251, "invalid body", err.Error()))
		return
	}
	// 转发器格式校验：每项必须是合法 IP 或 IP:port
	for _, f := range req.Settings.Forwarders {
		if f == "" {
			continue
		}
		host := f
		if i := strings.LastIndex(f, ":"); i > 0 && !strings.Contains(f[i+1:], "]") {
			host = f[:i]
		}
		host = strings.Trim(host, "[]")
		if net.ParseIP(host) == nil {
			writeJSON(w, 422, errBody(10252, "invalid forwarder", f+" 不是合法 IP"))
			return
		}
	}
	client := technitium.NewClient(cfg)
	if err := client.UpdateSettings(req.Settings, req.SetForwarders, req.SetBlocking); err != nil {
		writeJSON(w, 502, errBody(10253, "settings/set failed", err.Error()))
		return
	}
	// 回读确认真正生效
	got, gerr := client.GetSettings()
	resp := map[string]interface{}{"saved": true}
	if gerr == nil {
		resp["settings"] = got
	}
	writeJSON(w, 200, resp)
}
