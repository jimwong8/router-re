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
	"sync"
	"time"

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

	// Status() 的短 TTL 缓存。读多写少：每个 /api/v1/docker/* 请求都要
	// requireReady(Status())，而 Status 要 fork 4 次 systemctl + 1 次
	// docker --version，单次 47-82ms。
	statusMu sync.Mutex
	// statusGen 每次 InvalidateStatus 递增；Status 在锁外采集期间若发现
	// 代数变了，说明期间发生了写操作，采集到的结果直接丢弃、不写缓存。
	statusGen   uint64
	statusCache Status
	// statusStale 为 true 表示缓存里保存的是一次「systemctl 故障」快照。
	// 这种快照只保留极短的宽限期（见 Status），之后必须重新探测，否则
	// 故障恢复后还要白等一个完整 TTL。
	statusStale bool
	statusAt    time.Time
	statusOK    bool
}

// statusTTL 是成功状态的缓存时长。
//
// 为什么是 3 秒：
//   - 容器/镜像/网络状态不会在 2-5 秒内变化，面板上两个请求（列表 + 刷新）
//     落在同一秒内的概率很高，缓存能直接吃掉绝大部分重复的 systemctl 开销。
//   - 失效靠写路径上的 InvalidateStatus 兜底（本包所有改状态的方法成功后
//     都会清缓存），所以 TTL 只负责「别人改了 Docker」这种情况——比如用户
//     在 SSH 里 systemctl stop docker。3 秒是「页面还像是实时的」与「网络
//     抖动/重试/并发轮询期间不打爆 systemd」之间的折中：2 秒太短，一次前端
//     刷新里几个接口串行调用大概率各自过期满、退化成每次都 fork；5 秒则会
//     让外部改动在页面上最多滞后 5 秒，接近可感知的「没反应」。
//
// 注意：只缓存成功结果。Active=false 有两种可能——真的停了，或 systemctl
// 本身失败（D-Bus 挂了）。后者只给 statusDegradedGrace 的宽限期，避免把
// 瞬时故障缓存成 3 秒的「Docker 已停止」。
const (
	statusTTL           = 3 * time.Second
	statusDegradedGrace = 500 * time.Millisecond
)

// New builds a Manager bound to r.
func New(r execx.Runner) *Manager {
	return &Manager{R: r, SocketPath: socket, Lookup: execx.Lookup}
}

// Status reads the current engine state. Every field is read back from the
// system; a missing docker CLI or systemd is reported as available=false.
//
// The result is cached for statusTTL so that the many handlers that gate on
// requireReady(m.Status()) do not each pay 4 forks of systemctl. Only results
// that probe cleanly are cached for the full TTL; a snapshot where systemctl
// itself failed is kept only for statusDegradedGrace. Any successful mutating
// call (see *.go resources) invalidates the cache immediately.
func (m *Manager) Status() Status {
	if st, ok := m.cachedStatus(); ok {
		return st
	}

	// Snapshot the generation before probing: if a write lands while we are
	// collecting, the store below is dropped rather than persisting a stale view.
	gen := m.currentGen()

	st, probeFailed := m.collectStatus()
	if probeFailed {
		// systemctl is the ground truth for Active; if it could not answer,
		// the "not running" verdict is unreliable and must not be trusted for
		// a whole TTL.
		m.storeStatus(st, gen, statusDegradedGrace)
		return st
	}
	m.storeStatus(st, gen, statusTTL)
	return st
}

