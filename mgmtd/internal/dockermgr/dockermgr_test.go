package dockermgr

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeRunner struct {
	mu      sync.Mutex
	active  bool
	enabled bool
	calls   []string
}

func (f *fakeRunner) Run(name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	switch {
	case key == "systemctl is-active docker.service":
		if f.active {
			return "active", nil
		}
		return "inactive", os.ErrInvalid
	case key == "systemctl is-enabled docker.service":
		if f.enabled {
			return "enabled", nil
		}
		return "disabled", os.ErrInvalid
	case key == "systemctl list-unit-files docker.service":
		return "docker.service enabled", nil
	case key == "systemctl --version":
		return "systemd 252", nil
	case key == "docker --version":
		return "Docker version 20.10.24, build abc", nil
	case key == "timeout 8s docker ps -a --no-trunc --format {{json .}}":
		return `{"ID":"abc123","Image":"nginx:latest","Command":"nginx -g","CreatedAt":"2026-01-01","Status":"Up 2 hours","State":"running","Names":"/web","Ports":"0.0.0.0:80->80/tcp","ImageID":"sha256:deadbeef"}`, nil
	case key == "timeout 8s docker images --no-trunc --format {{json .}}":
		return `{"ID":"sha256:deadbeef","Repository":"nginx","Tag":"latest","CreatedAt":"2026-01-01","Size":"10MB","Containers":"1"}`, nil
	case key == "timeout 8s docker network ls --no-trunc --format {{json .}}":
		return `{"ID":"net123","Name":"mynet","Driver":"bridge","Scope":"local","CreatedAt":"2026-01-01","Internal":"false","IPv6":"false"}`, nil
	case key == "timeout 8s docker volume ls --format {{json .}}":
		return `{"Name":"myvol","Driver":"local","Scope":"local","Mountpoint":"/var/lib/docker/volumes/myvol"}`, nil
	case key == "timeout 8s docker system df --format {{json .}}":
		return `{"Type":"Images","Active":"1","Size":"10MB","Reclaimable":"0B","TotalCount":"1"}`, nil
	case strings.HasPrefix(key, "timeout 8s docker inspect "):
		return `[{"Id":"abc123","Name":"/web","Created":"2026-01-01","Config":{"Image":"nginx:latest"},"State":{"Running":true,"Status":"running"},"HostConfig":{"RestartPolicy":{"Name":"unless-stopped"},"Binds":[],"PortBindings":{}},"NetworkSettings":{"Networks":{"bridge":{}}}}]`, nil
	case strings.HasPrefix(key, "timeout 8s docker logs "):
		return "2026-01-01T00:00:00Z hello\n", nil
	case strings.HasPrefix(key, "timeout 8s docker stats "):
		return `{"ID":"abc123","Name":"web","CPUPerc":"0.50%","MemUsage":"10MiB / 1GiB","MemPerc":"1.00%","NetIO":"1kB / 2kB","BlockIO":"0B / 0B","PIDs":"1"}`, nil
	case strings.HasPrefix(key, "timeout 30s docker exec "):
		return "PID COMMAND\n1 nginx\n", nil
	case strings.HasPrefix(key, "timeout 15s docker-compose "), strings.HasPrefix(key, "timeout 30s docker-compose "), strings.HasPrefix(key, "timeout 8s docker-compose "), strings.HasPrefix(key, "timeout 180s docker-compose "):
		return "compose ok", nil
	case key == "timeout 30s docker rm -f abc123":
		return "abc123", nil
	case key == "timeout 30s docker rmi sha256:deadbeef":
		return "sha256:deadbeef", nil
	case key == "timeout 30s docker network rm net123":
		return "net123", nil
	case key == "timeout 30s docker volume rm myvol":
		return "myvol", nil
	case key == "systemctl enable docker.service docker.socket":
		f.enabled = true
		return "", nil
	case key == "systemctl disable docker.service docker.socket":
		f.enabled = false
		return "", nil
	case key == "systemctl start docker.service docker.socket":
		f.active = true
		return "", nil
	case key == "systemctl stop docker.service docker.socket":
		f.active = false
		return "", nil
	}
	return "", os.ErrInvalid
}

func (f *fakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return "", os.ErrInvalid
}

func newTestManager(t *testing.T, r *fakeRunner) *Manager {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	if err := os.WriteFile(sock, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Manager{
		R:          r,
		SocketPath: sock,
		Lookup: func(string) (string, error) {
			return "/usr/bin/docker", nil
		},
	}
}

func TestStatusRunning(t *testing.T) {
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)
	st := m.Status()
	if !st.Installed || !st.ServiceInstalled || !st.SystemdAvailable || !st.Active || !st.Enabled || !st.Socket || !st.Available {
		t.Fatalf("unexpected status: %+v", st)
	}
	if !strings.Contains(st.Version, "Docker version") {
		t.Fatalf("version not parsed: %+v", st)
	}
}

func TestSetEnabledStartStop(t *testing.T) {
	r := &fakeRunner{}
	m := newTestManager(t, r)

	st, err := m.SetEnabled(true)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !st.Active || !st.Enabled {
		t.Fatalf("enable did not start: %+v", st)
	}

	st, err = m.SetEnabled(false)
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if st.Active || st.Enabled || st.Socket {
		t.Fatalf("disable did not stop: %+v", st)
	}
}

