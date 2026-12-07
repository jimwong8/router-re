package server

// 策略路由规则的唯一存储层（按页面来源增量合并）。
//
// 这里修的是本次任务的核心：仓库里曾有两套策略路由各写各的 JSON 到同一个
// store key（policyroute / rules）——
//
//   - 「分流策略」页（RoutingPolicy.vue）经 /api/v1/routing/* 写 policyroute.Rule；
//   - 「端口映射」页的策略路由 tab（Network.vue）经 /api/v1/policyroute/* 写
//     portmap.Policy。
//
// 两边结构体字段名不同（from/to 对 src_cidr/dst_cidr），各自整片反序列化再
// 整片写回。A 存一次，B 读出来是一堆零值，B 一保存就把 A 的规则整片覆盖成
// 自己的那份——反之亦然。这不是并发竞争，是两条路径对同一份数据用了两种
// 互不兼容的结构。
//
// 修法：所有策略路由的读写都经过本文件，并按「规则来源」增量合并。
//
//  1. loadPolicyRules 是唯一读入口：先 policyroute.Migrate，把历史上两种形态
//     的 JSON 都认成 []policyroute.Rule（统一模型）；
//  2. savePolicyRules 是唯一写入口：落盘的永远是 []policyroute.Rule；
//  3. 每条规则带 Source（"routing" / "portmap"）。两条页面的 POST 都是「整集
//     替换本页规则的子集」：本页提交的规则替换掉存储里同 Source 的规则，另一
//     页 Source 的规则原样保留。于是无论谁保存，都不会冲掉对方的规则。
//
// 为什么按 Source 合并而不是「整集替换全部」：两个页面的 REPLACE 语义天然
// 只覆盖自己那一栏；把另一页的规则也一起替换掉，就会重现本次要修的覆盖问题。
//
// 下发沿用 portmap（真正实现过 ip rule + 对账的那一套）：Rule 经
// policyroute.ToPolicies 投影成 portmap.Policy；fwmark/iif 在投影时整批拒绝
// （见 stagePolicyRules），不会静默丢条件留下「匹配全部」的规则。

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

const (
	policyRulesSection = "policyroute"
	policyRulesOption  = "rules"
	policyTablesOption = "tables"
	// policyTableIfacesKey 必须与 wan_policyroute.go 的 prPolicyTableIfacesKey
	// 完全一致（同为 "policyroute/table_ifaces"，section="policyroute"），否则
	// WAN 断线切换读不到这份映射，切换会对不存在的默认路由发命令。
	policyTableIfacesKey = "policyroute/table_ifaces"

	// ruleSource* 标记一条规则来自哪一页。缺省（老数据）视为 routing——
	// 老分流页的 Rule 结构本就以 routing 为准；老端口映射页的规则迁移时带
	// src_cidr，迁移器会把它标成 portmap（见 policyroute.Migrate）。
	ruleSourceRouting = "routing"
	ruleSourcePortmap = "portmap"
)

// loadPolicyRules 读出统一模型的策略规则（含旧格式迁移）。
//
// 返回 error 只应是「落盘 JSON 根本不是数组」——那时不能当成空集合继续，否则
// 调用方按空集对账会把内核里的规则当成陈旧规则删掉。
func (s *Server) loadPolicyRules() ([]policyroute.Rule, error) {
	raw, err := s.store.Get(policyRulesSection, policyRulesOption)
	if err != nil {
		return nil, fmt.Errorf("读取 policyroute/rules 失败: %w", err)
	}
	if raw == "" {
		return []policyroute.Rule{}, nil
	}
	return policyroute.Migrate([]byte(raw))
}

// savePolicyRules 落盘统一模型。全部分支都必须走这里。
func (s *Server) savePolicyRules(rules []policyroute.Rule) error {
	if rules == nil {
		rules = []policyroute.Rule{}
	}
	b, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	return s.store.Set(policyRulesSection, policyRulesOption, string(b))
}

// policyTableIfaces 是「策略表 → 出口接口」的持久化映射。下发必须带上，否则
// RenderCommands 只加 `ip rule ... lookup N` 而不建默认路由，命中流量丢包。
func (s *Server) policyTableIfaces() map[int]string {
	raw, _ := s.store.Get(policyRulesSection, policyTableIfacesKey)
	bound := map[string]string{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &bound)
	}
	out := map[int]string{}
	for k, iface := range bound {
		tbl, err := strconv.Atoi(k)
		if err != nil || iface == "" {
			continue
		}
		out[tbl] = iface
	}
	return out
}

