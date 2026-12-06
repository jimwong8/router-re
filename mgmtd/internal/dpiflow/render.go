package dpiflow

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
)

// RenderNftMarkRules 把"应用→端口列表"渲染成 nftables 规则：对匹配端口的包打上
// 不同 fwmark，供 tc/策略路由按 mark 分流限速。
//
// mark 必须落进 dpi 的位域（MarkBase | 编号），因为 HTB 那边的 fw 过滤器是
// `handle <mark>/<dpi.MarkMask>`，内核做 `skb->mark & mask == id`：
//   - 曾经这里写死 mark=0x20，所有应用打同一个值 → 应用之间的限速串在一起；
//   - 而且 0x20 不含 MarkBase，`0x20 & 0x200FF != 0x20`，任何 fw 过滤器
//     都命中不了 —— 界面"配了应用限速"，实际一条都不生效。
//
// 编号区间划分（同一条 egress 根 qdisc，靠区间区分靠位）：
//
//	per-client 限速  1-127   见 qos.ClientMarkMax
//	应用端口规则    128-199  ← 本函数
//	应用限速(MarkRule) 200-255 见 dpi.markAppLo
//
// 约束（本模块硬性要求）：
//   - 绝不写 `flush ruleset`（会清空整个防火墙规则集，绝不允许）
//   - 绝不写 `policy drop`（只打 mark，不丢包）
//   - chain 声明必须多行（单行闭合会让后续规则落到 table 顶层导致 nft 语法错误）
func RenderNftMarkRules(appPorts map[string][]int) string {
	if appPorts == nil {
		appPorts = map[string][]int{}
	}
	// 稳定输出顺序：应用名排序，端口排序。
	apps := make([]string, 0, len(appPorts))
	for a := range appPorts {
		apps = append(apps, a)
	}
	sort.Strings(apps)

	var b strings.Builder
	b.WriteString("table inet router_dpi {\n")
	// chain 必须多行声明：闭括号留在下一行，规则才属于 chain 内部。
	b.WriteString("    chain classify {\n")
	b.WriteString("        type filter hook forward priority mangle; policy accept;\n")

	// 应用端口规则的编号起点。128 起，最多到 199（跨进 MarkRule 的 200 之前必须停）。
	const appPortMarkLo = 128
	appIdx := 0
	first := true
	for _, app := range apps {
		ports := appPorts[app]
		if len(ports) == 0 {
			continue
		}
		sort.Ints(ports)
		if !first {
			b.WriteString("\n")
		}
		first = false
		// 端口集合渲染为 tcp dport { a, b, c } 形式。
		parts := make([]string, 0, len(ports))
		for _, p := range ports {
			parts = append(parts, strconv.Itoa(p))
		}
		// 编号耗尽就停：宁可少渲染一条，也不要溢出到 MarkRule 的区间，
		// 否则两个应用的流量会被算进同一个 HTB 类。
		if appPortMarkLo+appIdx > 199 {
			break
		}
		mark := dpi.MarkBase | (appPortMarkLo + appIdx)
		b.WriteString(fmt.Sprintf("        tcp dport { %s } meta mark set %d\n",
			strings.Join(parts, ", "), mark))
		// 同样匹配 udp（多数 P2P/流媒体走 udp）
		b.WriteString(fmt.Sprintf("        udp dport { %s } meta mark set %d\n",
			strings.Join(parts, ", "), mark))
		appIdx++
	}
	b.WriteString("    }\n")
	b.WriteString("}\n")
	return b.String()
}

// RenderNfqueueRule 生成一条 NFQUEUE 规则，把匹配的包交给用户态队列 num。
//
// ⚠ bypass 是必须的：若用户态 DPI 进程挂掉/退出，内核的 queue 队列会积压，
// 所有命中流量会被卡死。`bypass` 让内核在队列无消费者时直接把包放行，
// 保证"DPI 挂了不至于断网"。这个特性是接入 NFQUEUE 数据面的前提。
func RenderNfqueueRule(chain string, queueNum int) string {
	if chain == "" {
		chain = "classify"
	}
	return fmt.Sprintf("table inet router_nfq {\n"+
		"    chain %s {\n"+
		"        type filter hook forward priority filter; policy accept;\n"+
		"        queue num %d bypass\n"+
		"    }\n"+
		"}\n", chain, queueNum)
}
