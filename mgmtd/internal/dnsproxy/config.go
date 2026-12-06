package dnsproxy

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Upstream is a recursive DNS server dnsmasq forwards to.
type Upstream struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	// Source is the source IP address to use when querying this upstream.
	// When set, dnsmasq uses `server=upstream@source` syntax,
	// useful for multi-WAN setups where different WAN lines
	// should use different source IPs for DNS queries.
	Source string `json:"source"`
}

// HostEntry maps one IP to one or more names for local resolution.
type HostEntry struct {
	IP    string   `json:"ip"`
	Names []string `json:"names"`
}

// Config is the whole DNS proxy configuration.
type Config struct {
	Upstreams    []Upstream  `json:"upstreams"`
	Hosts        []HostEntry `json:"hosts"`
	CacheSize    int         `json:"cache_size"`
	DomainNeeded bool        `json:"domain_needed"`
	BogusPriv    bool        `json:"bogus_priv"`
	Enabled      bool        `json:"enabled"`
	// ForceProxy 是「强制 DNS 代理」开关（默认关）。开启时把所有发往其它
	// 地址的 53/853 转发流量重定向到本机 DNS，阻止客户端硬设 8.8.8.8 绕过
	// 本地域名映射与 DNS 统计。nft 规则渲染见 force.go。
	ForceProxy bool `json:"force_proxy"`
	// ForceProxyIP 是重定向目标的本机地址（force_proxy 开启时必填）。
	// 实际上规则用的是 redirect to :53（改写为入接口地址），这里保留是为
	// 了校验「本机确实有一个合法单播地址」并让 API 回显用户填写值。
	ForceProxyIP string `json:"force_proxy_ip"`
}

// DefaultConfPath is where the rendered dnsmasq config is written.
const DefaultConfPath = "/etc/dnsmasq.d/router-re-dnsproxy.conf"

// nameRe is the strict allowlist for a host name passed to Resolve. Anything
// outside it is rejected before it can reach a shell, which is what keeps
// `getent hosts` / `nslookup` from being a command-injection vector.
var nameRe = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

// multiLineInterfaceRe 是多线路 DNS 允许的源接口名：字母数字开头，只允许
// 字母数字 . _ : @ -（vlan 点号、alias 冒号、bond/网桥的 . 与 -）。
//
// 必须在这里强制：Interface 会被原样拼进 dnsmasq 的 `server=<ip>@<iface>`。
// 带空格时 dnsmasq 把后面的 token 当成更多上游（`@eth0 8.8.8.8` 等于额外
// 加入一个未声明来源的上游），带换行则会写出任意新指令。
var multiLineInterfaceRe = regexp.MustCompile(`^[a-zA-Z0-9-][a-zA-Z0-9._:@-]*$`)

// UpstreamPort returns the effective port for an upstream: 53 when unset.
func UpstreamPort(p int) int {
	if p == 0 {
		return 53
	}
	return p
}

// reservedNets 是上游 DNS 必须拒绝的保留段（除组播/回环外）。
//
// 这些段上的地址作为上游 dnsmasq 会照常转发，但对端永远不会应答：每个
// 查询都要等完超时（默认 5 秒 × 重试），用户感知就是「DNS 变得巨慢」。
// 与其让用户排查，不如在配置时就拒绝。RFC1918 私网**不在此列**——内网
// 自建 DNS 是最常见的合法用法。
var reservedNets = []struct {
	cidr string
	why  string
}{
	{"0.0.0.0/8", "是未指定/本网络地址"},
	{"169.254.0.0/16", "是链路本地地址（APIPA），不会有 DNS 服务"},
	{"240.0.0.0/4", "是保留地址段"},
	{"192.0.2.0/24", "是文档专用地址段"},
	{"198.51.100.0/24", "是文档专用地址段"},
	{"203.0.113.0/24", "是文档专用地址段"},
	{"192.0.0.0/24", "是 IETF 协议保留地址段"},
}

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic("dnsproxy: bad cidr " + s)
	}
	return n
}

var reservedParsed = func() []struct {
	n   *net.IPNet
	why string
} {
	out := make([]struct {
		n   *net.IPNet
		why string
	}, 0, len(reservedNets))
	for _, r := range reservedNets {
		out = append(out, struct {
			n   *net.IPNet
			why string
		}{mustCIDR(r.cidr), r.why})
	}
	return out
}()

