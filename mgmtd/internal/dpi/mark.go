package dpi

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// MarkMask 是"应用限速"这条链路专用的 fwmark 位域（bit 17 + 低 7 位）。
//
// 打标与匹配必须用同一个位域、同一份掩码，原因有两层：
//
//  1. 净位：tc 的 fw 过滤器默认按全 32 位匹配（iproute2 f_fw.c 不传 mask 时
//     mask 缺省 0xFFFFFFFF，内核 cls_fw.c 的 fw_classify 做 `id = skb->mark &
//     head->mask`），而 skb->mark 上已经住着别的功能的位域：策略路由写
//     0x1000/0xff0000（见 wan/policy.go 的 `ip rule fwmark <mark> lookup`），
//     LB 写 0x80000/0xff0000。若这里打的是裸值（如 201）、HTB 也用裸值匹配，
//     任何同时带策略路由 mark 的包（mark=0x1000）都不会等于 201 —— 限速对这些
//     流静默失效。反过来，若改成裸值"或"上去，又会污染策略路由的 selector。
//     所以 DPI 位域只能取高位里别人不用的那一位，且匹配侧必须带掩码。
//
//  2. 可路由到 HTB：HTB 过滤挂在 egress。egress 上 `fw` 读的是 skb->priority，
//     而转发包重新入栈时优先级的唯一来源就是 conntrack 的 ct->mark（见内核
//     nf_conntrack_core.c resolve_normal_ct 的 `skb_dst(skb)->tclassid`），
//     本包自己的 skb->mark 在 egress 已经不可见。bit 17 落在 TC handle 的
//     minor 字段（bits 16-31）里、major 为 0，于是优先级被解释成 classid
//     `1:<mark&0xffff>`，可以直接指定 flowid 而不用挂 fw。数值上等价：
//     0x20000 | appMarkLo。
//
// 掩码必须同时覆盖低位标记值：内核匹配的是 `skb->mark & mask == id`，
// 掩码里缺一位，id 里那一位就会被"掩掉"（0x200c8 & 0x20000 = 0x20000 ≠
// 0x200c8），filter 永远命中不了。所以 MarkMask 必须与 MarkForApp 产出的
// 值逐位对齐（见下方常量），同时不碰策略路由/LB 占用的 0xff0000 与
// per-client 的 0x100。
// 位域布局（必须自洽，否则内核静默失配）：
//
//	bit 19  0x80000  LB 用（不归我们）
//	bit 17  0x20000  ← 我们：本位域在场标记（MarkBase）
//	bit 12  0x1000   策略路由用（不归我们）
//	bit 8-15 0x100   另一个 per-client 旧基址（已废弃，见下）
//	bit 0-7 0xff     ← 我们：规则编号（1-255，即 HTB class 1:N）
//
// 曾经写成 MarkMask=0x20100（不含低 8 位），理由写的是「掩码含低位会让
// 0x200ff|1 == 0x200ff|2」。那条推理是错的：它把"掩码值"和"mark 值"
// 混为一谈。`0x200ff` 这个**字面值**确实已经含满低 8 位，但正常产出的
// mark 是 `0x20000|编号`（如 0x200c8）。掩码 0x200FF 与它相与得到
// 0x200C8 本身，编号完整保留；而用 0x20100 相与得到 0x20000，编号被抹掉，
// 所有规则塌成同一个 id —— 这才是"永远命中不了"的真正原因。
//
// 因而不变量是：**mask 必须覆盖 base 与编号所在的全部位**，
// 且 `mark & mask == mark` 对每个产出的 mark 成立。
const (
	// MarkBase 是本位域的在场标记（bit 17），与 0x1000/0x80000 互不相交。
	MarkBase = 0x20000
	// MarkMask 覆盖 MarkBase 与编号位（bit 0-7）。tc fw 过滤器用
	// `handle <mark>/<MarkMask> fw`，内核做 `skb->mark & mask == id`。
	MarkMask = 0x200FF
	// markAppLo 是应用限速的默认编号起点。编号空间 1-255 与 per-client 共用：
	// 应用占 200-255（56 条），per-client 占 1-199（199 条），不重叠。
	markAppLo   = 200
	markAppBits = 0xff
)

// MarkForAppLo 返回应用限速的默认编号起点。per-client 的上限必须低于它，
// 否则同一个 mark 会同时代表一个终端和一个应用。
func MarkForAppLo() int { return markAppLo }

// ErrMarkOutOfRange 表示显式 mark 超出应用限速位域能表达的范围。
var ErrMarkOutOfRange = errors.New("app mark 超出可用位域（允许 1-255）")

