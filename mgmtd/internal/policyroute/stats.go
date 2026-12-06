package policyroute

// 策略路由的「命中数」读取。
//
// 先说清楚读得到什么、读不到什么——这条链路决定了数据是不是真的：
//
//  1. 下发形态是 `ip rule add from <cidr> [to <cidr>] lookup <N> priority <P>`
//     （见 portmap.RenderCommands），**不是** nft 规则。内核的 RPDB 规则表
//     只有包数/字节数这对计数器，而且必须在建规则时就带 `counter` 关键字。
//     没声明 counter 的规则，`ip -s rule` 里根本不出现 packets/bytes 字段
//     （ParseIPRuleStats 对此返回 HasCounter=false，而不是 0）。
//  2. 本仓库当前**不下发 counter**，所以现网每条规则都读不到计数。这里不修
//     下发路径（portmap 不在本次改动范围），而是把这份「不确定」如实透出：
//     读不到 → Present=false，附 reason，绝不填 0。要真想有数，得在
//     RenderCommands 的 `ip rule add` 后加 ` counter`，再重新下发生效——那是
//     另一个改动。
//  3. 多条 ip rule 可能属于同一条策略（组展开成多个前缀，每个前缀一条），
//     命中数是这几条的**逐条目**数据，不求和冒充「这条策略命中了多少」：
//     同一组前缀里，内核只会命中第一条匹配的，求和会重复计数。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// IPRuleStat 是内核里一条 ip rule 的计数。
type IPRuleStat struct {
	Priority int    `json:"priority"`
	Lookup   int    `json:"lookup"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	// HasCounter 表示该规则在建的时候就带了 counter；反之 Packets/Bytes 一律无意义。
	HasCounter bool   `json:"has_counter"`
	Packets    uint64 `json:"packets"`
	Bytes      uint64 `json:"bytes"`
}

// ParseIPRuleStats 解析 `ip -j -s rule` 的输出。
//
// 关键点：iproute2 只在规则带 counter 时才输出 packets/bytes 字段
// （`ip rule add ... counter`）。字段缺失 → HasCounter=false，调用方据此
// 显示「无计数」而不是 0 包 0 字节。`lookup` 可能是表号或 "main"/"local"
// 这类名字，解析成数字失败时跳过——那不是本模块下发的规则。
func ParseIPRuleStats(out string) ([]IPRuleStat, error) {
	out = strings.TrimSpace(out)
	if out == "" {
		return nil, fmt.Errorf("ip -j -s rule 输出为空")
	}
	var raw []map[string]interface{}
	dec := json.NewDecoder(strings.NewReader(out))
	// UseNumber：iproute2 的计数是大整数，float64 超过 2^53 会丢精度，
	// 而且某些路径下会变成 1e+06 这种形态导致 ParseUint 失败。
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse ip -j -s rule: %w", err)
	}
	var stats []IPRuleStat
	for _, row := range raw {
		prio, ok := jsonInt(row["priority"])
		if !ok {
			continue
		}
		// iproute2 6.1 的 `ip -j -s rule` 输出里表号放在 "table"（数字），
		// 老版本/其它路径可能用 "lookup"。两个都认，表名（local/main）跳过。
		lookup, ok := jsonInt(row["lookup"])
		if !ok {
			lookup, ok = jsonInt(row["table"])
		}
		if !ok {
			// 表名（local/main/default）不是策略表，没有计数需求。
			continue
		}
		st := IPRuleStat{Priority: prio, Lookup: lookup}
		st.From = jsonStr(row["src"])
		st.To = jsonStr(row["dst"])
		// src/dst 的 "all" 等价于未指定，归一成空串便于和规则字段比对。
		if st.From == "all" {
			st.From = ""
		}
		if st.To == "all" {
			st.To = ""
		}
		pk, hasPk := jsonUint(row["packets"])
		by, hasBy := jsonUint(row["bytes"])
		if hasPk || hasBy {
			st.HasCounter = true
			st.Packets, st.Bytes = pk, by
		}
		stats = append(stats, st)
	}
	return stats, nil
}

// ReadIPRuleStats 读取当前内核规则计数。读失败返回 error 由调用方原样透出。
func ReadIPRuleStats(r execx.Runner) ([]IPRuleStat, error) {
	out, err := r.Run("ip", "-j", "-s", "rule")
	if err != nil {
		return nil, fmt.Errorf("ip -j -s rule: %w", err)
	}
	return ParseIPRuleStats(out)
}

// RuleHits 是「一条策略规则」的计数视图。
//
// 规则本身没有唯一 ID，store 里的顺序就是索引；前端按 priority 关联。
// Matched 列出这条规则在内核里对应的 ip rule 条目（组展开后会多于一条）。
type RuleHits struct {
	RuleIndex int          `json:"rule_index"`
	Priority  int          `json:"priority"`
	Table     int          `json:"table"`
	Matched   []IPRuleStat `json:"matched"`
	// Present 为 true 才代表 Packets/Bytes 有真实值。
	Present  bool   `json:"present"`
	Packets  uint64 `json:"packets"`
	Bytes    uint64 `json:"bytes"`
	Evidence string `json:"evidence,omitempty"` // Present=false 时说明为什么
}

// CollectRuleHits 把内核规则计数对齐到策略规则。
//
// runner 为 nil 表示不下发模式（测试环境），返回 reason=nil runner 的空结果，
// 每条规则 Present=false 并写明原因。
//
// 有计数的条目才计入 Packets/Bytes；只要有一个匹配条目没计数，整条规则的
// Present 就是 false —— 展示一个偏小的和比不展示更误导。另一种情况：内核里
// 一条都没匹配上（规则未下发），同样 Present=false，reason 说明。
func CollectRuleHits(rules []Rule, stats []IPRuleStat, statsErr error) []RuleHits {
	out := make([]RuleHits, len(rules))
	for i, rl := range rules {
		out[i] = RuleHits{RuleIndex: i, Priority: rl.Priority, Table: rl.Table, Matched: []IPRuleStat{}}
	}
	if statsErr != nil {
		for i := range out {
			out[i].Evidence = "读取内核规则计数失败：" + statsErr.Error()
		}
		return out
	}
	if len(stats) == 0 {
		for i := range out {
			out[i].Evidence = "内核里没有带计数的 ip rule（本系统下发时未声明 counter，或规则尚未下发）"
		}
		return out
	}
	for i, rl := range rules {
		for _, st := range stats {
			if st.Lookup != rl.Table || st.Priority != rl.Priority {
				continue
			}
			out[i].Matched = append(out[i].Matched, st)
		}
		if len(out[i].Matched) == 0 {
			out[i].Evidence = fmt.Sprintf("内核里没有 priority %d lookup %d 的规则（未下发或已被对账删除）", rl.Priority, rl.Table)
			continue
		}
		ok := true
		var pk, by uint64
		for _, st := range out[i].Matched {
			if !st.HasCounter {
				ok = false
				continue
			}
			pk += st.Packets
			by += st.Bytes
		}
		if !ok {
			out[i].Evidence = "内核规则未带 counter（ip rule 计数需在下发时声明 counter 才有），拿不到真实命中数"
			continue
		}
		out[i].Present = true
		out[i].Packets, out[i].Bytes = pk, by
	}
	return out
}

// RuleHitsTable 是给 handler 的便捷入口：读 + 对齐。
func RuleHitsTable(r execx.Runner, rules []Rule) ([]RuleHits, []string) {
	var errs []string
	var stats []IPRuleStat
	var err error
	if r == nil {
		err = fmt.Errorf("未配置命令执行器（aclApplier=nil），无法读取内核")
	} else {
		stats, err = ReadIPRuleStats(r)
	}
	if err != nil {
		errs = append(errs, err.Error())
	}
	return CollectRuleHits(rules, stats, err), errs
}

// RenderCountedCommand 把一条 `ip rule add ...` 命令改写成带 counter 的形态。
//
// 仅供「改下发路径」时使用（当前未启用）：`ip rule add ... counter` 之后，
// `ip -s rule` 才会出现 packets/bytes。已有规则无法原地加计数，必须 del 后
// 重加——因此这里只做渲染，不声称能改造存量规则。
func RenderCountedCommand(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) < 3 || fields[0] != "ip" || fields[1] != "rule" || fields[2] != "add" {
		return cmd
	}
	for _, f := range fields {
		if f == "counter" {
			return cmd
		}
	}
	return cmd + " counter"
}

// ---- JSON 宽松取值：iproute2 的 -j 输出里数字有时是字符串 ----

func jsonStr(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func jsonInt(v interface{}) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case json.Number:
		n, err := strconv.Atoi(t.String())
		return n, err == nil
	case string:
		n, err := strconv.Atoi(t)
		return n, err == nil
	}
	return 0, false
}

func jsonUint(v interface{}) (uint64, bool) {
	switch t := v.(type) {
	case float64:
		if t < 0 {
			return 0, false
		}
		return uint64(t), true
	case json.Number:
		n, err := strconv.ParseUint(t.String(), 10, 64)
		return n, err == nil
	case string:
		n, err := strconv.ParseUint(t, 10, 64)
		return n, err == nil
	}
	return 0, false
}
