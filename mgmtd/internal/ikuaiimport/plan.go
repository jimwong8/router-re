package ikuaiimport

// 把解析出来的 iKuai 表映射成我们的配置结构。
//
// 这里只做**读和转换**，不写任何配置。真正落地由调用方拿着 Plan 去决定，
// 因为迁移是危险操作：一个地址池映射错了，整网段的设备都会拿不到 IP，
// 而人在现场才发现。所以这一层的输出是给人看的 Plan（含每项的来源和警告），
// 不是直接生效的副作用。

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// Plan 是一次导入的完整方案。
type Plan struct {
	// Source 是解析概况（读到了哪些表、各多少行）
	Source Summary `json:"source"`
	// KnownTables 是文件里有表结构的表名。用来区分"这张表不存在"和
	// "这张表存在但没有数据"——后者说明设备确实没配，前者说明备份不完整。
	KnownTables []string `json:"known_tables,omitempty"`
	// DHCPServers 是从 dhcp_server 表提出的 DHCP 配置
	DHCPServers []DHCPPlan `json:"dhcp_servers,omitempty"`
	// StaticLeases 是从 dhcp_static 表提出的静态绑定
	StaticLeases []StaticLeasePlan `json:"static_leases,omitempty"`
	// PortForwards 是从 nat_rule 表提出的端口映射
	PortForwards []PortForwardPlan `json:"port_forwards,omitempty"`
	// Warnings 是所有需要人看一眼的问题（无法解析的地址池、不支持的接口名等）
	Warnings []string `json:"warnings,omitempty"`
	// Skipped 是被跳过的行及原因，用于解释"为什么这个网段没导进来"
	Skipped []SkipNote `json:"skipped,omitempty"`
}

// DHCPPlan 对应一条 dhcp_server 记录。
type DHCPPlan struct {
	SourceID    int      `json:"source_id"`
	Interface   string   `json:"interface"`   // iKuai 的接口名（如 lan1）
	RangeStart  string   `json:"range_start"` // 从 addr_pool 拆出
	RangeEnd    string   `json:"range_end"`   //
	Netmask     string   `json:"netmask"`
	Gateway     string   `json:"gateway"`
	DNS         []string `json:"dns,omitempty"`
	Domain      string   `json:"domain,omitempty"`
	LeaseTime   string   `json:"lease_time"` // 转成 dnsmasq 能吃的形式
	Enabled     bool     `json:"enabled"`
	Comment     string   `json:"comment,omitempty"`
	BlockedHere string   `json:"blocked_here,omitempty"` // 不能直接用的原因
}

// StaticLeasePlan 对应一条 dhcp_static 记录。
type StaticLeasePlan struct {
	SourceID  int    `json:"source_id"`
	Interface string `json:"interface"`
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Hostname  string `json:"hostname,omitempty"`
	Enabled   bool   `json:"enabled"`
	Comment   string `json:"comment,omitempty"`
}

// PortForwardPlan 对应一条 nat_rule 记录。
type PortForwardPlan struct {
	SourceID  int    `json:"source_id"`
	Protocol  string `json:"protocol"`
	External  int    `json:"external_port"`
	Internal  string `json:"internal_ip"`
	InternalP int    `json:"internal_port"`
	Enabled   bool   `json:"enabled"`
	Comment   string `json:"comment"`
}

// SkipNote 说明某一行为什么没进方案。
type SkipNote struct {
	Table  string `json:"table"`
	ID     int    `json:"id"`
	Reason string `json:"reason"`
}

