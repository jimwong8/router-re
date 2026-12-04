package server

import (
	"encoding/json"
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
	var incoming []ipsec.Conn
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "invalid json: " + err.Error()})
		return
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
	body, err := json.Marshal(incoming)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := s.store.Set("tunnel", ipsecStoreKey, string(body)); err != nil {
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