// MarkForApp 计算第 i 条规则（i 为零基索引）在应用限速位域里的 fwmark。
// 显式配置的 Mark 优先；否则按位置编号。结果保证满足
// `mark & MarkMask == mark`，因此 HTB 的带掩码 filter 一定能匹配到它。
func MarkForApp(mark, i int) (int, error) {
	if mark <= 0 {
		id := markAppLo + i
		if id > markAppBits {
			return 0, ErrMarkOutOfRange
		}
		return MarkBase | id, nil
	}
	if mark > markAppBits {
		return 0, ErrMarkOutOfRange
	}
	// 只保留编号的低 8 位，再和 base 组合。这里绝不能用 MarkMask 做或
	// 运算——MarkMask 含 0xFF，或上去会让编号消失。
	return MarkBase | (mark & 0xFF), nil
}

// MustMarkForApp 是 MarkForApp 的错误上抛版本，供 validate() 已通过后的
// 渲染路径使用：调用点只需在 validate 里报错，渲染阶段不会再失败。
func MustMarkForApp(mark, i int) int {
	m, err := MarkForApp(mark, i)
	if err != nil {
		// 只在内部误用时触发；调用方（validate / 渲染入口）应先用错误版拦下。
		panic(err)
	}
	return m
}

// MarkWithinMask 报告 mark 是否落在本位域内，即 `mark & MarkMask == mark`
// 且带有 MarkBase。满足它的 mark 一定能被 `handle <mark>/<MarkMask> fw`
// 命中；不满足的说明混进了别人的位（0x1000/0x80000），应立即拒绝。
func MarkWithinMask(mark int) bool {
	// 判据是"mark 的每一位都在掩码内"，不是"mark 包含掩码的每一位"。
	//
	// 曾经写成 `mark&MarkMask == MarkMask`：那要求 mark 恰好等于 0x200FF，
	// 而正常产出的 mark 是 0x200C8（编号 200），于是每条规则都被判为越界
	// 而跳过 —— HTB 生成了 0 条 fw 过滤器，界面上"配了应用限速"却不生效。
	//
	// 内核匹配用的是 `skb->mark & mask == id`，所以真正需要保证的是
	// `mark & MarkMask == mark`：编号位不会被掩掉，而 LB/策略路由的
	// 0x80000/0x1000 等在掩码之外，不影响比较。
	return mark > 0 && mark&MarkBase == MarkBase && mark&MarkMask == mark
}

// AppMarkMinor 返回 mark 落在 TC handle minor 字段的部分（低 16 位）。
// 内核 rt_tos2priority 用 mark 的低半字填 minor、major 恒为 0，所以 egress
// 上的 tclass 分类器看到的 classid 恰好是 `1:<AppMarkMinor(mark)>`。
func AppMarkMinor(mark int) int { return mark & 0xffff }

// MarkRule describes an application-marking rule: match by protocol+dports,
// then either set an fwmark (for tc shaping) or drop the packet.
type MarkRule struct {
	App      string `json:"app"`       // 应用名，如 "netflix"
	Protocol string `json:"protocol"`  // "tcp" / "udp"
	DPorts   []int  `json:"dports"`    // 目标端口列表，可为空
	Mark     int    `json:"mark"`      // fwmark 值（mark/drop 动作使用）
	RateMbit int    `json:"rate_mbit"` // limit 时速率 Mbit
	RateMbps int    `json:"rate_mbps"` // alias
	Action   string `json:"action"`    // "mark" / "drop" / "limit"
}

func (r MarkRule) validate() error {
	if r.Protocol != "" && r.Protocol != "tcp" && r.Protocol != "udp" {
		return fmt.Errorf("invalid protocol %q (want tcp|udp)", r.Protocol)
	}
	if r.Action != "mark" && r.Action != "drop" && r.Action != "limit" {
		return fmt.Errorf("invalid action %q (mark|drop|limit)", r.Action)
	}
	if r.Action == "limit" && r.RateMbit <= 0 && r.RateMbps <= 0 {
		return fmt.Errorf("limit requires rate > 0")
	}
	// mark 超范围必须在渲染前报错：否则界面显示"已下发"，tc filter 却带着一个
	// 掩码匹配不上的 id，限速永远不生效。
	if _, err := MarkForApp(r.Mark, 0); err != nil {
		return fmt.Errorf("app %q: %w", r.App, err)
	}
	return nil
}

