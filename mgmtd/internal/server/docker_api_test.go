package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dockermgr"
)

type dockerTestRunner struct {
	calls  []string
	active bool
}

func (f *dockerTestRunner) Run(name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	switch key {
	case "systemctl is-active docker.service":
		if f.active {
			return "active", nil
		}
		return "inactive", os.ErrInvalid
	case "systemctl is-enabled docker.service":
		return "enabled", nil
	case "systemctl list-unit-files docker.service":
		return "docker.service enabled", nil
	case "systemctl --version":
		return "systemd 252", nil
	case "docker --version":
		return "Docker version 20.10.24", nil
	case "timeout 8s docker ps -a --no-trunc --format {{json .}}":
		return `{"ID":"abc123","Image":"nginx:latest","Status":"Up","State":"running","Names":"/web"}`, nil
	case "timeout 8s docker images --no-trunc --format {{json .}}":
		return `{"ID":"sha256:deadbeef","Repository":"nginx","Tag":"latest","Size":"10MB"}`, nil
	case "timeout 8s docker network ls --no-trunc --format {{json .}}":
		return `{"ID":"net123","Name":"bridge","Driver":"bridge","Scope":"local"}`, nil
	case "timeout 8s docker volume ls --format {{json .}}":
		return `{"Name":"myvol","Driver":"local","Mountpoint":"/x"}`, nil
	case "timeout 8s docker system df --format {{json .}}":
		return `{"Type":"Images","Size":"10MB"}`, nil
	case "systemctl disable docker.service docker.socket":
		return "", nil
	case "systemctl stop docker.service docker.socket":
		f.active = false
		return "", nil
	}
	return "", nil
}

func (f *dockerTestRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return "", nil
}

func dockerTestManager(t *testing.T) *dockermgr.Manager {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	if err := os.WriteFile(sock, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &dockermgr.Manager{
		R:          &dockerTestRunner{active: true},
		SocketPath: sock,
		Lookup:     func(string) (string, error) { return "/usr/bin/docker", nil },
	}
}

func TestDockerStatusHandler(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	w := httptest.NewRecorder()
	s.handleGetDocker(w, httptest.NewRequest("GET", "/api/v1/docker", nil))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["installed"] != true || body["active"] != true || body["available"] != true {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestDockerResourceHandlers(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	handlers := map[string]func(http.ResponseWriter, *http.Request){
		"containers": s.handleDockerContainers,
		"images":     s.handleDockerImages,
		"networks":   s.handleDockerNetworks,
		"volumes":    s.handleDockerVolumes,
		"df":         s.handleDockerSystemDF,
	}
	for name, fn := range handlers {
		w := httptest.NewRecorder()
		fn(w, httptest.NewRequest("GET", "/api/v1/docker/"+name, nil))
		if w.Code != 200 {
			t.Fatalf("%s status %d: %s", name, w.Code, w.Body.String())
		}
		var body map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["available"] != true {
			t.Fatalf("%s unavailable: %v", name, body)
		}
	}
}

func TestDockerRemoveContainerRequiresConfirm(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	req := httptest.NewRequest("POST", "/api/v1/docker/containers/abc123/action",
		strings.NewReader(`{"action":"remove"}`))
	req.SetPathValue("id", "abc123")
	w := httptest.NewRecorder()
	s.handleDockerContainerAction(w, req)
	if w.Code != 422 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

func TestDockerKillRequiresConfirm(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	req := httptest.NewRequest("POST", "/api/v1/docker/containers/abc123/action",
		strings.NewReader(`{"action":"kill"}`))
	req.SetPathValue("id", "abc123")
	w := httptest.NewRecorder()
	s.handleDockerContainerAction(w, req)
	if w.Code != 422 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

func TestDockerExecRequiresConfirm(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	req := httptest.NewRequest("POST", "/api/v1/docker/containers/abc123/exec",
		strings.NewReader(`{"argv":["ps","-ef"]}`))
	req.SetPathValue("id", "abc123")
	w := httptest.NewRecorder()
	s.handleDockerContainerExec(w, req)
	if w.Code != 422 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

func TestDockerComposeDownRequiresConfirm(t *testing.T) {
	s := &Server{dockerMgr: dockerTestManager(t)}
	w := httptest.NewRecorder()
	s.handleDockerComposeAction(w, httptest.NewRequest("POST", "/api/v1/docker/compose/action",
		strings.NewReader(`{"project":"demo","action":"down"}`)))
	if w.Code != 422 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

func TestDockerDisableRequiresConfirm(t *testing.T) {
	r := &dockerTestRunner{active: true}
	s := &Server{dockerMgr: &dockermgr.Manager{
		R: r, SocketPath: filepath.Join(t.TempDir(), "missing"),
		Lookup: func(string) (string, error) { return "/usr/bin/docker", nil },
	}}
	w := httptest.NewRecorder()
	s.handleSetDockerService(w, httptest.NewRequest("POST", "/api/v1/docker/service",
		strings.NewReader(`{"enabled":false}`)))
	if w.Code != 422 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	for _, c := range r.calls {
		if strings.Contains(c, "stop") || strings.Contains(c, "disable") {
			t.Fatalf("disable executed before confirm: %v", r.calls)
		}
	}
}
