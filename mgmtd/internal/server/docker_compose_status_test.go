package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dockermgr"
)

// GET /api/v1/docker/compose/status 对不存在的项目必须返回 404/10711，
// 与 GET /api/v1/docker/compose/project 保持同一契约（此前返回 500/10694，
// 把「项目不存在」伪装成引擎故障）。
func TestDockerComposeStatusMissingProjectIs404(t *testing.T) {
	s := &Server{dockerMgr: &dockermgr.Manager{
		R:          &dockerTestRunner{active: true},
		SocketPath: filepath.Join(t.TempDir(), "docker.sock"),
		Lookup:     func(string) (string, error) { return "/usr/bin/docker", nil },
	}}
	w := httptest.NewRecorder()
	s.handleDockerComposeStatus(w,
		httptest.NewRequest("GET", "/api/v1/docker/compose/status?project=no-such-project", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404: %s", w.Code, w.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "10711" {
		t.Fatalf("code %q, want 10711: %s", body["code"], w.Body.String())
	}
	if body["message"] != "compose project not found" {
		t.Fatalf("message %q", body["message"])
	}
}

// 缺少 project 参数仍是 400/10722，不能被新增的 404 分支吞掉。
func TestDockerComposeStatusRequiresProject(t *testing.T) {
	s := &Server{dockerMgr: &dockermgr.Manager{
		R:          &dockerTestRunner{active: true},
		SocketPath: filepath.Join(t.TempDir(), "docker.sock"),
		Lookup:     func(string) (string, error) { return "/usr/bin/docker", nil },
	}}
	w := httptest.NewRecorder()
	s.handleDockerComposeStatus(w, httptest.NewRequest("GET", "/api/v1/docker/compose/status", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "10722" {
		t.Fatalf("code %q, want 10722", body["code"])
	}
}
