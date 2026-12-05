package nat

import (
	"fmt"
	"strings"
)

// NATRule is a single NAT rule.
// Type is either "masquerade" (outbound source NAT) or "portforward"
// (destination NAT / port mapping).
//
// JSON 字段名必须和 store 里的键名以及前端提交的一致（srcport/dstaddr/
// dstport/toport）。这里曾经写成 src_port/dst_addr/…，与前端和
// handleGetNATRules 的键名对不上：POST 进来的端口和地址被静默丢弃，渲染出
// `tcp dport ...`（端口为空）和 `dnat to`（目标为空）这种非法脚本。
type NATRule struct {
	Type      string `json:"type"`
	Interface string `json:"interface"`
	Proto     string `json:"proto"`
	// 这四个字段的 JSON 键必须与前端（SecurityPlus.vue 的 NAT Tab）一致：
	// 前端读写用的都是 snake_case（src_port / dst_addr / dst_port / to_port）。
	// 曾经被改成 srcport 之类，结果 POST 收不到、GET 前端也读不到——同一结构体
	// 的 tag 同时决定入参和出参，改一处就是双向断裂。
	// store 内部的键是另一套（nat.<i>.srcport），与此无关，不要联动改。
	SrcPort string `json:"src_port"`
	DstAddr string `json:"dst_addr"`
	DstPort string `json:"dst_port"`
	ToPort  string `json:"to_port"`
}

// RenderNftables renders the rule list into a complete nftables NAT ruleset.
// - masquerade rules go in the postrouting chain (source NAT / SNAT).
// - portforward rules go in the prerouting chain as dnat to (destination NAT).
// Declares each chain exactly once; the output is idempotent when the old
// table is deleted first.
func RenderNftables(rules []NATRule) string {
	var b strings.Builder
	b.WriteString("table ip nat {\n")

	// Group rules by target chain, preserving first-seen order.
	masq := []NATRule{}
	dnat := []NATRule{}
	for _, r := range rules {
		switch r.Type {
		case "portforward", "dnat":
			dnat = append(dnat, r)
		default: // "masquerade"/"snat" (and anything unrecognized) → SNAT
			masq = append(masq, r)
		}
	}

	// postrouting chain (masquerade / SNAT)
	b.WriteString("  chain postrouting {\n")
	b.WriteString("    type nat hook postrouting priority srcnat; policy accept;\n")
	for _, r := range masq {
		parts := []string{}
		if r.Interface != "" {
			parts = append(parts, fmt.Sprintf("oifname %q", r.Interface))
		}
		if r.Proto != "" && r.SrcPort != "" {
			parts = append(parts, fmt.Sprintf("%s sport %s", r.Proto, r.SrcPort))
		}
		cond := ""
		if len(parts) > 0 {
			cond = strings.Join(parts, " ") + " "
		}
		b.WriteString("    " + cond + "masquerade\n")
	}
	b.WriteString("  }\n")

	// prerouting chain (dnat / port forward)
	b.WriteString("  chain prerouting {\n")
	b.WriteString("    type nat hook prerouting priority dstnat; policy accept;\n")
	for _, r := range dnat {
		parts := []string{}
		if r.Proto != "" {
			parts = append(parts, r.Proto)
		}
		if r.SrcPort != "" {
			parts = append(parts, fmt.Sprintf("dport %s", r.SrcPort))
		}
		cond := ""
		if len(parts) > 0 {
			cond = strings.Join(parts, " ") + " "
		}
		dnatTo := fmt.Sprintf("dnat to %s", r.DstAddr)
		if r.ToPort != "" && r.ToPort != r.SrcPort {
			dnatTo += fmt.Sprintf(":%s", r.ToPort)
		}
		b.WriteString("    " + cond + dnatTo + "\n")
	}
	b.WriteString("  }\n")

	b.WriteString("}\n")
	return b.String()
}
