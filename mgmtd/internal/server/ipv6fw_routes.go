package server

// IPv6 防火墙规则集：把地址组/端口组/规则渲染成 nft 文本并导出。
//
// 安全约束：本组端点只**生成**文本供人工审阅，绝不下发到内核——
// 与 /dpi/plan 同样的取舍：路由器上误下发一条 ip6tables 规则可能直接把自己锁在门外。

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"strconv"
)

func (s *Server) registerIPv6FwRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ipv6/firewall/plan", s.auth(s.handleIPv6FwPlan))
	mux.HandleFunc("POST /api/v1/ipv6/firewall/export", s.auth(s.handleIPv6FwExport))
	// w18-v6-frontend：v6 规则最小 CRUD。存储沿用既有 "firewall" 命名空间
	// （与 安全增强→防火墙规则 / GET/POST /api/v1/firewall/rules 同一份数据），
	// 渲染沿用既有 plan 逻辑（loadAllFwRules + expandIPv6FwRules）。
	mux.HandleFunc("GET /api/v1/ipv6/firewall/rules", s.auth(s.handleIPv6FwRulesList))
	mux.HandleFunc("POST /api/v1/ipv6/firewall/rules", s.auth(s.auditWrap("ipv6fw.rules.add", s.handleIPv6FwRuleAdd)))
	mux.HandleFunc("DELETE /api/v1/ipv6/firewall/rules/{id}", s.auth(s.auditWrap("ipv6fw.rules.delete", s.handleIPv6FwRuleDelete)))
}

// isV6FwRuleByExpansion 与 plan 页同判据：按展开后的 src/dst 判定一条中央
// 规则是否 IPv6 相关。模式规则（@device:… / @iface-prefix:…）的字面值不含
// ':'，必须展开后再判，否则会被漏掉。
func (s *Server) isV6FwRuleByExpansion(rl firewall.Rule) bool {
	derivatives, _ := expandFirewallPatterns([]firewall.Rule{rl}, s.resolveAddrs)
	for _, d := range derivatives {
		if isIPv6Rule(d.Src, d.Dst) {
			return true
		}
	}
	return false
}

// handleIPv6FwRulesList 列出中央防火墙规则库中的 IPv6 条目（含原始索引 id，
// 供删除用）。与 plan 页同一套过滤判据，展示集合一致。
func (s *Server) handleIPv6FwRulesList(w http.ResponseWriter, r *http.Request) {
	rawRules, comments := s.loadAllFwRules()
	items := make([]map[string]interface{}, 0)
	for i, rl := range rawRules {
		if !s.isV6FwRuleByExpansion(rl) {
			continue
		}
		cm := ""
		if i < len(comments) {
			cm = comments[i]
		}
		items = append(items, map[string]interface{}{
			"id":      i,
			"chain":   rl.Chain,
			"proto":   rl.Proto,
			"src":     rl.Src,
			"dst":     rl.Dst,
			"port":    rl.DPort,
			"action":  rl.Action,
			"jump":    rl.Jump,
			"comment": cm,
		})
	}
	writeJSON(w, 200, map[string]interface{}{
		"rules": items,
		"count": len(items),
		// 诚实标注：本组端点只改规则库（store），不在本页下发 nft。
		// 下发入口仍是 安全增强→防火墙规则 的整份保存（POST /api/v1/firewall/rules）。
		"applied": false,
		"note":    "读写中央防火墙规则库（与 安全增强→防火墙规则 同一份数据）；本页只改库不下发，下发请到 安全增强→防火墙规则 保存",
	})
}

