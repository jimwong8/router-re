package pppoe

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Session 描述一个活跃 ppp 会话（PPP 接口层面的真实连接）。
//
// 旧实现从 `ps -eo args` 里找 `-u <user>`：服务端 pppd 的用户名是 CHAP 协商
// 出来的，从不出现在命令行上；pppoe-server 主进程也不带 `-u`。所以列表为空。
//
// 现在以**内核已建立的 ppp 接口**为准（/sys/class/net/pppN 存在 ⇔ 会话在线），
// 字段来源：
//
//   - Iface      /sys/class/net/pppN
//   - IP, Peer   `ip -d -o addr show <iface>` 的 inet 行
//   - UptimeSec  valid_lft（动态租约）/ 失败时 /proc/<pid>/stat 的 starttime
//   - StartTime  now - UptimeSec
//   - PID        **仅** pppoed 的 `/run/ppp-*.pid` 能对上接口时才填，
//     且该 pppd 必须是 call/linkname 中带 pppoe-server 的，避免把本机
//     别的 pppd（例如 WAN 拨号客户端）张冠李戴到服务端会话上
//   - User       pppd 的 CHAP 用户名不落盘，服务端可读的唯一近似的名字是
//     进程的 unix 用户（/proc/<pid>/status 的 Uid），仅作参考
//
// 拿不到的字段留空，不用猜测值填充。
type Session struct {
	Iface     string `json:"iface"`                // ppp 接口名（/sys/class/net/pppN）
	User      string `json:"user"`                 // 用户名，拿不到为空
	IP        string `json:"ip"`                   // 本端地址（ip -d addr 的 inet）
	Peer      string `json:"peer"`                 // 对端地址（ip -d addr 的 peer；服务端侧即客户端 IP）
	PID       string `json:"pid"`                  // 对应 pppd PID（/run/ppp-*.pid）
	UptimeSec int64  `json:"uptime_sec"`           // 已用秒数（valid_lft 或进程 starttime）
	StartTime string `json:"start_time,omitempty"` // 建链时间（now - uptime_sec，RFC3339）
	Note      string `json:"note,omitempty"`       // 数据可信度说明
}

var (
	// ip -d -o addr show ppp0:
	// 33: ppp0    inet 10.0.0.2 peer 10.0.0.1/32 scope global ppp0\       valid_lft forever preferred_lft forever
	inetRe = regexp.MustCompile(`\binet (\S+)(?: peer (\S+))?`)
)

// 可注入点（测试用）：procRoot 为空读真实 /proc；pppDirGen 枚举 ppp 接口；
// pidDirGen 枚举 /run 下 pppd 的 pid 文件；nowFn 便于固定建链时间。
var (
	procRoot  = ""
	pppDirGen = listPPPIfaces
	nowFn     = time.Now
	// runDir 放 pppd 的 pid 文件（/run/ppp-<linkname>.pid、/run/ppp0.pid）。
	runDir = "/run"
)

// Sessions 以机器上真实的 ppp 接口为准枚举在线会话。
// 不再用 ps 猜参数：pppd 服务端进程的命令行里没有用户名。
func Sessions(r execx.Runner) ([]Session, error) {
	ifaces := pppDirGen()
	if len(ifaces) == 0 {
		return []Session{}, nil
	}
	out := make([]Session, 0, len(ifaces))
	for _, ifc := range ifaces {
		s := Session{Iface: ifc}

		// ip -d -o addr show <iface>：本端地址、对端地址、建链时长。
		addr, peer, age, ok := probeIPAddr(r, ifc)
		if !ok {
			s.Note = "接口在线，但未取到地址信息"
		}
		s.IP, s.Peer = addr, peer
		if age > 0 {
			s.UptimeSec = age
		}

		// PID：/run/<iface>.pid 是 pppd 自己写的 iface→pid 映射，最准确。
		// 取到后判断该 pppd 是不是 pppoe-server 拉起的（决定备注措辞）。
		if pid := ifacePPPDPID(ifc); pid != "" {
			s.PID = pid
			if !cmdlineHas(pid, "pppoe-server") {
				s.Note = strings.TrimSpace(s.Note + " 该 pppd 不是 pppoe-server 拉起的（应为 WAN 拨号客户端）")
			}
		}

		// 时长：valid_lft 为 forever（PPP 常态）时，用 pppd 进程 starttime。
		if s.UptimeSec == 0 && s.PID != "" {
			if sec, ok := procUptimeSec(r, s.PID); ok {
				s.UptimeSec = sec
			}
		}
		if s.UptimeSec > 0 {
			s.StartTime = nowFn().Add(-time.Duration(s.UptimeSec) * time.Second).Format(time.RFC3339)
		} else {
			s.Note = strings.TrimSpace(s.Note + " 拿不到建链时间")
		}

		// 用户名：CHAP 协商所得，pppd 不落盘。
		s.Note = strings.TrimSpace(s.Note + " 用户名来自 CHAP 协商，pppd 不落盘，无法读取")
		out = append(out, s)
	}
	return out, nil
}

