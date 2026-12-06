package netgroup

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// RefPrefix 是规则字段里「引用一个分组」的语法前缀：`@group:<分组名>`。
//
// 为什么用前缀而不是「看起来不像 IP 就当组名」：裸字段里混着单 IP、CIDR、
// 空值，任何「猜」的判据都会在某个输入上判错——比如给已经配置好的
// `10.0.0.1` 加一条更长的合法 IP，或者某个分组名恰好能被 ParseCIDR 吃掉。
// 前缀让判据只有一个字符，旧配置（纯 CIDR / 单 IP / 空）永远不可能是组引用，
// 不需要任何迁移，也不会被误判。
const RefPrefix = "@group:"

// 写错前缀时的明确错误。默认分支直接说「如果是想引用分组，语法是 @group:<名字>」，
// 而不是含糊地报「不是合法 CIDR」——后者会让管理员以为地址写错了。
var (
	ErrRefEmptyName  = fmt.Errorf("分组引用 %q 里没有分组名（正确写法：%s办公网段）", RefPrefix, RefPrefix)
	errRefBadAddress = fmt.Errorf("不是合法的 IP 或 CIDR")
)

// IsRef 判断规则字段值是不是分组引用（`@group:...`）。
//
// 只有前缀匹配才算引用。以 @ 开头但不是这个前缀的值（如 `@iface`）既不
// 是地址也不是本文法下的引用，由 ParseField 报错，而不是被当成地址放过去。
func IsRef(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), RefPrefix)
}

// ParseRef 从 `@group:<名字>` 里取分组名。不是引用或名字为空都返回错误。
func ParseRef(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, RefPrefix) {
		return "", fmt.Errorf("%q 不是分组引用（应以 %s 开头）", s, RefPrefix)
	}
	name := strings.TrimSpace(strings.TrimPrefix(s, RefPrefix))
	if name == "" {
		return "", ErrRefEmptyName
	}
	if n := len([]rune(name)); n > MaxNameLen {
		return "", fmt.Errorf("分组引用里的分组名 %q 长度 %d 超过上限 %d", name, n, MaxNameLen)
	}
	return name, nil
}

// Field 是一个规则字段（源地址 / 目的地址）解析后的形态：
// 或者是字面地址列表，或者是一个分组引用，两者只能二选一。
type Field struct {
	// Group 非空表示这是 `@group:<name>` 引用。
	Group string
	// Literals 是逗号分隔的字面地址（单 IP 或 CIDR），已 TrimSpace、去空项。
	Literals []string
}

// IsRef 报告该字段是否引用了分组。
func (f Field) IsRef() bool { return f.Group != "" }

// ParseField 解析一个规则字段值：空串 / 逗号分隔的地址列表 / `@group:<名字>`
// 三种形态互斥。任何其它写法（含 `@` 开头但不是正确前缀、组引用里带逗号）
// 都返回错误，而不是当成地址放过去。
//
// 组名里允许逗号吗？不允许——逗号是地址列表分隔符，`@group:a,b` 到底是
// 「一个叫 a,b 的分组」还是「分组 a + 地址 b」是有歧义的。显式拒绝歧义，
// 让管理员把分组名里的逗号去掉（分组名本身也可以由前端约束）。
func ParseField(s string) (Field, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Field{}, nil
	}
	if strings.HasPrefix(s, "@") {
		if !strings.HasPrefix(s, RefPrefix) {
			return Field{}, fmt.Errorf("%q 以 @ 开头但不是分组引用：正确写法是 %s<分组名>", s, RefPrefix)
		}
		name, err := ParseRef(s)
		if err != nil {
			return Field{}, err
		}
		if strings.Contains(name, ",") {
			return Field{}, fmt.Errorf("分组引用 %q 里含逗号：分组名不能带逗号（逗号是地址列表分隔符）", s)
		}
		return Field{Group: name}, nil
	}
	var lits []string
	seen := make(map[string]bool)
	for _, raw := range strings.Split(s, ",") {
		it := strings.TrimSpace(raw)
		if it == "" {
			continue
		}
		if strings.HasPrefix(it, "@") {
			// `10.0.0.1,@group:办公` 这种混合写法：语义上可以定义成「取并集」，
			// 但字段形态会变成「一组地址 + 一个分组」，与「分组引用是字段的
			// 整体取值」不一致。统一拒绝，要求分成两条规则或在分组里加条目。
			return Field{}, fmt.Errorf("%q: 分组引用只能单独作为整个字段的值，不能与字面地址混写（请把地址加进分组）", s)
		}
		if err := isLiteralAddr(it); err != nil {
			return Field{}, fmt.Errorf("%q: %w", it, err)
		}
		if seen[it] {
			continue
		}
		seen[it] = true
		lits = append(lits, it)
	}
	if len(lits) == 0 {
		return Field{}, fmt.Errorf("%q 里没有地址", s)
	}
	return Field{Literals: lits}, nil
}

