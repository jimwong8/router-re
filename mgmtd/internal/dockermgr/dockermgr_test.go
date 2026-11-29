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

type noSystemdRunner struct{ *fakeRunner }

func (n *noSystemdRunner) Run(name string, args ...string) (string, error) {
	if name == "systemctl" && len(args) == 1 && args[0] == "--version" {
		return "", os.ErrInvalid
	}
	return n.fakeRunner.Run(name, args...)
}
