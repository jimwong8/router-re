// Package svcmgr manages the enable/disable status of system services
// (ssh, telnet, ftp, dnsmasq) on OpenWrt-style hosts via /etc/init.d/<name>.
//
// It renders the OpenWrt rc.d / init.d enable/disable semantics as argv slices
// and executes them through an injected execx.Runner (real DefaultRunner in
// production, FakeRunner in tests) — never by building a shell string.
// 单次 systemctl 调用约 10-15ms；每次 Status 固定两次调用，所以 StatusAll
// （4 个服务）约 80-120ms。之前用 /etc/init.d/<name> running 时每次要 27ms，
// 两次就是 54ms/服务。
package svcmgr

import (
	"fmt"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Services is the canonical list of managed services.
var Services = []string{"ssh", "telnet", "ftp", "dnsmasq"}

// unitAliases 把服务名映射到 systemd unit 名。ssh 在 unit 里叫 ssh.service，
// 但 ftp 在部分发行版上叫 vsftpd，这里只做同名映射；如果 ftp 的 unit 不存在，
// 回退路径会去 /etc/init.d/ftp。
var unitAliases = map[string]string{
	"ssh":     "ssh",
	"telnet":  "telnet",
	"ftp":     "ftp",
	"dnsmasq": "dnsmasq",
}

// is-enabled 可能返回的"已启用"状态。enabled-runtime 是临时启用（重启丢失），
// 语义上仍算 enabled，因为用户当前能通过它启动服务。
var enabledStates = map[string]bool{
	"enabled":         true,
	"enabled-runtime": true,
	"static":          true,
	"indirect":        true,
}

// Status of one service.
type Status struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
}

// Manager wraps an exec runner.
type Manager struct {
	R execx.Runner
}

// New builds a Manager bound to r.
func New(r execx.Runner) *Manager { return &Manager{R: r} }

// StatusAll returns the status of every managed service.
//
// 一次 systemctl show 拿全部 unit 的状态：逐个查是 2 次 fork/服务（4 个服务
// 实测 ~120ms），合成一次 ~15ms。show 对没有 unit 文件的服务返回空
// UnitFileState，正好能区分「没装」和「装了但没启用」，比 is-enabled 的
// exit code 更细。整体失败或输出为空（异常）时回退到逐个查，保证可用性。
func (m *Manager) StatusAll() []Status {
	units := make([]string, 0, len(Services))
	for _, n := range Services {
		units = append(units, unitAliases[n])
	}
	args := append([]string{"show", "-p", "Id", "-p", "ActiveState", "-p", "UnitFileState"}, units...)
	out, err := m.R.Run("systemctl", args...)
	if err == nil {
		if res, ok := parseShowAll(out, m); ok {
			return res
		}
	}
	res := make([]Status, 0, len(Services))
	for _, n := range Services {
		st, _ := m.Status(n)
		res = append(res, st)
	}
	return res
}

// parseShowAll 解析 `systemctl show` 的多 unit 输出（块间以空行分隔）。
// 返回 ok=false 表示输出里一个服务都没识别出来，调用方应回退。
func parseShowAll(out string, m *Manager) ([]Status, bool) {
	parsed := map[string]Status{}
	// 记录下来「UnitFileState 为空」的 unit（= 没有 unit 文件，只有 init.d 脚本）
	noUnitFile := map[string]bool{}
	var cur Status
	var curID string
	var curUnitFile string
	flush := func() {
		if curID == "" {
			return
		}
		st := cur
		name := strings.TrimSuffix(curID, ".service")
		st.Name = name
		// key 统一成不带 .service 的服务名：调用方手里的 unitAliases 是 "ssh"
		// 这种短名，用 "ssh.service" 做 key 会全部查不到，静默走 fallback。
		parsed[name] = st
		if curUnitFile == "" {
			noUnitFile[name] = true
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			cur, curID, curUnitFile = Status{}, "", ""
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "Id":
			curID = v
		case "ActiveState":
			cur.Running = v == "active"
		case "UnitFileState":
			curUnitFile = v
			cur.Enabled = enabledStates[v]
		}
	}
	flush()
	if len(parsed) == 0 {
		return nil, false
	}
	res := make([]Status, 0, len(Services))
	for _, n := range Services {
		unit := unitAliases[n]
		st, found := parsed[unit]
		if !found {
			single, _ := m.Status(n)
			res = append(res, single)
			continue
		}
		st.Name = n
		// UnitFileState 为空 = 没有 unit 文件（只有 init.d 脚本），此时
		// show 的 ActiveState 不准，回退探测一次；有 unit 的不要多花这次 fork。
		if noUnitFile[unit] {
			if _, e := m.R.Run("/etc/init.d/"+n, "running"); e == nil {
				st.Running = true
			}
		}
		res = append(res, st)
	}
	return res, true
}

// Status returns the enabled/running status of one service.
//
// 优先用 systemctl（约 10-15ms/次），unit 不存在时回退到 /etc/init.d/<name>
// 的 running 探测。两种情况最多各两次进程调用，不再有重复探测。
func (m *Manager) Status(name string) (Status, error) {
	if !validService(name) {
		return Status{}, fmt.Errorf("unknown service %q (allowed: %s)", name, strings.Join(Services, ", "))
	}
	st := Status{Name: name}
	unit := unitAliases[name]

	// 1) is-enabled: enabled / enabled-runtime / static / indirect 视为已启用；
	//    not-found / disabled / masked 视为未启用（即"已停止"）。
	if out, err := m.R.Run("systemctl", "is-enabled", unit); err == nil {
		if enabledStates[strings.TrimSpace(out)] {
			st.Enabled = true
		}
	}
	// 2) is-active: exit 0 且 stdout == "active" 才算运行中。
	if out, err := m.R.Run("systemctl", "is-active", unit); err == nil && strings.TrimSpace(out) == "active" {
		st.Running = true
	}

	// 3) 回退：只在上面的 systemctl 判定全为否时，才去试 init.d。
	//    （systemctl 成功判定 active 说明服务在跑，无需再探测。）
	if !st.Enabled && !st.Running {
		if _, err := m.R.Run("/etc/init.d/"+name, "running"); err == nil {
			st.Running = true
		}
	}
	return st, nil
}

// SetEnabled toggles a service: runs /etc/init.d/<name> enable|disable.
func (m *Manager) SetEnabled(name string, enabled bool) error {
	if !validService(name) {
		return fmt.Errorf("unknown service %q (allowed: %s)", name, strings.Join(Services, ", "))
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	_, err := m.R.Run("/etc/init.d/"+name, action)
	return err
}

func validService(name string) bool {
	for _, s := range Services {
		if s == name {
			return true
		}
	}
	return false
}