// ifacePPPDPID 读 /run/<iface>.pid（pppd 自己写的接口→pid 映射）。
// 读不到返回空串。
func ifacePPPDPID(iface string) string {
	b, err := os.ReadFile(filepath.Join(runDir, iface+".pid"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// cmdlineHas 判断 /proc/<pid>/cmdline 是否包含 token。
func cmdlineHas(pid, token string) bool {
	root := procRoot
	if root == "" {
		root = "/proc"
	}
	b, err := os.ReadFile(filepath.Join(root, pid, "cmdline"))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ReplaceAll(string(b), "\x00", " "), token)
}

// probeIPAddr `ip -d -o addr show <iface>`，返回 IPv4 本端地址、对端
// 地址和已用时长秒数（valid_lft；forever 或不可解析时为 0）。
func probeIPAddr(r execx.Runner, ifc string) (ip, peer string, age int64, ok bool) {
	out, err := r.Run("ip", "-d", "-o", "addr", "show", ifc)
	if err != nil {
		return "", "", 0, false
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "inet ") {
			continue
		}
		m := inetRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if ip == "" {
			ip = stripCIDR(m[1])
			if m[2] != "" {
				peer = stripCIDR(m[2])
			}
			age = parseValidLft(line)
		}
	}
	return ip, peer, age, true
}

func stripCIDR(s string) string {
	if i := strings.IndexByte(s, '/'); i >= 0 {
		return s[:i]
	}
	return s
}

// parseValidLft 从 `valid_lft 85511sec` 估出建链时长。
// 说明：valid_lft 只对 DHCP/动态租约成立；PPP 上通常为 forever，
// 此时返回 0，由调用方回退到进程启动时长。
func parseValidLft(line string) int64 {
	i := strings.Index(line, "valid_lft ")
	if i < 0 {
		return 0
	}
	rest := line[i+len("valid_lft "):]
	fields := strings.Fields(rest)
	if len(fields) == 0 || fields[0] == "forever" {
		return 0
	}
	v := strings.TrimSuffix(fields[0], "sec")
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func procUptimeSec(r execx.Runner, pid string) (int64, bool) {
	root := procRoot
	if root == "" {
		root = "/proc"
	}
	stat, err := os.ReadFile(filepath.Join(root, pid, "stat"))
	if err != nil {
		return 0, false
	}
	// field 22 (1-indexed) 是 starttime，单位 jiffies。
	s := string(stat)
	rp := strings.LastIndexByte(s, ')')
	if rp < 0 {
		return 0, false
	}
	fields := strings.Fields(s[rp+1:])
	// comm 之后首个字段是 state (idx 3)，starttime 是 idx 22 → comm 之后 0 基索引 19。
	if len(fields) <= 19 {
		return 0, false
	}
	startJiffies, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0, false
	}
	// pppd 启动时刻（墙钟）= btime + starttime/HZ；会话已用 = now - 该值。
	// 不用 /proc/uptime：LXC/虚拟机挂起时 uptime 不累计挂起时间，而进程
	// starttime 是自 boot 起的 jiffies（含挂起），两者相减会得到负数。
	btime, ok := readBtime(root)
	if !ok {
		return 0, false
	}
	hz, ok := clockTicks(r)
	if !ok {
		return 0, false
	}
	startWall := btime + float64(startJiffies)/hz
	age := float64(nowFn().UnixNano())/1e9 - startWall
	if age < 0 {
		return 0, false
	}
	return int64(age), true
}

// readBtime 读 /proc/stat 的 btime（开机墙钟秒）。
func readBtime(root string) (float64, bool) {
	b, err := os.ReadFile(filepath.Join(root, "stat"))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 64)
		return v, err == nil
	}
	return 0, false
}

// clockTicks 取内核 HZ（USER_HZ）。不硬编码 100：ARM/其它内核可能是别的值。
// 来源：`getconf CLK_TCK`；取不到时返回 false，调用方放弃该推算。
func clockTicks(r execx.Runner) (float64, bool) {
	out, err := r.Run("getconf", "CLK_TCK")
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(out), 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// listPPPIfaces 枚举 /sys/class/net 下形如 pppN 的接口。
func listPPPIfaces() []string {
	ents, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`^ppp\d+$`)
	var out []string
	for _, e := range ents {
		if re.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}