func TestNoSystemdIsNotAvailable(t *testing.T) {
	r := &fakeRunner{}
	m := newTestManager(t, r)
	m.R = &noSystemdRunner{fakeRunner: r}
	st := m.Status()
	if st.SystemdAvailable || st.Available {
		t.Fatalf("systemd should be unavailable: %+v", st)
	}
	if _, err := m.SetEnabled(true); err == nil {
		t.Fatal("enable must fail without systemd")
	}
}

func TestResourceListsAndActions(t *testing.T) {
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)

	cs, err := m.Containers()
	if err != nil || len(cs) != 1 || cs[0].State != "running" {
		t.Fatalf("containers: %+v %v", cs, err)
	}
	im, err := m.Images()
	if err != nil || len(im) != 1 || im[0].Repository != "nginx" {
		t.Fatalf("images: %+v %v", im, err)
	}
	nw, err := m.Networks()
	if err != nil || len(nw) != 1 || nw[0].Name != "mynet" {
		t.Fatalf("networks: %+v %v", nw, err)
	}
	vs, err := m.Volumes()
	if err != nil || len(vs) != 1 || vs[0].Name != "myvol" {
		t.Fatalf("volumes: %+v %v", vs, err)
	}
	df, err := m.SystemDF()
	if err != nil || len(df) != 1 || df[0].Type != "Images" {
		t.Fatalf("df: %+v %v", df, err)
	}

	if _, err := m.ContainerAction("abc123", "remove"); err != nil {
		t.Fatalf("container rm: %v", err)
	}
	if _, err := m.RemoveImage("sha256:deadbeef"); err != nil {
		t.Fatalf("image rm: %v", err)
	}
	if _, err := m.RemoveNetwork("net123"); err != nil {
		t.Fatalf("network rm: %v", err)
	}
	if _, err := m.RemoveVolume("myvol"); err != nil {
		t.Fatalf("volume rm: %v", err)
	}
}

func TestResourceInputValidation(t *testing.T) {
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)
	if _, err := m.ContainerAction("../x", "start"); err == nil {
		t.Fatal("invalid container id accepted")
	}
	if _, err := m.ContainerAction("abc123", "exec"); err == nil {
		t.Fatal("invalid action accepted")
	}
	if _, err := m.PullImage("-x"); err == nil {
		t.Fatal("invalid image ref accepted")
	}
	if _, err := m.CreateNetwork("../x", "bridge"); err == nil {
		t.Fatal("invalid network name accepted")
	}
	if _, err := m.CreateNetwork("ok", "exec"); err == nil {
		t.Fatal("invalid network driver accepted")
	}
}

func TestAdvancedContainerFeatures(t *testing.T) {
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)
	d, err := m.ContainerDetail("abc123")
	if err != nil || d["name"] != "web" {
		t.Fatalf("detail: %+v %v", d, err)
	}
	logs, err := m.ContainerLogs("abc123", 100)
	if err != nil || !strings.Contains(logs, "hello") {
		t.Fatalf("logs: %q %v", logs, err)
	}
	st, err := m.ContainerStats("abc123")
	if err != nil || st.CPUPerc != "0.50%" {
		t.Fatalf("stats: %+v %v", st, err)
	}
	out, err := m.Exec("abc123", []string{"ps", "-ef"})
	if err != nil || !strings.Contains(out, "nginx") {
		t.Fatalf("exec: %q %v", out, err)
	}
	if _, err := m.Exec("abc123", []string{"sh", "-c", "id"}); err == nil {
		t.Fatal("shell exec must be rejected")
	}
}

func TestComposeSaveStatusAndValidation(t *testing.T) {
	old := composeRoots
	defer func() { composeRoots = old }()
	composeRoots = []string{t.TempDir()}
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)
	yaml := "services:\n  web:\n    image: busybox:latest\n"
	file, err := m.SaveComposeProject("demo", yaml, true)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("file missing: %v", err)
	}
	if _, body, err := m.GetComposeProject("demo"); err != nil || body != yaml {
		t.Fatalf("get: %q %v", body, err)
	}
	st, err := m.ComposeStatus("demo")
	if err != nil || st.Services != 1 || st.Running != 1 || st.State != "running" {
		t.Fatalf("status: %+v %v", st, err)
	}
	if _, err := m.SaveComposeProject("demo", "not yaml", false); err == nil {
		t.Fatal("invalid yaml must fail")
	}
}

func TestComposeWhitelist(t *testing.T) {
	old := composeRoots
	defer func() { composeRoots = old }()
	root := t.TempDir()
	composeRoots = []string{root}
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo", "docker-compose.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{active: true, enabled: true}
	m := newTestManager(t, r)
	ps, err := m.ComposeProjects()
	if err != nil || len(ps) != 1 || ps[0].Name != "demo" {
		t.Fatalf("projects: %+v %v", ps, err)
	}
	if _, err := m.ComposeAction("demo", "down", false); err == nil {
		t.Fatal("down without confirm must fail")
	}
	if _, err := m.ComposeAction("../etc", "up", false); err == nil {
		t.Fatal("path traversal must fail")
	}
	if _, err := m.ComposeAction("demo", "up", false); err != nil {
		t.Fatalf("up: %v", err)
	}
}

type noSystemdRunner struct{ *fakeRunner }

func (n *noSystemdRunner) Run(name string, args ...string) (string, error) {
	if name == "systemctl" && len(args) == 1 && args[0] == "--version" {
		return "", os.ErrInvalid
	}
	return n.fakeRunner.Run(name, args...)
}