// ExpandField 把一个字段展开成字面地址列表：引用分组时取分组成员（已按 Kind
// 归一化），字面地址列表原样返回。
//
// 不在这里做「分组存在 / 类型对不对」的判断——那是 ResolveRefs 的事；本函数
// 只在渲染路径上被调用，此时调用方已经用 CheckField 校验过。
func ExpandField(f Field, groups []Group) ([]string, error) {
	if !f.IsRef() {
		return append([]string{}, f.Literals...), nil
	}
	res := ResolveRefs(groups, []string{f.Group}, KindSet{IP: true, MAC: true, Terminal: true})
	if len(res) != 1 {
		return nil, fmt.Errorf("分组引用 %q 解析失败", f.Group)
	}
	if err := res[0].Err(); err != nil {
		return nil, err
	}
	return append([]string{}, res[0].Members...), nil
}

// isLiteralAddr 判断字面地址是否合法（单 IP 或 CIDR）。
func isLiteralAddr(s string) error {
	if net.ParseIP(s) != nil {
		return nil
	}
	if _, _, err := net.ParseCIDR(s); err != nil {
		return errRefBadAddress
	}
	return nil
}

// LiteralPredicate 描述调用方接受哪种字面地址：Family 取 "ipv4"/"ipv6"/"any"，
// Interval 表示是否接受 CIDR（部分下游按整条前缀匹配，而不是按单地址）。
type LiteralPredicate struct {
	Family   string
	Interval bool
}

// CheckLiteral 判断一个字面地址是否满足调用方的接受条件。
func (p LiteralPredicate) CheckLiteral(s string) error {
	if err := isLiteralAddr(s); err != nil {
		return fmt.Errorf("%q %w", s, err)
	}
	if pfx, err := netip.ParsePrefix(s); err == nil {
		if !p.Interval {
			return fmt.Errorf("%q 是网段：此处只接受单个地址", s)
		}
		return p.checkFamily(pfx.Addr(), s)
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return fmt.Errorf("%q %w", s, errRefBadAddress)
	}
	return p.checkFamily(addr, s)
}

func (p LiteralPredicate) checkFamily(a netip.Addr, s string) error {
	switch p.Family {
	case "", "any":
		return nil
	case "ipv4":
		if !a.Is4() {
			return fmt.Errorf("%q 是 IPv6 地址，此字段只支持 IPv4", s)
		}
	case "ipv6":
		if a.Is4() {
			return fmt.Errorf("%q 是 IPv4 地址，此字段只支持 IPv6", s)
		}
	}
	return nil
}

// FieldUsage 是「一个字段引用分组后能不能用」的摘要，供接口返回 warning。
type FieldUsage struct {
	// Side 是字段名（如 from/to/src/dst），供 warning 文案定位。
	Side string
	// Status 取 RefResolution 的 Status 常量（"ok"/"missing"/"wrong_kind"）。
	Status string
	// Kind 是分组类型（missing 时为空）。
	Kind string
	// Members 是分组条目（Status ok 时可用），用于「展开成了几条」。
	Members []string
	// Literals 是字段里手填的字面地址。
	Literals []string
}

