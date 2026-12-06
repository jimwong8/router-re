package acl

import (
	"bytes"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// NftName is the nft binary resolved via execx.Lookup at apply time.
const NftName = "nft"

// NftListArgs lists the router_acl table for verification.
var NftListArgs = []string{"list", "table", "inet", "router_acl"}

// Rule is a single forward-chain ACL rule backed by nftables.
type Rule struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	SrcIP   string `json:"src_ip"`
	DstIP   string `json:"dst_ip"`
	SrcMAC  string `json:"src_mac"`
	DstMAC  string `json:"dst_mac"`
	DstPort int    `json:"dst_port"`
	Proto   string `json:"proto"`
	Action  string `json:"action"`
	Enabled bool   `json:"enabled"`

	// SrcGroups 是对 netgroup IP 分组的引用（按组名）。
	//
	// 落盘存组名而不是展开后的地址：一条 ACL 引用「20 个办公网段」这种组时，
	// 落盘展开结果会让「改组 → 重新下发」永远追不回来（前端看到的是一条
	// 几百项的巨大规则，改组分后也没人知道该删哪几项）。存组名 + 每次下发
	// 重新展开，才是和分流规则（portmap.Policy.SrcGroups）一致的语义。
	//
	// 为什么是「源」分组：ACL 的组引用按 `ip saddr @set` 落到 nft 命名集合，
	// 目的地址侧目前没有组入口（DstIP 单值足够表达目的网段）。
	SrcGroups []string `json:"src_groups,omitempty"`
}

// groupSet 是渲染期的一个 nft 命名集合：一条规则引用的一组地址。
//
// 用命名集合而不是把组摊成 N 条规则：ACL 是「优先级列表」，同一条规则
// 展开成 20 条会让顺序（accept/drop 谁先命中）在界面上不可见，也无法
// 在保持顺序的前提下做上移/下移。nft set + `ip saddr @set` 保持「一条
// 规则 = 一个策略意图」，成员变化只影响集合内容。
//
// 集合名由分组名派生（GroupID），同一分组被多条规则引用时只定义一次。
type groupSet struct {
	Name    string
	Kind    string
	Members []string
}

// safe set 名允许的字符（GroupID 产出恒为 ASCII 标识符，这里再收紧一次：
// 集合名会直接拼进 nft 脚本文本，任何空白/引号都等于注入语句）。
func safeSetName(name string) bool {
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_':
		default:
			return false
		}
	}
	return true
}

var validProtos = map[string]bool{"tcp": true, "udp": true, "icmp": true, "any": true}
var validActions = map[string]bool{"accept": true, "drop": true, "reject": true}

// Validate checks the structural correctness of a rule set. Empty slices
// are allowed (an empty rule set means "allow all").
//
// 分组引用只校验写法（非空、不超长、不重复）；分组是否存在、是不是 IP 分组
// 由 ApplyGroups 在拿到分组表后校验。
func Validate(rs []Rule) error {
	for i, r := range rs {
		proto := strings.ToLower(strings.TrimSpace(r.Proto))
		if !validProtos[proto] {
			return fmt.Errorf("rule[%d] invalid proto %q: must be tcp/udp/icmp/any", i, r.Proto)
		}
		if err := netgroup.ValidateRefNames(r.SrcGroups, "src_groups"); err != nil {
			return fmt.Errorf("rule[%d] %v", i, err)
		}
		// 一条规则只能挂一个源分组：nft 一条规则里不能写两个 `ip saddr`
		// （写两个是 AND 语义，结果永远是空集）。真需要两个网的并集，
		// 就把它们建成一个分组——这正是分组存在的意义。
		if len(r.SrcGroups) > 1 {
			return fmt.Errorf("rule[%d]: src_groups 只能引用一个分组（需要多个网段时请合并成一个分组）", i)
		}
		if len(r.SrcGroups) > 0 && strings.TrimSpace(r.SrcIP) != "" {
			return fmt.Errorf("rule[%d]: src_ip 与 src_groups 只能二选一（同时存在时后者会覆盖前者，容易误判）", i)
		}
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if !validActions[action] {
			return fmt.Errorf("rule[%d] invalid action %q: must be accept/drop/reject", i, r.Action)
		}
		if r.DstPort < 0 || r.DstPort > 65535 {
			return fmt.Errorf("rule[%d] dst_port %d out of range 0-65535", i, r.DstPort)
		}
		if r.SrcIP != "" && !isValidNet(r.SrcIP) {
			return fmt.Errorf("rule[%d] invalid src_ip %q: must be IP or CIDR", i, r.SrcIP)
		}
		if r.DstIP != "" && !isValidNet(r.DstIP) {
			return fmt.Errorf("rule[%d] invalid dst_ip %q: must be IP or CIDR", i, r.DstIP)
		}
		if r.SrcMAC != "" {
			if _, err := net.ParseMAC(r.SrcMAC); err != nil {
				return fmt.Errorf("rule[%d] invalid src_mac %q", i, r.SrcMAC)
			}
		}
		if r.DstMAC != "" {
			if _, err := net.ParseMAC(r.DstMAC); err != nil {
				return fmt.Errorf("rule[%d] invalid dst_mac %q", i, r.DstMAC)
			}
		}
	}
	return nil
}