// handleIPv6FwRuleAdd 新增一条 IPv6 规则：追加到中央规则库末尾（不动既有
// 索引），校验链/动作/协议白名单，且 src/dst 必须与 IPv6 相关（按展开判据
// 或模式表达式），防止把 v4 规则混进 v6 页。只落库，不下发。
func (s *Server) handleIPv6FwRuleAdd(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeJSON(w, 400, errBody(13984, "invalid rule body", "请求体不是合法 JSON: "+err.Error()))
		return
	}
	if _, ok := raw["rules"]; ok {
		// 误用整份替换端点形态：拒绝，避免一次请求清掉全部规则。
		writeJSON(w, 422, errBody(13984, "invalid rule body", "本端点只接受单条规则对象，不接受 {rules:[...]} 整份替换（防止误清整个规则库）"))
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		writeJSON(w, 400, errBody(13984, "invalid rule body", err.Error()))
		return
	}
	var req struct {
		Chain   string `json:"chain"`
		Proto   string `json:"proto"`
		Src     string `json:"src"`
		Dst     string `json:"dst"`
		DPort   string `json:"dport"`
		Action  string `json:"action"`
		Jump    string `json:"jump"`
		Comment string `json:"comment"`
	}
	if err := json.Unmarshal(b, &req); err != nil {
		writeJSON(w, 400, errBody(13984, "invalid rule body", err.Error()))
		return
	}
	req.Chain = strings.TrimSpace(req.Chain)
	req.Proto = strings.ToLower(strings.TrimSpace(req.Proto))
	req.Action = strings.ToLower(strings.TrimSpace(req.Action))
	switch req.Chain {
	case "input", "forward", "output":
	default:
		writeJSON(w, 422, errBody(13984, "invalid chain", "chain 仅支持 input/forward/output，收到 "+req.Chain))
		return
	}
	switch req.Proto {
	case "", "tcp", "udp":
	default:
		writeJSON(w, 422, errBody(13984, "invalid proto", "proto 仅支持 tcp/udp 或留空，收到 "+req.Proto))
		return
	}
	switch req.Action {
	case "accept", "drop", "reject":
	case "jump":
		if strings.TrimSpace(req.Jump) == "" {
			writeJSON(w, 422, errBody(13984, "jump target required", "action=jump 时必须提供 jump 目标链"))
			return
		}
	default:
		writeJSON(w, 422, errBody(13984, "invalid action", "action 仅支持 accept/drop/reject/jump，收到 "+req.Action))
		return
	}
	// 必须与 IPv6 相关：字面 v6 地址/CIDR，或模式表达式（展开后可能解析出 v6）。
	if !isIPv6Rule(req.Src, req.Dst) && !isFWPatternExpr(req.Src) && !isFWPatternExpr(req.Dst) {
		writeJSON(w, 422, errBody(13984, "not an ipv6 rule", "src/dst 需含 IPv6 地址/CIDR 或模式表达式（如 fd00:200:*、@device:<MAC>）"))
		return
	}
	rule := firewall.Rule{Chain: req.Chain, Proto: req.Proto, Src: req.Src, Dst: req.Dst, DPort: req.DPort, Action: req.Action, Jump: req.Jump, Comment: req.Comment}
	// 复用中央端点同款校验（带分组表），挡住语法/引用错误。
	expanded, _ := expandFirewallPatterns([]firewall.Rule{rule}, s.resolveAddrs)
	if err := firewall.ValidateGroups(expanded, s.loadGroups()); err != nil {
		writeJSON(w, 422, errBody(13984, "firewall validation failed", err.Error()))
		return
	}
	next := s.maxIndexedIndex("firewall", "chain", 2048) + 1
	if err := s.persistFwRuleAt(next, rule); err != nil {
		writeJSON(w, 500, errBody(13986, "store write failed", err.Error()))
		return
	}
	s.logAudit(r, "ipv6fw.rules.add", itoa(next), "ok", "chain="+rule.Chain+" src="+rule.Src+" dst="+rule.Dst)
	writeJSON(w, 200, map[string]interface{}{"ok": true, "id": next, "rule": rule, "applied": false,
		"note": "已写入规则库；下发请到 安全增强→防火墙规则 保存"})
}

// handleIPv6FwRuleDelete 删除一条规则（按原始索引 id）。只允许删 IPv6 条目
// （同 plan 展开判据），v4 规则必须回 安全增强 页管理，避免从 v6 页误删。
// 删除后尾部规则前移并清理最后一格（与中央整份保存同款幽灵清理）。
func (s *Server) handleIPv6FwRuleDelete(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(strings.TrimSpace(idStr))
	if err != nil || id < 0 {
		writeJSON(w, 400, errBody(13985, "invalid id", "规则 id 必须是非负整数，收到 "+idStr))
		return
	}
	rawRules, _ := s.loadAllFwRules()
	if id >= len(rawRules) {
		writeJSON(w, 404, errBody(13985, "rule not found", "规则 id "+itoa(id)+" 不存在"))
		return
	}
	if !s.isV6FwRuleByExpansion(rawRules[id]) {
		writeJSON(w, 422, errBody(13985, "not an ipv6 rule", "目标规则不是 IPv6 条目，请在 安全增强→防火墙规则 中管理"))
		return
	}
	remaining := make([]firewall.Rule, 0, len(rawRules)-1)
	remaining = append(remaining, rawRules[:id]...)
	remaining = append(remaining, rawRules[id+1:]...)
	oldMax := len(rawRules) - 1
	for i, rl := range remaining {
		if err := s.persistFwRuleAt(i, rl); err != nil {
			writeJSON(w, 500, errBody(13986, "store write failed", err.Error()))
			return
		}
	}
	// 尾部幽灵清理（与 handleSetFirewallRules 同款）。
	s.unsetIndexedFrom("firewall", len(remaining), oldMax,
		"chain", "src", "dst", "proto", "dport", "action", "jump", "comment")
	s.logAudit(r, "ipv6fw.rules.delete", itoa(id), "ok", "")
	writeJSON(w, 200, map[string]interface{}{"ok": true, "removed": id, "count": len(remaining)})
}

