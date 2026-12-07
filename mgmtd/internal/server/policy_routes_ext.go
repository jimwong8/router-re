package server

// 策略路由路由注册与 handler（两套页面合并后的唯一入口）。
//
// registerPolicyRoutes 由主控统一调用（本文件不碰 server.go）。它注册的路径
// 是「分流策略」页（RoutingPolicy.vue）和「端口映射」页策略路由 tab
// （Network.vue）正在用的那几条——两个页面现在写的是同一份规则集合，存储层
// 见 policy_store_ext.go。
//
// 合并前的问题（本次修复的对象）：两组端点各自按自己的结构体读写同一个
// store key（policyroute / rules）。「分流策略」页写 policyroute.Rule，
// 「端口映射」页写 portmap.Policy，字段名不同（from/to 对 src_cidr/dst_cidr），
// 谁保存一次，另一方读出来就是一堆零值，再保存就把对方整片覆盖。现在所有
// 端点都经过 loadPolicyRules / savePolicyRules，落盘的永远是 []policyroute.Rule。
//
// /api/v1/routing/rules 与 /api/v1/policyroute/rules 都是「全量替换同一集合」，
// 区别只在外壳字段名：policyroute 额外接受旧前端的 {"policies":[...]}。
//
// 注：分流策略页原有的两个 handler（handleGetPolicyRules / handleSetPolicyRules）
// 定义在 p11.go，本次已改成调用同一个存储层，这里不重复定义。

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

// registerPolicyRoutes 注册策略路由相关路由。
//
// 幂等性由主控保证：Go 1.22+ 对同一 pattern 重复注册会 panic。如果主控仍保留
// 着旧的同名注册，这里能立刻暴露出来，而不是出现两条不同 handler 抢同一路径
// ——后者会让「改了 A 页、B 页还是旧逻辑」这种问题悄悄回来。
func (s *Server) registerPolicyRoutes(mux *http.ServeMux) {
	// 分流策略页（RoutingPolicy.vue）
	mux.HandleFunc("GET /api/v1/routing/tables", s.auth(s.handleGetPolicyTablesExt))
	mux.HandleFunc("POST /api/v1/routing/tables", s.auth(s.auditWrap("routing.tables.set", s.handleSetPolicyTablesExt)))
	mux.HandleFunc("GET /api/v1/routing/rules", s.auth(s.handleGetPolicyRulesExt))
	mux.HandleFunc("POST /api/v1/routing/rules", s.auth(s.auditWrap("routing.rules.set", s.handleSetPolicyRulesExt)))

	// 端口映射页策略路由 tab（Network.vue）——同一份规则集合
	mux.HandleFunc("GET /api/v1/policyroute/rules", s.auth(s.handleGetPolicyRouteRulesExt))
	mux.HandleFunc("GET /api/v1/policyroute/hits", s.auth(s.handleGetPolicyRouteHitsExt))
	mux.HandleFunc("POST /api/v1/policyroute/rules", s.auth(s.auditWrap("policyroute.apply", s.handleSetPolicyRouteRulesExt)))
	mux.HandleFunc("DELETE /api/v1/policyroute/rules/{id}", s.auth(s.auditWrap("policyroute.apply", s.handleDeletePolicyRouteRuleExt)))
}

// ---------- 路由表（另一份 key：policyroute/tables） ----------

// handleGetPolicyTablesExt 返回策略路由表 + 渲染预览。
func (s *Server) handleGetPolicyTablesExt(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get(policyRulesSection, policyTablesOption)
	tables := []policyroute.Table{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &tables)
	}
	rendered := map[int][]string{}
	for _, t := range tables {
		rendered[t.ID] = policyroute.RenderTableRoutes(t)
	}
	writeJSON(w, 200, map[string]interface{}{"tables": tables, "count": len(tables), "rendered": rendered})
}

