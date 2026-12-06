package firewall

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// 规则里「引用对象组」的接线。
//
// 语法：Src / Dst 字段可以直接写 `@group:<组名>`（见 netgroup.RefPrefix），
// 与裸 CIDR / 单 IP 用前缀区分，旧配置一个字节都不用改。
//
// 展开方式：`ip saddr @<setname>` / `ip daddr @<setname>`，setname 由
// netgroup.GroupID 派生。与 internal/acl 的 ACL 规则同款——两者都是 nft 渲染，
// 集合定义在本规则集所在的表里；没有理由让同一个分组在两张表里呈现成两种形态。
//
// 为什么不把组摊成 N 条规则：本表按规则顺序匹配（accept/drop 谁先命中），
// 一条规则展开成 20 条会让顺序在界面上不可见；而 ip saddr 一列写多个值是
// AND 语义（结果永远是空集），也做不到「任一命中」。
//
// 为什么不用 `{ a, b }` 逗号列表：语法上是合法的，但一份引用「256 个网段的组」
// 的规则会变成一行几十 KB 的渲染文本，nft 报错位置无法对应回规则。命名集合让
// 「一条规则 = 一个策略意图」，改组成员只改集合内容。

// FieldPredicate 是防火墙地址字段接受的字面地址形态：IPv4，接受 CIDR。
//
// 为什么只收 IPv4：renderMatch 把地址写成 `ip saddr`（IPv4 专用），IPv6 会
// 被 nft 当成 ipv6 地址报错。这里与渲染层对齐，而不是让渲染层静默丢掉一半。
var FieldPredicate = netgroup.LiteralPredicate{Family: "ipv4", Interval: true}

// SrcKinds / DstKinds 是两侧允许的分组类型。
//
// 只接受 IP 分组：目的侧尤其不能用 MAC 分组（MAC 是链路层地址，展开到
// `ip daddr` 毫无意义）；源侧虽然有 `ether saddr`，但那条路径由 SrcMAC 字段
// 承担，组引用只落 IP 语义，避免同一个字段有两种解释。
var (
	SrcKinds = netgroup.IPOnly
	DstKinds = netgroup.IPOnly
)

// resolvedSets 是渲染期收集到的、需要在本表内定义的命名集合。
type resolvedSets struct {
	// byName 是集合名 → 成员（有序，供渲染）。
	byName map[string][]string
	// order 保持首次出现顺序，渲染输出稳定（同样的规则集得到同样的文本）。
	order []string
}

func newResolvedSets() *resolvedSets {
	return &resolvedSets{byName: make(map[string][]string)}
}

func (r *resolvedSets) add(name string, members []string) {
	if _, ok := r.byName[name]; ok {
		return
	}
	r.byName[name] = members
	r.order = append(r.order, name)
}

// ruleSets 是一条规则对两个字段解析后的集合名（空串表示该字段不引用分组）。
type ruleSets struct {
	src string
	dst string
}

// resolveGroupFields 把规则集里的 `@group:` 引用解析成集合名与成员。
//
// 校验顺序与 internal/acl 的 ApplyGroups 一致：先结构（ParseField，不需要
// 分组表），再分组存在 / 类型 / 非空（CheckField），最后才进渲染。
//
// 空分组在这里直接报错：`ip saddr @空集` 会让这条规则永远不命中。accept 规则
// 失效是「该放行的被后面的规则拦掉」，drop 规则失效是「该拦的全放过去」，
// 两种都是看起来在、实际不生效——必须在下发前拦下。
func resolveGroupFields(rs []Rule, groups []netgroup.Group) ([]ruleSets, *resolvedSets, error) {
	out := make([]ruleSets, len(rs))
	sets := newResolvedSets()
	for i, r := range rs {
		if !netgroup.IsRef(r.Src) && !netgroup.IsRef(r.Dst) {
			// 两侧都是字面地址：完全走旧路径（checkAddr 在 renderMatch 里），
			// 报错文案、IPv6 放行等行为一个字节都不变。
			continue
		}
		// 只有含 `@group:` 的规则才走新解析：ParseField 会把逗号列表拆开，
		// 但旧路径的字段可能含其它历史写法，不该被新语法连带收紧。
		if netgroup.IsRef(r.Src) {
			src, err := netgroup.ParseField(r.Src)
			if err != nil {
				return nil, nil, fmt.Errorf("rule %d: src: %w", i, err)
			}
			if err := checkFieldErr(i, "src", src, groups, SrcKinds); err != nil {
				return nil, nil, err
			}
			name, members := setOf(groups, src.Group)
			sets.add(name, members)
			out[i].src = name
		}
		if netgroup.IsRef(r.Dst) {
			dst, err := netgroup.ParseField(r.Dst)
			if err != nil {
				return nil, nil, fmt.Errorf("rule %d: dst: %w", i, err)
			}
			if err := checkFieldErr(i, "dst", dst, groups, DstKinds); err != nil {
				return nil, nil, err
			}
			name, members := setOf(groups, dst.Group)
			sets.add(name, members)
			out[i].dst = name
		}
	}
	return out, sets, nil
}

