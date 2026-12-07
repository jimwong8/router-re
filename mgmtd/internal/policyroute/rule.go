package policyroute

import (
	"fmt"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

// Rule 是一条策略路由规则：把满足条件的流量导向指定 table。
//
// 这是两套策略路由合并后的**唯一**落盘模型：「分流策略」页与「端口映射」页
// 的规则都以内核里同一个 `ip rule ... lookup <table>` 形态落地，因此合并成
// 一个结构体。旧端口映射页的 portmap.Policy 字段（id/name/src_cidr/dst_cidr/
// src_groups/dst_groups/enabled）由 legacy.go 识别并迁移。
type Rule struct {
	// ID 是稳定标识。旧分流页没有 ID、按数组下标派生伪 ID；旧端口映射页有
	// ID 且按它删除。统一后 ID 是删除与前端关联的唯一依据。
	ID int `json:"id,omitempty"`

	Priority int    `json:"priority"`       // 规则优先级，越小越先匹配
	From     string `json:"from"`           // 源地址/CIDR，可空
	To       string `json:"to"`             // 目的地址/CIDR，可空
	FWMark   int    `json:"fwmark"`         // 防火墙标记，0=不用
	Table    int    `json:"table"`          // 目标表 ID
	Iif      string `json:"iif"`            // 入接口，可空
	Hits     uint64 `json:"hits,omitempty"` // 命中计数

	// Source 记录这条规则最初来自哪一页（"routing" / "portmap"）。空值按
	// routing 处理（老分流页数据没有这个字段）。合并保存时按它区分「本页规则」
	// 与「另一页规则」——见 server 的 composeRules。它是内部字段，前端不关心，
	// 但必须落盘，否则「另一页的规则」在下次保存时无从识别。
	Source string `json:"source,omitempty"`

	// Enabled 是「首值 true」的可空布尔（见 legacy.go 的 enabledFlag）：
	// 旧分流页从来不写这个字段、旧端口映射页会写 "enabled":false。零值 true
	// 让「缺失 = 生效」，避免升级后原本生效的规则被悄悄判定成停用。
	Enabled Enabled `json:"enabled"`

	// FromGroups / ToGroups 是对 netgroup IP 分组的引用（按组名）。
	// 落盘存组名、下发改写前的副本里展开成前缀——ip rule 只认字面 CIDR，
	// 用不了 nft set。from_groups、to_groups 两个键也是旧端口映射页的字段名。
	FromGroups []string `json:"from_groups,omitempty"`
	ToGroups   []string `json:"to_groups,omitempty"`
}

// ExpandGroups 把规则里的分组引用展开成前缀列表，返回只用于下发的副本。
//
// 返回副本、不改原规则：落盘必须是组名，否则分组身份就丢了。
// 一条规则可能展开成多条 ip rule（每个前缀一条），渲染交给 portmap.RenderCommands
// ——分流的实际形态是 `ip rule from <cidr>`，nft set 在这里用不上。
//
// 展开是复用 portmap.ResolveGroups：分组→前缀的规则（单 IP 补 /32、去重、
// 手填与组取并集、组不存在时报错）只应有一份实现，否则两条下发路径迟早会
// 对同一个分组给出不同结果。
func ExpandGroups(rules []Rule, groups []netgroup.Group) ([]portmap.Policy, error) {
	// 先归一化：字段里的 `@group:<名>` 要搬进 FromGroups/ToGroups，否则
	// portmap.ResolveGroups 看到的是一个像地址的字符串，整段丢掉。归一化同时
	// 校验空组 / 不存在 / 类型不对（见 syntax.go）。
	//
	// 但 GET 预览路径上已经落盘的规则通常带 fwmark/iif（旧分流页允许），
	// 投影成 portmap.Policy 会丢掉它们——预览必须让用户看到真实形态，因此
	// 这里不做 ToPolicies 的严格拒绝，只在 ResolveGroups 的必要字段上展开。
	normalized, _, err := NormalizeRules(rules, groups)
	if err != nil {
		return nil, err
	}
	ps := make([]portmap.Policy, len(normalized))
	for i, rl := range normalized {
		ps[i] = portmap.Policy{
			ID:        rl.ID,
			Name:      rl.Iif,
			SrcCIDR:   rl.From,
			DstCIDR:   rl.To,
			SrcGroups: rl.FromGroups,
			DstGroups: rl.ToGroups,
			Table:     rl.Table,
			Priority:  rl.Priority,
			// Enabled 透传：旧端口映射页里停用的规则不能重新被下发。
			// 停用的规则 ip rule 不该存在，但展开结果里仍保留它们（Enabled=false），
			// 由 portmap.RenderCommands 跳过——store 仍是一条完整的规则。
			Enabled: rl.Enabled.Enabled(),
		}
	}
	return portmap.ResolveGroups(ps, groups)
}

// ValidateRule 校验一条路由规则。
//
// 安全红线：
//   - Priority 必须 > 0。ip rule 的 priority 0 属于 local 表，抢占它会导致
//     本机流量（含收包/发包）被重定向，行为异常甚至失联。
//   - From/To/FWMark/Iif **至少一个非空**。全空的规则匹配所有流量，等于
//     劫持默认路由，必须拒绝。
//   - Table 必须 1-252（283/254/255 内核保留）。
//
// From/To 接受：逗号分隔的字面地址列表，或 `@group:<分组名>`。分组是否存在、
// 是否为空由 NormalizeRules 拿到分组表后校验——这里没有分组表。
func ValidateRule(r Rule) error {
	if r.Priority <= 0 {
		return fmt.Errorf("rule priority 必须 > 0, got %d；priority 0 被内核 local 表占用，抢占会导致本机流量异常失联", r.Priority)
	}
	if r.Table < 1 || r.Table > 252 {
		return fmt.Errorf("rule table 必须在 1-252, got %d（253/254/255 保留），覆盖会使系统路由全乱", r.Table)
	}
	for _, v := range []struct{ what, s string }{
		{"from", r.From}, {"to", r.To},
	} {
		if strings.TrimSpace(v.s) == "" {
			continue
		}
		side, err := parseSide(v.s)
		if err != nil {
			return fmt.Errorf("rule %s: %w", v.what, err)
		}
		if side.IsRef() {
			continue // 分组引用交给 NormalizeRules 校验
		}
		for _, lit := range side.Literals {
			// 模式表达式（* 通配、@iface:/@device: 识别引用）不是字面地址：
			// 落盘保留原文，下发时由 server 识别层展开，这里只放行格式。
			if IsPatternLiteral(lit) {
				continue
			}
			if !isValidLiteral(lit) {
				return fmt.Errorf("rule %s 必须是合法 IP / CIDR / %s<分组名>, got %q", v.what, RefPrefix, lit)
			}
		}
	}
	// 全条件为空 = 匹配所有流量，劫持默认路由，拒绝。
	// 分组引用也算条件：只在组里有成员时生效，不是模型意义上的「匹配所有」。
	if strings.TrimSpace(r.From) == "" &&
		strings.TrimSpace(r.To) == "" &&
		r.FWMark == 0 &&
		strings.TrimSpace(r.Iif) == "" &&
		len(r.FromGroups) == 0 &&
		len(r.ToGroups) == 0 {
		return fmt.Errorf("rule 至少需要 from/to/fwmark/iif/分组 之一，全空的规则会匹配所有流量，等于劫持默认路由")
	}
	return nil
}

// RenderRule 生成 `ip rule add ...` 命令，只输出非空字段。
func RenderRule(r Rule) string {
	var b strings.Builder
	b.WriteString("ip rule add")
	if r.Priority > 0 {
		fmt.Fprintf(&b, " priority %d", r.Priority)
	}
	if r.From != "" {
		b.WriteString(" from ")
		b.WriteString(r.From)
	}
	if r.To != "" {
		b.WriteString(" to ")
		b.WriteString(r.To)
	}
	if r.FWMark > 0 {
		fmt.Fprintf(&b, " fwmark %d", r.FWMark)
	}
	if r.Iif != "" {
		b.WriteString(" iif ")
		b.WriteString(r.Iif)
	}
	fmt.Fprintf(&b, " table %d", r.Table)
	return b.String()
}

// RenderTableRoutes 为表内每条路由生成一条
// `ip route add <dst> via <via> dev <dev> metric <m> table <id>`。直连路由
// （Via 为空）不写 via；Dev/Metric 为空同样省略。
func RenderTableRoutes(t Table) []string {
	var out []string
	for _, r := range t.Routes {
		cmd := fmt.Sprintf("ip route add %s", r.Dst)
		if r.Via != "" {
			cmd += " via " + r.Via
		}
		if r.Dev != "" {
			cmd += " dev " + r.Dev
		}
		if r.Metric > 0 {
			cmd += fmt.Sprintf(" metric %d", r.Metric)
		}
		cmd += fmt.Sprintf(" table %d", t.ID)
		out = append(out, cmd)
	}
	return out
}