// mergePolicyTableIfaces 把本次带的 table→接口映射并入持久化映射（不整片替换：
// 整片替换会把另一页规则所在 table 的出口映射删掉，那条规则还在、但默认路由
// 不再被下发 = 黑洞）。
func (s *Server) mergePolicyTableIfaces(add map[int]string) (map[int]string, error) {
	if err := portmap.ValidateTableIfaces(add); err != nil {
		return nil, err
	}
	merged := s.policyTableIfaces()
	for tbl, iface := range add {
		if iface == "" {
			continue
		}
		merged[tbl] = iface
	}
	clean := map[string]string{}
	for tbl, iface := range merged {
		clean[strconv.Itoa(tbl)] = iface
	}
	b, _ := json.Marshal(clean)
	if err := s.store.Set(policyRulesSection, policyTableIfacesKey, string(b)); err != nil {
		return nil, err
	}
	return merged, nil
}

// stagePolicyRules 校验 + 归一化 + 投影成下发形态，但**不下发**。
//
// 关键：展开之后还必须过 policyroute.ToPolicies——它拒绝 fwmark/iif 规则。
// 只走 ExpandGroups 会把 fwmark 静默丢掉（ResolveGroups 只关心 from/to），
// 于是一条原本「只对打了 mark 的流量生效」的规则变成「匹配全部流量」，而界面
// 显示保存成功。
func (s *Server) stagePolicyRules(rules []policyroute.Rule) ([]policyroute.Rule, []portmap.Policy, []string, error) {
	if err := policyroute.ValidateRules(rules); err != nil {
		return nil, nil, nil, err
	}
	groups := s.loadGroups()
	normalized, warnings, err := policyroute.NormalizeRules(rules, groups)
	if err != nil {
		return nil, nil, nil, err
	}
	// 模式表达式（* 通配 / @iface: / @device:）下发时才识别展开成当前具体地址；
	// normalized 仍是落盘形态（保留模式原文），concrete 只用于下发。
	concrete, pw := s.expandPolicyPatterns(normalized)
	warnings = append(warnings, pw...)
	if _, err := policyroute.ToPolicies(concrete); err != nil {
		return nil, nil, nil, err // 「能否用 ip rule 表达」的硬校验
	}
	resolved, err := policyroute.ExpandGroups(concrete, groups)
	if err != nil {
		return nil, nil, nil, err
	}
	return normalized, resolved, warnings, nil
}

// applyPolicyRules 下发。runner 为 nil 表示只保存不下发（测试环境）。
//
// previous 是「本次保存之前，内核里可能有我们的哪些规则」——清空时必须给，
// 否则 ApplyPolicy 无从判断那些 live 规则归谁管，一条都不删。
func (s *Server) applyPolicyRules(resolved, previous []portmap.Policy, tableIfaces map[int]string) (bool, error) {
	if s.aclApplier == nil {
		return false, nil
	}
	if err := portmap.ApplyPolicyWithPrevious(s.aclApplier, resolved, previous, tableIfaces); err != nil {
		return false, err
	}
	return true, nil
}

// storedPolicyScope 把落盘规则转成"对账范围"，只保留 priority 与 table。
//
// 为什么不复用 ExpandGroups：对账只关心「哪些 priority/table 归我们管」，
// 与源/目的的具体前缀无关。之前用 ExpandGroups 有两个问题：
//   - 它对规则做分组展开和一堆校验，任何一条失败就整体返回错误，
//     而我们当时把错误吞成 nil → previous 为空 → 清空时一条都删不掉；
//   - 展开是 N×M 的笛卡尔积，对账根本用不上。
//
// 只填 ID/Table/Priority：StaleRulesWithPrevious 只用这三个字段构造
// tabs[priority][table] 的归属表。宁可少填字段，也不要因为展开失败
// 让"清空"失效 —— 那正是真机上 store 空了、内核还在按旧策略分流的成因。
func storedPolicyScope(rules []policyroute.Rule) []portmap.Policy {
	out := make([]portmap.Policy, 0, len(rules))
	for _, r := range rules {
		out = append(out, portmap.Policy{
			ID:       r.ID,
			Table:    r.Table,
			Priority: r.Priority,
		})
	}
	return out
}

// composeRules 把「本页提交的规则」与「另一页此前保存的规则」合成完整集合。
// 本页提交的每条规则改写为 source=mySource；另一页的规则保留原 source。
func composeRules(stored, submitted []policyroute.Rule, mySource string) []policyroute.Rule {
	out := make([]policyroute.Rule, 0, len(stored)+len(submitted))
	for _, r := range stored {
		if r.Source == mySource {
			continue // 本页这次整体替换掉了自己之前的规则
		}
		out = append(out, r)
	}
	for _, r := range submitted {
		r.Source = mySource
		out = append(out, r)
	}
	return out
}

// filterBySource 取出某一页的规则。
func filterBySource(rules []policyroute.Rule, source string) []policyroute.Rule {
	out := make([]policyroute.Rule, 0, len(rules))
	for _, r := range rules {
		if r.Source == source {
			out = append(out, r)
		}
	}
	return out
}

