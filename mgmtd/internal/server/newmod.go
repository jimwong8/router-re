package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
	"github.com/jimwong/router-re/mgmtd/internal/ipsec"
	"github.com/jimwong/router-re/mgmtd/internal/ovpn"
	"github.com/jimwong/router-re/mgmtd/internal/timesched"
	"github.com/jimwong/router-re/mgmtd/internal/voucher"
	"github.com/jimwong/router-re/mgmtd/internal/vpn"
)

const (
	errOVPNRevokedBody = 13400
	errOVPNRevokeBody  = 13401
	errOVPNRevoke      = 13402
	errOVNPCRL         = 13403
	errDHCPv6Body      = 13404
	errDHCPv6Config    = 13405
	errDHCPv6Store     = 13406
	errIPsecBody       = 13407
	errIPsecPreset     = 13408
	errWGBody          = 13409
	errWGClient        = 13410
	errTimeBody        = 13411
	errTimeMatch       = 13412
	errVoucherBody     = 13413
	errVoucherURLCode  = 13414
	errVoucherBatch    = 13415
)

// --- OpenVPN revoke ---

func (s *Server) handleGetOVPNRevoked(w http.ResponseWriter, r *http.Request) {
	ca, err := ovpn.LoadOrCreate(openvpnPKIDir)
	if err != nil {
		writeJSON(w, 500, errBody(errOVPNRevokedBody, "load ca failed", err.Error()))
		return
	}
	entries, err := ca.ListRevoked()
	if err != nil {
		writeJSON(w, 500, errBody(errOVPNRevokedBody, "list revoked failed", err.Error()))
		return
	}
	if entries == nil {
		entries = []ovpn.RevokedEntry{}
	}
	writeJSON(w, 200, map[string]interface{}{"revoked": entries})
}

func (s *Server) handleRevokeOVPN(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CN     string `json:"cn"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errOVPNRevokeBody, "invalid body", err.Error()))
		return
	}
	if err := ovpn.ValidateCN(req.CN); err != nil {
		writeJSON(w, 422, errBody(errOVPNRevoke, "invalid cn", err.Error()))
		return
	}
	ca, err := ovpn.LoadOrCreate(openvpnPKIDir)
	if err != nil {
		writeJSON(w, 500, errBody(errOVPNRevoke, "load ca failed", err.Error()))
		return
	}
	if err := ca.RevokeClient(req.CN, req.Reason); err != nil {
		writeJSON(w, 422, errBody(errOVPNRevoke, "revoke failed", err.Error()))
		return
	}
	crlPath, err := ca.WriteCRL()
	crlWritten := err == nil
	if err != nil {
		crlPath = ""
	}
	writeJSON(w, 200, map[string]interface{}{
		"revoked":     true,
		"crl_written": crlWritten,
		"crl_path":    crlPath,
	})
}

func (s *Server) handleGetOVNPCRL(w http.ResponseWriter, r *http.Request) {
	ca, err := ovpn.LoadOrCreate(openvpnPKIDir)
	if err != nil {
		writeJSON(w, 500, errBody(errOVNPCRL, "load ca failed", err.Error()))
		return
	}
	pemBytes, err := ca.CRLPEM()
	if err != nil {
		writeJSON(w, 500, errBody(errOVNPCRL, "crl failed", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.WriteHeader(200)
	_, _ = w.Write(pemBytes)
}

// --- DHCPv6 server ---

func (s *Server) handleGetDHCPv6Server(w http.ResponseWriter, r *http.Request) {
	cfg := dhcp.V6Server{}
	if raw, _ := s.store.Get("dhcpv6", "server"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg})
}

func (s *Server) handleSetDHCPv6Server(w http.ResponseWriter, r *http.Request) {
	var cfg dhcp.V6Server
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(errDHCPv6Body, "invalid body", err.Error()))
		return
	}
	if err := dhcp.ValidateV6Server(cfg); err != nil {
		writeJSON(w, 422, errBody(errDHCPv6Config, "invalid dhcpv6 server", err.Error()))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(errDHCPv6Store, "save failed", err.Error()))
		return
	}
	if err := s.store.Set("dhcpv6", "server", string(b)); err != nil {
		writeJSON(w, 500, errBody(errDHCPv6Store, "save failed", err.Error()))
		return
	}
	warnings := cfg.Warnings()
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":  false,
		"config":   cfg,
		"rendered": dhcp.RenderDhcpRangeV6(cfg),
		"warnings": warnings,
		"detail":   "仅保存并渲染 dnsmasq 片段，未下发",
	})
}

// --- IPsec role preset ---

func (s *Server) handleIPsecRolePreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role       string `json:"role"`
		LocalAddr  string `json:"local_addr"`
		RemoteAddr string `json:"remote_addr"`
		BehindNAT  bool   `json:"behind_nat"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errIPsecBody, "invalid body", err.Error()))
		return
	}
	preset, err := ipsec.BuildRolePreset(ipsec.Role(req.Role), req.LocalAddr, req.RemoteAddr, req.BehindNAT)
	if err != nil {
		writeJSON(w, 422, errBody(errIPsecPreset, "invalid role preset", err.Error()))
		return
	}
	swanctl, err := ipsec.RenderRolePreset(preset)
	if err != nil {
		writeJSON(w, 422, errBody(errIPsecPreset, "render failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"preset":  preset,
		"swanctl": swanctl,
		"explain": ipsec.ExplainRole(preset.Role),
	})
}

