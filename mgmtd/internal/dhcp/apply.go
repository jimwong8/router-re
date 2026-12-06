// Package dhcp 提供 DHCP 配置应用（真实执行 dnsmasq 写入与重载）与租约解析。
package dhcp

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// DefaultLeasesPath 是 dnsmasq 租约文件（v4）的默认位置。
const DefaultLeasesPath = "/var/lib/misc/dnsmasq.leases"

// leasesPathEnv 允许部署脚本覆盖租约文件路径。
//
// 默认路径只在「dnsmasq 用自己的配置」时成立；LXC/docker 里的 dnsmasq 常以
// --dhcp-leasefile 指到别的文件（LXC 自带的就是
// /var/lib/misc/dnsmasq.lxcbr0.leases），父命名空间里也没有
// /var/lib/misc/dnsmasq.leases。没有这个开关时，租约页永远显示 0 条，
// 而看的人会以为「确实没有客户端」——这正是地址池用量要避免的错误信息。
// 默认值不变，行为与之前一致。
const leasesPathEnv = "MGM_DHCP_LEASES_FILE"

func defaultLeasesPath() string {
	if v := os.Getenv(leasesPathEnv); v != "" {
		return v
	}
	return DefaultLeasesPath
}

// Lease 描述 dnsmasq 租约文件中的一条租约记录。
// 解析自 /var/lib/misc/dnsmasq.leases。
//
// Expiry 是租约文件里写的绝对时间（unix 秒，dnsmasq 自己维护）。
// RemainingSec / IsStatic / Interface 是派生字段，只在 Applier.Leases()
// 返回时填充：前两个给前端直接展示「还剩多久」「是不是静态」，第三个是
// 借邻居表补出来的接口名（租约文件本身没有接口列）。
type Lease struct {
	Expiry   int64  `json:"expiry"`
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	ClientID string `json:"client_id"`

	// RemainingSec = Expiry - now，已过期或 Expiry<=0 时为 0。
	// 用 int 是为了和前端 Date.now()/1000 的比较语义一致，避免 JSON
	// 里出现一长串 float。
	RemainingSec int `json:"remaining_sec"`
	// State 区分三态，避免 RemainingSec 把「无限期」和「已过期」都吞成 0：
	//   "active"   有到期时间且未到
	//   "expired"  有到期时间且已过
	//   "infinite" 过期时间戳 <= 0，dnsmasq 对无限期租约的写盘形式
	State string `json:"state"`
	// IsStatic 表示该 MAC 已在静态租约（dhcp-host）里登记。
	IsStatic bool `json:"is_static"`
	// Interface 取自 ip neigh / /proc/net/arp 的「MAC → 设备」映射；
	// 补不上就留空串，不猜。
	Interface string `json:"interface"`
}

// Applier 执行 DHCP 配置的真实应用（写配置文件 + 重载 dnsmasq）。
// 使用 execx.Runner 执行外部命令（可被测试 FakeRunner 替代）。
//
// LeasesPath 是租约文件路径（测试用临时文件替换）；空则用 DefaultLeasesPath。
// Now 是时间源（测试注入固定时钟）；nil 则用 time.Now。
type Applier struct {
	R          execx.Runner
	ConfPath   string
	LeasesPath string
	Now        func() time.Time
}

// NewApplier 创建真实 Applier（使用 DefaultRunner 与标准配置路径）。
func NewApplier() *Applier {
	return &Applier{
		R:          execx.DefaultRunner{},
		ConfPath:   "/etc/dnsmasq.d/router-re.conf",
		LeasesPath: defaultLeasesPath(),
	}
}

// leaseFile 返回本 Applier 使用的租约文件路径。
func (a *Applier) leaseFile() string {
	if a.LeasesPath != "" {
		return a.LeasesPath
	}
	return defaultLeasesPath()
}

// LeaseFilePath 导出 leaseFile：只读接口（如 /dhcp/pool-usage 的 lease_source）
// 需要告诉用户实际读的是哪个文件，模板化部署里这个路径可能不是默认值。
func LeaseFilePath(a *Applier) string {
	if a == nil {
		return ""
	}
	return a.leaseFile()
}

// now 返回本 Applier 的时间源。
func (a *Applier) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Apply 将 DHCPConfig 渲染为 dnsmasq 配置并写入 ConfPath，
// 然后尝试重载 dnsmasq。
//
// Deprecated: 用 ApplyServer。这个路径只渲染 DHCPConfig，不含 domain 和
// 静态租约，而它写的正是 /etc/dnsmasq.d/router-re.conf——和 ApplyServer
// 同一个文件。用它保存一次，另一个入口配好的静态租约就被整份覆盖没了。
// 保留它只是为了不破坏已有调用方，内部已经转调 ApplyServer。
func (a *Applier) Apply(cfg DHCPConfig) error {
	return a.ApplyServer(ServerConfig{DHCPConfig: cfg, Enabled: true})
}

