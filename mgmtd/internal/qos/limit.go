package qos

import (
	"fmt"
	"strings"
)

type RateLimit struct {
	Interface string `json:"interface"` // "eth0", "lan", etc.
	RateMbps  int    `json:"rate_mbps"` // rate in Mbps
	BurstKB   int    `json:"burst_kb"`  // burst size in KB
	Direction string `json:"direction"` // "egress" or "ingress"
	// Priority 已废弃：从未被 tbf/police 命令消费，保留仅为兼容 server.go
	// 的现有结构体字面量；后续应连同 server.go 的读写一起删除。
	Priority int `json:"priority,omitempty"`
}

// RenderTcCommands generates `tc` command strings for the given limits.
// Each limit produces either an egress TBF (tbf) rule or an ingress policing
// (police) rule depending on Direction.
func RenderTcCommands(limits []RateLimit) []string {
	cmds := make([]string, 0, len(limits)*2)
	for _, lim := range limits {
		iface := lim.Interface
		if iface == "" {
			iface = "eth0"
		}
		rateStr := fmt.Sprintf("%dmbit", lim.RateMbps)
		// burst 兜底：历史数据里 burst 可能是 0（早期版本没写这个字段），
		// 渲染出 `burst 0kb` 会被 tc 判为 Illegal burst，或把吞吐限到极低。
		// 读路径（GET /qos/limits）不走 Apply 的校验，所以必须在渲染层兜底。
		// 取约 3 个 MTU 且不小于 15KB：小到不浪费缓冲，大到能装下一个突发。
		burstKB := lim.BurstKB
		if burstKB <= 0 {
			burstKB = lim.RateMbps * 3 / 8 // 3ms @ 该速率对应的字节数折算成 KB
			if burstKB < 15 {
				burstKB = 15
			}
		}
		burstStr := fmt.Sprintf("%dkb", burstKB)
		if lim.Direction == "ingress" {
			// ingress qdisc 必须 replace：add 在接口已有 ffff: 时报 File exists，
			// 让整个 Apply 在第一条就失败，多接口场景留下半下发状态。
			// 这与 htb root qdisc 不同（htb 不支持 replace，只能 del+add）。
			cmds = append(cmds,
				fmt.Sprintf("tc qdisc replace dev %s handle ffff: ingress", iface),
				// filter 同样 replace：重复 apply 时 add 会因 handle 已存在而失败。
				fmt.Sprintf("tc filter replace dev %s parent ffff: protocol ip prio 1 u32 match ip src 0.0.0.0/0 police rate %s burst %s drop flowid :1", iface, rateStr, burstStr),
			)
		} else {
			cmds = append(cmds,
				fmt.Sprintf("tc qdisc replace dev %s root tbf rate %s burst %s latency 50ms", iface, rateStr, burstStr),
			)
		}
	}
	return cmds
}

// RenderNftLimit 仅供 API 预览展示，实际限速由 tc 层生效。
func RenderNftLimit(limits []RateLimit) string {
	var b strings.Builder
	b.WriteString("table inet qos_limit {\n")
	// chain 必须声明 hook/policy 才有合法 nft 语法；limit 后必须有匹配动作，
	// 否则规则不完整。mbit/second 是 Mbit/s 单位——写成 mbytes/second 会差 8 倍。
	b.WriteString("  chain output {\n")
	b.WriteString("    type filter hook output priority 0; policy accept;\n")
	for _, lim := range limits {
		if lim.Direction == "" || lim.Direction == "egress" {
			fmt.Fprintf(&b, "    limit rate over %d mbit/second drop\n", lim.RateMbps)
		}
	}
	b.WriteString("  }\n")
	b.WriteString("  chain input {\n")
	b.WriteString("    type filter hook input priority 0; policy accept;\n")
	for _, lim := range limits {
		if lim.Direction == "ingress" {
			fmt.Fprintf(&b, "    limit rate over %d mbit/second drop\n", lim.RateMbps)
		}
	}
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}
