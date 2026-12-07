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
)

func (s *Server) registerIPv6FwRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ipv6/firewall/plan", s.auth(s.handleIPv6FwPlan))
	mux.HandleFunc("POST /api/v1/ipv6/firewall/export", s.auth(s.handleIPv6FwExport))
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
