package wanaccess

import (
	"os"
	"os/exec"
	"strings"
)

// RecentLog 返回这条连接最近的 pppd 日志，并说明取自哪里。
//
// 拨不上时最有用的信息在 pppd 自己的日志里（PADI 超时、认证失败、
// 对端无响应），而它们既不在 mgmtd 日志里也不在配置文件里。
//
// 优先按 pidfile 里的 pid 过滤：同一台机器上可能同时有 VPN 的 pppd，
// 不区分会把不相干的报错混进来。
func RecentLog(peer string, lines int) (text, source string) {
	if lines <= 0 {
		lines = 80
	}
	pid := ""
	if b, err := os.ReadFile("/run/ppp-" + peer + ".pid"); err == nil {
		pid = strings.TrimSpace(string(b))
	}

	// 1) systemd journal：Debian 12 默认有它，且带时间戳。
	if _, err := exec.LookPath("journalctl"); err == nil {
		out, err := exec.Command("journalctl", "-t", "pppd", "--no-pager",
			"-n", "2000", "--output=short-iso").Output()
		if err == nil && len(out) > 0 {
			got := filterLines(string(out), pid, lines)
			if got != "" {
				return got, "journalctl -t pppd"
			}
		}
	}

	// 2) 退回 syslog 文件。
	for _, p := range []string{"/var/log/syslog", "/var/log/messages"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var ppp []string
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "pppd") {
				ppp = append(ppp, line)
			}
		}
		if len(ppp) > 0 {
			if pid != "" {
				var only []string
				for _, line := range ppp {
					if strings.Contains(line, "pppd["+pid+"]") {
						only = append(only, line)
					}
				}
				if len(only) > 0 {
					ppp = only
				}
			}
			return tail(ppp, lines), p
		}
	}
	return "", "none"
}

func filterLines(all, pid string, lines int) string {
	var keep []string
	for _, line := range strings.Split(all, "\n") {
		if line == "" {
			continue
		}
		if pid == "" || strings.Contains(line, "pppd["+pid+"]") {
			keep = append(keep, line)
		}
	}
	return tail(keep, lines)
}

func tail(in []string, n int) string {
	if len(in) > n {
		in = in[len(in)-n:]
	}
	return strings.Join(in, "\n")
}
