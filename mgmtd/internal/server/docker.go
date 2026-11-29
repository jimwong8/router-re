package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/dockermgr"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

func (s *Server) dockerManager() *dockermgr.Manager {
	if s.dockerMgr == nil {
		return dockermgr.New(execx.DefaultRunner{})
	}
	return s.dockerMgr
}

func dockerList(w http.ResponseWriter, items interface{}, available bool, detail string) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"available": available,
		"items":     items,
		"detail":    detail,
	})
}

func dockerListError(w http.ResponseWriter, err error) {
	if errors.Is(err, dockermgr.ErrNotReady) {
		dockerList(w, []interface{}{}, false, "Docker 引擎未运行，请先开启 Docker 服务")
		return
	}
	writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
}

// GET /api/v1/docker
func (s *Server) handleGetDocker(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.dockerManager().Status())
}

// POST /api/v1/docker/service body {enabled:bool, confirm?:bool}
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
	st, err := s.dockerManager().SetEnabled(body.Enabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10682, "docker service switch failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "enabled": body.Enabled, "status": st})
}

// GET /api/v1/docker/containers
func (s *Server) handleDockerContainers(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().Containers()
	if err != nil {
		dockerListError(w, err)
		return
	}
	dockerList(w, items, true, "")
}

// POST /api/v1/docker/containers/{id}/action body {action, confirm?}
func (s *Server) handleDockerContainerAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action  string `json:"action"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if body.Action == "remove" && !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10693, "confirm required to remove container",
			"删除容器不可恢复；请带 confirm:true 重试"))
		return
	}
	if body.Action == "kill" && !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10704, "confirm required to kill container",
			"强制终止容器会立即杀死进程；请带 confirm:true 重试"))
		return
	}
	id := r.PathValue("id")
	out, err := s.dockerManager().ContainerAction(id, body.Action)
	if err != nil {
		if err.Error() == "invalid container id" {
			writeJSON(w, http.StatusBadRequest, errBody(10692, "invalid container id", err.Error()))
			return
		}
		if err.Error() == "invalid container action" {
			writeJSON(w, http.StatusBadRequest, errBody(10691, "invalid container action", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/images
func (s *Server) handleDockerImages(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().Images()
	if err != nil {
		dockerListError(w, err)
		return
	}
	dockerList(w, items, true, "")
}

// POST /api/v1/docker/images/pull body {ref}
func (s *Server) handleDockerImagePull(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10695, "invalid image reference", err.Error()))
		return
	}
	out, err := s.dockerManager().PullImage(body.Ref)
	if err != nil {
		if err.Error() == "invalid image reference" {
			writeJSON(w, http.StatusBadRequest, errBody(10695, "invalid image reference", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// POST /api/v1/docker/images/{id}/remove body {confirm:true}
func (s *Server) handleDockerImageRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10696, "confirm required to remove image",
			"删除镜像不可恢复；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().RemoveImage(r.PathValue("id"))
	if err != nil {
		if err.Error() == "invalid image id" {
			writeJSON(w, http.StatusBadRequest, errBody(10702, "invalid image id", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/networks
func (s *Server) handleDockerNetworks(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().Networks()
	if err != nil {
		dockerListError(w, err)
		return
	}
	dockerList(w, items, true, "")
}

// POST /api/v1/docker/networks body {name, driver}
func (s *Server) handleDockerNetworkCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string `json:"name"`
		Driver string `json:"driver"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	out, err := s.dockerManager().CreateNetwork(body.Name, body.Driver)
	if err != nil {
		if err.Error() == "invalid network name" {
			writeJSON(w, http.StatusBadRequest, errBody(10697, "invalid network name", err.Error()))
			return
		}
		if err.Error() == "invalid network driver" {
			writeJSON(w, http.StatusBadRequest, errBody(10698, "invalid network driver", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// POST /api/v1/docker/networks/{id}/remove body {confirm:true}
func (s *Server) handleDockerNetworkRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10699, "confirm required to remove network",
			"删除网络不可恢复；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().RemoveNetwork(r.PathValue("id"))
	if err != nil {
		if err.Error() == "invalid network id" {
			writeJSON(w, http.StatusBadRequest, errBody(10703, "invalid network id", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/volumes
func (s *Server) handleDockerVolumes(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().Volumes()
	if err != nil {
		dockerListError(w, err)
		return
	}
	dockerList(w, items, true, "")
}

// POST /api/v1/docker/volumes/{id}/remove body {confirm:true}
func (s *Server) handleDockerVolumeRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10701, "confirm required to remove volume",
			"删除卷会丢失数据；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().RemoveVolume(r.PathValue("id"))
	if err != nil {
		if err.Error() == "invalid volume name" {
			writeJSON(w, http.StatusBadRequest, errBody(10700, "invalid volume name", err.Error()))
			return
		}
		if errors.Is(err, dockermgr.ErrNotReady) {
			dockerListError(w, err)
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/df
func (s *Server) handleDockerSystemDF(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().SystemDF()
	if err != nil {
		dockerListError(w, err)
		return
	}
	dockerList(w, items, true, "")
}