// ApplyServer 把完整的 ServerConfig（含 domain、静态租约、v6、RA）
// 渲染成 dnsmasq 配置并重启服务。
//
// 用 restart 而不是 reload：dnsmasq 的 dhcp-range 变更在 SIGHUP 下不保证
// 生效，只换文件不换运行态，会出现"保存成功但新地址池不生效"。iKuai 的
// dhcp_server.sh 也是 restart。
func (a *Applier) ApplyServer(cfg ServerConfig) error {
	content := cfg.RenderDnsmasq()
	dir := filepath.Dir(a.ConfPath)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}

	// 写之前先留一份旧的：重启失败要能退回去，否则坏配置留在磁盘上，
	// 下次开机 dnsmasq 直接带着它起不来。
	old, hadOld := []byte(nil), false
	if b, err := os.ReadFile(a.ConfPath); err == nil {
		old, hadOld = b, true
	}

	if err := os.WriteFile(a.ConfPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("写 dnsmasq 配置 %s 失败: %w", a.ConfPath, err)
	}

	if err := a.restartDnsmasq(); err != nil {
		// 回滚：有旧内容就写回，没有就删掉这个新文件
		if hadOld {
			if werr := os.WriteFile(a.ConfPath, old, 0644); werr != nil {
				return fmt.Errorf("dnsmasq 重启失败且回滚失败（配置可能已损坏）: 重启=%v 回滚=%v", err, werr)
			}
			return fmt.Errorf("dnsmasq 重启失败，已恢复上一版配置: %w", err)
		}
		_ = os.Remove(a.ConfPath)
		return fmt.Errorf("dnsmasq 重启失败（该配置此前不存在，已删除）: %w", err)
	}
	return nil
}

// restartDnsmasq 重启 dnsmasq，并把两条路径的真实错误都带出来。
//
// 不用 reload：dhcp-range 的变更在 SIGHUP 下不保证生效。
// 失败时不再"重跑一遍"——原实现把所有方法试完后又跑一遍 systemctl 和
// init.d，返回的错误来自第二轮，第一轮的真实原因被覆盖，而且一次失败
// 要等四次超时。
func restartDnsmasq(r execx.Runner) error {
	sysOut, sysErr := r.Run("systemctl", "restart", "dnsmasq")
	if sysErr == nil {
		return nil
	}
	initOut, initErr := r.Run("/etc/init.d/dnsmasq", "restart")
	if initErr == nil {
		return nil
	}
	return fmt.Errorf("systemctl restart: %v (%s); init.d restart: %v (%s)",
		sysErr, strings.TrimSpace(sysOut), initErr, strings.TrimSpace(initOut))
}

// restartDnsmasq 是 Applier 方法的薄封装，供外部调用方（如 server_config.go
// 的包级 Apply）复用同一套重启逻辑，避免两处实现分叉。
func (a *Applier) restartDnsmasq() error {
	return restartDnsmasq(a.R)
}

// parseLeases 解析 dnsmasq 租约文件内容（每行 5 字段：expiry mac ip hostname clientid）。
// hostname 为 "*" 表示无主机名，转为空串。字段不足 4 的行跳过。
func parseLeases(data string) []Lease {
	var result []Lease
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		l := Lease{}
		if len(fields) >= 1 {
			_, _ = fmt.Sscanf(fields[0], "%d", &l.Expiry)
		}
		if len(fields) >= 2 {
			l.MAC = fields[1]
		}
		if len(fields) >= 3 {
			l.IP = fields[2]
		}
		if len(fields) >= 4 {
			l.Hostname = fields[3]
			if l.Hostname == "*" {
				l.Hostname = ""
			}
		}
		if len(fields) >= 5 {
			l.ClientID = fields[4]
		}
		result = append(result, l)
	}
	return result
}

// Leases 解析租约文件并补齐派生字段（剩余租期、是否静态、接口）。
//
// 文件不存在时返回空切片和 nil 错误。静态租约集合取自第一个参数
// （通常是 ServerConfig.StaticLeases），为 nil 时 IsStatic 恒为 false。
// 接口从 ip neigh 补，补不上留空——租约文件没有接口信息，编不出来。
func (a *Applier) Leases(staticLeases ...StaticLease) ([]Lease, error) {
	path := a.leaseFile()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Lease{}, nil
		}
		return nil, fmt.Errorf("read leases: %w", err)
	}
	leases := parseLeases(string(data))
	return enrichLeases(leases, staticLeases, a.neighByMAC(), a.now()), nil
}

