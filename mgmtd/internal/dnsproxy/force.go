package dnsproxy

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// NftTableForce 是「强制 DNS 代理」独占的 nftables 表名。
//
// 为什么是独立一张表而不是塞进 internal/nat 的 router_nat：
//
//   - router_nat 是**用户的** NAT 规则（端口映射 / masquerade），它的 Apply
//     是整表 delete+重建，数据源是内部 store 里的 nat.*（用户手工配置）。
//     把 DNS 重定向追加进那张表，用户下一次保存 NAT 时整表重建、校验层
//     （nat.Validate）又不认识这条规则，重定向就被静默抹掉——开关看起来开着
//     实际没生效，且没有任何报错。
//   - 反过来，如果为了保留重定向去改 nat.Validate / countInList，等于让
//     「用户 NAT」的渲染逻辑背上一个它不拥有的规则，回读计数也会对不上。
//   - 独立表在同一个 netfilter 钩子上共存：nft 允许多张表挂在同一个
//     prerouting/dstnat 钩子上，按 priority 排序、同优先级按表名串接执行。
//     `ip` family 的 NAT 内建链只允许建在 router_nat 里，这里用 `inet`
//     family 的普通链（is 关键字）做**只读判断 + redirect**，不触碰任何
//     已有表，delete 也只删自己的表。
//
// 生命周期与 router_nat 完全解耦：开 = 建表，关 = delete table（表不存在
// 视为成功），还原后内核里不留任何残留规则 / 链 / 表。
const NftTableForce = "router_dnsforce"

// NftForcePrio 是本表在 prerouting/dstnat 钩子上的优先级。
//
// 必须低于路由决策之后的 dstnat（-100），且在用户端口映射之后执行：
// 用 -95 时，本地已映射到内网的 53 服务（比如内网自建 DNS）先被 DNAT，
// 剩下的”发往公网 53 的流量才被我们重定向到本机，不会截胡用户明确配置
// 的端口映射。同优先级的表之间按名字排序，不依赖它。
const NftForcePrio = -95

// LocalDNSPorts 是被强制代理接管的目的端口：53（普通 DNS）与 853（DNS
// over TLS）。DoH(443) 不在此列——443 上无法与普通网站区分，硬重定向会
// 把一切 HTTPS 打坏，iKuai 的强制 DNS 代理同样只处理 53。
var LocalDNSPorts = []int{53, 853}

// ValidateLocalIP 校验重定向目标（本机地址）必须是本机一个可路由的单播地址。
// 空串 / 非法 IP / 未指定 / 组播在这里拒绝，避免渲染出 `redirect to :53`
// 这种能被 nft 接受但什么都不转的规则。
func ValidateLocalIP(ip string) error {
	ip = strings.TrimSpace(ip)
	p := net.ParseIP(ip)
	if p == nil {
		return fmt.Errorf("强制 DNS 代理的本机地址 %q 不是合法 IP", ip)
	}
	if p.IsUnspecified() {
		return fmt.Errorf("强制 DNS 代理的本机地址 %q 是未指定地址（0.0.0.0/::），无法作为 DNAT 目标", ip)
	}
	if p.IsMulticast() {
		return fmt.Errorf("强制 DNS 代理的本机地址 %q 是组播地址", ip)
	}
	return nil
}

