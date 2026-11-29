package server

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/dockermgr"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// GET /api/v1/docker
// Returns the real local Docker service state. A missing engine is not an
// error: it is an explicit installed=false state that the UI can explain.
func (s *Server) handleGetDocker(w http.ResponseWriter, r *http.Request) {
	mgr := s.dockerMgr
	if mgr == nil {
		mgr = dockermgr.New(execx.DefaultRunner{})
	}
	writeJSON(w, http.StatusOK, mgr.Status())
}

// POST /api/v1/docker/service body {enabled:bool, confirm?:bool}
// Enable: systemctl enable docker + start docker.
// Disable: systemctl disable docker + stop docker; requires confirm=true.
func (s *Server) handleSetDockerService(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Enabled && !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10681, "confirm required to stop Docker",
			"停止 Docker 会停止所有容器；请带 confirm:true 重试"))
		return
	}

	mgr := s.dockerMgr
	if mgr == nil {
		mgr = dockermgr.New(execx.DefaultRunner{})
	}
	st, err := mgr.SetEnabled(body.Enabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10682, "docker service switch failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"applied": true,
		"enabled": body.Enabled,
		"status":  st,
	})
}
