package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/ipsec"
)

const ipsecStoreKey = "config"

// ipsecConfPath returns where the generated swanctl include file lives.
// Overridable so tests never touch the real strongSwan configuration.
func routerIPsecConfPath() string {
	if v := os.Getenv("MGM_IPSEC_CONF"); v != "" {
		return v
	}
	return "/etc/swanctl/conf.d/router-re.conf"
}

// ipsec registers site-to-site IPsec management.
func (s *Server) ipsec() {
	s.mux.HandleFunc("GET /api/v1/tunnel/ipsec", s.auth(s.handleGetIPsec))
	s.mux.HandleFunc("POST /api/v1/tunnel/ipsec", s.auth(s.auditWrap("tunnel.ipsec.set", s.handleSetIPsec)))
	s.mux.HandleFunc("POST /api/v1/tunnel/ipsec/apply", s.auth(s.auditWrap("tunnel.ipsec.apply", s.handleApplyIPsec)))
	s.mux.HandleFunc("GET /api/v1/tunnel/ipsec/status", s.auth(s.handleIPsecStatus))
}

func (s *Server) loadIPsecConns() []ipsec.Conn {
	raw, _ := s.store.Get("tunnel", ipsecStoreKey)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []ipsec.Conn
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func (s *Server) handleGetIPsec(w http.ResponseWriter, r *http.Request) {
	// Secrets never leave the process, even to an authenticated caller: a read
	// from a proxy log would be just as damaging as an unauthenticated read.
	writeJSON(w, http.StatusOK, map[string]interface{}{"conns": ipsec.Redacted(s.loadIPsecConns())})
}

func (s *Server) handleSetIPsec(w http.ResponseWriter, r *http.Request) {
	// Same absent-means-enabled rule as the GRE endpoint: a Conn's Enabled is a
	// plain bool, so omitting the field would silently store the connection
	// disabled and apply would write it out of the config file.
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(11023, "invalid json", err.Error()))
		return
	}
	// An explicit clear is a deliberate act. It uses a different body shape on
	// purpose, so an accidental empty array from a failed frontend load cannot
	// wipe every saved tunnel.
	var clearReq struct {
		Clear bool `json:"clear"`
	}
	if err := json.Unmarshal(body, &clearReq); err == nil && clearReq.Clear {
		if err := s.store.Set("tunnel", ipsecStoreKey, "[]"); err != nil {
			writeJSON(w, http.StatusInternalServerError, errBody(11025, "clear failed", err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "conns": []ipsec.Conn{}})
		return
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(body, &raws); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(11023, "invalid json", err.Error()))
		return
	}
	// A GET with a failed load may hand back an empty form. Saving an empty array
	// used to wipe every saved tunnel (and the next apply wrote an empty
	// swanctl config). Requiring an explicit clear keeps that a deliberate act.
	if len(raws) == 0 {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(11022, "empty conns rejected", "保存空列表会清除所有隧道；如确需清空请显式提交 {\"clear\":true}"))
		return
	}
	incoming := make([]ipsec.Conn, 0, len(raws))
	for i, raw := range raws {
		var c ipsec.Conn
		if err := json.Unmarshal(raw, &c); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "conns[" + strconv.Itoa(i) + "]: " + err.Error()})
			return
		}
		var probe struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.Unmarshal(raw, &probe); err == nil && probe.Enabled == nil {
			c.Enabled = true
		}
		incoming = append(incoming, c)
	}
	// A GET returns the PSK as "********"; if that comes back in a PUT the
	// caller did not change the secret and we must keep the stored one.
	existing := map[string]string{}
	for _, c := range s.loadIPsecConns() {
		existing[c.Name] = c.PSK
	}
	seen := map[string]bool{}
	for i := range incoming {
		if prev, ok := existing[incoming[i].Name]; ok && incoming[i].PSK == "********" {
			incoming[i].PSK = prev
		}
		if err := incoming[i].Validate(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{
				"error": "conns[" + strconv.Itoa(i) + "]: " + err.Error(),
			})
			return
		}
		if seen[incoming[i].Name] {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "duplicate conn " + incoming[i].Name})
			return
		}
		seen[incoming[i].Name] = true
	}
	stored, err := json.Marshal(incoming)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := s.store.Set("tunnel", ipsecStoreKey, string(stored)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "conns": ipsec.Redacted(incoming)})
}

// handleApplyIPsec renders the config, writes it and asks strongSwan to load it.
func (s *Server) handleApplyIPsec(w http.ResponseWriter, r *http.Request) {
	conns := s.loadIPsecConns()
	rendered, err := ipsec.Render(conns)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}

	path := routerIPsecConfPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	// 0600: the file contains pre-shared keys in clear text.
	if err := os.WriteFile(path, []byte(rendered), 0o600); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := os.Chmod(path, 0o600); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}

	out, err := s.swanctlRunner.Run("swanctl", "--load-all")
	if err != nil {
		// The config is on disk; report both facts so the operator knows the
		// file is written and what strongSwan objected to.
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"ok": false, "written": path, "error": strings.TrimSpace(out + " " + err.Error()),
		})
		return
	}
	enabled := 0
	for _, c := range conns {
		if c.Enabled {
			enabled++
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "written": path, "conns": enabled, "output": strings.TrimSpace(out),
	})
}

func (s *Server) handleIPsecStatus(w http.ResponseWriter, r *http.Request) {
	out, err := s.swanctlRunner.Run("swanctl", "--list-sas")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok": false, "error": strings.TrimSpace(err.Error()), "raw": out,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "raw": out})
}