// replacePolicyRules 是两条页面共用的保存入口：把 submitted 视为「本页完整
// 规则集」，与另一页已有的规则合并后下发、落盘。source 决定覆盖哪一页。
//
// 顺序「先下发、后落盘」：下发失败时内核与 store 一起停在旧状态，不出现
// 「盘里有、内核没有」的漂移。
func (s *Server) replacePolicyRules(submitted []policyroute.Rule, tableIfaces map[int]string, source string) (applied bool, page []policyroute.Rule, warnings []string, err error) {
	// 先对本页提交校验一次，给出明确到「本页哪条」的错误。
	if _, _, _, err := s.stagePolicyRules(submitted); err != nil {
		return false, nil, nil, err
	}
	stored, err := s.loadPolicyRules()
	if err != nil {
		return false, nil, nil, err
	}
	full := composeRules(stored, submitted, source)
	// 合成后整体再校验：另一页的规则可能与本次提交的 priority 撞车。
	normalized, resolved, warnings, err := s.stagePolicyRules(full)
	if err != nil {
		return false, nil, nil, err
	}
	mergedIfaces, err := s.mergePolicyTableIfaces(tableIfaces)
	if err != nil {
		return false, nil, nil, err
	}
	// previous = 保存前内核里可能存在的规则（由旧 store 展开）。
	// 清空时必须传，否则对账找不到"我们上次下发过哪些 priority"，
	// 内核里的旧规则一条都删不掉 —— 界面显示已清空、实际还在分流。
	previous := storedPolicyScope(stored)
	applied, err = s.applyPolicyRules(resolved, previous, mergedIfaces)
	if err != nil {
		return false, nil, nil, err
	}
	if err := s.savePolicyRules(normalized); err != nil {
		return applied, nil, nil, err
	}
	// 回给本页的是「本页的规则」（归一化后），不是全量——前端只渲染自己那一栏。
	return applied, filterBySource(normalized, source), warnings, nil
}

// deletePolicyRuleFrom 从某一页的规则里按 ID（兜底按 priority）删一条，
// 保留另一页规则，整集重新下发。
//
// 按 ID 删：统一后 ID 是稳定标识。旧链接（DELETE /policyroute/rules/<priority>）
// 仍会带 priority，所以没命中 ID 时按 priority 兜底——只在本页范围内兜底，
// 避免把另一页同 priority 的规则误删。
func (s *Server) deletePolicyRuleFrom(id int, source string) (pageRules []policyroute.Rule, deleted, applied bool, err error) {
	all, err := s.loadPolicyRules()
	if err != nil {
		return nil, false, false, err
	}
	before := all // 删除前的全量，用来给对账提供"上次下发过哪些 priority"
	keep := make([]policyroute.Rule, 0, len(all))
	var victim *policyroute.Rule
	for i := range all {
		// ID 全局唯一，按 ID 删除跨两页都生效。
		if victim == nil && all[i].ID == id {
			victim = &all[i]
			continue
		}
		keep = append(keep, all[i])
	}
	if victim == nil {
		// 兜底：本页里按 priority 匹配。
		keep = keep[:0]
		for i := range all {
			if victim == nil && all[i].Source == source && all[i].Priority == id {
				victim = &all[i]
				continue
			}
			keep = append(keep, all[i])
		}
	}
	if victim == nil {
		return filterBySource(all, source), false, false, nil
	}
	normalized, resolved, _, serr := s.stagePolicyRules(keep)
	if serr != nil {
		return nil, false, false, fmt.Errorf("删除后剩余规则无法下发: %w", serr)
	}
	applied, aerr := s.applyPolicyRules(resolved, storedPolicyScope(before), s.policyTableIfaces())
	if aerr != nil {
		return nil, false, false, aerr
	}
	if err := s.savePolicyRules(normalized); err != nil {
		return nil, false, applied, err
	}
	return filterBySource(normalized, source), true, applied, nil
}

// policyRuleGroupRefs 返回规则集合引用到的全部 IP 分组名（去重），供
// objects.go 的 groupRefsInUse 做「被引用就不许删组」的反向检查。
func policyRuleGroupRefs(rules []policyroute.Rule) []string {
	ps := make([]portmap.Policy, 0, len(rules))
	for _, r := range rules {
		ps = append(ps, r.ToPolicy())
	}
	return portmap.PolicyGroupRefs(ps)
}

// normalizeRuleIDs 给缺 ID 的规则补号并在集合有改动时写回，保证 GET 视图里的
// ID 与后续 DELETE 能对上。
func (s *Server) normalizeRuleIDs(rules []policyroute.Rule) []policyroute.Rule {
	out, changed := policyroute.NormalizeIDs(rules)
	if changed {
		_ = s.savePolicyRules(out)
	}
	return out
}
