package policyroute

// 规则字段语法与归一化：字面地址列表 + `@group:<分组名>` 引用。
//
// 两种写法并存：
//
//   - From/To 里写字面地址（逗号分隔），或直接写 `@group:办公网段`；
//   - FromGroups/ToGroups 里写分组名（旧端口映射页、旧前端的下拉）。
//
// NormalizeRules 把两者收成一条路径：`@group:` 搬进 FromGroups/ToGroups、把
// 字面地址留在 From/To（逗号列表），于是落盘与下发只有一种形态。落盘必须是
// 组名——展开成 CIDR 落盘就丢了分组身份，改组成员文件后再也追不回来。
//
// 三类必须拒绝的情况，拒绝理由各不相同但后果相同（静默失去条件 vs 放大成
// 劫持）：
//   - 引用的分组不存在 → 静默跳过会让这一侧退化成「不限制」；
//   - 引用的分组是空的 → 展开后这一侧没有任何地址，等于匹配所有流量；
//   - 同一侧同时写 `@group:` 与 from_groups → 歧义，无法确定以谁为准。

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

// RefPrefix 是分组引用的前缀写法：字段值 `@group:<分组名>`。
const RefPrefix = "@group:"

// IsResolveRef 判断字段值是否为地址识别引用（@iface: / @iface-prefix: / @device:）。
// 这类引用与分组引用是两套东西：分组引用查分组表，识别引用查当前真实地址
// （接口地址/邻居/租约），在 server 层下发时展开，落盘保留原文。
func IsResolveRef(s string) bool {
	s = strings.TrimSpace(s)
	for _, p := range []string{"@iface-prefix:", "@iface:", "@device:"} {
		if strings.HasPrefix(s, p) && strings.TrimSpace(strings.TrimPrefix(s, p)) != "" {
			return true
		}
	}
	return false
}

// IsPatternLiteral 判断一个字面量是否为模式表达式（* 通配或识别引用）。
// 这类值不在 ValidateRule 按字面 IP/CIDR 校验，合法性由下发时的识别展开兜底。
func IsPatternLiteral(s string) bool {
	return strings.Contains(s, "*") || IsResolveRef(s)
}

// sideField 是规则一侧解析后的结果。
type sideField struct {
	Literals []string // 字面地址（CIDR / 单 IP），已去空格
	Group    string   // 分组名；空表示这一侧不是引用
}

// IsRef 表示这一侧是分组引用。
func (f sideField) IsRef() bool { return f.Group != "" }

// parseSide 解析一侧字段。
func parseSide(s string) (sideField, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return sideField{}, nil
	}
	if strings.HasPrefix(s, "@") {
		if !strings.HasPrefix(s, RefPrefix) {
			// 地址识别引用（@iface: / @iface-prefix: / @device:）不是分组引用：
			// 它是「按当前真实地址识别」的表达式，字面保留在 From/To 里落盘，
			// 由 server 层在下发时展开成具体地址（动态前缀下次续约自动跟随）。
			if IsResolveRef(s) {
				return sideField{Literals: []string{s}}, nil
			}
			return sideField{}, fmt.Errorf("%q 以 @ 开头但不是分组引用：正确写法是 %s<分组名>（或地址识别引用 @iface:<接口> / @iface-prefix:<接口> / @device:<MAC>）", s, RefPrefix)
		}
		name := strings.TrimSpace(strings.TrimPrefix(s, RefPrefix))
		if name == "" {
			return sideField{}, fmt.Errorf("%s 后面缺少分组名", RefPrefix)
		}
		if strings.Contains(name, ",") {
			return sideField{}, fmt.Errorf("分组引用 %q 不能同时写多个分组：一条规则一侧只引用一个分组，多个分组请合并到一个分组里", s)
		}
		return sideField{Group: name}, nil
	}
	var lits []string
	for _, raw := range strings.Split(s, ",") {
		if lit := strings.TrimSpace(raw); lit != "" {
			lits = append(lits, lit)
		}
	}
	return sideField{Literals: lits}, nil
}

// lookupIPGroup 在分组表里按名字找一个 IP 分组。
func lookupIPGroup(groups []netgroup.Group, name string) (netgroup.Group, error) {
	for _, g := range groups {
		if g.Name != name {
			continue
		}
		if g.Kind != netgroup.KindIP {
			return g, fmt.Errorf("分组 %q 是 %s 类型，分流规则只接受 IP 分组", name, g.Kind)
		}
		return g, nil
	}
	return netgroup.Group{}, fmt.Errorf("引用的分组 %q 不存在", name)
}

