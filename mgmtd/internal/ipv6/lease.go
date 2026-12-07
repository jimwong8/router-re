package ipv6

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

// Lease 是一条 DHCPv6 租约。字段与 dnsmasq 租约文件的对应关系见
// ParseDnsmasqDhcpv6Leases。
type Lease struct {
	DUID      string `json:"duid"`
	IAID      string `json:"iaid"`
	Address   string `json:"address"`
	PrefixLen int    `json:"prefix_len"`
	Hostname  string `json:"hostname"`
	MAC       string `json:"mac"`
	ExpiresAt string `json:"expires_at"`
}

// Neighbor 是 `ip -6 neighbor show` 的一行。
type Neighbor struct {
	Address string `json:"address"`
	Iface   string `json:"iface"`
	MAC     string `json:"mac"`
	State   string `json:"state"`
}

// minLeaseFields 是租约行的最少字段数：duid iaid address hostname [mac] expires。
//
// 为什么不是固定 6：客户端没上报 MAC 时 dnsmasq 会把整列省掉，留下
// `<duid> <iaid> <address> <hostname> <expires>` 这种 5 字段的行（实测样例里
// 就有一条 hostname 为 laptop- 的）。按 6 硬卡会把这条真实租约丢掉，
// 页面上的「有租约但终端列表少一台」最难查。少于 5 字段才是真的半行。
const (
	minLeaseFields  = 5 // duid iaid addr hostname expires（无 MAC）
	fullLeaseFields = 6 // duid iaid addr hostname mac expires
)

// ParseDnsmasqDhcpv6Leases 解析 dnsmasq 的 DHCPv6 租约文件。
//
// 行格式（空白分隔）：
//
//	<duid> <iaid> <address> <hostname> <mac-or--> <expires>
//
// 为什么逐行跳过而不是整体报错：租约文件是 dnsmasq 持续追加的，里面本来就会
// 混着过期条目、旧版本留下的行、被手工改坏的行。一行不合规就让整个列表读不
// 出来，运维在页面上会看到「一条租约都没有」，比少一行危险得多。
//
// address 必须能被 net.ParseIP 认出来且是 IPv6（To4()==nil）：IPv4 租约在同一
// 个文件里也有，混进 v6 列表会让人误判双栈状态。
// mac 为 "-" 时置空串（dnsmasq 用 - 表示这条租约没有客户端 MAC）。
// expires 原样保留字符串：Unix 时间戳还是 ISO 时间取决于 dnsmasq 版本，
// 自己解析反而会把不同版本的值改错。
//
// 返回的 error 目前恒为 nil，保留它是为了以后要加「严格模式」（把跳过的行
// 报出来）时不用改签名。
func ParseDnsmasqDhcpv6Leases(text string) ([]Lease, error) {
	leases := make([]Lease, 0, 16)
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < minLeaseFields {
			// 字段不足 = 半行/被截断的写入。跳过，不能让一条烂行把整份租约读挂。
			continue
		}
		addrField := fields[2]
		prefixLen := 128
		// 有些部署会把地址写成 fd42::1a2b/64；拆出前缀长度再校验地址本体，
		// 否则 /64 那部分会让 net.ParseIP 直接失败、整行被丢掉。
		if i := strings.IndexByte(addrField, '/'); i >= 0 {
			if n, err := strconv.Atoi(addrField[i+1:]); err == nil && n >= 0 && n <= 128 {
				prefixLen = n
			}
			addrField = addrField[:i]
		}
		ip := net.ParseIP(addrField)
		if ip == nil || ip.To4() != nil {
			// IPv4 租约（或写坏的地址）不属于 v6 列表。
			continue
		}
		// 6 字段：duid iaid addr hostname mac expires；
		// 5 字段：客户端未上报 MAC，整列被省掉（mac 留空，expires 仍在最后）。
		mac, expiresAt := "", fields[len(fields)-1]
		if len(fields) >= fullLeaseFields {
			mac = fields[4]
			expiresAt = fields[5]
		}
		if mac == "-" {
			mac = ""
		}
		leases = append(leases, Lease{
			DUID:      fields[0],
			IAID:      fields[1],
			Address:   addrField,
			PrefixLen: prefixLen,
			Hostname:  fields[3],
			MAC:       mac,
			ExpiresAt: expiresAt,
		})
	}
	return leases, nil
}

// neighborRe 解析 `ip -6 neighbor show` 的一行：
//
//	fd42::5 dev eth0 lladdr 00:11:22:33:44:55 REACHABLE
//	fd42::5 dev eth0 FAILED
//
// 第三组（lladdr 后面的 MAC）是可选的 —— FAILED/INCOMPLETE 状态下内核不会给出
// MAC，这时 MAC 置空，而不是把状态词当成 MAC。
var neighborRe = regexp.MustCompile(`^([0-9a-fA-F:]+)\s+dev\s+(\S+)(?:\s+lladdr\s+(\S+))?\s+(\S+)`)

// ifaceRe 是接口名的白名单：iproute2 的接口名不会含空格/引号/分号，
// 而这三个字符正是拼命令行时会被注入利用的。长度上限 15 是内核 IFNAMSIZ。
var ifaceRe = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,15}$`)

// neighborStates 是 ip neigh 可能给出的状态集合。用它做白名单，而不是「取最后
// 一个词当状态」：接口名里带空格的行（`... dev bad iface lladdr ...`）会被正则切成
// iface=bad、state=iface，白名单一卡就丢掉，不会把伪造行塞进邻居表。
var neighborStates = map[string]bool{
	"REACHABLE":  true,
	"STALE":      true,
	"DELAY":      true,
	"PROBE":      true,
	"FAILED":     true,
	"INCOMPLETE": true,
	"NOARP":      true,
	"PERMANENT":  true,
	"NONE":       true,
}

// ValidIface 判断接口名是否落在白名单内（只允许 [A-Za-z0-9_.:@-]，≤15 字节）。
// 供上层在做 iface 过滤参数校验时复用。
func ValidIface(iface string) bool {
	return ifaceRe.MatchString(iface)
}

// ParseIPv6Neighbors 解析 `ip -6 neighbor show` 的输出。
//
// 非法行（地址不是 IPv6、接口名不合白名单、被截断）一律跳过：这个输出是给
// 页面做「谁在这个网段上」的可观测视图的，混进 IPv4 邻居或畸形字符串只会
// 让排查走偏。
func ParseIPv6Neighbors(text string) []Neighbor {
	out := make([]Neighbor, 0, 16)
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := neighborRe.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		ip := net.ParseIP(m[1])
		if ip == nil || ip.To4() != nil {
			continue
		}
		if !ValidIface(m[2]) {
			// 接口名里带空格/特殊字符的行不可能是真实内核输出，丢掉。
			continue
		}
		state := m[4]
		if !neighborStates[state] {
			continue
		}
		out = append(out, Neighbor{
			Address: m[1],
			Iface:   m[2],
			MAC:     m[3], // 无 lladdr 时为空
			State:   state,
		})
	}
	return out
}