// checkUpstreamAddr 判断一个上游地址是否可接收。返回空串表示允许，
// 否则返回给人看的原因（用于拼进带位置的报错）。
//
// 允许：任何公网单播地址、RFC1918 私网地址（内网 DNS）、IPv6 全球单播 /
// 唯一本地地址（fc00::/7）。
// 拒绝：未指定（0.0.0.0 / ::）、广播（255.255.255.255）、组播
// （224.0.0.0/4 / ff00::/8）、回环（127.0.0.0/8 / ::1）、链路本地
// （169.254.0.0/16 / fe80::/10）、保留段（240.0.0.0/4 等）。
//
// 回环一律拒绝：本机 dnsmasq 是转发者本身，上游指向 127.0.0.1 只在「本机
// 另跑了一个递归解析器」时才有意义，而那种情况下客户端拿到的又是同一个
// 会转发的端口——绝大多数人是误填，结果是查询自己转给自己、直接超时。
func checkUpstreamAddr(ip net.IP) string {
	if ip.IsUnspecified() {
		return "是未指定地址（0.0.0.0/::），不会收到任何应答"
	}
	if ip.IsMulticast() {
		return "是组播地址，DNS 查询会全部超时"
	}
	if ip.Equal(net.IPv4bcast) {
		return "是广播地址，DNS 查询会全部超时"
	}
	if ip.IsLoopback() {
		return "是本机回环地址，dnsmasq 会把查询转给自身，导致超时"
	}
	if ip.IsLinkLocalUnicast() {
		if ip.To4() != nil {
			return "是链路本地地址（169.254.0.0/16），不会有 DNS 服务"
		}
		return "是 IPv6 链路本地地址（fe80::/10），需带 zone，dnsmasq 无法作为通用上游"
	}
	for _, r := range reservedParsed {
		if r.n.Contains(ip) {
			return "位于保留地址段 " + r.n.String() + "，" + r.why
		}
	}
	return ""
}

// Validate checks the configuration for structural correctness.
func Validate(c Config) error {
	if len(c.Upstreams) == 0 && c.Enabled {
		return fmt.Errorf("at least one upstream is required when enabled")
	}
	for i, u := range c.Upstreams {
		ip := net.ParseIP(u.Address)
		if ip == nil {
			return fmt.Errorf("第 %d 个上游 %q 不是合法 IP 地址", i+1, u.Address)
		}
		if why := checkUpstreamAddr(ip); why != "" {
			return fmt.Errorf("第 %d 个上游 %s %s", i+1, u.Address, why)
		}
		if u.Port != 0 && (u.Port < 1 || u.Port > 65535) {
			return fmt.Errorf("upstream %d: port must be 1-65535, got %d", i, u.Port)
		}
		if u.Source != "" {
			src := net.ParseIP(strings.TrimSpace(u.Source))
			if src == nil {
				return fmt.Errorf("第 %d 个上游的源地址 %q 不是合法 IP", i+1, u.Source)
			}
		}
	}
	if c.ForceProxy {
		if err := ValidateLocalIP(c.ForceProxyIP); err != nil {
			return err
		}
	}
	if c.CacheSize < 0 || c.CacheSize > 1000000 {
		return fmt.Errorf("cache_size must be 0-1000000, got %d", c.CacheSize)
	}
	for i, h := range c.Hosts {
		if net.ParseIP(h.IP) == nil {
			return fmt.Errorf("host %d: invalid ip %q", i, h.IP)
		}
		if len(h.Names) == 0 {
			return fmt.Errorf("host %d: at least one name is required", i)
		}
		for _, n := range h.Names {
			n = strings.TrimSpace(n)
			if n == "" {
				return fmt.Errorf("host %d: name must not be empty", i)
			}
			if strings.ContainsAny(n, " ,") {
				return fmt.Errorf("host %d: name must not contain space or comma: %q", i, n)
			}
			if len(n) > 253 {
				return fmt.Errorf("host %d: name longer than 253 chars", i)
			}
		}
	}
	return nil
}

// RenderDnsmasq renders the dnsmasq configuration for this config.
//
// 关于 address= 的语义（重要）：`address=/<name>/<ip>` 会把该域名（及其所有
// 子域）的**所有**查询固定返回这个 IP —— 效果等同于本地解析，但作用在
// dnsmasq 内部，不需要写 /etc/hosts。它不区分 A/AAAA：同一条规则同时覆盖
// IPv4 与 IPv6 查询。若只想映射单个地址族，用 `host-record=` 或 hosts 文件。
func RenderDnsmasq(c Config) string {
	var b strings.Builder
	pfx := ""
	if !c.Enabled {
		pfx = "# "
	}
	b.WriteString(pfx + "no-resolv\n")
	for _, u := range c.Upstreams {
		// 渲染层兜底：Address/Source 必须是 IP 字面量。注意 pfx="# " 只是
		// 注释前缀，一旦 Address 里带换行，"# server=x\nserver=/evil.com/1.2.3.4"
		// 的**第二行会脱离注释**变成生效指令——等于完整的 DNS 劫持。
		addr := strings.TrimSpace(u.Address)
		if net.ParseIP(addr) == nil {
			continue
		}
		server := addr
		if u.Port != 0 {
			server += "#" + strconv.Itoa(UpstreamPort(u.Port))
		} else {
			server += "#53"
		}
		if u.Source != "" {
			src := strings.TrimSpace(u.Source)
			if net.ParseIP(src) == nil {
				continue
			}
			server += "@" + src
		}
		fmt.Fprintf(&b, "%sserver=%s\n", pfx, server)
	}
	fmt.Fprintf(&b, "%scache-size=%d\n", pfx, c.CacheSize)
	if c.DomainNeeded {
		b.WriteString(pfx + "domain-needed\n")
	}
	if c.BogusPriv {
		b.WriteString(pfx + "bogus-priv\n")
	}
	for _, h := range c.Hosts {
		ip := strings.TrimSpace(h.IP)
		if net.ParseIP(ip) == nil {
			continue
		}
		for _, n := range h.Names {
			name := strings.TrimSpace(n)
			// 名字只能含域名字符：带空白/换行会让 address= 变成两条指令。
			if !isSimpleHostname(name) {
				continue
			}
			fmt.Fprintf(&b, "%saddress=/%s/%s\n", pfx, name, ip)
		}
	}
	return b.String()
}

