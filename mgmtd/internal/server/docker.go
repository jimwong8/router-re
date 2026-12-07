package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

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

// POST /api/v1/docker/containers/create body {name,image,command,ports,env,volumes,restart,confirm}
func (s *Server) handleDockerContainerCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		dockermgr.ContainerCreateRequest
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10718, "confirm required to create container",
			"创建容器会占用资源并运行镜像；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().CreateContainer(body.ContainerCreateRequest)
	if err != nil {
		switch err.Error() {
		case "invalid image reference":
			writeJSON(w, http.StatusBadRequest, errBody(10695, "invalid image reference", err.Error()))
		case "invalid container name":
			writeJSON(w, http.StatusBadRequest, errBody(10713, "invalid container name", err.Error()))
		case "invalid restart policy":
			writeJSON(w, http.StatusBadRequest, errBody(10714, "invalid restart policy", err.Error()))
		case "invalid port mapping":
			writeJSON(w, http.StatusBadRequest, errBody(10715, "invalid port mapping", err.Error()))
		case "invalid environment variable":
			writeJSON(w, http.StatusBadRequest, errBody(10716, "invalid environment variable", err.Error()))
		case "invalid volume mapping":
			writeJSON(w, http.StatusBadRequest, errBody(10717, "invalid volume mapping", err.Error()))
		default:
			writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// POST /api/v1/docker/volumes body {name,driver,confirm?}
func (s *Server) handleDockerVolumeCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Driver  string `json:"driver"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	out, err := s.dockerManager().CreateVolume(body.Name, body.Driver)
	if err != nil {
		switch err.Error() {
		case "invalid volume name":
			writeJSON(w, http.StatusBadRequest, errBody(10700, "invalid volume name", err.Error()))
		case "invalid volume driver":
			writeJSON(w, http.StatusBadRequest, errBody(10720, "invalid volume driver", err.Error()))
		default:
			writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/containers/{id}/detail
func (s *Server) handleDockerContainerDetail(w http.ResponseWriter, r *http.Request) {
	d, err := s.dockerManager().ContainerDetail(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// GET /api/v1/docker/containers/{id}/logs?tail=500
func (s *Server) handleDockerContainerLogs(w http.ResponseWriter, r *http.Request) {
	tail := 500
	if raw := r.URL.Query().Get("tail"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			tail = v
		}
	}
	logs, err := s.dockerManager().ContainerLogs(r.PathValue("id"), tail)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"logs": logs})
}

// GET /api/v1/docker/containers/{id}/stats
func (s *Server) handleDockerContainerStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.dockerManager().ContainerStats(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// POST /api/v1/docker/containers/{id}/exec body {argv:[...],confirm:true}
func (s *Server) handleDockerContainerExec(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Argv    []string `json:"argv"`
		Confirm bool     `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10707, "confirm required to exec in container",
			"容器内执行只读诊断命令；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().Exec(r.PathValue("id"), body.Argv)
	if err != nil {
		switch err.Error() {
		case "invalid exec argv", "exec argv too long", "invalid exec arg":
			writeJSON(w, http.StatusBadRequest, errBody(10705, "invalid exec argv", err.Error()))
		case "exec binary not allowed":
			writeJSON(w, http.StatusBadRequest, errBody(10706, "exec binary not allowed", err.Error()))
		default:
			writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}

// GET /api/v1/docker/compose/projects
func (s *Server) handleDockerComposeProjects(w http.ResponseWriter, r *http.Request) {
	items, err := s.dockerManager().ComposeProjects()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	dockerList(w, items, true, "")
}

// GET /api/v1/docker/compose/status?project=demo
func (s *Server) handleDockerComposeStatus(w http.ResponseWriter, r *http.Request) {
	project := r.URL.Query().Get("project")
	if project == "" {
		writeJSON(w, http.StatusBadRequest, errBody(10722, "invalid compose project", "project is required"))
		return
	}
	st, err := s.dockerManager().ComposeStatus(project)
	if err != nil {
		// 契约与 GET /docker/compose/project 保持一致：项目不存在是 404，
		// 不是 docker 命令失败。此前这里统一报 500/10694，前端只能把它当成
		// 引擎故障，而实际只是选了一个不存在的项目。
		if err.Error() == "compose project not found" {
			writeJSON(w, http.StatusNotFound, errBody(10711, "compose project not found", err.Error()))
			return
		}
		if err.Error() == "invalid compose project" {
			writeJSON(w, http.StatusBadRequest, errBody(10722, "invalid compose project", err.Error()))
			return
		}
		writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// GET /api/v1/docker/compose/project?project=demo
func (s *Server) handleDockerComposeGet(w http.ResponseWriter, r *http.Request) {
	project := r.URL.Query().Get("project")
	if project == "" {
		writeJSON(w, http.StatusBadRequest, errBody(10722, "invalid compose project", "project is required"))
		return
	}
	file, yaml, err := s.dockerManager().GetComposeProject(project)
	if err != nil {
		writeJSON(w, http.StatusNotFound, errBody(10711, "compose project not found", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"file": file, "yaml": yaml})
}

// POST /api/v1/docker/compose/project body {project,yaml,confirm}
func (s *Server) handleDockerComposeCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		YAML    string `json:"yaml"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10725, "confirm required to create compose project",
			"创建 Compose 项目会写入白名单目录；请带 confirm:true 重试"))
		return
	}
	file, err := s.dockerManager().SaveComposeProject(body.Project, body.YAML, true)
	if err != nil {
		switch err.Error() {
		case "invalid compose project":
			writeJSON(w, http.StatusBadRequest, errBody(10708, "invalid compose project", err.Error()))
		case "compose project already exists":
			writeJSON(w, http.StatusConflict, errBody(10724, "compose project already exists", err.Error()))
		case "compose yaml must be 1..256KiB", "compose yaml must contain services:":
			writeJSON(w, http.StatusBadRequest, errBody(10723, "invalid compose yaml", err.Error()))
		default:
			writeJSON(w, http.StatusBadRequest, errBody(10723, "invalid compose yaml", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "file": file})
}

// PUT /api/v1/docker/compose/project body {project,yaml,confirm}
func (s *Server) handleDockerComposeUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		YAML    string `json:"yaml"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10725, "confirm required to create compose project",
			"编辑 Compose 项目会覆盖 YAML；请带 confirm:true 重试"))
		return
	}
	file, err := s.dockerManager().SaveComposeProject(body.Project, body.YAML, false)
	if err != nil {
		switch err.Error() {
		case "invalid compose project":
			writeJSON(w, http.StatusBadRequest, errBody(10708, "invalid compose project", err.Error()))
		case "compose project not found":
			writeJSON(w, http.StatusNotFound, errBody(10711, "compose project not found", err.Error()))
		case "compose yaml must be 1..256KiB", "compose yaml must contain services:":
			writeJSON(w, http.StatusBadRequest, errBody(10723, "invalid compose yaml", err.Error()))
		default:
			writeJSON(w, http.StatusBadRequest, errBody(10723, "invalid compose yaml", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "file": file})
}

// POST /api/v1/docker/compose/action body {project,action,confirm?}
func (s *Server) handleDockerComposeAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		Action  string `json:"action"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10680, "invalid JSON body", err.Error()))
		return
	}
	if body.Action == "down" && !body.Confirm {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(10710, "confirm required to stop compose project",
			"compose down 会停止并删除项目容器；请带 confirm:true 重试"))
		return
	}
	out, err := s.dockerManager().ComposeAction(body.Project, body.Action, body.Confirm)
	if err != nil {
		switch err.Error() {
		case "invalid compose project":
			writeJSON(w, http.StatusBadRequest, errBody(10708, "invalid compose project", err.Error()))
		case "invalid compose action":
			writeJSON(w, http.StatusBadRequest, errBody(10709, "invalid compose action", err.Error()))
		case "compose project not found":
			writeJSON(w, http.StatusNotFound, errBody(10711, "compose project not found", err.Error()))
		default:
			writeJSON(w, http.StatusInternalServerError, errBody(10694, "docker command failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"applied": true, "output": out})
}
