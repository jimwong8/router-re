package policyroute

// CIDR 重叠冲突提示。
//
// 两条策略规则的源/目的前缀有交集、却指向不同的 table 时，谁先匹配谁赢
// （ip rule 按 priority 升序，同一 priority 下内核的次序不确定）。用户配出
// 这种组合多半是没意识到前一条已经把流量截走了——保存后「第二条不生效」，
// 界面却毫无提示。
//
// 语义对齐 iKuai：只提示，不拒绝。拒绝保存会让「暂时留一条停用的重叠规则」
// 这种正常操作也做不了，而真正的告警应该在用户看得见的地方。
//
// 全部用 net/netip：手写前缀比较必须自己处理「/24 与 /25 是否相交」「单 IP
// 是否在网段内」「v4 与 v6 不能相混」这些情况，写错一次就是误报或漏报。

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// OverlapWarning 是两条规则之间的冲突提示。
//
// 字段刻意用中文可读文本（Field/FromRule/ToRule），因为它是直接展示给用户
// 的；索引用 Rules[i] 的 i（0 基），前端加 1 即可对应界面行号。
type OverlapWarning struct {
	Field    string `json:"field"`      // "from" 或 "to"
	Rule     int    `json:"rule"`       // 前一条（priority 更小）的索引
	Peer     int    `json:"peer"`       // 后一条的索引
	CIDR     string `json:"cidr"`       // 前一条的该字段值
	PeerCIDR string `json:"peer_cidr"`  // 后一条的该字段值
	Table    int    `json:"table"`      // 前一条的 table
	PeerTbl  int    `json:"peer_table"` // 后一条的 table
	Message  string `json:"message"`
}

// overlapPrefixes 把一个字段值解析成前缀列表：单 IP 当成 /32 或 /128，
// 空串/非法值返回空列表（非法值由 ValidateRule 负责拒绝，这里只做展示）。
func overlapPrefixes(s string) []netip.Prefix {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		// Masked() 防止 10.0.0.5/24 这种主机位非零的写法被当成不同位串。
		return []netip.Prefix{p.Masked()}
	}
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap().WithZone("")
		return []netip.Prefix{netip.PrefixFrom(a, a.BitLen())}
	}
	return nil
}

// prefixesOverlap 判断两组前缀是否存在交集。netip.Prefix.Overlaps 已处理
// v4/v6 不同地址族（返回 false）与主机位，逐对比较即可。
//
// 注意 /0（0.0.0.0/0、::/0）**也照报**：它代表「不限定源/目的」，与任何
// 具体范围都确实抢流量——一条 `any → 8.8.8.8 table 100` 排在前面，后面的
// `192.168.10.0/24 → 8.8.8.8 table 200` 就永远不生效，这正是要提示的东西。
// 曾经想跳过 /0，但那与「from 留空 = 任意源也要报」自相矛盾。
func prefixesOverlap(a, b []netip.Prefix) (netip.Prefix, netip.Prefix, bool) {
	for _, pa := range a {
		for _, pb := range b {
			if pa.Overlaps(pb) {
				return pa, pb, true
			}
		}
	}
	return netip.Prefix{}, netip.Prefix{}, false
}

// sameRuleIdentity 判断两条规则是否同一 priority（同一 priority 的两条规则
// 在内核里次序不确定，也属于「谁赢谁输说不清」，照报）。
func DetectOverlaps(rules []Rule) []OverlapWarning {
	// 稳定排序副本：提示按「先匹配的规则」在前排列，索引仍指回原切片。
	idx := make([]int, len(rules))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		return rules[idx[i]].Priority < rules[idx[j]].Priority
	})

	var out []OverlapWarning
	for oi := 0; oi < len(idx); oi++ {
		i := idx[oi]
		for oj := oi + 1; oj < len(idx); oj++ {
			j := idx[oj]
			a, b := rules[i], rules[j]
			// 只有「指向不同表」的重叠才有害：同表的两条重叠规则把同一批流量
			// 送进同一张表，结果一样，提示只会淹没真正的问题。
			if a.Table == b.Table {
				continue
			}
			for _, dim := range []struct {
				name   string
				av, bv string
			}{
				{"from", a.From, b.From},
				{"to", a.To, b.To},
			} {
				pa, pb := overlapPrefixes(dim.av), overlapPrefixes(dim.bv)
				// 写错的前缀解析不出来：ValidateRule 会拒绝它，这里不拿它参与
				// 比较——把 garbage 当成「任意」会误报每一条。
				if (strings.TrimSpace(dim.av) != "" && len(pa) == 0) ||
					(strings.TrimSpace(dim.bv) != "" && len(pb) == 0) {
					continue
				}
				// 该维度两条都未指定 = 都是「任意」，不构成差异。
				if skipBothEmpty(dim.av, dim.bv) {
					continue
				}
				// 空表示「任意」：视作 0.0.0.0/0 + ::/0 参与比较。
				if len(pa) == 0 {
					pa = anyPrefixes()
				}
				if len(pb) == 0 {
					pb = anyPrefixes()
				}
				_, _, ok := prefixesOverlap(pa, pb)
				if !ok {
					continue
				}
				out = append(out, OverlapWarning{
					Field:    dim.name,
					Rule:     i,
					Peer:     j,
					CIDR:     dim.av,
					PeerCIDR: dim.bv,
					Table:    a.Table,
					PeerTbl:  b.Table,
					Message: fmt.Sprintf(
						"规则 #%d 与 #%d 的 %s 有重叠（%s ↔ %s），但去向不同（table %d vs %d）：priority %d 先匹配，后者可能不生效",
						i+1, j+1, dim.name,
						orAny(dim.av), orAny(dim.bv),
						a.Table, b.Table, a.Priority),
				})
			}
		}
	}
	return out
}

func fromEmpty(r Rule) bool {
	return strings.TrimSpace(r.From) == ""
}

// skipBothEmpty 判断某维度两条都未指定（都匹配全部）。
func skipBothEmpty(av, bv string) bool {
	return strings.TrimSpace(av) == "" && strings.TrimSpace(bv) == ""
}

// anyPrefixes 表示「任意地址」。
func anyPrefixes() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("::/0"),
	}
}

func orAny(s string) string {
	if strings.TrimSpace(s) == "" {
		return "任意"
	}
	return s
}
