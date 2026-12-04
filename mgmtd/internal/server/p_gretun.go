package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/gretun"
)

const greStoreKey = "tunnels"

// gre registers GRE tunnel management.
func (s *Server) gre() {
	s.mux.HandleFunc("GET /api/v1/tunnel/gre", s.auth(s.handleGetGre))
	s.mux.HandleFunc("POST /api/v1/tunnel/gre", s.auth(s.auditWrap("tunnel.gre.set", s.handleSetGre)))
	s.mux.HandleFunc("POST /api/v1/tunnel/gre/apply", s.auth(s.auditWrap("tunnel.gre.apply", s.handleApplyGre)))
	s.mux.HandleFunc("GET /api/v1/tunnel/gre/status", s.auth(s.handleGreStatus))
}

func (s *Server) loadGreTunnels() []gretun.Tunnel {
	raw, _ := s.store.Get("tunnel", greStoreKey)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []gretun.Tunnel
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func (s *Server) handleGetGre(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"tunnels": s.loadGreTunnels()})
}

// handleSetGre saves the definitions. It does not touch the kernel: applying is
// a separate, audited step, because tearing down a live tunnel in the middle of
// a save is not something an operator asks for by editing a list.
func (s *Server) handleSetGre(w http.ResponseWriter, r *http.Request) {
	var incoming []gretun.Tunnel
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "invalid json: " + err.Error()})
		return
	}
	seen := map[string]bool{}
	for i, t := range incoming {
		if err := t.Validate(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "tunnels[" + strconv.Itoa(i) + "]: " + err.Error()})
			return
		}
		if seen[t.Name] {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "duplicate tunnel name " + t.Name})
			return
		}
		seen[t.Name] = true
	}
	body, err := json.Marshal(incoming)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := s.store.Set("tunnel", greStoreKey, string(body)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "tunnels": incoming})
}

func (s *Server) handleApplyGre(w http.ResponseWriter, r *http.Request) {
	tunnels := s.loadGreTunnels()
	if len(tunnels) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "applied": 0})
		return
	}
	applied := 0
	for _, t := range tunnels {
		if err := gretun.Apply(s.greRunner, t); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "applied": applied, "error": t.Name + ": " + err.Error(),
			})
			return
		}
		applied++
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "applied": applied})
}

func (s *Server) handleGreStatus(w http.ResponseWriter, r *http.Request) {
	tunnels := s.loadGreTunnels()
	out := make([]gretun.Status, 0, len(tunnels))
	for _, t := range tunnels {
		st := gretun.Query(s.greRunner, t.Name)
		st.Name = t.Name
		out = append(out, st)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": out})
}