func isValidNet(s string) bool {
	if ip := net.ParseIP(s); ip != nil {
		return true
	}
	_, _, err := net.ParseCIDR(s)
	return err == nil
}

// RenderNft renders a rule set to an nftables ruleset fragment. The chain
// declaration is MULTILINE (closing brace on its own line) to satisfy the
// nft parser. A final unconditional `accept` rule is appended so an
// empty/misconfigured list cannot lock out the operator.
//
// 等价于 RenderNftGroups(rs, nil)：分组引用没有分组表可展开时报错（不是
// 静默丢掉源条件——丢掉的后果是「只拦这 20 个网段」变成「拦所有人」）。
func RenderNft(rs []Rule) string {
	out, _ := RenderNftGroups(rs, nil)
	return out
}

// RenderNftGroups 渲染带分组引用的 ACL 规则集。
//
// 规则引用分组时，先在同一条链里定义命名集合（set），再用 `ip saddr @set`
// 匹配。集合必须定义在链内部或表内部——放在这里（链内）可以和规则写在
// 一起，删表重建（Apply 先 delete table）时不会残留悬空集合。
//
// 任何一条规则的引用解析失败都直接返回错误，不做部分渲染：半份规则集
// 下发下去，比一条都不下发更难排查。
func RenderNftGroups(rs []Rule, groups []netgroup.Group) (string, error) {
	// 先解析全部引用，收集需要定义的集合（同名只定义一次）。
	// srcSets[i] 是第 i 条规则要匹配的集合名列表。
	srcSets := make([][]string, len(rs))
	var defined []groupSet
	definedIdx := make(map[string]int)

	for i, r := range rs {
		if len(r.SrcGroups) == 0 {
			continue
		}
		if !r.Enabled {
			// 未启用的规则不渲染，它的引用也不该产生集合（否则会留下
			// 一个没人用的集合，看起来像配置泄漏）。
			continue
		}
		res := netgroup.ResolveRefs(groups, r.SrcGroups, netgroup.IPOnly)
		for _, rr := range res {
			if err := rr.Err(); err != nil {
				return "", fmt.Errorf("rule[%d] (name=%q): %w", i, r.Name, err)
			}
			if rr.MemberCount == 0 {
				return "", fmt.Errorf("rule[%d] (name=%q): 分组 %q 是空的，展开后规则会失去源条件（等于 match all）",
					i, r.Name, rr.Name)
			}
			name := netgroup.GroupID(rr.Kind, rr.Name)
			if !safeSetName(name) {
				return "", fmt.Errorf("rule[%d]: 分组 %q 无法生成合法的 nft 集合名", i, rr.Name)
			}
			srcSets[i] = append(srcSets[i], name)
			if _, ok := definedIdx[name]; ok {
				continue
			}
			definedIdx[name] = len(defined)
			defined = append(defined, groupSet{Name: name, Kind: rr.Kind, Members: rr.Members})
		}
	}

	var b bytes.Buffer
	// 绝不写 flush ruleset：Apply() 只删 table inet router_acl，全量 flush 会
	// 连带清掉 firewall/dpi/portal/portmap 等所有表，等于把整台机器的规则集
	// 干掉。也不需要任何占位 set —— 空集合字面量 {} 本身在 nft 里就是语法错误
	// （实测报 `syntax error, unexpected '}'``）。
	b.WriteString("table inet router_acl {\n")
	b.WriteString("    chain forward {\n")
	b.WriteString("        type filter hook forward priority filter;\n")
	for _, s := range defined {
		line, err := renderSet(s)
		if err != nil {
			return "", err
		}
		b.WriteString("        ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	for i, r := range rs {
		if !r.Enabled {
			continue
		}
		b.WriteString("        ")
		b.WriteString(renderRuleWithSets(r, srcSets[i]))
		b.WriteString("\n")
	}
	b.WriteString("        accept\n") // safety net: never drop-all (avoids self-lock)
	b.WriteString("    }\n")
	b.WriteString("}\n")
	return b.String(), nil
}

// renderSet 渲染一个命名集合定义。
//
// IP 分组用 `type ipv4_addr; flags interval`：分组条目可以写 CIDR，
// interval 是 nft 对「区间匹配」的必要标志，缺了 nft 会报
// "set type does not support intervals"。条目在 netgroup 里已经过校验
// （ParseIP / ParseCIDR），这里只负责拼文本。
func renderSet(s groupSet) (string, error) {
	switch s.Kind {
	case netgroup.KindIP:
		var v4 []string
		for _, m := range s.Members {
			norm, ok := normalizeACLAddr(m)
			if !ok {
				return "", fmt.Errorf("分组 %q 的条目 %q 不是合法地址", s.Name, m)
			}
			if strings.Contains(norm, ":") {
				// IPv6 条目：router_acl 表是 inet 族，但源匹配写的是
				// `ip saddr`（IPv4 专用）。混入 IPv6 会让匹配静默失效，
				// 所以整条拒绝而不是丢掉。
				return "", fmt.Errorf("分组 %q 含 IPv6 条目 %q：ACL 源匹配只支持 IPv4", s.Name, m)
			}
			v4 = append(v4, norm)
		}
		return fmt.Sprintf("set %s { type ipv4_addr; flags interval; elements = { %s } }",
			s.Name, strings.Join(v4, ", ")), nil
	default:
		return "", fmt.Errorf("分组 %q 的类型 %s 不支持作为 ACL 源地址", s.Name, s.Kind)
	}
}

// normalizeACLAddr 把单 IP 规整成原样、CIDR 规整成网络地址写法。
func normalizeACLAddr(s string) (string, bool) {
	if _, cidr, err := net.ParseCIDR(strings.TrimSpace(s)); err == nil && cidr != nil {
		return cidr.String(), true
	}
	if ip := net.ParseIP(strings.TrimSpace(s)); ip != nil {
		return ip.String(), true
	}
	return "", false
}

// renderRule renders a single rule's match+action, omitting empty fields.
//
// 每个字段都重新校验一次：渲染层不能假设调用方一定跑过 Validate。
// MAC 用 net.ParseMAC 规整（裸字符串带空格/换行会追加任意 nft 参数），
// IP 解析失败则直接丢弃——以前会渲染成字面 "<nil>"，让整份 nft 脚本
// 因为语法错误而加载失败（面板显示下发成功，实际一条都没生效）。
func renderRule(r Rule) string {
	return renderRuleWithSets(r, nil)
}

// renderRuleWithSets 渲染一条规则；srcSets 非空时用 `ip saddr @set` 替代
// 手填的 SrcIP 匹配（分组与手填源地址是二选一：同一规则里写两个 saddr
// 在 nft 里是 AND 语义，只会得到空集，界面上看不出为什么一条都没命中）。
func renderRuleWithSets(r Rule, srcSets []string) string {
	var parts []string
	if len(srcSets) > 0 {
		parts = append(parts, "ip saddr @"+srcSets[0])
	} else if r.SrcIP != "" {
		if _, cidr, err := net.ParseCIDR(r.SrcIP); err == nil && cidr != nil {
			parts = append(parts, "ip saddr "+cidr.String())
		} else if ip := net.ParseIP(r.SrcIP); ip != nil {
			parts = append(parts, "ip saddr "+ip.String())
		}
	}
	if r.DstIP != "" {
		if _, cidr, err := net.ParseCIDR(r.DstIP); err == nil && cidr != nil {
			parts = append(parts, "ip daddr "+cidr.String())
		} else if ip := net.ParseIP(r.DstIP); ip != nil {
			parts = append(parts, "ip daddr "+ip.String())
		}
	}
	proto := strings.ToLower(strings.TrimSpace(r.Proto))
	action := strings.ToLower(strings.TrimSpace(r.Action))
	if proto != "" && proto != "any" && validProtos[proto] {
		parts = append(parts, proto)
	}
	if r.DstPort > 0 {
		parts = append(parts, "dport "+strconv.Itoa(r.DstPort))
	}
	if r.SrcMAC != "" {
		if mac, err := net.ParseMAC(r.SrcMAC); err == nil {
			parts = append(parts, "ether saddr "+mac.String())
		}
	}
	if r.DstMAC != "" {
		if mac, err := net.ParseMAC(r.DstMAC); err == nil {
			parts = append(parts, "ether daddr "+mac.String())
		}
	}
	parts = append(parts, action)
	return strings.Join(parts, " ")
}

// Apply validates then atomically replaces the nft ruleset via stdin.
// `nft delete table inet router_acl` is run first (errors ignored: table may
// not exist on a fresh apply).
func Apply(r execx.Runner, rs []Rule) error {
	return ApplyGroups(r, rs, nil)
}

// ApplyGroups 是带分组表的 Apply：先展开分组引用再下发。
//
// 校验分三层，顺序不能调换：
//  1. Validate 结构校验（不需要分组表）；
//  2. netgroup.CheckRefs 校验每个引用：分组存在、是 IP 类型、非空；
//  3. RenderNftGroups 渲染（再次解析，保证渲染用的就是校验过的那份）。
//
// 第 2 步是必需的：不给分组表时，一条引用了分组的规则会被渲染成
// 「没有源条件」，也就是把「只拦这 20 个网段」静默放大成「拦所有人」。
func ApplyGroups(r execx.Runner, rs []Rule, groups []netgroup.Group) error {
	if err := Validate(rs); err != nil {
		return err
	}
	for i, rl := range rs {
		if len(rl.SrcGroups) == 0 {
			continue
		}
		if err := netgroup.CheckRefs(groups, rl.SrcGroups, netgroup.IPOnly); err != nil {
			return fmt.Errorf("rule[%d] (name=%q): %w", i, rl.Name, err)
		}
	}
	script, err := RenderNftGroups(rs, groups)
	if err != nil {
		return err
	}
	// Drop the existing table (ignore "table not found" / no-such errors).
	del := "nft delete table inet router_acl 2>/dev/null || true\n"
	_, _ = r.RunWithInput("nft", "nft", del)
	applyOut, applyErr := r.RunWithInput(script, "nft", "-f", "-")
	if applyErr != nil {
		return fmt.Errorf("nft apply failed: %v: %s", applyErr, applyOut)
	}
	return nil
}

// GroupRefs 返回规则列表里引用到的全部分组名（去重）。
// server 侧保存分组时用它做「被引用就不许删」的反向检查。
//
// 只返回名字不够：调用方还要告诉管理员「被谁引用」，所以用 netgroup.Ref
// 描述引用方，统一进 netgroup.CollectRefs 合并。
func GroupRefs(rs []Rule) []string {
	var names []string
	for _, r := range rs {
		names = append(names, r.SrcGroups...)
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