func checkFieldErr(i int, side string, f netgroup.Field, groups []netgroup.Group, kinds netgroup.KindSet) error {
	_, _, err := netgroup.CheckField(f, groups, kinds, FieldPredicate, side, nil)
	if err != nil {
		return fmt.Errorf("rule %d: %w", i, err)
	}
	return nil
}

// setOf 给出分组名对应的 nft 集合名与归一化成员（调用方已用 CheckField 确认
// 分组存在且非空）。
//
// 集合名必须由分组类型 + 名字派生（GroupID），不能只用名字：同名 IP 组与 MAC
// 组的集合名一旦相同，后者会覆盖前者，规则静默匹配到错误地址族。
func setOf(groups []netgroup.Group, name string) (string, []string) {
	for _, g := range groups {
		if g.Name == name || (g.ID != "" && g.ID == name) {
			return netgroup.GroupID(g.Kind, g.Name), netgroup.NormalizeItems(g.Kind, g.Items)
		}
	}
	return netgroup.SetName(name), nil
}

// render 把命名集合渲染成 nft 语句（一行一条）。
//
// 集合定义放在表内、chain 之前：nft 要求使用前定义，且删表重建（Apply 先
// delete table）时集合随之消失，不会有悬空集合。
//
// 条目在这里再过一遍 normalizeACLAddr 与 IPv4 判定：分组是独立对象，可能被
// 别处改过（例如手工导入含 IPv6 的组）。混入 IPv6 会让 `ip saddr @set` 静默
// 不匹配，所以整条报错而不是丢掉那个成员。
func (r *resolvedSets) render() ([]string, error) {
	out := make([]string, 0, len(r.order))
	for _, name := range r.order {
		// GroupID 产出恒为标识符形态；这里再拦一次，因为集合名会直接拼进
		// nft 脚本文本，任何空白/大括号都等于注入语句。
		if !chainRe.MatchString(name) {
			return nil, fmt.Errorf("分组 %q 无法生成合法的 nft 集合名", name)
		}
		var v4 []string
		for _, m := range r.byName[name] {
			norm, ok := normalizeACLAddr(m)
			if !ok {
				return nil, fmt.Errorf("分组 %q 的条目 %q 不是合法地址", name, m)
			}
			if strings.Contains(norm, ":") {
				return nil, fmt.Errorf("分组 %q 含 IPv6 条目 %q：防火墙地址匹配只支持 IPv4", name, m)
			}
			v4 = append(v4, norm)
		}
		if len(v4) == 0 {
			// 理论上 CheckField 已经拦掉空组；这里兜底，绝不输出 `elements = { }`
			// ——空集合字面量在 nft 里直接是语法错误。
			return nil, fmt.Errorf("分组 %q 展开后为空，规则会匹配不到任何流量", name)
		}
		out = append(out, fmt.Sprintf("set %s { type ipv4_addr; flags interval; elements = { %s } }",
			name, strings.Join(v4, ", ")))
	}
	return out, nil
}

// normalizeACLAddr 把单 IP 规整成原样、CIDR 规整成网络地址写法（与 acl 同款）。
func normalizeACLAddr(s string) (string, bool) {
	if _, cidr, err := net.ParseCIDR(strings.TrimSpace(s)); err == nil && cidr != nil {
		return cidr.String(), true
	}
	if ip := net.ParseIP(strings.TrimSpace(s)); ip != nil {
		return ip.String(), true
	}
	return "", false
}

// GroupRefs 返回规则集里引用到的分组名（去重）。server 的删除分组反向检查用它。
func GroupRefs(rules []Rule) []string {
	seen := make(map[string]bool)
	var out []string
	for _, r := range rules {
		for _, s := range []string{r.Src, r.Dst} {
			if !netgroup.IsRef(s) {
				continue
			}
			name, err := netgroup.ParseRef(s)
			if err != nil || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}