// BuildPlan 把 Dump 转成 Plan。
// 对 nil Dump 返回空 Plan（而非 panic）：调用方可能在解析失败后仍想展示空方案，
// 且空 Plan 的 JSON 序列化是合法的；空 Dump 与空 Plan 语义上等价。
func BuildPlan(d *Dump) *Plan {
	if d == nil {
		return &Plan{}
	}
	p := &Plan{Source: d.Summarize()}
	for name := range d.Columns {
		p.KnownTables = append(p.KnownTables, name)
	}
	sort.Strings(p.KnownTables)

	for _, r := range d.Table("dhcp_server") {
		plan, warn := mapDHCPServer(r)
		for _, w := range warn {
			p.Warnings = append(p.Warnings, w)
		}
		if plan.BlockedHere != "" {
			p.Skipped = append(p.Skipped, SkipNote{
				Table: "dhcp_server", ID: plan.SourceID, Reason: plan.BlockedHere,
			})
			continue
		}
		p.DHCPServers = append(p.DHCPServers, plan)
	}

	for _, r := range d.Table("dhcp_static") {
		plan, blocked, warn := mapDHCPStatic(r)
		for _, w := range warn {
			p.Warnings = append(p.Warnings, w)
		}
		if blocked != "" {
			p.Skipped = append(p.Skipped, SkipNote{
				Table: "dhcp_static", ID: plan.SourceID, Reason: blocked,
			})
			continue
		}
		p.StaticLeases = append(p.StaticLeases, plan)
	}

	for _, r := range d.Table("nat_rule") {
		plan, blocked, warn := mapNatRule(r)
		for _, w := range warn {
			p.Warnings = append(p.Warnings, w)
		}
		if blocked != "" {
			p.Skipped = append(p.Skipped, SkipNote{
				Table: "nat_rule", ID: plan.SourceID, Reason: blocked,
			})
			continue
		}
		p.PortForwards = append(p.PortForwards, plan)
	}

	return p
}

// mapDHCPServer 转换一条 dhcp_server。
func mapDHCPServer(r Row) (DHCPPlan, []string) {
	var warns []string
	plan := DHCPPlan{
		SourceID:  r.GetInt("id"),
		Interface: strings.TrimSpace(r.Get("interface")),
		Netmask:   strings.TrimSpace(r.Get("netmask")),
		Gateway:   strings.TrimSpace(r.Get("gateway")),
		Domain:    strings.TrimSpace(r.Get("domain")),
		Enabled:   r.GetInt("enabled") != 0,
		Comment:   strings.TrimSpace(r.Get("tagname")),
	}

	// 地址池：iKuai 用 "起始-结束" 一个字段，我们拆成两个。
	pool := strings.TrimSpace(r.Get("addr_pool"))
	start, end := splitPool(pool)
	plan.RangeStart, plan.RangeEnd = start, end

	switch {
	case pool == "":
		plan.BlockedHere = "addr_pool 为空"
	case start == "" || end == "":
		plan.BlockedHere = fmt.Sprintf("addr_pool %q 无法解析成 起始-结束（可能是 IPv6 池或多段）", pool)
	}

	// DNS：dns1/dns2 两个字段
	for _, col := range []string{"dns1", "dns2"} {
		if v := strings.TrimSpace(r.Get(col)); v != "" && net.ParseIP(v) != nil {
			plan.DNS = append(plan.DNS, v)
		} else if v != "" {
			warns = append(warns, fmt.Sprintf("dhcp_server id=%d 的 %s=%q 不是合法 IP，已忽略", plan.SourceID, col, v))
		}
	}

	// 租期：iKuai 存秒数，我们转成带单位的字符串（dnsmasq 两种都认，
	// 但显式写单位更容易读懂）。
	lt := r.GetInt("lease_time")
	if lt <= 0 {
		lt = 7200
	}
	plan.LeaseTime = formatLease(lt)

	// 接口名：iKuai 的 lan1/lan2 和我们不一定同名，提示用户核对。
	if plan.Interface != "" && !strings.HasPrefix(plan.Interface, "lan") {
		warns = append(warns, fmt.Sprintf("dhcp_server id=%d 的接口名 %q 不是 lanN 形式，导入后请核对是否对应本机实际网卡", plan.SourceID, plan.Interface))
	}

	return plan, warns
}

// mapDHCPStatic 转换一条 dhcp_static。
func mapDHCPStatic(r Row) (StaticLeasePlan, string, []string) {
	var warns []string
	plan := StaticLeasePlan{
		SourceID:  r.GetInt("id"),
		Interface: strings.TrimSpace(r.Get("interface")),
		MAC:       strings.ToLower(strings.TrimSpace(r.Get("mac"))),
		IP:        strings.TrimSpace(r.Get("ip_addr")),
		Hostname:  strings.TrimSpace(r.Get("cl_name")),
		Enabled:   r.GetInt("enabled") != 0,
		Comment:   strings.TrimSpace(r.Get("comment")),
	}
	if plan.MAC == "" || plan.IP == "" {
		return plan, "mac 或 ip_addr 为空", warns
	}
	if net.ParseIP(plan.IP) == nil {
		return plan, fmt.Sprintf("ip_addr %q 不是合法 IP", plan.IP), warns
	}
	if _, err := net.ParseMAC(plan.MAC); err != nil {
		return plan, fmt.Sprintf("mac %q 不合法: %v", plan.MAC, err), warns
	}
	return plan, "", warns
}

