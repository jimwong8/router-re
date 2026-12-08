package server

import (
	"fmt"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
)

// expandPolicyPatterns 在策略路由下发前把 From/To 中的模式表达式
// （`*` 通配、`@iface:`/`@iface-prefix:`/`@device:` 识别引用）展开成当前具体地址。
//
// 落盘形态（normalized）保持模式原文：动态前缀下次变化时，重新保存/看守重下发
// 会按当时真实地址再次展开。本函数只产出下发用的 concrete 列表，绝不改入参。
//
// 语义与防火墙展开一致：某一侧有模式且解析为空 → 整条剔除并记 warning，
// 绝不让该侧退化成「空 = 匹配全部」。
func (s *Server) expandPolicyPatterns(rules []policyroute.Rule) ([]policyroute.Rule, []string) {
	out := make([]policyroute.Rule, 0, len(rules))
	var warnings []string
	for i, r := range rules {
		from, w1, ok1 := s.expandPolicySide(r.From)
		to, w2, ok2 := s.expandPolicySide(r.To)
		for _, w := range append(w1, w2...) {
			warnings = append(warnings, fmt.Sprintf("规则 #%d（priority %d）：%s", i+1, r.Priority, w))
		}
		if !ok1 || !ok2 {
			continue // 某侧模式解析为空：整条不下发（但仍落盘，下次前缀回来自动生效）
		}
		nr := r
		nr.From = from
		nr.To = to
		out = append(out, nr)
	}
	return out, warnings
}

// expandPolicySide 展开一侧（逗号分隔字面量列表）。返回（展开后字段值，警告，是否可下发）。
// 非模式字面量原样保留；模式字面量替换为其解析结果（多个以逗号连接）。
// 任一模式解析为空 → ok=false。
func (s *Server) expandPolicySide(side string) (string, []string, bool) {
	side = strings.TrimSpace(side)
	if side == "" {
		return "", nil, true
	}
	var warnings []string
	var parts []string
	for _, raw := range strings.Split(side, ",") {
		lit := strings.TrimSpace(raw)
		if lit == "" {
			continue
		}
		// @group: 是分组引用（由 NormalizeRules/ExpandGroups 处理），不是模式，不展开。
		if strings.HasPrefix(lit, policyroute.RefPrefix) {
			parts = append(parts, lit)
			continue
		}
		if !IsPatternExpr(lit) {
			parts = append(parts, lit)
			continue
		}
		resolved, w := s.resolveAddrs(lit)
		warnings = append(warnings, w...)
		if len(resolved) == 0 {
			warnings = append(warnings, fmt.Sprintf("表达式 %q 未匹配到当前地址，本条不下发", lit))
			return "", warnings, false
		}
		parts = append(parts, resolved...)
	}
	return strings.Join(parts, ","), warnings, true
}