// enrichLeases 给解析出的租约填派生字段。单拆出来是为了能脱离文件系统测试：
// 输入租约、静态集合、MAC→接口映射、当前时间，输出被填好的租约。
func enrichLeases(leases []Lease, staticLeases []StaticLease, macToIface map[string]string, now time.Time) []Lease {
	staticSet := make(map[string]bool, len(staticLeases))
	for _, sl := range staticLeases {
		if m := normalizeMAC(sl.MAC); m != "" {
			staticSet[m] = true
		}
	}
	nowUnix := now.Unix()
	for i := range leases {
		l := &leases[i]
		l.State = LeaseState(l.Expiry, now)
		switch {
		case l.Expiry <= 0:
			// dnsmasq 在 expiry=0 时表示「无限租期」的写盘形式（实际很少见），
			// 但不能算出负数剩余时间，统一按 0 处理；State 用 infinite 区分。
			l.RemainingSec = 0
		case l.Expiry > nowUnix:
			l.RemainingSec = int(l.Expiry - nowUnix)
		default:
			l.RemainingSec = 0
		}
		l.IsStatic = staticSet[normalizeMAC(l.MAC)]
		if macToIface != nil {
			// 映射表的两个来源（parseNeigh / parseARP）键已归一；这里再归一
			// 一次是便宜的保险，防止调用方传入未归一化的键导致接口静默丢失。
			l.Interface = macToIface[normalizeMAC(l.MAC)]
		}
	}
	return leases
}

// normalizeMAC 统一 MAC 大小写并去掉非十六进制分隔符，便于跨来源比对
// （租约文件小写、arp 大写、静态租约用户可能乱写分隔符）。
func normalizeMAC(mac string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(mac) {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeMACForCompare 导出 normalizeMAC：server 层判断「同 MAC 是否已存在
// 静态保留」需要和租约解析用同一套归一化，否则 aa:bb.. 与 AA-BB.. 会被当成两条。
func NormalizeMACForCompare(mac string) string { return normalizeMAC(mac) }

// neighByMAC 构建 MAC → 接口名映射，来源依次为 ip neigh、/proc/net/arp。
//
// 租约文件不含接口列；dnsmasq 的接口只能从邻居表反查。两条路径都拿不到
// 就返回空 map —— 调用方据此留空，而不是写一个猜测值。
func (a *Applier) neighByMAC() map[string]string {
	out := map[string]string{}
	if a.R != nil {
		if s, err := a.R.Run("ip", "neigh", "show"); err == nil {
			for mac, iface := range parseNeigh(string(s)) {
				out[mac] = iface
			}
		}
	}
	// ip neigh 缺失（busybox / 无 iproute2）时退回 /proc/net/arp
	if data, err := os.ReadFile("/proc/net/arp"); err == nil {
		for mac, iface := range parseARP(string(data)) {
			if _, exists := out[mac]; !exists {
				out[mac] = iface
			}
		}
	}
	return out
}

// parseNeigh 解析 `ip neigh show` 输出，返回 MAC → 设备。
//
// 格式：<ip> dev <iface> lladdr <mac> REACHABLE|STALE|DELAY ...
// 只取带 lladdr 的行；FAILED/INCOMPLETE 本来就没有 lladdr 字段，自然排除。
func parseNeigh(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		iface, mac := "", ""
		for i := 0; i < len(f)-1; i++ {
			switch f[i] {
			case "dev":
				iface = f[i+1]
			case "lladdr":
				mac = f[i+1]
			}
		}
		if iface == "" || mac == "" {
			continue
		}
		if _, err := net.ParseMAC(mac); err != nil {
			continue
		}
		out[normalizeMAC(mac)] = iface
	}
	return out
}

// parseARP 解析 /proc/net/arp（首行表头）。
// 格式：IP type flags HW-address mask Device；MAC 全 0 表示未解析，跳过。
func parseARP(s string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if i == 0 {
			continue // 表头
		}
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		mac := f[3]
		if strings.Trim(mac, "0:") == "" {
			continue // 00:00:00:00:00:00
		}
		if _, err := net.ParseMAC(mac); err != nil {
			continue
		}
		out[normalizeMAC(mac)] = f[5]
	}
	return out
}
