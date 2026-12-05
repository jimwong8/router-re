package wanaccess

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Status 是 WAN 拨号的实时状态。
//
// 所有字段都来自本机真实数据源；拿不到的留空并在 Note 里说明，
// 不用 0 或猜的值填充——"已连接但 IP 是 0.0.0.0"比空白更容易误导人。
type Status struct {
	Iface        string   `json:"iface"`
	PeerName     string   `json:"peer_name"`
	Running      bool     `json:"running"`
	PPPIFace     string   `json:"ppp_iface,omitempty"`
	IP           string   `json:"ip,omitempty"`
	Peer         string   `json:"peer,omitempty"`
	UptimeSec    int      `json:"uptime_sec,omitempty"`
	DNS          []string `json:"dns,omitempty"`
	DefaultRoute bool     `json:"default_route"`
	Note         string   `json:"note,omitempty"`
}

// StatusOf 读取该接口当前的拨号状态。
func StatusOf(iface string) Status {
	st := Status{Iface: iface, PeerName: PeerName(iface)}

	pppIf, pid := findPPPProcess(PeerName(iface))
	if pppIf == "" {
		st.Note = "pppd 未在运行"
		return st
	}
	st.Running = true
	st.PPPIFace = pppIf

	if nif, err := net.InterfaceByName(pppIf); err == nil {
		if addrs, err := nif.Addrs(); err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
					st.IP = ipn.IP.String()
					break
				}
			}
		}
	}
	if st.IP == "" {
		st.Note = "pppd 在运行但还没拿到地址（可能正在协商）"
	}

	st.Peer = pppPeerAddr(pppIf)
	st.UptimeSec = processUptimeSec(pid)
	st.DNS = pppDNS()
	st.DefaultRoute = defaultRouteVia(pppIf)
	if st.IP != "" && !st.DefaultRoute {
		st.Note = "已拿到地址，但默认路由不在 " + pppIf + " 上"
	}
	return st
}

// findPPPProcess 找出跑着我们这条 peers 的 pppd，并返回它的 ppp 接口名。
//
// pidfile 由 linkname 决定，内容是两行：
//
//	1073
//	ppp0
//
// 第一行 pid，第二行接口名。按单行读会把 "1073\nppp0" 丢给 Atoi，
// 解析失败后被当成"没在运行"——接口明明通着，界面却说未连接。
// 备用的交叉匹配兜底老版本 pppd（只写 pid 不写接口名的情况）。
//
// 不能靠 net.FlagUp 判断接口：PPP 的 operstate 是 UNKNOWN，
// 按 IFF_UP 过滤会得到空集。
func findPPPProcess(peer string) (iface string, pid int) {
	b, err := os.ReadFile("/run/ppp-" + peer + ".pid")
	if err != nil {
		return "", 0
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	p, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || p <= 0 {
		return "", 0
	}
	if _, err := os.Stat(fmt.Sprintf("/proc/%d", p)); err != nil {
		return "", 0 // pidfile 是退出后的残留
	}
	if len(lines) > 1 {
		if name := strings.TrimSpace(lines[1]); strings.HasPrefix(name, "ppp") {
			return name, p
		}
	}
	// 兜底：老格式只有 pid，去 /run/ppp<N>.pid 里找内容相同的
	entries, err := os.ReadDir("/run")
	if err != nil {
		return "", p
	}
	want := strconv.Itoa(p)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "ppp") || !strings.HasSuffix(name, ".pid") || strings.Contains(name, "-") {
			continue
		}
		if c, err := os.ReadFile("/run/" + name); err == nil && strings.TrimSpace(string(c)) == want {
			return strings.TrimSuffix(name, ".pid"), p
		}
	}
	return "", p
}

// pppPeerAddr 是对端（BRAS）分配的地址，从 /proc/net/route 的
// 网关字段反映不出来，用 ip 命令拿 PPP 是点对点链路这一点。
func pppPeerAddr(iface string) string {
	out, err := exec.Command("ip", "-4", "-o", "addr", "show", "dev", iface).Output()
	if err != nil {
		return ""
	}
	// 形如：3: ppp0    inet 10.1.2.3 peer 10.1.2.1/32 scope global ppp0
	s := string(out)
	if i := strings.Index(s, " peer "); i >= 0 {
		rest := s[i+6:]
		if j := strings.IndexAny(rest, " \n"); j > 0 {
			return strings.TrimSuffix(rest[:j], "/32")
		}
	}
	return ""
}

// processUptimeSec 用 /proc/<pid>/stat 的启动时间换算运行秒数。
func processUptimeSec(pid int) int {
	if pid == 0 {
		return 0
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 22 {
		return 0
	}
	startTicks, err := strconv.ParseInt(f[21], 10, 64)
	if err != nil {
		return 0
	}
	boot, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	var btime int64
	for _, line := range strings.Split(string(boot), "\n") {
		if strings.HasPrefix(line, "btime ") {
			btime, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			break
		}
	}
	if btime == 0 {
		return 0
	}
	// 100 ticks/秒是 Linux 的通用值；拿不到 hz 时用它，误差不影响判断。
	started := btime + startTicks/100
	return int(time.Now().Unix() - started)
}

// pppDNS 读 pppd 用 usepeerdns 写下的解析服务器。
func pppDNS() []string {
	for _, p := range []string{"/etc/ppp/resolv.conf", "/run/ppp/resolv.conf"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		defer f.Close()
		var out []string
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "nameserver ") {
				if v := strings.TrimSpace(strings.TrimPrefix(line, "nameserver ")); net.ParseIP(v) != nil {
					out = append(out, v)
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// defaultRouteVia 判断默认路由是否走这个接口。
func defaultRouteVia(iface string) bool {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Scan() // 表头
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		// destination 00000000 = 默认路由
		if fields[1] == "00000000" && fields[0] == iface {
			return true
		}
	}
	return false
}

// UnitName 是这条连接对应的 systemd 单元。
//
// 为什么不用 pon/poff：从 mgmtd（或任何在登录会话里启动的进程）直接
// 起 pppd，会话一结束 systemd-logind 就清理整个 cgroup，pppd 会在
// PPPoE 发现阶段被 SIGTERM 掉，表现为"发了 PADI 却等不到 PADO"——
// 看着像线路不通，实际是自己的进程被杀了。交给 systemd 托管后
// pppd 在独立 cgroup 里，和登录会话无关。
func UnitName(iface string) string {
	return "pppoe-wan@" + PeerName(iface)
}

// Dial 启动这条 PPPoE 连接。pppd 自带 persist，拉起一次即可。
func Dial(iface string) error {
	unit := UnitName(iface)
	// 上次认证失败留下的 failed 状态会挡住 start，先清掉。
	_ = exec.Command("systemctl", "reset-failed", unit).Run()
	if out, err := exec.Command("systemctl", "start", unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl start %s 失败: %v: %s", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Hangup 断开连接。stop 会走 ExecStop=poff，比 kill 干净。
func Hangup(iface string) error {
	unit := UnitName(iface)
	if out, err := exec.Command("systemctl", "stop", unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl stop %s 失败: %v: %s", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}