// handleSetPolicyTablesExt 全量替换路由表。
//
// 空数组是全量替换语义（会清空所有表），必须显式 confirm:true，与
// timeschedule 对齐：误发空 body 就静默清空配置的风险太高。
func (s *Server) handleSetPolicyTablesExt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tables  []policyroute.Table `json:"tables"`
		Confirm bool                `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 422, errBody(10316, "invalid body", err.Error()))
		return
	}
	if len(body.Tables) == 0 && !body.Confirm {
		writeJSON(w, 422, errBody(10318, "tables must not be empty",
			"to clear all policy routing tables, send {\"tables\":[],\"confirm\":true}"))
		return
	}
	for i, t := range body.Tables {
		if err := policyroute.ValidateTable(t); err != nil {
			writeJSON(w, 422, errBody(10317, "invalid table", "tables["+strconv.Itoa(i)+"] "+t.Name+": "+err.Error()))
			return
		}
	}
	b, _ := json.Marshal(body.Tables)
	if err := s.store.Set(policyRulesSection, policyTablesOption, string(b)); err != nil {
		writeJSON(w, 500, errBody(10323, "保存失败", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"tables": body.Tables, "count": len(body.Tables)})
}

// ---------- 规则：分流策略页 ----------

// handleGetPolicyRulesExt 统一规则集 + 展开后的内核命令预览。
func (s *Server) handleGetPolicyRulesExt(w http.ResponseWriter, r *http.Request) {
	rules, err := s.loadPolicyRules()
	if err != nil {
		writeJSON(w, 500, errBody(10322, "读取策略规则失败", err.Error()))
		return
	}
	rules = s.normalizeRuleIDs(rules)
	resp := map[string]interface{}{
		"rules":    rules,
		"count":    len(rules),
		"overlaps": policyroute.DetectOverlaps(rules),
	}
	// 预览必须与下发同口径：模式表达式（* / @）先按当前真实地址展开再渲染，
	// 否则 rendered 里会出现 `ip rule add from 2409:*` 这类根本下发不出去的假命令，
	// 用户会把预览当真去排障。展开为空的规则不进预览（与 stagePolicyRules 一致），
	// warnings 带回让界面知道哪条当前没生效。
	concrete, pw := s.expandPolicyPatterns(rules)
	if len(pw) > 0 {
		resp["pattern_warnings"] = pw
	}
	resolved, rerr := policyroute.ExpandGroups(concrete, s.loadGroups())
	if rerr != nil {
		// 展开失败（引用的分组被删了 / 规则带 fwmark 这类表达不了的字段）时
		// 退回逐条空渲染，并把原因带给界面——不能吞掉整个列表，否则用户看不到
		// 自己配的规则，也就无从修改。
		rendered := make([]string, 0, len(rules))
		for _, rl := range rules {
			rendered = append(rendered, policyroute.RenderRule(rl))
		}
		resp["rendered"] = rendered
		resp["render_error"] = rerr.Error()
		writeJSON(w, 200, resp)
		return
	}
	tableIfaces := s.policyTableIfaces()
	rendered := make([]string, 0, len(resolved))
	for _, p := range resolved {
		rendered = append(rendered, portmap.RenderCommands([]portmap.Policy{p}, tableIfaces)...)
	}
	resp["rendered"] = rendered
	writeJSON(w, 200, resp)
}

// handleSetPolicyRulesExt 分流策略页整集替换。
func (s *Server) handleSetPolicyRulesExt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules   []policyroute.Rule `json:"rules"`
		Confirm bool               `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 422, errBody(10318, "invalid body", err.Error()))
		return
	}
	// 空数组 = 清空本页规则（同端口映射页）。confirm 保留兼容，但不再强制：
	// 强制一个 confirm 字段只是让「清空」多一步，前端漏传就变回「删不掉」。
	_ = body.Confirm

	applied, page, warnings, err := s.replacePolicyRules(body.Rules, nil, ruleSourceRouting)
	if err != nil {
		writeJSON(w, 422, errBody(10319, "invalid rule", err.Error()))
		return
	}
	resp := map[string]interface{}{
		"rules": page, "count": len(page),
		"applied": applied, "warnings": warnings,
	}
	if !applied && s.aclApplier != nil {
		resp["error"] = "下发失败：内核执行出错"
	}
	writeJSON(w, 200, resp)
}

// ---------- 规则：端口映射页 ----------

// handleGetPolicyRouteRulesExt 同一份规则集 + 内核实时 ip rule。
func (s *Server) handleGetPolicyRouteRulesExt(w http.ResponseWriter, r *http.Request) {
	rules, err := s.loadPolicyRules()
	if err != nil {
		writeJSON(w, 500, errBody(10322, "读取策略规则失败", err.Error()))
		return
	}
	rules = s.normalizeRuleIDs(rules)
	live := []map[string]string{}
	if s.aclApplier != nil {
		if out, lerr := s.aclApplier.Run("ip", "-j", "rule", "show"); lerr == nil {
			var raw []map[string]interface{}
			if json.Unmarshal([]byte(out), &raw) == nil {
				for _, m := range raw {
					row := make(map[string]string, len(m))
					for k, v := range m {
						row[k] = strings.TrimSpace(strings.Trim(fmtCanon(v), `"`))
					}
					live = append(live, row)
				}
			}
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"rules":    rules,
		"count":    len(rules),
		"policies": rules, // 旧前端（Network.vue）读这个键，取自同一份规则
		"live":     live,
	})
}

