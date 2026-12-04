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
	// Decode twice: once into the tunnel and once into a shape that can tell
	// "enabled": false from "the field was absent". A Tunnel's Enabled is a
	// plain bool, so an omitted field becomes false and the tunnel is stored
	// disabled — someone POSTing a name and a peer address, the obvious
	// minimum, would create nothing and get no warning. Absent means on.
	var raws []json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raws); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "invalid json: " + err.Error()})
		return
	}
	incoming := make([]gretun.Tunnel, 0, len(raws))
	for i, raw := range raws {
		var t gretun.Tunnel
		if err := json.Unmarshal(raw, &t); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "tunnels[" + strconv.Itoa(i) + "]: " + err.Error()})
			return
		}
		var probe struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.Unmarshal(raw, &probe); err == nil && probe.Enabled == nil {
			t.Enabled = true
		}
		incoming = append(incoming, t)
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
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "applied": 0, "disabled": 0})
		return
	}
	applied, disabled := 0, 0
	for _, t := range tunnels {
		if err := gretun.Apply(s.greRunner, t); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "applied": applied, "disabled": disabled, "error": t.Name + ": " + err.Error(),
			})
			return
		}
		// A disabled tunnel applies as "delete the link", which succeeds
		// without creating anything. Counting it as applied makes the number
		// answer "how many definitions did I walk" instead of "how many
		// tunnels are now up" — and those differ exactly when something is
		// wrong.
		if t.Enabled {
			applied++
		} else {
			disabled++
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "applied": applied, "disabled": disabled})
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