// normalizeRule 归一化单条规则（校验由 NormalizeRules 先跑 ValidateRule）。
func normalizeRule(r Rule, groups []netgroup.Group) (Rule, []string, error) {
	from, err := parseSide(r.From)
	if err != nil {
		return r, nil, fmt.Errorf("from: %w", err)
	}
	to, err := parseSide(r.To)
	if err != nil {
		return r, nil, fmt.Errorf("to: %w", err)
	}
	// 同一侧同时写 `@group:` 与老字段是歧义来源，拒绝。
	if from.IsRef() && len(r.FromGroups) > 0 {
		return r, nil, fmt.Errorf("from 同时写了 %s%s 和 from_groups，二者只能选一种写法", RefPrefix, from.Group)
	}
	if to.IsRef() && len(r.ToGroups) > 0 {
		return r, nil, fmt.Errorf("to 同时写了 %s%s 和 to_groups，二者只能选一种写法", RefPrefix, to.Group)
	}
	// 一侧引用分组、另一侧是字面地址 → 拒绝：展开后方向语义不可预测。
	if from.IsRef() && !to.IsRef() && len(to.Literals) > 0 {
		return r, nil, fmt.Errorf("from 引用分组 %q，to 却是字面地址 %q：两侧混用会让展开后的方向语义不可预测，请把 to 的地址也放进一个分组，或拆成两条规则", from.Group, r.To)
	}
	if to.IsRef() && !from.IsRef() && len(from.Literals) > 0 {
		return r, nil, fmt.Errorf("to 引用分组 %q，from 却是字面地址 %q：两侧混用会让展开后的方向语义不可预测，请把 from 的地址也放进一个分组，或拆成两条规则", to.Group, r.From)
	}

	out := r
	out.From = strings.Join(from.Literals, ",")
	out.To = strings.Join(to.Literals, ",")
	if from.IsRef() {
		out.FromGroups = []string{from.Group}
	}
	if to.IsRef() {
		out.ToGroups = []string{to.Group}
	}

	var warnings []string
	check := func(side string, names []string) error {
		for _, n := range names {
			n = strings.TrimSpace(n)
			if n == "" {
				return fmt.Errorf("%s_groups 里有空分组名", side)
			}
			g, lerr := lookupIPGroup(groups, n)
			if lerr != nil {
				return fmt.Errorf("%s: %w", side, lerr)
			}
			items := netgroup.NormalizeItems(netgroup.KindIP, g.Items)
			if len(items) == 0 {
				// 空分组展开后这一侧没有任何条件 = 匹配所有流量、劫持默认路由。
				return fmt.Errorf("%s 引用的分组 %q 是空分组：展开后这一侧没有任何地址，等于匹配所有流量、劫持默认路由；请先把地址加进分组", side, n)
			}
			warnings = append(warnings, fmt.Sprintf("%s 引用的分组 %q 已展开为 %d 个网段", side, n, len(items)))
		}
		return nil
	}
	// 归一化已经把 `@group:` 与老字段收进 FromGroups/ToGroups，这里只查这两处，
	// 否则同一条引用会被数和告警两次。
	if err := check("from", out.FromGroups); err != nil {
		return r, nil, err
	}
	if err := check("to", out.ToGroups); err != nil {
		return r, nil, err
	}
	return out, warnings, nil
}

// NormalizeRules 校验并归一化一批规则，返回只含组名的落盘形态与 warning。
//
// 空分组、不存在的分组、类型不对、两侧混用、同一侧两种写法都拒绝（保存即
// 报错，不等下发）。校验与归一化在同一个函数里做，避免调用方漏跑其中一步。
func NormalizeRules(rules []Rule, groups []netgroup.Group) ([]Rule, []string, error) {
	out := make([]Rule, len(rules))
	var warnings []string
	for i, r := range rules {
		if err := ValidateRule(r); err != nil {
			return nil, nil, fmt.Errorf("rules[%d]: %w", i, err)
		}
		nr, w, err := normalizeRule(r, groups)
		if err != nil {
			return nil, nil, fmt.Errorf("rules[%d]: %w", i, err)
		}
		out[i] = nr
		for _, s := range w {
			warnings = append(warnings, fmt.Sprintf("规则 #%d（priority %d）%s", i+1, r.Priority, s))
		}
	}
	return out, warnings, nil
}

// ExpandGroupsWithWarnings 归一化后展开，额外返回 warning。
// ExpandGroups（rule.go）是它的薄包装，保持现有调用点不变。
func ExpandGroupsWithWarnings(rules []Rule, groups []netgroup.Group) ([]portmap.Policy, []string, error) {
	// NormalizeRules 已含分组引用校验与展开条数（warning 里就有「N 个网段」），
	// 所以这里只取它的 warning；展开结果直接交给 ExpandGroups 统一产出，
	// 避免对归一化结果再跑一遍 ValidateRule。
	_, warnings, err := NormalizeRules(rules, groups)
	if err != nil {
		return nil, nil, err
	}
	ps, err := ExpandGroups(rules, groups)
	if err != nil {
		return nil, nil, err
	}
	return ps, warnings, nil
}

// isValidLiteral 是 ValidateRule 用的字面地址校验（单 IP 或 CIDR）。
func isValidLiteral(lit string) bool {
	if net.ParseIP(lit) != nil {
		return true
	}
	_, _, err := net.ParseCIDR(lit)
	return err == nil
}
