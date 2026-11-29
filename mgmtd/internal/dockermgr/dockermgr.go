// Package dockermgr manages the local Docker engine service.
//
// It only manages the systemd unit (docker.service) and reports the real
// engine/socket state. It never installs Docker and never talks to the Docker
// HTTP API: the router panel's job is to start/stop the already-installed
// engine, not to become a container manager.
package dockermgr

import (
	"fmt"
	"os"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

const (
	unit       = "docker.service"
	socketUnit = "docker.socket"
	socket     = "/var/run/docker.sock"
	cliBinary  = "docker"
)

// Status is the real, read-back state of the Docker engine.
type Status struct {
	Installed        bool   `json:"installed"`
	ServiceInstalled bool   `json:"service_installed"`
	SystemdAvailable bool   `json:"systemd_available"`
	Active           bool   `json:"active"`
	Enabled          bool   `json:"enabled"`
	Socket           bool   `json:"socket"`
	Version          string `json:"version,omitempty"`
	Available        bool   `json:"available"`
	Detail           string `json:"detail,omitempty"`
}

// Manager wraps an exec runner. SocketPath is injectable for tests.
type Manager struct {
	R          execx.Runner
	SocketPath string
	Lookup     func(string) (string, error)
}

// New builds a Manager bound to r.
func New(r execx.Runner) *Manager {
	return &Manager{R: r, SocketPath: socket, Lookup: execx.Lookup}
}

// Status reads the current engine state. Every field is read back from the
// system; a missing docker CLI or systemd is reported as available=false.
func (m *Manager) Status() Status {
	st := Status{}
	if m.R == nil {
		m.R = execx.DefaultRunner{}
	}
	lookup := m.Lookup
	if lookup == nil {
		lookup = execx.Lookup
	}
	if _, err := lookup(cliBinary); err == nil {
		st.Installed = true
	}
	if out, err := m.R.Run("systemctl", "is-active", unit); err == nil && strings.TrimSpace(out) == "active" {
		st.Active = true
	}
	if out, err := m.R.Run("systemctl", "is-enabled", unit); err == nil {
		v := strings.TrimSpace(out)
		st.Enabled = v == "enabled" || v == "enabled-runtime" || v == "static"
	}
	if out, err := m.R.Run("systemctl", "list-unit-files", unit); err == nil &&
		strings.Contains(out, unit) {
		st.ServiceInstalled = true
	}
	if _, err := m.R.Run("systemctl", "--version"); err == nil {
		st.SystemdAvailable = true
	}
	if fi, err := os.Stat(m.SocketPath); err == nil && !fi.IsDir() {
		// stop docker.socket 后可能留下 /run/docker.sock 文件；只有服务 active
		// 且 socket 存在才算真正可用，避免关闭时仍显示“socket 存在”。
		st.Socket = st.Active
	}
	if st.Installed {
		if out, err := m.R.Run(cliBinary, "--version"); err == nil {
			st.Version = strings.TrimSpace(out)
		}
	}
	st.Available = st.SystemdAvailable && st.ServiceInstalled
	switch {
	case !st.SystemdAvailable:
		st.Detail = "当前系统没有 systemd，无法管理 Docker 服务"
	case !st.ServiceInstalled:
		st.Detail = "docker.service 未安装；请先安装 Docker 引擎"
	case !st.Installed:
		st.Detail = "docker 命令不存在；请先安装 Docker 引擎"
	case st.Active && st.Socket:
		st.Detail = "Docker 正在运行"
	case st.Active:
		st.Detail = "Docker 服务 active，但 socket 不存在"
	default:
		st.Detail = "Docker 已停止"
	}
	return st
}

// SetEnabled enables/starts or disables/stops the Docker service.
// Caller must already have passed the confirm gate for disable.
func (m *Manager) SetEnabled(enabled bool) (Status, error) {
	st := m.Status()
	if !st.SystemdAvailable {
		return st, fmt.Errorf("systemd is not available")
	}
	if !st.ServiceInstalled {
		return st, fmt.Errorf("docker.service is not installed")
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	// Debian 的 docker.service 由 docker.socket 按需拉起；只停 service 会被
	// 下一次客户端连接重新激活。两个单元必须一起 disable/stop，才是真关闭。
	if _, err := m.R.Run("systemctl", action, unit, socketUnit); err != nil {
		return m.Status(), fmt.Errorf("systemctl %s: %w", action, err)
	}
	startStop := "stop"
	if enabled {
		startStop = "start"
	}
	if _, err := m.R.Run("systemctl", startStop, unit, socketUnit); err != nil {
		return m.Status(), fmt.Errorf("systemctl %s: %w", startStop, err)
	}
	return m.Status(), nil
}