// collectStatus is the uncached probe. The second return value reports whether
// systemctl failed to give a usable answer (as opposed to answering "inactive"
// / "disabled"), in which case the result is not trustworthy for a full TTL.
func (m *Manager) collectStatus() (Status, bool) {
	st := Status{}
	r := m.R
	if r == nil {
		r = execx.DefaultRunner{}
	}
	lookup := m.Lookup
	if lookup == nil {
		lookup = execx.Lookup
	}
	if _, err := lookup(cliBinary); err == nil {
		st.Installed = true
	}
	// is-active / is-enabled 的退出码非零本身是正常语义（inactive / disabled），
	// 输出仍是已知状态词；只有「退出码非零 且 输出不是已知状态词」才说明
	// systemctl 本身没跑起来（D-Bus 不可达等），此时结果不可信。
	probeFailed := false
	if out, err := r.Run("systemctl", "is-active", unit); err == nil && strings.TrimSpace(out) == "active" {
		st.Active = true
	} else if err != nil && !knownSystemctlState(out) {
		probeFailed = true
	}
	if out, err := r.Run("systemctl", "is-enabled", unit); err == nil {
		v := strings.TrimSpace(out)
		st.Enabled = v == "enabled" || v == "enabled-runtime" || v == "static"
		if v == "" {
			probeFailed = true
		}
	} else if err != nil && !knownSystemctlState(out) {
		probeFailed = true
	}
	if out, err := r.Run("systemctl", "list-unit-files", unit); err == nil &&
		strings.Contains(out, unit) {
		st.ServiceInstalled = true
	}
	if _, err := r.Run("systemctl", "--version"); err == nil {
		st.SystemdAvailable = true
	}
	if fi, err := os.Stat(m.SocketPath); err == nil && !fi.IsDir() {
		// stop docker.socket 后可能留下 /run/docker.sock 文件；只有服务 active
		// 且 socket 存在才算真正可用，避免关闭时仍显示“socket 存在”。
		st.Socket = st.Active
	}
	if st.Installed {
		if out, err := r.Run(cliBinary, "--version"); err == nil {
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
	return st, probeFailed
}

func knownSystemctlState(out string) bool {
	switch strings.TrimSpace(out) {
	case "active", "inactive", "failed", "activating", "deactivating", "reloading",
		"enabled", "enabled-runtime", "disabled", "static", "masked", "masked-runtime",
		"linked", "linked-runtime", "indirect", "generated", "not-found", "alias":
		return true
	}
	return false
}

func (m *Manager) cachedStatus() (Status, bool) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	if !m.statusOK {
		return Status{}, false
	}
	ttl := statusTTL
	if m.statusStale {
		ttl = statusDegradedGrace
	}
	if time.Since(m.statusAt) >= ttl {
		return Status{}, false
	}
	return m.statusCache, true
}

func (m *Manager) currentGen() uint64 {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	return m.statusGen
}

func (m *Manager) storeStatus(st Status, gen uint64, ttl time.Duration) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	if gen != m.statusGen {
		return // a mutating call happened mid-probe; its invalidation wins
	}
	if ttl <= 0 {
		return
	}
	m.statusCache = st
	m.statusAt = time.Now()
	m.statusOK = true
	m.statusStale = ttl < statusTTL
}

// InvalidateStatus drops the cached Status. Every mutating method calls it on
// its success path so the next request re-probes immediately instead of
// serving a pre-action snapshot ("操作没生效" symptom).
func (m *Manager) InvalidateStatus() {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	m.statusGen++
	m.statusOK = false
	m.statusCache = Status{}
	m.statusAt = time.Time{}
	m.statusStale = false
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
	// systemctl 成功后立刻失效缓存：返回给调用方（以及随后的刷新）必须是
	// 写操作之后的状态，不能是 enable 之前那次 Status 的快照。
	if _, err := m.R.Run("systemctl", action, unit, socketUnit); err != nil {
		return m.Status(), fmt.Errorf("systemctl %s: %w", action, err)
	}
	m.InvalidateStatus()
	startStop := "stop"
	if enabled {
		startStop = "start"
	}
	if _, err := m.R.Run("systemctl", startStop, unit, socketUnit); err != nil {
		return m.Status(), fmt.Errorf("systemctl %s: %w", startStop, err)
	}
	m.InvalidateStatus()
	return m.Status(), nil
}
