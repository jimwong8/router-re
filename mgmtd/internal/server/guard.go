package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/attackguard"
	"github.com/jimwong/router-re/mgmtd/internal/webfilter"
)

func (s *Server) handleGetWebfilterRules(w http.ResponseWriter, r *http.Request) {
	rules := []webfilter.Rule{}
	if raw, _ := s.store.Get("webfilter", "rules"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &rules)
	}
	writeJSON(w, 200, map[string]interface{}{
		"rules":   rules,
		"dnsmasq": webfilter.RenderDnsmasq(rules),
	})
}

func (s *Server) handleSetWebfilterRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rules []webfilter.Rule `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10120, "invalid body", err.Error()))
		return
	}
	if len(req.Rules) == 0 {
		writeJSON(w, 422, errBody(10121, "empty rule set", "POST /webfilter/rules must carry at least one rule"))
		return
	}
	if err := webfilter.Validate(req.Rules); err != nil {
		writeJSON(w, 422, errBody(10122, "validation failed", err.Error()))
		return
	}
	b, _ := json.Marshal(req.Rules)
	_ = s.store.Set("webfilter", "rules", string(b))
	applied := false
	detail := ""
	if s.aclApplier != nil {
		if err := webfilter.Apply(s.aclApplier, req.Rules, "/etc/dnsmasq.d/router-re-webfilter.conf"); err != nil {
			detail = err.Error()
		} else {
			applied = true
			detail = "dnsmasq restarted with new rules"
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": applied,
		"rules":   req.Rules,
		"dnsmasq": webfilter.RenderDnsmasq(req.Rules),
		"detail":  detail,
	})
}

func (s *Server) handleGetAttackGuard(w http.ResponseWriter, r *http.Request) {
	cfg := attackguard.Config{}
	raw, _ := s.store.Get("security", "attackguard")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	// read back live nft state if possible
	nft := ""
	if s.aclApplier != nil {
		if out, err := s.aclApplier.Run("nft", "list", "table", "inet", "router_guard"); err == nil {
			nft = out
		}
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg, "nft": nft})
}

func (s *Server) handleSetAttackGuard(w http.ResponseWriter, r *http.Request) {
	var cfg attackguard.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(10123, "invalid body", err.Error()))
		return
	}
	if err := attackguard.Validate(cfg); err != nil {
		writeJSON(w, 422, errBody(10124, "validation failed", err.Error()))
		return
	}
	// Persist first: the operator's configuration must survive even when the
	// live apply fails (no CAP_NET_ADMIN in a dev box, nft not installed, a
	// transient kernel error). The response reports `applied` separately so
	// the UI can show "saved but not active" instead of losing the edit.
	b, _ := json.Marshal(cfg)
	_ = s.store.Set("security", "attackguard", string(b))

	applied := false
	detail := ""
	nftOut := attackguard.RenderNft(cfg)
	if s.aclApplier != nil {
		// 已禁用：删除内核里的 router_guard 表（忽略“不存在”），不再建空壳表。
		// 否则 Enabled=false 仍会 delete+create 一张全注释的表，base chain
		// 仍是 type filter hook input priority filter; policy accept;，
		// 运维会误以为关掉了，实际还有一个空壳表挂在内核里。
		if !cfg.Enabled {
			if _, err := s.aclApplier.Run("nft", "delete", "table", "inet", "router_guard"); err != nil {
				// 表本身不存在也算“已清理”，只把真正的意外错误报上去。
				if !strings.Contains(err.Error(), "No such file or directory") &&
					!strings.Contains(err.Error(), "does not exist") &&
					!strings.Contains(err.Error(), "No such table") {
					detail = err.Error()
				} else {
					applied = true
					detail = "nft table router_guard removed (attackguard disabled)"
				}
			} else {
				applied = true
				detail = "nft table router_guard removed (attackguard disabled)"
			}
			writeJSON(w, 200, map[string]interface{}{
				"applied": applied,
				"config":  cfg,
				"nft":     nftOut,
				"detail":  detail,
			})
			return
		}
		if err := attackguard.Apply(s.aclApplier, cfg); err != nil {
			detail = err.Error()
		} else {
			applied = true
			detail = "nft table router_guard applied"
			if out, err := s.aclApplier.Run("nft", "list", "table", "inet", "router_guard"); err == nil {
				nftOut = out
			}
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": applied,
		"config":  cfg,
		"nft":     nftOut,
		"detail":  detail,
	})
}
