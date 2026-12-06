package server

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/jimwong/router-re/mgmtd/internal/dnsproxy"
)

const dnsConfigKey = "dns/proxy"

// loadDNSConfig reads the persisted DNS proxy config (empty when unset).
func (s *Server) loadDNSConfig() dnsproxy.Config {
	cfg := dnsproxy.Config{}
	raw, _ := s.store.Get("dns", "proxy")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

// mustRenderForceNft 渲染强制 DNS 代理预览；开关关闭或本机地址非法时返回空串。
func mustRenderForceNft(cfg dnsproxy.Config) string {
	s, err := dnsproxy.RenderForcedProxyNft(cfg.ForceProxy, cfg.ForceProxyIP)
	if err != nil {
		return ""
	}
	return s
}

// handleGetDNSConfig returns the config plus the rendered dnsmasq text so the
// UI can show exactly what would be written to disk.
func (s *Server) handleGetDNSConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadDNSConfig()
	writeJSON(w, 200, map[string]interface{}{
		"config":  cfg,
		"dnsmasq": dnsproxy.RenderDnsmasq(cfg),
		"hosts":   dnsproxy.RenderHosts(cfg),
		// 开关开启但本机地址缺失/非法时预览为空（Validate 会在保存时给出
		// 明确报错），这里不阻断 GET——配置本身照常展示。
		"force_nft": mustRenderForceNft(cfg),
	})
}

// handleSetDNSConfig validates, persists, then applies the config.
//
// 持久化优先且失败即返回 500：_ = s.store.Set 的错误不能再被吞掉，否则“运行态是
// 新配置、持久化是旧配置”，下一轮 restore/reboot 会静默回滚。Set 失败时
// 不再继续 Apply，避免把运行态带到不一致的状态。
func (s *Server) handleSetDNSConfig(w http.ResponseWriter, r *http.Request) {
	var cfg dnsproxy.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(10130, "invalid body", err.Error()))
		return
	}
	if err := dnsproxy.Validate(cfg); err != nil {
		writeJSON(w, 422, errBody(10131, "validation failed", err.Error()))
		return
	}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dns", "proxy", string(b)); err != nil {
		writeJSON(w, 500, errBody(10533, "store fail", err.Error()))
		return
	}

	applied := false
	detail := ""
	if s.aclApplier != nil {
		if err := dnsproxy.Apply(s.aclApplier, cfg, dnsproxy.DefaultConfPath); err != nil {
			detail = err.Error()
		} else {
			applied = true
			detail = "dnsmasq restarted with new config"
		}
	} else {
		detail = "no runner configured"
	}
	// 强制 DNS 代理是独立的 nft 表（router_dnsforce），与 dnsmasq 重启解耦：
	// dnsmasq 起不来说明端口没在监听，这时开重定向只会把全部 DNS 打黑洞，
	// 所以只有 dnsmasq 真正生效后才下发重定向；关闭方向永远执行（还原不受
	// dnsmasq 状态影响）。
	forceApplied := false
	forceDetail := ""
	if cfg.ForceProxy && !applied {
		forceDetail = "dnsmasq 未生效，已跳过强制 DNS 代理下发"
	} else {
		runner := s.aclApplier
		if runner == nil {
			forceDetail = "no runner configured"
		} else {
			var ok bool
			ok, forceDetail = dnsproxy.ApplyForcedProxy(runner, cfg.ForceProxy, cfg.ForceProxyIP)
			forceApplied = ok
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":       applied,
		"config":        cfg,
		"dnsmasq":       dnsproxy.RenderDnsmasq(cfg),
		"force_applied": forceApplied,
		"force_detail":  forceDetail,
		"detail":        detail,
	})
}

// handleDNSResolve resolves a name through the local resolver.
// The name is validated inside dnsproxy.Resolve before any command runs.
func (s *Server) handleDNSResolve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10132, "invalid body", err.Error()))
		return
	}
	ips, err := dnsproxy.Resolve(s.aclApplier, req.Name)
	if err != nil {
		writeJSON(w, 404, errBody(10133, "resolve failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"name": req.Name,
		"ips":  ips,
	})
}

// handleGetDNSStatus reports dnsmasq's running state, whether the rendered
// config file exists, and the configured upstreams.
func (s *Server) handleGetDNSStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadDNSConfig()
	running := false
	statusDetail := ""
	if s.aclApplier != nil {
		if out, err := s.aclApplier.Run("systemctl", "is-active", "dnsmasq"); err == nil {
			running = out == "active"
			statusDetail = out
		} else {
			statusDetail = err.Error()
		}
	}
	confExists := false
	if _, err := os.Stat(dnsproxy.DefaultConfPath); err == nil {
		confExists = true
	}
	writeJSON(w, 200, map[string]interface{}{
		"running":     running,
		"status":      statusDetail,
		"conf_exists": confExists,
		"conf_path":   dnsproxy.DefaultConfPath,
		"enabled":     cfg.Enabled,
		"upstreams":   cfg.Upstreams,
		"cache_size":  cfg.CacheSize,
		"force_proxy": cfg.ForceProxy,
	})
}