// handleGetPolicyRouteHitsExt 命中计数，按 priority 关联（前端就是这么关联的）。
func (s *Server) handleGetPolicyRouteHitsExt(w http.ResponseWriter, r *http.Request) {
	rules, err := s.loadPolicyRules()
	if err != nil {
		writeJSON(w, 500, errBody(10322, "读取策略规则失败", err.Error()))
		return
	}
	hits, errs := policyroute.RuleHitsTable(s.aclApplier, rules)
	out := make([]map[string]interface{}, 0, len(rules))
	for i, rl := range rules {
		entry := map[string]interface{}{"rule": rl, "priority": rl.Priority, "hits": rl.Hits}
		if i < len(hits) {
			entry["present"] = hits[i].Present
			entry["packets"] = hits[i].Packets
			entry["bytes"] = hits[i].Bytes
			if hits[i].Evidence != "" {
				entry["evidence"] = hits[i].Evidence
			}
		}
		out = append(out, entry)
	}
	writeJSON(w, 200, map[string]interface{}{"hits": out, "count": len(out), "errors": errs})
}

// handleSetPolicyRouteRulesExt 端口映射页整集替换。
//
// 兼容两种请求体：
//
//	{"rules":[{统一 Rule}]}                    新写法
//	{"policies":[{portmap.Policy}],"table_ifaces":{"100":"eth1"}}
//	                                           旧写法（Network.vue 现状）
//
// 旧写法的 policies 先迁移成统一 Rule 再落盘——「端口映射页保存一次，
// 分流策略页的规则消失」不再发生：两页读写的是同一份 []policyroute.Rule。
func (s *Server) handleSetPolicyRouteRulesExt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules       []policyroute.Rule `json:"rules"`
		Policies    []portmap.Policy   `json:"policies"`
		TableIfaces map[string]string  `json:"table_ifaces"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, errBody(10120, "invalid body", err.Error()))
		return
	}
	rules := body.Rules
	if len(rules) == 0 && len(body.Policies) > 0 {
		rules = make([]policyroute.Rule, len(body.Policies))
		for i, p := range body.Policies {
			rules[i] = policyroute.FromPolicy(p)
		}
	}
	// 空数组 = 清空本页规则，不是错误。
	//
	// 配置类接口里 `len(x)==0 → 400/422` 默认就是错的：「空」是一个合法且有
	// 意义的撤销指令，用户点「保存」把规则全删掉，服务器却回「至少要有一条」，
	// 于是永远删不掉。这与 /dpi/rules、/htb、/qos/client-limits 是同一类问题
	// （本项目里已出现第五次）。
	//
	// 增量合并保证另一页的规则不受影响：composeRules 只替换 Source==本页 的子集。

	// table_ifaces 的键在 JSON 里只能是字符串，转成 int 后交给
	// mergePolicyTableIfaces 校验接口名——名字会拼进 ip route 命令再被重新
	// 分词成 argv，带空格就能追加任意参数。
	addIfaces := make(map[int]string, len(body.TableIfaces))
	for k, v := range body.TableIfaces {
		tbl, err := strconv.Atoi(k)
		if err != nil {
			writeJSON(w, 422, errBody(10121, "validation failed", "table_ifaces 的键必须是表号, got "+k))
			return
		}
		addIfaces[tbl] = v
	}
	applied, page, warnings, err := s.replacePolicyRules(rules, addIfaces, ruleSourcePortmap)
	if err != nil {
		writeJSON(w, 422, errBody(10121, "validation failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":  applied,
		"rules":    page,
		"policies": page, // 旧前端读这个键
		"warnings": warnings,
	})
}

// handleDeletePolicyRouteRuleExt 按 ID 删一条（兼容按 priority 兜底——旧端口
// 映射页的 DELETE 路径参数就是 priority）。
func (s *Server) handleDeletePolicyRouteRuleExt(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, 400, errBody(10123, "bad policy id", idStr))
		return
	}
	rules, deleted, applied, derr := s.deletePolicyRuleFrom(id, ruleSourcePortmap)
	if derr != nil {
		writeJSON(w, 500, errBody(10125, "policy delete failed", derr.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"deleted":  deleted,
		"applied":  applied,
		"rules":    rules,
		"policies": rules,
	})
}

// fmtCanon 把 iproute2 -j 输出里的数字/字符串统一成字符串形式。
// 优先级/表号在 JSON 里是 float64，对整数值走 FormatInt，保证和 ip rule 的
// 显示一致（避免 1e+06 之类科学计数法）。
func fmtCanon(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
