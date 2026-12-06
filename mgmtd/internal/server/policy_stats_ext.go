package server

// 策略路由的「真数据」扩展：命中计数 + CIDR 重叠提示。
//
// 放在独立文件里（不改 server.go，那边有并行改动），路由由
// registerPolicyStatsRoutes(mux) 单独注册。
//
// 设计要点：
//   - 命中数只报内核里**读得到**的计数。下发形态是 `ip rule`，内核规则表
//     只有 counter，没有 I/O 字节统计的替身；当前下发路径不带 counter，
//     所以现网读不到。读不到就 present=false + reason，绝不返回 0 假装有数。
//   - 重叠提示直接挂在列表接口上（GET /api/v1/policyroute/rules 的规则数组里
//     加 warnings 字段），前端不必再拉一次；同时提供独立端点给旧页面。
//   - 不改 Rule 结构：Hits 字段保持不动，真数据走独立的 RuleHits 视图，
//     避免「读写同一个字段」的语义混乱（Hits 的写入方原本就不存在）。

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
)

// prRulesStoreKey 与 p11.go 的 prRulesKey 同值。
//
// 这里**必须**是裸 "rules"：store 的键是 (section, option) 两段，
// p11.go 用的是 Get/Set("policyroute", "rules")。之前这里写成
// "policyroute/rules"（把 section 也拼进 option 了），于是
// Get("policyroute","policyroute/rules") 永远读不到 —— 命中数端点
// 恒返回 0 条规则，看起来像"规则没下发"，实际是读错了键。
// 这与 DHCP 那次 "dhcp/server" → "server" 是同一个错误。
const prRulesStoreKey = "rules"

// loadPolicyRulesForStats 读落盘规则。读不到返回空集与错误说明（不吞）。
func (s *Server) loadPolicyRulesForStats() ([]policyroute.Rule, string) {
	raw, err := s.store.Get("policyroute", prRulesStoreKey)
	if err != nil {
		return nil, "读取策略规则失败：" + err.Error()
	}
	if raw == "" {
		return []policyroute.Rule{}, ""
	}
	// 只按 policyroute.Rule 解析：这是统一之后唯一的落盘形态（ID/Priority/
	// From/To/Table/Enabled）。历史 portmap.Policy 形态由 p11.go 的迁移负责，
	// 不在本文件里重复一套迁移逻辑。
	var rules []policyroute.Rule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, "解析策略规则失败：" + err.Error()
	}
	return rules, ""
}

// policyRuleWarnings 生成按规则索引分组的重叠提示。
// key 是规则在切片中的索引（0 基），value 为该规则相关的全部提示。
func policyRuleWarnings(rules []policyroute.Rule) map[string][]policyroute.OverlapWarning {
	warns := policyroute.DetectOverlaps(rules)
	if len(warns) == 0 {
		return map[string][]policyroute.OverlapWarning{}
	}
	out := map[string][]policyroute.OverlapWarning{}
	for _, w := range warns {
		a, b := itoa(w.Rule), itoa(w.Peer)
		out[a] = append(out[a], w)
		out[b] = append(out[b], w)
	}
	return out
}

// handlePolicyRuleWarnings 返回全部重叠提示（独立端点，供旧页面轮询）。
func (s *Server) handlePolicyRuleWarnings(w http.ResponseWriter, r *http.Request) {
	rules, loadErr := s.loadPolicyRulesForStats()
	overlaps := policyroute.DetectOverlaps(rules)
	body := map[string]interface{}{
		"warnings": overlaps,
		"count":    len(overlaps),
	}
	if loadErr != "" {
		body["load_error"] = loadErr
	}
	writeJSON(w, 200, body)
}

// handlePolicyStats 是「命中数」的权威端点。
//
// 返回每条规则的 RuleHits：present=true 才有真实 packets/bytes；
// 其余情况带 reason，前端应显示「—（原因）」而不是 0。
// 同时附 overlaps，让一次性拉取可用。
func (s *Server) handlePolicyStats(w http.ResponseWriter, r *http.Request) {
	rules, loadErr := s.loadPolicyRulesForStats()
	hits, readErrs := policyroute.RuleHitsTable(s.applier(), rules)
	overlaps := policyroute.DetectOverlaps(rules)

	body := map[string]interface{}{
		"rules":    rules,
		"count":    len(rules),
		"hits":     hits,
		"overlaps": overlaps,
		// 计数能力本身的状态：readable=false 时前端整列显示「不可用」，
		// 而不是逐行显示 0。
		"stats_readable": statsReadable(hits),
	}
	msgs := append([]string{}, readErrs...)
	if loadErr != "" {
		msgs = append(msgs, loadErr)
	}
	if len(msgs) > 0 {
		body["errors"] = msgs
	}
	writeJSON(w, 200, body)
}

func statsReadable(hits []policyroute.RuleHits) bool {
	if len(hits) == 0 {
		return false
	}
	for _, h := range hits {
		if h.Present {
			return true
		}
	}
	return false
}

// registerPolicyStatsRoutes 注册本文件的端点。由启动时在 mux 上调用；
// 不碰 server.go，避免与并行改动冲突。
func (s *Server) registerPolicyStatsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/policyroute/stats", s.auth(s.handlePolicyStats))
	mux.HandleFunc("GET /api/v1/policyroute/overlaps", s.auth(s.handlePolicyRuleWarnings))
}