// persistFwRuleAt 把一条规则写到 "firewall" 命名空间的指定索引（8 个字段
// 与中央端点一一对应，comment 必写：不写会丢备注）。
func (s *Server) persistFwRuleAt(idx int, rule firewall.Rule) error {
	key := itoa(idx)
	pairs := map[string]string{
		"chain":   rule.Chain,
		"src":     rule.Src,
		"dst":     rule.Dst,
		"proto":   rule.Proto,
		"dport":   rule.DPort,
		"action":  rule.Action,
		"jump":    rule.Jump,
		"comment": rule.Comment,
	}
	for f, v := range pairs {
		if err := s.store.Set("firewall", key+"."+f, v); err != nil {
			return err
		}
	}
	return nil
}

// handleIPv6FwPlan 返回当前 IPv6 防火墙规则集的渲染计划（只生成，不下发）。
// 模式规则（fd00:200:*、@iface-prefix:…）先展开再按展开结果过滤 IPv6；
// 展示项保留模式原文，模式字段额外带 resolved_src/resolved_dst。
func (s *Server) handleIPv6FwPlan(w http.ResponseWriter, r *http.Request) {
	rawRules, comments := s.loadAllFwRules()
	filtered, warnings := s.expandIPv6FwRules(rawRules)
	if len(filtered) == 0 {
		writeJSON(w, 404, errBody(13903, "ipv6 firewall rules missing", "本机防火墙规则里没有 IPv6 条目（src/dst 都不含 IPv6 地址）"))
		return
	}
	ruleMaps := make([]map[string]interface{}, 0, len(rawRules))
	for i, rl := range rawRules {
		derivatives, _ := expandFirewallPatterns([]firewall.Rule{rl}, s.resolveAddrs)
		isV6 := false
		for _, d := range derivatives {
			if isIPv6Rule(d.Src, d.Dst) {
				isV6 = true
				break
			}
		}
		if !isV6 {
			continue
		}
		cm := ""
		if i < len(comments) {
			cm = comments[i]
		}
		item := map[string]interface{}{
			"chain":   rl.Chain,
			"proto":   rl.Proto,
			"src":     rl.Src,
			"dst":     rl.Dst,
			"port":    rl.DPort,
			"action":  rl.Action,
			"comment": cm,
		}
		if isFWPatternExpr(rl.Src) {
			addrs, _ := s.resolveAddrs(rl.Src)
			if addrs == nil {
				addrs = []string{}
			}
			item["resolved_src"] = addrs
		}
		if isFWPatternExpr(rl.Dst) {
			addrs, _ := s.resolveAddrs(rl.Dst)
			if addrs == nil {
				addrs = []string{}
			}
			item["resolved_dst"] = addrs
		}
		ruleMaps = append(ruleMaps, item)
	}
	nft, err := firewall.RenderNftablesGroups(filtered, s.loadGroups())
	note := "仅生成，不下发；请人工审阅后手动应用"
	if err != nil {
		nft = ""
		note = "渲染失败: " + err.Error()
	}
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":           false,
		"apply":             "manual",
		"rules":             ruleMaps,
		"nft":               nft,
		"rules_total":       len(ruleMaps),
		"resolved_warnings": warnings,
		"note":              note,
	})
}

// handleIPv6FwExport 导出为 nft / json 文本（只生成，不下发）。
func (s *Server) handleIPv6FwExport(w http.ResponseWriter, r *http.Request) {
	req := struct {
		Format string `json:"format"`
	}{}
	dec := json.NewDecoder(r.Body)
	_ = dec.Decode(&req)
	if req.Format == "" {
		req.Format = r.URL.Query().Get("format")
	}
	if req.Format == "" {
		req.Format = "nft"
	}
	// 参数校验必须排在任何状态读取之前：否则本机没有 IPv6 规则时，
	// 传个非法 format 会先撞上 13903「缺配置」，用户以为是配置问题，
	// 实际是自己写错了参数——两个错误互相掩盖。
	if req.Format != "nft" && req.Format != "json" {
		writeJSON(w, 422, errBody(13902, "invalid format", "format 仅支持 nft 或 json，收到 "+req.Format))
		return
	}
	rawRules, _ := s.loadAllFwRules()
	rules, warnings := s.expandIPv6FwRules(rawRules)
	if len(rules) == 0 {
		writeJSON(w, 404, errBody(13903, "ipv6 firewall rules missing", "本机防火墙规则里没有 IPv6 条目（src/dst 都不含 IPv6 地址）"))
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	switch req.Format {
	case "nft":
		nft, err := firewall.RenderNftablesGroups(rules, s.loadGroups())
		if err != nil {
			writeJSON(w, 500, errBody(13904, "render failed", err.Error()))
			return
		}
		// 解析警告以 nft 注释行附在文件头（不破坏可执行性）
		prefix := ""
		if len(warnings) > 0 {
			var sb strings.Builder
			sb.WriteString("# resolved_warnings:\n")
			for _, w := range warnings {
				sb.WriteString("# - " + w + "\n")
			}
			prefix = sb.String()
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=\"ipv6-firewall.nft\"")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(prefix + nft))
	case "json":
		b, _ := json.MarshalIndent(map[string]interface{}{
			"rules":             rules,
			"resolved_warnings": warnings,
		}, "", "  ")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=\"ipv6-firewall.json\"")
		w.WriteHeader(200)
		_, _ = w.Write(b)
	default:
		writeJSON(w, 422, errBody(13902, "invalid format", "format 仅支持 nft 或 json"))
	}
}

