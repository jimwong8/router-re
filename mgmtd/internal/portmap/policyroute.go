package portmap

import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// ifaceNameRe 限定接口名只能是标识符形态。
//
// 这里的接口名来自请求体的 table_ifaces，最终会拼进
// "ip route replace default dev <iface> table <n>" 再被 strings.Fields 切成
// argv —— 名字里带空格就等于追加任意 ip-route 参数（例如
// "eth0 mtu 9000" 会把 mtu 9000 塞成额外参数）。与 bond/qos 用同一套规则。
var ifaceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@:-]{0,31}$`)

func ipFamily(s string) (bool, bool) {
	// 返回 (isV6, ok)。空字符串表示未指定，ok=true 且 isV6=false。
	s = strings.TrimSpace(s)
	if s == "" {
		return false, true
	}
	// CIDR
	if _, ipnet, err := net.ParseCIDR(s); err == nil {
		return ipnet.IP.To4() == nil && ipnet.IP.To16() != nil, true
	}
	// 裸地址
	if ip := net.ParseIP(s); ip != nil {
		return ip.To4() == nil, true
	}
	return false, false
}

// ValidateTableIfaces 校验 table→接口名映射。接口名不合法时整批拒绝，
// 而不是静默跳过：调用方应当看到明确的 422。
func ValidateTableIfaces(m map[int]string) error {
	for tbl, iface := range m {
		if !ifaceNameRe.MatchString(iface) {
			return fmt.Errorf("table %d: invalid interface name %q", tbl, iface)
		}
	}
	return nil
}

// Policy 描述一条策略路由规则（ip rule + 对应 default 路由）。
//
// SrcGroups / DstGroups 是对 netgroup IP 分组的引用（按组名）。落盘的是组名而
// 不是展开后的 CIDR：ip rule 只认字面 CIDR、用不了 nft set，所以只能在渲染前
// 展开；但如果落盘也存展开结果，改组分组成员后没人知道规则该变成什么。
// 存组名 + 每次 Apply 重新展开，才能让「改组 → 重新下发」真的生效。
// 组名与手填 CIDR 可以同时出现，两者取并集。
type Policy struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	SrcCIDR   string   `json:"src_cidr"`             // 可为空（不限制源）
	DstCIDR   string   `json:"dst_cidr"`             // 可为空
	SrcGroups []string `json:"src_groups,omitempty"` // IP 分组名，可空
	DstGroups []string `json:"dst_groups,omitempty"` // IP 分组名，可空
	Table     int      `json:"table"`                // 路由表号 1-252
	Priority  int      `json:"priority"`             // 1-32765，不得重复
	Enabled   bool     `json:"enabled"`

	// SrcCIDRs / DstCIDRs 是 ResolveGroups 的产出，不落盘（json:"-"）。
	//
	// 为什么不复用 SrcCIDR：一条策略展开成 N 个前缀以后要生成 N 条 ip rule，
	// 单个字符串装不下；而把展开结果写回 SrcCIDR 会让落盘内容变成
	// "cidr,cidr,cidr"，下次读回来解析失败。分开存字段，落盘永远只有组名。
	SrcCIDRs []string `json:"-"`
	DstCIDRs []string `json:"-"`
}

// ValidatePolicy 校验策略路由规则列表。
//
// 这里也校验分组引用：组名可以是中文（netgroup.MaxNameLen 按字符计），且
// 必须唯一指向一个 ip 类型的分组。不能等到 ResolveGroups 才报错——那时
// handler 已经走到 apply，会变成一个 500 而不是明确的 422。
func ValidatePolicy(ps []Policy) error {
	prios := make(map[int]bool)
	for _, p := range ps {
		if p.SrcCIDR != "" {
			if _, ok := ipFamily(p.SrcCIDR); !ok {
				return fmt.Errorf("policy %d (name=%q): src_cidr 非法地址 %q（应为单个 IP 或 CIDR，如 192.168.1.0/24 或 fd00:200::/64）", p.ID, p.Name, p.SrcCIDR)
			}
		}
		if p.DstCIDR != "" {
			if _, ok := ipFamily(p.DstCIDR); !ok {
				return fmt.Errorf("policy %d (name=%q): dst_cidr 非法地址 %q（应为单个 IP 或 CIDR，如 192.168.1.0/24 或 fd00:200::/64）", p.ID, p.Name, p.DstCIDR)
			}
		}
		// 混族拒绝（单数路径）
		if p.SrcCIDR != "" && p.DstCIDR != "" {
			sv, _ := ipFamily(p.SrcCIDR)
			dv, _ := ipFamily(p.DstCIDR)
			if sv != dv {
				return fmt.Errorf("policy %d (name=%q): src_cidr 与 dst_cidr 地址族不一致（ip rule 不允许跨地址族：一边 IPv4、一边 IPv6），请拆成两条规则", p.ID, p.Name)
			}
		}
		// 展开后列表（SrcCIDRs/DstCIDRs）逐条校验 + 整条规则地址族必须一致：
		// ip rule 一条命令只能是 ip 或 ip -6，混族条目下发必然失败，提前明确拒绝。
		fam := -1 // -1 未定，0=v4，1=v6
		checkList := func(list []string, what string) error {
			for _, c := range list {
				is6, ok := ipFamily(c)
				if !ok || c == "" {
					return fmt.Errorf("policy %d (name=%q): %s 非法地址 %q（应为单个 IP 或 CIDR）", p.ID, p.Name, what, c)
				}
				f := 0
				if is6 {
					f = 1
				}
				if fam == -1 {
					fam = f
				} else if fam != f {
					return fmt.Errorf("policy %d (name=%q): src/dst 地址族不一致（同一条规则不能混 IPv4 与 IPv6），请拆成两条规则", p.ID, p.Name)
				}
			}
			return nil
		}
		if err := checkList(p.SrcCIDRs, "src_cidrs"); err != nil {
			return err
		}
		if err := checkList(p.DstCIDRs, "dst_cidrs"); err != nil {
			return err
		}
		// 单数字段与列表并存时也要同族（ResolveGroups 后单数会被清空，这里防未展开路径）
		if p.SrcCIDR != "" {
			if is6, _ := ipFamily(p.SrcCIDR); (is6 && fam == 0) || (!is6 && fam == 1) {
				return fmt.Errorf("policy %d (name=%q): src_cidr 与展开地址族不一致，请拆成两条规则", p.ID, p.Name)
			}
		}
		if p.DstCIDR != "" {
			if is6, _ := ipFamily(p.DstCIDR); (is6 && fam == 0) || (!is6 && fam == 1) {
				return fmt.Errorf("policy %d (name=%q): dst_cidr 与展开地址族不一致，请拆成两条规则", p.ID, p.Name)
			}
		}
		if err := validateGroupRefs(p, p.SrcGroups, "src"); err != nil {
			return err
		}
		if err := validateGroupRefs(p, p.DstGroups, "dst"); err != nil {
			return err
		}
		if p.Table < 1 || p.Table > 252 {
			return fmt.Errorf("policy %d (name=%q): table %d out of range 1-252", p.ID, p.Name, p.Table)
		}
		if p.Priority < 1 || p.Priority > 32765 {
			return fmt.Errorf("policy %d (name=%q): priority %d out of range 1-32765", p.ID, p.Name, p.Priority)
		}
		if prios[p.Priority] {
			return fmt.Errorf("policy %d (name=%q): duplicate priority %d", p.ID, p.Name, p.Priority)
		}
		prios[p.Priority] = true
	}
	return nil
}

// validateGroupRefs 校验一条规则上的分组引用：名字非空、不超长、不得重复。
// 引用的分组是否存在（以及是不是 ip 类型）在 ResolveGroups 里校验，
// 因为这里拿不到分组表。
func validateGroupRefs(p Policy, names []string, side string) error {
	seen := make(map[string]bool, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			return fmt.Errorf("policy %d (name=%q): %s_groups 里有空分组名", p.ID, p.Name, side)
		}
		if n := len([]rune(name)); n > netgroup.MaxNameLen {
			return fmt.Errorf("policy %d (name=%q): %s_groups 分组名 %q 长度 %d 超过上限 %d",
				p.ID, p.Name, side, name, n, netgroup.MaxNameLen)
		}
		if seen[name] {
			return fmt.Errorf("policy %d (name=%q): %s_groups 重复引用分组 %q", p.ID, p.Name, side, name)
		}
		seen[name] = true
	}
	return nil
}

// PolicyGroupRefs 返回策略列表里引用到的全部 IP 分组名（去重）。
// server 侧在保存分组时用它做「被引用就不许删」的反向检查。
func PolicyGroupRefs(ps []Policy) []string {
	seen := make(map[string]bool)
	var out []string
	for _, p := range ps {
		for _, n := range append(append([]string{}, p.SrcGroups...), p.DstGroups...) {
			n = strings.TrimSpace(n)
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// indexIPGroups 把 ip 类型分组按名字（与 ID）建索引。
//
// 按名字而非 ID 引用：名字是管理员在界面上看到并选择的东西，ID 是派生值
// （netgroup.GroupID，中文名会变成哈希），让用户对着哈希值写规则不现实。
// 同时索引 ID，是为了让前端无论提交名字还是 ID 都能落到同一个分组。
func indexIPGroups(groups []netgroup.Group) map[string]netgroup.Group {
	idx := make(map[string]netgroup.Group, len(groups)*2)
	for _, g := range groups {
		if g.Kind != netgroup.KindIP {
			continue
		}
		if g.Name != "" {
			idx[g.Name] = g
		}
		if g.ID != "" {
			idx[g.ID] = g
		}
	}
	return idx
}

// lookupGroups 按名字取分组表里的 ip 分组；缺失或类型不对时返回明确错误。
func lookupGroups(idx map[string]netgroup.Group, names []string, side string, p Policy) ([]netgroup.Group, error) {
	out := make([]netgroup.Group, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		g, ok := idx[name]
		if !ok {
			return nil, fmt.Errorf("policy %d (name=%q): %s 引用的分组 %q 不存在或不是 IP 分组", p.ID, p.Name, side, name)
		}
		out = append(out, g)
	}
	return out, nil
}

// ResolveGroups 把策略里的分组引用展开成 CIDR 列表，返回展开后的副本。
//
// 返回副本而不是就地改写：调用方要先把原规则（存组名的版本）落盘，否则
// 下次读出来只剩展开结果，组变更就再也追不回来了。
//
// 条目规则：
//   - 单 IP 条目补成 /32（ip rule 的 from/to 要的是前缀，裸 IP 会被 iproute2
//     当成 host 前缀处理，行为随版本变化，不如显式写死）；
//   - 不带 /len 的 IPv6 条目补成 /128；IPv6 CIDR 原样保留；
//   - 同一规则里展开结果与手填 CIDR 取并集，保证手填那份不会被组覆盖。
func ResolveGroups(ps []Policy, groups []netgroup.Group) ([]Policy, error) {
	idx := indexIPGroups(groups)
	out := make([]Policy, len(ps))
	for i, p := range ps {
		out[i] = p
		src, err := lookupGroups(idx, p.SrcGroups, "src", p)
		if err != nil {
			return nil, err
		}
		dst, err := lookupGroups(idx, p.DstGroups, "dst", p)
		if err != nil {
			return nil, err
		}
		out[i].SrcCIDRs = mergeCIDRs(p.SrcCIDR, groupCIDRs(src))
		out[i].DstCIDRs = mergeCIDRs(p.DstCIDR, groupCIDRs(dst))
		// 字面地址已折进 SrcCIDRs/DstCIDRs 后就清空单数字段：
		// From 里写逗号分隔的多个字面地址时，SrcCIDR 是整条逗号串，
		// ValidatePolicy 按「单个 IP 或 CIDR」口径校验会把它误判为非法地址。
		// 渲染层在 plural 非空时优先用 plural（见 RenderCommands），清空不影响下发。
		if len(out[i].SrcCIDRs) > 0 {
			out[i].SrcCIDR = ""
		}
		if len(out[i].DstCIDRs) > 0 {
			out[i].DstCIDR = ""
		}
	}
	return out, nil
}

// groupCIDRs 把一组 IP 分组的条目摊平成 CIDR 列表（去重，保持顺序）。
func groupCIDRs(gs []netgroup.Group) []string {
	var out []string
	for _, g := range gs {
		for _, it := range netgroup.NormalizeItems(netgroup.KindIP, g.Items) {
			cidr, ok := normalizeToCIDR(it)
			if !ok {
				continue // netgroup 已校验过条目，这里只是防御
			}
			out = append(out, cidr)
		}
	}
	return out
}

// normalizeToCIDR 把单 IP / CIDR 统一成前缀写法。
func normalizeToCIDR(item string) (string, bool) {
	if pfx, err := netip.ParsePrefix(item); err == nil {
		return pfx.Masked().String(), true
	}
	if addr, err := netip.ParseAddr(item); err == nil {
		addr = addr.Unmap().WithZone("")
		bits := 32
		if addr.Is6() {
			bits = 128
		}
		return netip.PrefixFrom(addr, bits).String(), true
	}
	return "", false
}

// mergeCIDRs 把首项（手填 CIDR，可为空）与组的展开结果合并去重。
func mergeCIDRs(first string, rest []string) []string {
	var out []string
	seen := make(map[string]bool, len(rest)+1)
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	// first 是字面地址字段，可能写了逗号分隔的多个地址（From/To 字面列表）。
	// 不拆的话整条逗号串会被当成一个 CIDR 条目带进 SrcCIDRs，下游校验与下发全错。
	for _, part := range strings.Split(first, ",") {
		add(strings.TrimSpace(part))
	}
	for _, s := range rest {
		add(s)
	}
	return out
}

// StaleRules 从已下发的 `ip rule` 里挑出本策略集合负责、但这次不该再存在的
// 规则，返回需要删除的 (priority, src, dst) 三元组（空串表示该维度未指定）。
//
// 为什么必须删旧再建：ApplyPolicy 用 `ip rule add` 且对 "File exists" 静默
// 忽略。一条策略展开成多条 from 前缀以后，「已存在」不再等于「这次的正确
// 状态」：
//   - 从组里删掉成员 → 旧前缀还在内核里继续分流；
//   - 组的成员和其它规则的 CIDR 撞上 → 后者被当成「已存在」跳过，界面上
//     显示成功，实际这条规则根本没进去。
//
// live 是 ListRules 的输出（ip -j rule show）；wanted 是本次要下发的策略
// （应已 ResolveGroups 展开）。只清理 priority 与 table 都与本次策略重合的
// 条目——其它 priority 的规则不属于我们，碰了就是误删。
// src/dst 只比较 "from"/"to" 字段，值为前缀或 "default"。
func StaleRules(live []map[string]string, wanted []Policy) [][3]string {
	return StaleRulesWithPrevious(live, wanted, nil)
}

// StaleRulesWithPrevious 在 StaleRules 的基础上加上「上次下发过的规则」。
//
// 为什么需要它：StaleRules 只用本次要下发的规则（wanted）来划定"哪些 priority
// 归我们管"。清空规则时 wanted 是空的，于是所有 live 规则都被判成"别人的、
// 绝不能动"，内核里一条都不删 —— 界面显示已清空、nft/ip rule 里还在跑，
// 这正是真机上抓到的"清空只清了一半"。
// previous 提供"我们上次下发过哪些 priority"，清空时据此对账删除。
func StaleRulesWithPrevious(live []map[string]string, wanted, previous []Policy) [][3]string {
	// 本次每个 priority 的期望状态（src|dst|table 组合）。
	tabs := make(map[string]map[int]bool, len(wanted)+len(previous))
	want := make(map[string]bool)
	for _, p := range wanted {
		prio := strconv.Itoa(p.Priority)
		if tabs[prio] == nil {
			tabs[prio] = make(map[int]bool, 1)
		}
		tabs[prio][p.Table] = true
		for _, src := range append([]string{""}, p.SrcCIDRs...) {
			for _, dst := range append([]string{""}, p.DstCIDRs...) {
				want[ruleKey(prio, src, dst, p.Table)] = true
			}
		}
	}
	// 上次下发过的 priority 也归我们管：清空时 wanted 为空，
	// 只靠它才能把旧规则从内核里删掉。
	for _, p := range previous {
		prio := strconv.Itoa(p.Priority)
		if tabs[prio] == nil {
			tabs[prio] = make(map[int]bool, 1)
		}
		tabs[prio][p.Table] = true
	}
	var stale [][3]string
	seen := make(map[string]bool)
	for _, row := range live {
		prio := row["priority"]
		tables, ours := tabs[prio]
		if !ours {
			continue // 不是我们下发的 priority，绝不动
		}
		// 表号字段名在两个版本里不同：`ip -j rule show` 在 iproute2 6.1
		// 上输出的是 "table":"100"，而代码原来只认 "lookup"。取不到就
		// continue，于是**每条规则都被跳过、stale 恒为 0** —— 界面删了规则、
		// 内核里还在跑，而且没有任何报错。
		// 两个名字都认；local/main/default 这类命名表 Atoi 失败，自然跳过。
		tblStr := row["lookup"]
		if tblStr == "" {
			tblStr = row["table"]
		}
		if tblStr == "" {
			continue
		}
		tbl, err := strconv.Atoi(tblStr)
		if err != nil || !tables[tbl] {
			continue // 同 priority 但指向别的 table：不是本集合的规则
		}
		src := liveCIDR(row, "src", "srclen")
		dst := liveCIDR(row, "dst", "dstlen")
		key := ruleKey(prio, src, dst, tbl)
		if want[key] || seen[key] {
			continue
		}
		seen[key] = true
		stale = append(stale, [3]string{prio, src, dst})
	}
	return stale
}

// liveCIDR 把 `ip -j rule show` 的一行还原成 CIDR 形式。
//
// 关键：iproute2 的 JSON 把前缀拆成两个字段——`src`/`dst` 是**地址**，
// `srclen`/`dstlen` 是**长度**，不是完整的 "10.0.0.0/24"。
// 直接拿 row["src"] 和规则里的 "10.0.0.0/24" 比永远不相等，于是对账把
// 每条规则都判成 stale：
//
//	① 每次保存都先全删再全加（路由短暂中断）；
//	② 删除命令变成 `ip rule del from 203.0.113.0`（缺 /24），内核回
//	   No such file 被当作幂等忽略 —— 规则永远删不掉。
//
// 真机上的表现就是「store 已清空、ip rule 里还在跑」。
func liveCIDR(row map[string]string, addrKey, lenKey string) string {
	addr := row[addrKey]
	if addr == "" || addr == "all" {
		return ""
	}
	if l := row[lenKey]; l != "" {
		return addr + "/" + l
	}
	return addr
}

// ruleKey 是 (priority, src, dst, table) 的字符串化，只用于比较是否同一状态。
func ruleKey(prio, src, dst string, table int) string {
	return prio + "|" + src + "|" + dst + "|" + strconv.Itoa(table)
}

// RenderCommands 生成 ip rule add 命令（可选 from/to），若 ifaceByTable 有对应 table
// 则追加 ip route replace default dev <iface> table <table>。
//
// 一条策略可能展开成多条 ip rule（组的每个前缀一条）。单个 SrcCIDR/DstCIDR
// 走原来的单条路径；有 SrcCIDRs/DstCIDRs（ResolveGroups 的产出）时按笛卡尔
// 积展开——通常源和目的只有一个方向有值，那就是 N 行。
func RenderCommands(ps []Policy, ifaceByTable map[int]string) []string {
	var cmds []string
	// claimed 记下已经被前面的规则占用的 (priority,src,dst)。
	//
	// 关键：iproute2 在插入第二条 `pref N from X lookup T` 时会返回 "RTNETLINK
	// answers: File exists"，而 ApplyPolicy 把这个错误当成幂等跳过。于是两条
	// 不同策略如果展开出同一个 (priority, 前缀) 组合，后一条会静默丢失——界面
	// 显示成功、内核里什么都没加。这里先记下，重复的组合只渲染一次，避免制造
	// 一个注定被吞掉的命令。
	claimed := make(map[string]bool)
	// v4Tables/v6Tables 记每张表里实际渲染出的地址族（默认路由按族发，见循环后）。
	v4Tables := make(map[int]bool)
	v6Tables := make(map[int]bool)
	var tableOrder []int
	seenTable := make(map[int]bool)
	for _, p := range ps {
		if !p.Enabled {
			continue
		}
		srcs := p.SrcCIDRs
		if len(srcs) == 0 && p.SrcCIDR != "" {
			srcs = []string{p.SrcCIDR}
		}
		dsts := p.DstCIDRs
		if len(dsts) == 0 && p.DstCIDR != "" {
			dsts = []string{p.DstCIDR}
		}
		if len(srcs) == 0 {
			srcs = []string{""}
		}
		if len(dsts) == 0 {
			dsts = []string{""}
		}
		for _, src := range srcs {
			for _, dst := range dsts {
				key := ruleKey(strconv.Itoa(p.Priority), src, dst, p.Table)
				if claimed[key] {
					continue
				}
				claimed[key] = true
				v6 := strings.Contains(src, ":") || strings.Contains(dst, ":")
				if !seenTable[p.Table] {
					seenTable[p.Table] = true
					tableOrder = append(tableOrder, p.Table)
				}
				if v6 {
					v6Tables[p.Table] = true
				} else {
					v4Tables[p.Table] = true
				}
				var parts []string
				if v6 {
					parts = append(parts, "ip", "-6", "rule", "add")
				} else {
					parts = append(parts, "ip", "rule", "add")
				}
				if src != "" {
					parts = append(parts, "from", src)
				}
				if dst != "" {
					parts = append(parts, "to", dst)
				}
				parts = append(parts, "lookup", strconv.Itoa(p.Table), "priority", strconv.Itoa(p.Priority))
				// 这里**不能**加 `counter`。
				//
				// 曾在真机上试 `ip rule add from X lookup Y priority Z counter`：
				//   Error: argument "counter" is wrong: Failed to parse rule type
				// iproute2 的 ip rule 没有 counter 关键字（那是 nft 的写法）。
				// 更关键的是，该机 `ip -s rule show` 连系统默认的 32766 main
				// 规则都不显示 packets/bytes —— 说明这个内核根本没提供
				// FIB 规则计数，加什么都读不到。
				//
				// 所以命中数在当前设备上无法实现，readIPRuleStats 会如实回报
				// present=false + 原因，界面显示「—」。绝不编一个数字出来。
				cmds = append(cmds, strings.Join(parts, " "))
			}
		}
	}
	// 表默认路由按该表实际渲染出的地址族发：有 v4 规则发 v4 版、有 v6 规则发 ip -6 版，
	// 双栈共存的表两条都发；只有 v4 时不发 v6 版、只有 v6 时不发 v4 版（空 src/dst 按 v4 计）。
	for _, tbl := range tableOrder {
		iface, ok := ifaceByTable[tbl]
		if !ok {
			continue
		}
		if v4Tables[tbl] {
			cmds = append(cmds, fmt.Sprintf("ip route replace default dev %s table %d", iface, tbl))
		}
		if v6Tables[tbl] {
			cmds = append(cmds, fmt.Sprintf("ip -6 route replace default dev %s table %d", iface, tbl))
		}
	}
	return cmds
}

// MissingCounterRules 找出「属于本次下发范围、内核里已存在、但没有挂计数器」
//
// 当前**未接入 ApplyPolicy**：它成立的前提是"渲染时能加 counter"，
// 而真机上 ip rule 不支持 counter 关键字，所以内核里永远不会有 packets
// 字段 —— 一旦接入，它会把所有规则都判成"缺计数器"，每次保存都全删全加，
// 路由会短暂中断。留在这里是因为换到支持 FIB 计数的新内核后这条思路可用，
// 但必须先确认 `ip rule add ... counter` 在该机可用。

// 的规则，交给调用方先删掉再重新 add。
//
// 为什么需要它：`ip rule add` 遇到已存在的规则只会报 "File exists"，
// 改不了它的属性。升级到"带 counter 下发"之后，库里早已存在的老规则
// 会一直读不到计数——同一个页面，新加的规则有数字、老规则全是「—」。
// 先 del 再 add 是唯一能让老规则开始计数的办法。
//
// 删除会让该条规则的计数从 0 重新开始，所以只在「确实没有计数器」时做，
// 已经挂着计数器的一律不动。返回的坐标交给 pruneStale 复用同一套删除逻辑
// （只按 priority + lookup 定位，绝不碰别人的 priority）。
func MissingCounterRules(live []map[string]string, wanted []Policy) [][3]string {
	tabs := make(map[string]map[int]bool, len(wanted))
	for _, p := range wanted {
		prio := strconv.Itoa(p.Priority)
		if tabs[prio] == nil {
			tabs[prio] = make(map[int]bool, 1)
		}
		tabs[prio][p.Table] = true
	}
	var out [][3]string
	seen := make(map[string]bool)
	for _, row := range live {
		prio := row["priority"]
		tables, ours := tabs[prio]
		if !ours {
			continue // 不是我们的 priority
		}
		if row["lookup"] == "" {
			continue // local/main 这类没有 lookup，不碰
		}
		tbl, err := strconv.Atoi(row["lookup"])
		if err != nil || !tables[tbl] {
			continue
		}
		// 有 packets 字段 = 已挂计数器，不动它（免得白清零）。
		if _, has := row["packets"]; has {
			continue
		}
		key := ruleKey(prio, liveCIDR(row, "src", "srclen"), liveCIDR(row, "dst", "dstlen"), tbl)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, [3]string{prio, liveCIDR(row, "src", "srclen"), liveCIDR(row, "dst", "dstlen")})
	}
	return out
}

// ApplyPolicy 逐条执行策略路由命令。错误含 "File exists" 时忽略继续（重复添加同一规则）。
//
// 执行前先校验 table→接口名：这些名字会被 strings.Fields 重新切分成 argv，
// 带空格就能追加任意 ip route 参数。校验放在这里而不是只放 handler，
// 是为了让任何调用路径（含将来的内部调用）都受保护。
//
// 下发流程是「先对账、再添加」：
//  1. 读当前 live 规则（读失败不算致命，最多是跳过对账）；
//  2. 删掉 StaleRules 里那些本集合负责、但本次不该再存在的规则；
//  3. 再逐条 add。
//
// 第 2 步是组引用的正确性前提：组的成员改了以后，旧前缀必须真的从内核里消失，
// 否则「改组分 → 重新下发」只是把新的加上去，旧的继续分流。
func ApplyPolicy(r execx.Runner, ps []Policy, ifaceByTable map[int]string) error {
	return ApplyPolicyWithPrevious(r, ps, nil, ifaceByTable)
}

// ApplyPolicyWithPrevious 与 ApplyPolicy 相同，但额外知道「上次下发过什么」，
// 使清空（ps 为空）时也能把旧规则从内核删掉。见 StaleRulesWithPrevious。
func ApplyPolicyWithPrevious(r execx.Runner, ps, previous []Policy, ifaceByTable map[int]string) error {
	if err := ValidatePolicy(ps); err != nil {
		return err
	}
	if err := ValidateTableIfaces(ifaceByTable); err != nil {
		return err
	}
	// 读不到现状就必须停手，不能"跳过对账直接下发"。
	//
	// 原实现是 `if live, err := ListRules(r); err == nil { ... }` ——
	// 读失败时静默跳过对账，然后照常 add，调用方拿到 applied:true。
	// 后果是内核里留着上一版规则（本集合负责、但本次不该存在的那些），
	// 用户界面上已经删掉了、流量还在按旧策略走，而且没有任何错误提示。
	// 真机上"清空规则后 ip rule 里还在跑"就是这么来的：
	// ListRules 在设备上失败，对账整段被跳过，add 空集什么都不做，
	// 于是返回成功。
	//
	// 现在改成失败即返回：宁可不改内核，也不能在内核状态未知时增删规则。
	live, err := ListRules(r)
	if err != nil {
		return fmt.Errorf("读取现有 ip rule 失败，无法对账（为免留下孤儿规则，本次不下发）: %w", err)
	}
	if err := pruneStale(r, StaleRulesWithPrevious(live, ps, previous)); err != nil {
		return err
	}
	for _, cmd := range RenderCommands(ps, ifaceByTable) {
		fields := strings.Fields(cmd)
		if len(fields) == 0 {
			continue
		}
		if _, err := r.Run(fields[0], fields[1:]...); err != nil {
			if strings.Contains(err.Error(), "File exists") {
				continue // 已存在的规则，幂等忽略
			}
			return fmt.Errorf("policy command %q: %w", cmd, err)
		}
	}
	return nil
}

// pruneStale 删除对账发现的旧规则。参数里为空的 src/dst 不拼进命令
// （`ip rule del from  lookup 100` 会解析失败），靠 priority + lookup 定位。
func pruneStale(r execx.Runner, stale [][3]string) error {
	for _, s := range stale {
		v6 := strings.Contains(s[1], ":") || strings.Contains(s[2], ":")
		bin := "ip"
		args := []string{"rule", "del"}
		if v6 {
			args = []string{"-6", "rule", "del"}
		}
		if s[1] != "" {
			args = append(args, "from", s[1])
		}
		if s[2] != "" {
			args = append(args, "to", s[2])
		}
		args = append(args, "priority", s[0])
		if _, err := r.Run(bin, args...); err != nil {
			// 已经被别人删掉/从未存在：幂等，继续。
			if strings.Contains(err.Error(), "No such file") || strings.Contains(err.Error(), "not found") {
				continue
			}
			return fmt.Errorf("policy prune (priority %s from %q to %q): %w", s[0], s[1], s[2], err)
		}
	}
	return nil
}

// ListRules 用 `ip -j rule show` 解析当前策略路由规则列表，并合并 IPv6 家族
// （`ip -6 -j -s rule show`）——只查 v4 时 v6 规则永远不在对账视野里，
// StaleRules 删不掉它们会留下改不掉的孤儿。v6 查询失败（内核无 IPv6）只降级为
// 不合并，不连累 v4 对账；v4 查询失败仍是致命错误（见 ApplyPolicy 的停手逻辑）。
func ListRules(r execx.Runner) ([]map[string]string, error) {
	// -s（stats）必须带上：不带时内核不输出 packets/bytes，我们无法判断
	// 某条 live 规则是否挂了计数器。而"挂没挂计数器"决定了界面命中数能不能
	// 显示真实值——不带 -s 就永远以为大家都没挂。
	listFamily := func(args ...string) ([]map[string]string, error) {
		out, err := r.Run("ip", args...)
		if err != nil {
			return nil, fmt.Errorf("ip %v: %w", args, err)
		}
		var raw []map[string]interface{}
		if err := json.Unmarshal([]byte(out), &raw); err != nil {
			return nil, fmt.Errorf("parse ip rule show: %w", err)
		}
		var rules []map[string]string
		for _, item := range raw {
			m := make(map[string]string)
			for k := range item {
				m[k] = fmt.Sprintf("%v", item[k])
			}
			rules = append(rules, m)
		}
		return rules, nil
	}
	rules, err := listFamily("-j", "-s", "rule", "show")
	if err != nil {
		return nil, err
	}
	if v6rules, verr := listFamily("-6", "-j", "-s", "rule", "show"); verr == nil {
		rules = append(rules, v6rules...)
	}
	return rules, nil
}