// CheckField 校验一个字段在当前分组表 / 接受条件 / 规则「至少一个条件」约束下
// 能不能用，并在所有条件都满足时返回展开后的字面地址列表。
//
// 三条规则与 CheckRefs 保持一致（保存与下发用同一套判据）：
//  1. 引用的分组必须存在且是允许的类型；
//  2. 分组不能是空的——空组展开后字段没有条件。ACL/防火墙里会从「只拦这 20 个
//     网段」放大成「拦所有人」，限速/分流里变成「谁也匹配不到」。两种都是
//     静默失效，必须在入口拒绝；
//  3. 分组展开出的每一个条目都必须满足调用方的字面地址条件（地址族、是否允许
//     CIDR），否则整条规则拒绝——而不是丢掉那几条，让规则悄悄变宽或变窄。
//
// requireOneSide 用于「from/to 互斥极性」：同一规则里 from 与 to 不能一个引用
// 分组、另一个是字面地址。下游把两侧组合成笛卡尔积，`from @组 to 10.0.0.0/8`
// 的方向语义极易被误读（看着像「组内访问该网段」，展开后是两侧地址的全组合）。
// 传 nil 表示不做这项检查。
func CheckField(f Field, groups []Group, kinds KindSet, pred LiteralPredicate, side string, requireOneSide *bool) ([]string, *FieldUsage, error) {
	for _, lit := range f.Literals {
		if err := pred.CheckLiteral(lit); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", side, err)
		}
	}
	if !f.IsRef() {
		if requireOneSide != nil {
			*requireOneSide = true
		}
		return append([]string{}, f.Literals...), nil, nil
	}
	res := ResolveRefs(groups, []string{f.Group}, kinds)
	if len(res) != 1 {
		return nil, nil, fmt.Errorf("%s: 分组引用 %q 解析失败", side, f.Group)
	}
	rr := res[0]
	if err := rr.Err(); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", side, err)
	}
	usage := &FieldUsage{Side: side, Status: rr.Status, Kind: rr.Kind, Members: rr.Members}
	if rr.MemberCount == 0 {
		return nil, usage, fmt.Errorf("%s: 分组 %q 是空的：展开后该字段没有任何条件，规则会静默匹配不到任何流量（或失去筛选条件），请先给分组添加成员", side, rr.Name)
	}
	for _, m := range rr.Members {
		if err := pred.CheckLiteral(m); err != nil {
			return nil, usage, fmt.Errorf("%s: 分组 %q 的成员 %w（整条规则拒绝，而不是丢掉这个成员让规则变宽）", side, rr.Name, err)
		}
	}
	if requireOneSide != nil {
		*requireOneSide = false
	}
	return append([]string{}, rr.Members...), usage, nil
}

// GlobalRefIssues 扫描「整个分组表」层面的引用健康问题，供分组接口返回 warning：
//   - 空分组被某条规则引用 → 规则正在静默失效 / 静默放大；
//   - 引用的分组已不存在 → 组被绕过接口直接删掉了。
//
// 只保证「被引用方」这一侧报警；具体哪条规则由调用方的 FieldUsage 提供。
func GlobalRefIssues(refs map[string][]string, groups []Group) []string {
	byName := make(map[string]Group, len(groups))
	for _, g := range groups {
		byName[g.Name] = g
	}
	var out []string
	for _, name := range sortedRefNames(refs) {
		g, ok := byName[name]
		owner := strings.Join(refs[name], "、")
		if !ok {
			out = append(out, fmt.Sprintf("分组 %q 不存在，但被 %s 引用", name, owner))
			continue
		}
		if len(NormalizeItems(g.Kind, g.Items)) == 0 {
			out = append(out, fmt.Sprintf("分组 %q 是空的（被 %s 引用）：引用它的规则匹配不到任何流量", name, owner))
		}
	}
	return out
}

// sortedRefNames 返回稳定的名字顺序（名字量级是几十，插入排序足够）。
func sortedRefNames(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
