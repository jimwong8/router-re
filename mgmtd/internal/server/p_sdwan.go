package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/gretun"
	"github.com/jimwong/router-re/mgmtd/internal/ipsec"
	"github.com/jimwong/router-re/mgmtd/internal/sdwan"
)

const sdwanStoreKey = "mesh"

// sdwan registers multi-site mesh management.
func (s *Server) sdwan() {
	s.mux.HandleFunc("GET /api/v1/sdwan/mesh", s.auth(s.handleGetMesh))
	s.mux.HandleFunc("POST /api/v1/sdwan/mesh", s.auth(s.auditWrap("sdwan.mesh.set", s.handleSetMesh)))
	s.mux.HandleFunc("GET /api/v1/sdwan/plan", s.auth(s.handleMeshPlan))
	s.mux.HandleFunc("POST /api/v1/sdwan/apply", s.auth(s.auditWrap("sdwan.apply", s.handleMeshApply)))
}

func (s *Server) handleGetMesh(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get("sdwan", sdwanStoreKey)
	if strings.TrimSpace(raw) == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"mesh": nil, "local": ""})
		return
	}
	var body struct {
		Mesh  sdwan.Mesh `json:"mesh"`
		Local string     `json:"local"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"mesh": nil, "local": "", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"mesh": body.Mesh, "local": body.Local})
}

// handleSetMesh stores the topology. The body is {mesh, local}: the mesh is
// identical on every site, `local` says which site this box is.
func (s *Server) handleSetMesh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mesh  sdwan.Mesh `json:"mesh"`
		Local string     `json:"local"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "invalid json: " + err.Error()})
		return
	}
	if err := body.Mesh.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}
	if _, err := body.Mesh.Plan(body.Local); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}
	// The site name doubles as the mesh identity in the store; keep the whole
	// document so the same file can be shipped to every router unchanged.
	payload := map[string]interface{}{"mesh": body.Mesh, "local": body.Local}
	buf, err := json.Marshal(payload)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := s.store.Set("sdwan", sdwanStoreKey, string(buf)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "local": body.Local})
}

func (s *Server) currentPlan() (sdwan.Plan, error) {
	raw, _ := s.store.Get("sdwan", sdwanStoreKey)
	if strings.TrimSpace(raw) == "" {
		return sdwan.Plan{}, errNoMesh
	}
	var body struct {
		Mesh  sdwan.Mesh `json:"mesh"`
		Local string     `json:"local"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return sdwan.Plan{}, errNoMesh
	}
	return body.Mesh.Plan(body.Local)
}

type meshError string

func (e meshError) Error() string { return string(e) }

const errNoMesh = meshError("no mesh configured")

func (s *Server) handleMeshPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := s.currentPlan()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	// Secrets must not leak through the plan preview.
	if len(plan.IPsec) > 0 {
		plan.IPsec = ipsec.Redacted(plan.IPsec)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "plan": plan})
}

// handleMeshApply is the "one command builds the whole mesh" path: it expands
// the topology into tunnel definitions and applies both transports.
func (s *Server) handleMeshApply(w http.ResponseWriter, r *http.Request) {
	plan, err := s.currentPlan()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}

	if len(plan.GRE) > 0 {
		if err := gretun.ApplyAll(s.greRunner, plan.GRE); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "transport": "gre", "error": err.Error(),
			})
			return
		}
		// Routes over the tunnels: without them only the tunnel endpoints are
		// reachable, which looks like "the VPN works but nothing replies".
		for _, rt := range plan.Routes {
			// proto static tags the route as ours: `ip route` then shows where
			// it came from, and a cleanup can remove exactly these instead of
			// guessing by destination.
			if _, err := s.greRunner.Run("ip", "route", "replace", rt.Destination, "dev", rt.Device, "proto", "static"); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
					"ok": false, "transport": "gre", "error": "route " + rt.Destination + ": " + err.Error(),
				})
				return
			}
		}
	}

	if len(plan.IPsec) > 0 {
		rendered, err := ipsec.Render(plan.IPsec)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		path := routerIPsecConfPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		if err := os.WriteFile(path, []byte(rendered), 0o600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		out, err := s.swanctlRunner.Run("swanctl", "--load-all")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "transport": "ipsec", "written": path,
				"error": strings.TrimSpace(out + " " + err.Error()),
			})
			return
		}
	}

	// Persist the expanded plan under the same keys the single-tunnel APIs use.
	// Otherwise /tunnel/gre/status reports "nothing" right after a successful
	// mesh apply, which reads as a failed rollout.
	if len(plan.GRE) > 0 {
		if buf, err := json.Marshal(plan.GRE); err == nil {
			_ = s.store.Set("tunnel", greStoreKey, string(buf))
		}
	}
	if len(plan.IPsec) > 0 {
		if buf, err := json.Marshal(plan.IPsec); err == nil {
			_ = s.store.Set("tunnel", ipsecStoreKey, string(buf))
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"local":   plan.Local,
		"gre":     len(plan.GRE),
		"routes":  len(plan.Routes),
		"ipsec":   len(plan.IPsec),
		"skipped": plan.Skipped,
	})
}
