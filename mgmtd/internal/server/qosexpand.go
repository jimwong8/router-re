package server

import (
	"net/netip"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

// expandClientLimitPatterns 把 ClientLimit 中 Selector 的值部分若是模式表达式
// （IsPatternExpr：含 '*' 或 '@' 前缀），用 resolve 展开成多条具体地址限速。
//
// - 每条展开结果一个具体地址/CIDR，kind 按结果地址族定为 "ip" / "ip6"。
// - 解析为空时该条被剔除，并追加 warning。
// - 非模式表达式（纯 IP/MAC/CIDR）原样保留。
// - 空 Selector（纯分组规则）原样保留。
//
// resolve 签名与 Server.resolveAddrs 一致：func(...string)([]string, []string)。
// store 里仍存原始 limits（模式保留），本函数只用于 GET 预览与 SET 下发的展开集。
func expandClientLimitPatterns(limits []qos.ClientLimit, resolve func(...string) ([]string, []string)) ([]qos.ClientLimit, []string) {
	out := []qos.ClientLimit{}
	warnings := []string{}
	for _, lim := range limits {
		sel := strings.TrimSpace(lim.Selector)
		if sel == "" {
			out = append(out, lim)
			continue
		}
		kind, val, ok := strings.Cut(sel, ":")
		if !ok {
			out = append(out, lim)
			continue
		}
		kind = strings.TrimSpace(kind)
		val = strings.TrimSpace(val)
		if kind != "ip" && kind != "ip6" && kind != "mac" {
			out = append(out, lim)
			continue
		}
		// 非模式：校验并原样保留。
		if !IsPatternExpr(val) {
			if _, _, err := qos.ParseSelector(sel); err != nil {
				out = append(out, lim)
				continue
			}
			out = append(out, lim)
			continue
		}
		// 模式：展开。
		resolved, w := resolve(val)
		warnings = append(warnings, w...)
		if len(resolved) == 0 {
			warnings = append(warnings, "限速选择器 "+sel+" 解析为空，已剔除")
			continue
		}
		for _, r := range resolved {
			newLim := lim
			newKind := kind
			if kind == "ip" || kind == "ip6" {
				if isIPv6Addr(r) {
					newKind = "ip6"
				} else {
					newKind = "ip"
				}
			}
			newLim.Selector = newKind + ":" + r
			out = append(out, newLim)
		}
	}
	return out, warnings
}

// isIPv6Addr 判断一个地址/CIDR 字符串是否为 IPv6。
func isIPv6Addr(s string) bool {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Is6()
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Addr().Is6()
	}
	return false
}