// mapNatRule 转换一条 nat_rule（端口映射）。
func mapNatRule(r Row) (PortForwardPlan, string, []string) {
	var warns []string
	plan := PortForwardPlan{
		SourceID: r.GetInt("id"),
		Protocol: strings.ToLower(strings.TrimSpace(r.Get("protocol"))),
		External: r.GetInt("nat_port"),
		Internal: strings.TrimSpace(r.Get("dst_addr")),
		Comment:  strings.TrimSpace(r.Get("comment")),
		Enabled:  r.GetInt("enabled") != 0,
	}
	// 内网端口：iKuai 的 nat_rule 里 src_port/dst_port 都有，
	// 具体哪个是内网端口取决于规则方向。这里取 src_port 作为内网端口，
	// 拿不到就退化成和外网端口一致。
	if v := r.GetInt("src_port"); v > 0 {
		plan.InternalP = v
	} else {
		plan.InternalP = plan.External
	}

	switch {
	case plan.Protocol == "":
		return plan, "protocol 为空", warns
	case plan.Protocol != "tcp" && plan.Protocol != "udp":
		return plan, fmt.Sprintf("protocol %q 不是 tcp/udp", plan.Protocol), warns
	case plan.External <= 0:
		return plan, "nat_port 无效", warns
	case plan.Internal == "":
		return plan, "dst_addr 为空（无法确定内网目标）", warns
	case net.ParseIP(plan.Internal) == nil:
		return plan, fmt.Sprintf("dst_addr %q 不是合法 IP", plan.Internal), warns
	}
	if plan.InternalP <= 0 {
		warns = append(warns, fmt.Sprintf("nat_rule id=%d 内网端口无法确定，按外网端口 %d 处理", plan.SourceID, plan.External))
		plan.InternalP = plan.External
	}
	return plan, "", warns
}

// splitPool 把 "192.168.1.100-192.168.1.200" 拆成起止。
//
// iKuai 的地址池也可能写成 "192.168.1.100,192.168.1.150-192.168.1.200"
// 这种多段形式，或带排除段。这类复杂写法这里不猜——返回空让上层报
// "无法解析"，由人决定怎么处理。猜错了会让整个网段拿不到 IP。
func splitPool(pool string) (string, string) {
	pool = strings.TrimSpace(pool)
	if pool == "" {
		return "", ""
	}
	// 多段/含逗号：不猜
	if strings.Contains(pool, ",") {
		return "", ""
	}
	parts := strings.SplitN(pool, "-", 2)
	if len(parts) != 2 {
		return "", ""
	}
	start := strings.TrimSpace(parts[0])
	end := strings.TrimSpace(parts[1])
	if net.ParseIP(start) == nil || net.ParseIP(end) == nil {
		return "", ""
	}
	// 起止必须是同一网段的 IPv4
	if !sameSubnet(start, end) {
		return "", ""
	}
	return start, end
}

// sameSubnet 粗判两个 IPv4 是否在同一 /24（iKuai 的池基本都是 /24）。
func sameSubnet(a, b string) bool {
	ia, ib := net.ParseIP(a), net.ParseIP(b)
	if ia == nil || ib == nil || ia.To4() == nil || ib.To4() == nil {
		return false
	}
	return ia.To4()[0] == ib.To4()[0] &&
		ia.To4()[1] == ib.To4()[1] &&
		ia.To4()[2] == ib.To4()[2]
}

// formatLease 把秒数转成便于阅读的形式。
func formatLease(sec int) string {
	switch {
	case sec%(86400) == 0:
		return strconv.Itoa(sec/86400) + "d"
	case sec%(3600) == 0:
		return strconv.Itoa(sec/3600) + "h"
	case sec%(60) == 0:
		return strconv.Itoa(sec/60) + "m"
	default:
		return strconv.Itoa(sec)
	}
}