// RenderForcedProxyNft 渲染强制 DNS 代理的整张 nft 表（inet family）。
//
// 规则语义（inet family 里 tcp/udp 同时涵盖 IPv4 与 IPv6）：
//
//   - 链挂在 prerouting/dstnat，只做 DNAT 前判断，不做过滤——policy accept。
//   - fib daddr type != local：只接管「发往非本机地址」的查询。客户端
//     显式指向路由器自身 LAN IP 的解析（这是正常用法）必须放行，否则会被
//     DNAT 到本机再转给本机同一端口，形成回环。
//   - 目标端口 53/853：只接管 DNS，不碰其它端口。
//   - redirect to :53：在 prerouting 阶段把目的地址改写为本机的**入接口
//     地址**（相当于 DNAT 到「本机接收该包的地址」），不需要事先知道本机
//     有哪个 IP、也不会把跨网段的包改写到一个客户端不可达的地址上。
//     这就是 nft 对「重定向到本机」的惯用写法。
//
// 输出不需要调用方做任何拼接：localIP 只用于校验，不进入规则文本，所以
// 不存在注入面。返回空串表示未启用（调用方应走 Cleanup）。
func RenderForcedProxyNft(enabled bool, localIP string) (string, error) {
	if !enabled {
		return "", nil
	}
	if err := ValidateLocalIP(localIP); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("table inet " + NftTableForce + " {\n")
	b.WriteString("  chain prerouting {\n")
	fmt.Fprintf(&b, "    type nat hook prerouting priority %d; policy accept;\n", NftForcePrio)
	b.WriteString("    fib daddr type != local udp dport { 53, 853 } redirect to :53\n")
	b.WriteString("    fib daddr type != local tcp dport { 53, 853 } redirect to :53\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String(), nil
}

// 回读校验用的指纹：redirect 行数。开启时必须是 2（udp+tcp 各一），
// 关闭/未加载时必须是 0。
const wantRedirectRules = 2

// ApplyForcedProxy 开启/关闭强制 DNS 代理，并回读确认。
//
// 开启：delete table + create table 放进同一份 `nft -f -` 脚本（单事务），
// 失败时内核保持原样；成功后 `nft list table` 回读，redirect 行数不符即
// 报失败（并发修改、外部 flush 都会造成这种「看起来成功」）。
// 关闭：`nft delete table inet router_dnsforce`；表不存在本身就等于「已关」，
// 此时把输出当作空指纹通过，而不是把「幂等关闭」报成错误。
//
// 返回 (applied, 说明)。applied=false 表示内核不是期望状态，详见说明。
func ApplyForcedProxy(r execx.Runner, enabled bool, localIP string) (bool, string) {
	if r == nil {
		r = execx.DefaultRunner{}
	}
	if !enabled {
		out, err := r.Run("nft", "delete", "table", "inet", NftTableForce)
		_ = out
		if err != nil && !isNoSuchTable(err) {
			return false, "删除 " + NftTableForce + " 失败: " + err.Error()
		}
		// 回读：表必须真的不在了。delete 成功 / 本来就不存在都走这里统一确认。
		if _, lerr := r.Run("nft", "list", "table", "inet", NftTableForce); lerr == nil {
			return false, "nft delete 返回成功，但 " + NftTableForce + " 仍然存在（可能被并发重建）"
		}
		return true, "强制 DNS 代理已关闭，相关 nft 规则已移除"
	}

	body, err := RenderForcedProxyNft(true, localIP)
	if err != nil {
		return false, err.Error()
	}
	script := "table inet " + NftTableForce + "\ndelete table inet " + NftTableForce + "\n" + body
	if _, err := r.RunWithInput(script, "nft", "-f", "-"); err != nil {
		return false, "nft -f - 下发失败（内核未改动）: " + err.Error()
	}
	out, err := r.Run("nft", "list", "table", "inet", NftTableForce)
	if err != nil {
		return false, "下发命令已执行，但回读 " + NftTableForce + " 失败: " + err.Error()
	}
	if got := countRedirect(out); got != wantRedirectRules {
		return false, fmt.Sprintf("回读不匹配: 期望 %d 条 redirect 规则，内核实际 %d 条", wantRedirectRules, got)
	}
	return true, "强制 DNS 代理已开启：发往其它地址的 53/853 查询被重定向到本机 DNS"
}

// countRedirect 统计 `nft list table` 输出里的 redirect 规则行。
func countRedirect(out string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "redirect to ") {
			n++
		}
	}
	return n
}

// isNoSuchTable 判断 nft delete 的错误是否只是「表不存在」。execx 的错误
// 文本里带 stderr，nft 的原文是 `No such file or directory` /
// `Could not process rule`；两种都当作已关闭幂等处理。
func isNoSuchTable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "No such file or directory") ||
		strings.Contains(msg, "no such table") ||
		strings.Contains(msg, "does not exist")
}

// DNSServerIPs 从主机网卡地址里挑出可用作 DNAT 目标的本机 IPv4 单播地址，
// 优先 RFC1918 私网地址（LAN 侧），排除回环、链路本地、组播。
//
// 路由器的 DNS 服务主要面向 LAN 客户端，WAN 公网地址作为目标虽然技术上
// 也可达，但跨接口回到 WAN 地址在部分实现上会被 rp_filter/firewall 丢弃，
// 所以优先私网。找不到私网地址时退回第一个合法单播地址。
func DNSServerIPs(ifaceIPs []string) (string, error) {
	var firstUnicast string
	for _, raw := range ifaceIPs {
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip == nil || ip.To4() == nil {
			continue
		}
		if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
			continue
		}
		v4 := ip.To4()
		if isRFC1918(v4) {
			return v4.String(), nil
		}
		if firstUnicast == "" {
			firstUnicast = v4.String()
		}
	}
	if firstUnicast != "" {
		return firstUnicast, nil
	}
	return "", fmt.Errorf("找不到可作为强制 DNS 代理目标的本机 IPv4 单播地址")
}

func isRFC1918(ip net.IP) bool {
	return ip[0] == 10 ||
		(ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) ||
		(ip[0] == 192 && ip[1] == 168)
}
