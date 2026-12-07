package server

// 防火墙规则模式展开：store 里存模式原文（fd00:200:*、@iface-prefix:br-lan 等），
// 下发时经识别层（resolveAddrs）展开成当前具体地址——与 @group 分组展开同一时机。
//
// 例外：`@group:` 引用不走识别层。它语义上是「nft set 引用」而非地址模式，
// 由 ApplyGroups/RenderNftablesGroups 按分组表渲染成 set，展开成具体地址反而会
// 破坏分组复用。故 IsPatternExpr 为真但 netgroup.IsRef 为真的值原样保留。

import (
	"fmt"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// fwPatternCap 单条原始规则展开后的条数上限，超过截断并告警。
const fwPatternCap = 64

// isFWPatternExpr 判断字段值是否需要走识别层展开（模式且不是 @group 引用）。
func isFWPatternExpr(v string) bool {
	return IsPatternExpr(v) && !netgroup.IsRef(v)
}

// expandFirewallPatterns 把规则 src/dst 中的模式表达式展开为具体地址的笛卡尔积。
//
// 语义：
//   - 非模式字段（含 @group: 引用、纯 CIDR、空串）原样保留；
//   - 模式解析为空 → 整条规则剔除，warnings 记录规则序号与表达式；
//   - 展开条数以单条原始规则计超过 64 时截断，warnings 说明；
//   - 展开出的多条规则复制其余字段（Comment 相同）。
func expandFirewallPatterns(rules []firewall.Rule, resolve func(...string) ([]string, []string)) ([]firewall.Rule, []string) {
	expanded := make([]firewall.Rule, 0, len(rules))
	warnings := []string{}

	expandSide := func(idx int, field, v string) ([]string, bool) {
		if !isFWPatternExpr(v) {
			return []string{strings.TrimSpace(v)}, true
		}
		addrs, w := resolve(v)
		for _, msg := range w {
			warnings = append(warnings, fmt.Sprintf("规则 #%d %s 表达式 %q: %s", idx, field, v, msg))
		}
		if len(addrs) == 0 {
			warnings = append(warnings, fmt.Sprintf("规则 #%d %s 表达式 %q 解析为空，整条规则已剔除", idx, field, v))
			return nil, false
		}
		return addrs, true
	}

	for i, r := range rules {
		srcs, ok := expandSide(i, "src", r.Src)
		if !ok {
			continue
		}
		dsts, ok := expandSide(i, "dst", r.Dst)
		if !ok {
			continue
		}
		total := len(srcs) * len(dsts)
		if total > fwPatternCap {
			warnings = append(warnings, fmt.Sprintf("规则 #%d 展开后共 %d 条，超过单条上限 %d，已截断为前 %d 条", i, total, fwPatternCap, fwPatternCap))
		}
		count := 0
		for _, s := range srcs {
			for _, d := range dsts {
				if count >= fwPatternCap {
					break
				}
				nr := r
				nr.Src, nr.Dst = s, d
				expanded = append(expanded, nr)
				count++
			}
			if count >= fwPatternCap {
				break
			}
		}
	}
	return expanded, warnings
}