// loadAllFwRules 从本机配置读取全部防火墙规则（不过滤）及各自备注，与
// GET /api/v1/firewall/rules 读的是同一份 store 数据（"firewall" 命名空间索引形态）。
// IPv6 过滤改在展开模式之后做（见 expandIPv6FwRules）：模式规则的字面值不含 ':'
// 地址形态，按原文过滤会把 @device:… 这类规则漏掉。
func (s *Server) loadAllFwRules() ([]firewall.Rule, []string) {
	var rules []firewall.Rule
	var comments []string
	for i := 0; ; i++ {
		chain, err := s.store.Get("firewall", itoa(i)+".chain")
		if err != nil || chain == "" {
			break
		}
		proto, _ := s.store.Get("firewall", itoa(i)+".proto")
		dport, _ := s.store.Get("firewall", itoa(i)+".dport")
		action, _ := s.store.Get("firewall", itoa(i)+".action")
		src, _ := s.store.Get("firewall", itoa(i)+".src")
		dst, _ := s.store.Get("firewall", itoa(i)+".dst")
		jump, _ := s.store.Get("firewall", itoa(i)+".jump")
		comment, _ := s.store.Get("firewall", itoa(i)+".comment")
		rules = append(rules, firewall.Rule{
			Chain: chain, Src: src, Dst: dst, Proto: proto, DPort: dport,
			Action: action, Jump: jump, Comment: comment,
		})
		comments = append(comments, comment)
	}
	return rules, comments
}

// expandIPv6FwRules 先展开模式规则（expandFirewallPatterns），再按展开后的
// src/dst 过滤出 IPv6 条目。返回过滤结果与展开警告（可能为空切片）。
func (s *Server) expandIPv6FwRules(raw []firewall.Rule) ([]firewall.Rule, []string) {
	expanded, warnings := expandFirewallPatterns(raw, s.resolveAddrs)
	filtered := make([]firewall.Rule, 0, len(expanded))
	for _, r := range expanded {
		if isIPv6Rule(r.Src, r.Dst) {
			filtered = append(filtered, r)
		}
	}
	if warnings == nil {
		warnings = []string{}
	}
	return filtered, warnings
}

// loadIPv6FwRules 保留旧签名供 ipv6link_routes 等既有调用方使用：按原文过滤 IPv6
// （不展开模式）。新端点（plan/export）已改走 loadAllFwRules+expandIPv6FwRules。
func (s *Server) loadIPv6FwRules() ([]firewall.Rule, []string, string) {
	raw, comments := s.loadAllFwRules()
	var rules []firewall.Rule
	var cs []string
	for i, r := range raw {
		if !isIPv6Rule(r.Src, r.Dst) {
			continue
		}
		rules = append(rules, firewall.Rule{
			Chain: r.Chain, Src: r.Src, Dst: r.Dst, Proto: r.Proto, DPort: r.DPort,
			Action: r.Action, Jump: r.Jump,
		})
		cs = append(cs, comments[i])
	}
	if len(rules) == 0 {
		return nil, nil, "本机防火墙规则里没有 IPv6 条目（src/dst 都不含 IPv6 地址）"
	}
	return rules, cs, ""
}

// isIPv6Rule 判断一条规则是否属于 IPv6：src/dst 是 IPv6 地址或 IPv6 分组引用。
// 分组引用形如 "@group:名称"，名称里可能有 ':'，因此先把前缀剥掉再判地址。
func isIPv6Rule(src, dst string) bool {
	for _, v := range []string{src, dst} {
		v = strings.TrimSpace(v)
		if v == "" || strings.HasPrefix(v, "@") {
			continue
		}
		if strings.Contains(v, ":") {
			return true
		}
	}
	return false
}