// isSimpleHostname 判断是否为可安全写进 dnsmasq/hosts 的主机名。
func isSimpleHostname(n string) bool {
	if n == "" || len(n) > 253 {
		return false
	}
	for _, r := range n {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

// RenderHosts renders an /etc/hosts style mapping.
//
// 与 RenderDnsmasq 中 address= 的区别：
//   - hosts 文件由 glibc/nss 在**解析链最前端**直接查表，只对本机进程生效，
//     且只映射名字 -> IP（不参与转发、不影响其他客户端）；
//   - address=/name/ip 是 dnsmasq 的转发规则，对所有经过该 DNS 的客户端生效，
//     并且会拦截该名字的所有查询（包括 A 与 AAAA）。
//
// 两者可以同时存在，但语义不同，不要混用。
func RenderHosts(c Config) string {
	var b strings.Builder
	pfx := ""
	if !c.Enabled {
		pfx = "# "
	}
	for _, h := range c.Hosts {
		names := make([]string, 0, len(h.Names))
		for _, n := range h.Names {
			names = append(names, strings.TrimSpace(n))
		}
		fmt.Fprintf(&b, "%s%s %s\n", pfx, strings.TrimSpace(h.IP), strings.Join(names, " "))
	}
	return b.String()
}

// Apply validates the config, writes it to confPath and restarts dnsmasq.
// Both restart paths are attempted and both errors are reported when neither
// works, so an operator can tell "service missing" from "no permission".
func Apply(r execx.Runner, c Config, confPath string) error {
	if err := Validate(c); err != nil {
		return err
	}
	if confPath == "" {
		confPath = DefaultConfPath
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(confPath), err)
	}
	if err := os.WriteFile(confPath, []byte(RenderDnsmasq(c)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", confPath, err)
	}
	sysErr := error(nil)
	if _, err := r.Run("systemctl", "restart", "dnsmasq"); err == nil {
		return nil
	} else {
		sysErr = err
	}
	initErr := error(nil)
	if _, err := r.Run("/etc/init.d/dnsmasq", "restart"); err == nil {
		return nil
	} else {
		initErr = err
	}
	return fmt.Errorf("配置已写入 %s，但 dnsmasq 未重启：systemctl: %v；init.d: %v", confPath, sysErr, initErr)
}

// Resolve looks a name up on the local resolver and returns the IPs found.
//
// name is restricted to [a-zA-Z0-9.-] before it reaches any command: the value
// is passed as an argv element (never through a shell), but the allowlist keeps
// a hostile caller from smuggling shell metacharacters into the argument list
// and makes the rejection explicit instead of relying on exec quoting.
func Resolve(r execx.Runner, name string) ([]string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("name must not be empty")
	}
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("name %q contains characters outside [a-zA-Z0-9.-]", name)
	}
	// getent is preferred: it consults nsswitch (hosts file + dnsmasq) and
	// prints one "IP name" line per address. nslookup is the fallback for
	// images without getent.
	if out, err := r.Run("getent", "hosts", name); err == nil {
		ips := parseGetent(out)
		if len(ips) > 0 {
			return ips, nil
		}
	}
	if out, err := r.Run("nslookup", name); err == nil {
		ips := parseNslookup(out)
		if len(ips) > 0 {
			return ips, nil
		}
	}
	return nil, fmt.Errorf("no address found for %q", name)
}

// parseGetent extracts the first field of each non-empty getent hosts line.
func parseGetent(out string) []string {
	var ips []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if ip := net.ParseIP(f[0]); ip != nil {
			ips = append(ips, ip.String())
		}
	}
	return ips
}

// parseNslookup extracts Address:/Address lines that hold a real IP.
func parseNslookup(out string) []string {
	var ips []string
	for _, line := range strings.Split(out, "\n") {
		idx := strings.LastIndex(line, ":")
		if idx < 0 {
			continue
		}
		v := strings.TrimSpace(line[idx+1:])
		if ip := net.ParseIP(v); ip != nil {
			ips = append(ips, ip.String())
		}
	}
	return ips
}
