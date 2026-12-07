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
func (s *Server) handleIPv6FwPlan(w http.ResponseWriter, r *http.Request) {
	rules, comments, missing := s.loadIPv6FwRules()
	if missing != "" {
		writeJSON(w, 404, errBody(13903, "ipv6 firewall rules missing", missing))
		return
	}
	ruleMaps := make([]map[string]interface{}, 0, len(rules))
	for i, rl := range rules {
		cm := ""
		if i < len(comments) {
			cm = comments[i]
		}
		ruleMaps = append(ruleMaps, map[string]interface{}{
			"chain":   rl.Chain,
			"proto":   rl.Proto,
			"src":     rl.Src,
			"dst":     rl.Dst,
			"port":    rl.DPort,
			"action":  rl.Action,
			"comment": cm,
		})
	}
	nft, err := firewall.RenderNftables(rules)
	note := "仅生成，不下发；请人工审阅后手动应用"
	if err != nil {
		nft = ""
		note = "渲染失败: " + err.Error()
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":     false,
		"apply":       "manual",
		"rules":       ruleMaps,
		"nft":         nft,
		"rules_total": len(rules),
		"note":        note,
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
	rules, _, missing := s.loadIPv6FwRules()
	if missing != "" {
		writeJSON(w, 404, errBody(13903, "ipv6 firewall rules missing", missing))
		return
	}
	switch req.Format {
	case "nft":
		nft, err := firewall.RenderNftables(rules)
		if err != nil {
			writeJSON(w, 500, errBody(13904, "render failed", err.Error()))
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=\"ipv6-firewall.nft\"")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(nft))
	case "json":
		b, _ := json.MarshalIndent(rules, "", "  ")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=\"ipv6-firewall.json\"")
		w.WriteHeader(200)
		_, _ = w.Write(b)
	default:
		writeJSON(w, 422, errBody(13902, "invalid format", "format 仅支持 nft 或 json"))
	}
}

// loadIPv6FwRules 从本机配置读取 IPv6 防火墙规则。
//
// 规则的真身在 store 的 "firewall" 命名空间（索引形态 N.chain/N.src/...），
// 和 GET /api/v1/firewall/rules 读的是同一份数据——不是另开的 "ipv6/firewall_rules"。
// 之前读错命名空间，导致这个端点在任何机器上都只会返回「缺配置」。
//
// IPv6 的判定：src 或 dst 里出现 ':'（IPv4 与分组名 "@group:x" 都不含冒号地址形态，
// 但分组名本身可能带 ':' 前缀，所以先排除 "@group:" 开头再判）。
// 读不到规则返回 nil + 缺失说明，绝不凭空造规则。
func (s *Server) loadIPv6FwRules() ([]firewall.Rule, []string, string) {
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
		if !isIPv6Rule(src, dst) {
			continue
		}
		rules = append(rules, firewall.Rule{
			Chain: chain, Src: src, Dst: dst, Proto: proto, DPort: dport,
			Action: action, Jump: jump,
		})
		comments = append(comments, comment)
	}
	if len(rules) == 0 {
		return nil, nil, "本机防火墙规则里没有 IPv6 条目（src/dst 都不含 IPv6 地址）"
	}
	return rules, comments, ""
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
