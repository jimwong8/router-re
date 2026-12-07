package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

// v6-6-api: IPv6 WAN / RA advanced configuration and observation endpoints.
// These handlers only save configuration and render a plan/UCI snippet; they
// never claim a daemon was reconfigured. Applying WAN needs odhcpd/ndppd and
// applying RA needs odhcpd, none of which this endpoint drives.
const (
	errIPv6WANBody         = 13030
	errIPv6WANConfig       = 13031
	errIPv6WANStore        = 13034
	errIPv6RAAdvancedBody  = 13032
	errIPv6RAAdvancedCfg   = 13033
	errIPv6RAAdvancedStore = 13035
	// p150 compatibility codes.
	errIPv6BadIface   = 13025
	errIPv6NeighRead  = 13026
	errIPv6LeaseRead  = 13027
	errIPv6LeaseParse = 13036
)

// dhcpV6LeaseFile is overridable in tests; production uses dnsmasq's default
// lease file (v4 and v6 leases share it, the parser filters by address family).
var dhcpV6LeaseFile = "/var/lib/misc/dnsmasq.leases"

// defaultWANConfig is the response when no WAN config has been saved yet.
func defaultWANConfig() ipv6.WANConfig {
	return ipv6.WANConfig{Mode: ipv6.WANModeDHCP, Enabled: false, Metric: 1, MTU: 0}
}

// POST /api/v1/ipv6/wan — save + dry-run plan only, never applied.
func (s *Server) handleSetIPv6WAN(w http.ResponseWriter, r *http.Request) {
	var cfg ipv6.WANConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(errIPv6WANBody, "invalid body", err.Error()))
		return
	}
	if err := ipv6.ValidateWAN(cfg); err != nil {
		writeJSON(w, 422, errBody(errIPv6WANConfig, "invalid wan config", err.Error()))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6WANStore, "save wan config failed", err.Error()))
		return
	}
	if err := s.store.Set("ipv6", "wan", string(b)); err != nil {
		writeJSON(w, 500, errBody(errIPv6WANStore, "save wan config failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": false,
		"plan":    ipv6.RenderWAN(cfg),
		"detail":  "仅保存并生成计划，未下发",
		"config":  cfg,
	})
}

// GET /api/v1/ipv6/wan — real implementation (not a stub). This function is
// registered as s.handleGetIPv6WAN in server.go and is the single read path.
func (s *Server) handleGetIPv6WAN(w http.ResponseWriter, r *http.Request) {
	cfg := defaultWANConfig()
	if raw, _ := s.store.Get("ipv6", "wan"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"plan":   ipv6.RenderWAN(cfg),
	})
}

// GET /api/v1/ipv6/ra-advanced
func (s *Server) handleGetIPv6RAAdvanced(w http.ResponseWriter, r *http.Request) {
	cfg := ipv6.RAAdvanced{}
	if raw, _ := s.store.Get("ipv6", "ra_advanced"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"uci":    ipv6.RenderOdhcpd(cfg, 0),
	})
}

// inheritedWANRAMTU reads the saved WAN config and returns the MTU a
// downstream RA may inherit (0 means "do not force").
func (s *Server) inheritedWANRAMTU() int {
	raw, _ := s.store.Get("ipv6", "wan")
	if raw == "" {
		return 0
	}
	var wan ipv6.WANConfig
	if err := json.Unmarshal([]byte(raw), &wan); err != nil {
		return 0
	}
	parents := []ipv6.ParentWAN{{Iface: wan.Iface, RAMTU: wan.MTU}}
	return ipv6.InheritRAMTU(parents)
}

// POST /api/v1/ipv6/ra-advanced — save + UCI render only, never applied.
func (s *Server) handleSetIPv6RAAdvanced(w http.ResponseWriter, r *http.Request) {
	var cfg ipv6.RAAdvanced
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(errIPv6RAAdvancedBody, "invalid body", err.Error()))
		return
	}
	if err := ipv6.ValidateRAAdvanced(cfg); err != nil {
		writeJSON(w, 422, errBody(errIPv6RAAdvancedCfg, "invalid ra advanced config", err.Error()))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6RAAdvancedStore, "save ra advanced config failed", err.Error()))
		return
	}
	if err := s.store.Set("ipv6", "ra_advanced", string(b)); err != nil {
		writeJSON(w, 500, errBody(errIPv6RAAdvancedStore, "save ra advanced config failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": false,
		"uci":     ipv6.RenderOdhcpd(cfg, s.inheritedWANRAMTU()),
		"detail":  "仅保存并渲染 UCI，未下发",
		"config":  cfg,
	})
}

// GET /api/v1/ipv6/leases
func (s *Server) handleGetIPv6Leases(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(dhcpV6LeaseFile)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, 200, map[string]interface{}{
				"leases": []ipv6.Lease{},
				"count":  0,
				"total":  0, // legacy alias
				"source": dhcpV6LeaseFile,
				"reason": "租约文件不存在：" + err.Error(),
			})
			return
		}
		writeJSON(w, 500, errBody(errIPv6LeaseRead, "lease file read failed", err.Error()))
		return
	}
	leases, err := ipv6.ParseDnsmasqDhcpv6Leases(string(raw))
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6LeaseParse, "lease parse failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"leases": leases,
		"count":  len(leases),
		"total":  len(leases), // legacy alias
		"source": dhcpV6LeaseFile,
	})
}

// GET /api/v1/ipv6/neighbors
func (s *Server) handleGetIPv6Neighbors(w http.ResponseWriter, r *http.Request) {
	iface := strings.TrimSpace(r.URL.Query().Get("iface"))
	if iface != "" && !ipv6.ValidIface(iface) {
		writeJSON(w, 422, errBody(errIPv6BadIface, "invalid iface",
			"接口名只允许 [A-Za-z0-9_.:@-]，长度不超过 15 字节，例如 eth0 / br-lan / wg0"))
		return
	}
	runner := execx.Runner(execx.DefaultRunner{})
	if s.aclApplier != nil {
		runner = s.aclApplier
	}
	// argv slice: never concatenate user input into a shell string.
	args := []string{"-6", "neighbor", "show"}
	if iface != "" {
		args = append(args, "dev", iface)
	}
	out, err := runner.Run("ip", args...)
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6NeighRead, "ip -6 neighbor show failed", err.Error()))
		return
	}
	neighbors := ipv6.ParseIPv6Neighbors(out)
	if iface != "" {
		filtered := make([]ipv6.Neighbor, 0, len(neighbors))
		for _, n := range neighbors {
			if n.Iface == iface {
				filtered = append(filtered, n)
			}
		}
		neighbors = filtered
	}
	writeJSON(w, 200, map[string]interface{}{
		"neighbors": neighbors,
		"count":     len(neighbors),
		"total":     len(neighbors), // legacy alias
	})
}