// --- WG client ---

func (s *Server) handleWGClient(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string   `json:"name"`
		ServerPubKey string   `json:"server_pubkey"`
		Endpoint     string   `json:"endpoint"`
		ClientAddr   string   `json:"client_addr"`
		DNS          []string `json:"dns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errWGBody, "invalid body", err.Error()))
		return
	}
	cfg, err := vpn.NewClientPeer(req.Name, req.ServerPubKey, req.Endpoint, req.ClientAddr, req.DNS, nil)
	if err != nil {
		writeJSON(w, 422, errBody(errWGClient, "invalid client", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"config": vpn.RenderClientConfig(cfg),
		"url":    vpn.ConfigAsURL(cfg),
	})
}

// --- timesched match ---

func (s *Server) handleTimeSchedMatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Schedule timesched.Schedule `json:"schedule"`
		At       string             `json:"at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errTimeBody, "invalid body", err.Error()))
		return
	}
	at, err := time.Parse(time.RFC3339, req.At)
	if err != nil {
		writeJSON(w, 422, errBody(errTimeMatch, "invalid time", err.Error()))
		return
	}
	match := timesched.MatchSchedule(req.Schedule, at)
	next, ok := timesched.NextTransition(req.Schedule, at)
	nextStr := ""
	if ok {
		nextStr = next.Format(time.RFC3339)
	}
	writeJSON(w, 200, map[string]interface{}{
		"match":           match,
		"next_transition": nextStr,
		"describe":        timesched.DescribeSchedule(req.Schedule),
	})
}

// --- voucher ---

func (s *Server) handleVoucherURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BaseURL string `json:"base_url"`
		Code    string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errVoucherBody, "invalid body", err.Error()))
		return
	}
	u, err := voucher.VoucherURL(req.BaseURL, req.Code)
	if err != nil {
		writeJSON(w, 422, errBody(errVoucherURLCode, "invalid voucher url", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"url": u})
}

func (s *Server) handleVoucherBatchValidate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Codes []string `json:"codes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errVoucherBody, "invalid body", err.Error()))
		return
	}
	if err := voucher.ValidateVoucherBatch(req.Codes); err != nil {
		writeJSON(w, 422, errBody(errVoucherBatch, "invalid codes", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"valid": true, "count": len(req.Codes)})
}