// RenderMarkNft renders the mark rules into nftables text under
// table inet router_dpi. Returns an error if any rule is invalid.
func RenderMarkNft(rules []MarkRule) (string, error) {
	for _, r := range rules {
		if err := r.validate(); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	b.WriteString("table inet router_dpi {\n")
	// The chain body must be multi-line: writing
	//   `chain classify { type filter hook forward priority mangle; }`
	// closes the chain on the same line, so every following rule lands at
	// the table's top level and nft rejects it ("syntax error, unexpected tcp").
	b.WriteString("  chain classify {\n")
	b.WriteString("    type filter hook forward priority mangle;\n")

	for i, r := range rules {
		var match string
		// nftables rejects `meta l4proto tcp tcp dport {...}` — the protocol
		// keyword already implies the L4 match. Use either `<proto> dport {...}`
		// or a bare `meta l4proto <proto>`, never both.
		switch {
		case len(r.DPorts) > 0 && (r.Protocol == "tcp" || r.Protocol == "udp"):
			parts := make([]string, 0, len(r.DPorts))
			for _, p := range r.DPorts {
				parts = append(parts, strconv.Itoa(p))
			}
			match = r.Protocol + " dport { " + strings.Join(parts, ", ") + " }"
		case r.Protocol != "":
			match = "meta l4proto " + r.Protocol
		}
		b.WriteString("    ")
		if match != "" {
			b.WriteString(match)
			b.WriteString(" ")
		}
		switch r.Action {
		case "drop":
			b.WriteString("drop\n")
		case "limit":
			// 注意：nft 的 `limit rate` 是"匹配限速"而非"执行限速"——超过阈值
			// 后只是不再命中，不会丢包。真正限速必须由 tc/HTB 按 fwmark 做整形，
			// 所以这里只打 mark，由 htb.LimitRulesToHTB 生成对应的类与 fw 过滤器。
			// mark 值必须走 MarkForApp：它保证 mark 落在 MarkMask 位域里，
			// 与 HTB 侧 `handle <mark>/0x200ff` 的匹配口径完全一致。
			b.WriteString(fmt.Sprintf("meta mark set %d\n", MustMarkForApp(r.Mark, i)))
		default: // mark
			if r.Mark > 0 {
				// 与 limit 同一个位域：MarkRulesForTC 生成的 fw 过滤器按
				// `handle <mark>/0x200ff` 匹配，两边都走 MarkForApp 才不会错位。
				b.WriteString(fmt.Sprintf("meta mark set %d\n", MustMarkForApp(r.Mark, i)))
			} else {
				b.WriteString("accept\n")
			}
		}
	}
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String(), nil
}

// ApplyMarks applies the mark rules via the runner: first delete the
// router_dpi table (ignore "not exist"), then feed the rendered rules.
func ApplyMarks(r execx.Runner, rules []MarkRule) error {
	if r == nil {
		return errors.New("nil runner")
	}
	// Delete table, ignoring "not exist" error (first apply).
	_, _ = r.Run("nft", "delete", "table", "inet", "router_dpi")
	rendered, err := RenderMarkNft(rules)
	if err != nil {
		return err
	}
	if rendered == "" {
		return nil
	}
	_, err = r.RunWithInput(rendered, "nft", "-f", "-")
	return err
}

// LimitRulesToHTB is implemented in internal/htb/htb.go and converts limit
// rules into an HTB Config (one class per limit rule, rate=ceil=RateMbit,
// prio 5). Use htb.LimitRulesToHTB(rules, iface, rootMbit).

// MarkRulesForTC generates tc filter commands that route marked flows to a
// classid. Each mark rule becomes: tc filter replace dev <dev> parent 1:
// protocol ip handle <mark>/<MarkMask> fw classid 1:<i>.
//
// 掩码不能省：缺了 `/0x20000` 时 iproute2 按全 32 位建 mask（f_fw.c 的 mask
// 缺省 0xFFFFFFFF），而 DPI 打上去的 mark 还可能带着策略路由的低字节，
// 裸值永远等不下来。
func MarkRulesForTC(rules []MarkRule) []string {
	cmds := []string{}
	// Deterministic base interface placeholder — caller replaces <dev>.
	dev := "eth0"
	for i, r := range rules {
		if r.Action != "mark" || r.Mark <= 0 {
			continue
		}
		if _, err := MarkForApp(r.Mark, i); err != nil {
			continue
		}
		cmds = append(cmds, fmt.Sprintf("tc filter replace dev %s parent 1: protocol ip handle %d/%#x fw classid 1:%d", dev, MustMarkForApp(r.Mark, i), MarkMask, i+1))
	}
	return cmds
}
