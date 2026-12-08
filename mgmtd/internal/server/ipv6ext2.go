package server

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"

	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

const (
	errIPv6ACLBody     = 13200
	errIPv6ACLConfig   = 13201
	errIPv6ACLStore    = 13202
	errIPv6NDPBody     = 13203
	errIPv6NDPConfig   = 13204
	errIPv6NDPStore    = 13205
	errIPv6TrafficRead = 13206
)

func (s *Server) handleGetIPv6ACL(w http.ResponseWriter, r *http.Request) {
	cfg := ipv6.MACACL{Mode: "disable", MACs: []string{}}
	if raw, _ := s.store.Get("ipv6", "acl"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.MACs == nil {
		cfg.MACs = []string{}
	}
	plan, _ := ipv6.RenderDHCP6ACL(cfg, "lan0")
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"plan":   plan,
	})
}

func (s *Server) handleSetIPv6ACL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ipv6.MACACL
		LANIface string `json:"lan_iface"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errIPv6ACLBody, "invalid body", err.Error()))
		return
	}
	if err := ipv6.ValidateMACACL(req.MACACL); err != nil {
		writeJSON(w, 422, errBody(errIPv6ACLConfig, "invalid dhcpv6 acl", err.Error()))
		return
	}
	iface := req.LANIface
	if iface == "" {
		iface = "lan0"
	}
	b, err := json.Marshal(req.MACACL)
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6ACLStore, "save acl failed", err.Error()))
		return
	}
	if err := s.store.Set("ipv6", "acl", string(b)); err != nil {
		writeJSON(w, 500, errBody(errIPv6ACLStore, "save acl failed", err.Error()))
		return
	}
	plan, perr := ipv6.RenderDHCP6ACL(req.MACACL, iface)
	if perr != nil {
		writeJSON(w, 422, errBody(errIPv6ACLConfig, "invalid dhcpv6 acl", perr.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": false,
		"config":  req.MACACL,
		"plan":    plan,
		"detail":  "仅保存并生成命令，未下发",
	})
}

func (s *Server) handleGetIPv6NDPRelay(w http.ResponseWriter, r *http.Request) {
	cfg := ipv6.NDPRelayConfig{}
	if raw, _ := s.store.Get("ipv6", "ndp_relay"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"plan":   ipv6.RenderNDPRelayPlan(cfg),
	})
}

func (s *Server) handleSetIPv6NDPRelay(w http.ResponseWriter, r *http.Request) {
	var cfg ipv6.NDPRelayConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(errIPv6NDPBody, "invalid body", err.Error()))
		return
	}
	if err := ipv6.ValidateNDPRelay(cfg); err != nil {
		writeJSON(w, 422, errBody(errIPv6NDPConfig, "invalid ndp relay", err.Error()))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6NDPStore, "save ndp relay failed", err.Error()))
		return
	}
	if err := s.store.Set("ipv6", "ndp_relay", string(b)); err != nil {
		writeJSON(w, 500, errBody(errIPv6NDPStore, "save ndp relay failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": false,
		"config":  cfg,
		"plan":    ipv6.RenderNDPRelayPlan(cfg),
		"detail":  "仅保存并生成命令，未下发",
	})
}

func (s *Server) handleGetIPv6Traffic(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6TrafficRead, "proc net dev read failed", err.Error()))
		return
	}
	m, err := ipv6.ParseProcNetDevV6(string(raw))
	if err != nil {
		writeJSON(w, 500, errBody(errIPv6TrafficRead, "proc net dev parse failed", err.Error()))
		return
	}
	ifaces := make([]ipv6.IFTraffic, 0, len(m))
	for _, v := range m {
		ifaces = append(ifaces, v)
	}
	sort.Slice(ifaces, func(i, j int) bool { return ifaces[i].Iface < ifaces[j].Iface })
	writeJSON(w, 200, map[string]interface{}{
		"interfaces": ifaces,
		"count":      len(ifaces),
		"source":     "/proc/net/dev",
	})
}
