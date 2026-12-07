package server

import (
	"net/http"
	"strings"
)

// IPv6 地址识别与模式解析（第 7 波预建桩）。
//
// 背景：家宽/动态 PD 场景下内网前缀会变，按写死的 IPv6 前缀做策略很快失效。
// 本文件提供两类能力，由 ipv6resolve.go（worker B）实现：
//   1. `*` 模糊模式：如 fd00:200:* 、2001:db8:*:* —— 按 hextet 通配匹配当前真实地址；
//   2. `@` 符号引用：如 @iface-prefix:br-lan、@device:<mac> —— 按接口/设备身份识别当前地址。
//
// 契约（冻结，C/D/E 三条 lane 按此签名编码，不要改名）：
//   - resolveExpr(expr) ResolveResult：单个表达式 → 具体地址/CIDR 列表 + 警告。
//     纯 CIDR（无 *、无 @）直接归一透传；解析不到返回空列表 + warning，绝不报错中断。
//   - resolveAddrs(addrs...)：批量版，跳过空块，给防火墙/QoS 的 src/dst 展开用。
//   - IsPatternExpr(s)：含 '*' 或 '@' 前缀开头即模式（决定要不要走识别层）。
//
// 错误码段：13951 resolve（参数非法等）。

const errIPv6Resolve = 13951

type ResolveResult struct {
	Expr     string   `json:"expr"`
	Resolved []string `json:"resolved"`
	Warnings []string `json:"warnings"`
}

// IsPatternExpr 判断一个地址表达式是否需要走识别层（模式或符号引用）。
func IsPatternExpr(s string) bool {
	s = strings.TrimSpace(s)
	return strings.Contains(s, "*") || strings.HasPrefix(s, "@")
}

// resolveExpr 把一个地址表达式解析成具体地址/CIDR 列表。
// 实现在 ipv6resolve.go：非模式透传；模式分支先懒启动看守器，再采集
// 候选并委托纯函数 resolveExprAgainst 解析。采集失败只给 warning，不中断。
func (s *Server) resolveExpr(expr string) ResolveResult {
	if !IsPatternExpr(strings.TrimSpace(expr)) {
		// 纯地址/纯 CIDR 原样透传：不采集候选，也不必启动看守器。
		return resolveExprAgainst(expr, resolveCand{})
	}
	s.ensureResolveWatcherStarted()
	cands, collectWarnings := s.collectResolveCandidates()
	res := resolveExprAgainst(expr, cands)
	if len(collectWarnings) > 0 {
		res.Warnings = append(append([]string{}, collectWarnings...), res.Warnings...)
	}
	return res
}

// resolveAddrs 批量解析：逐个 expr 解析后拼接去重，收集全部 warnings。
// 空结果自动跳过（调用方据此把规则展开成 0..N 条具体规则）。
func (s *Server) resolveAddrs(exprs ...string) ([]string, []string) {
	seen := map[string]bool{}
	var out, warnings []string
	for _, e := range exprs {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !IsPatternExpr(e) {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
			continue
		}
		r := s.resolveExpr(e)
		warnings = append(warnings, r.Warnings...)
		for _, v := range r.Resolved {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out, warnings
}

func (s *Server) registerIPv6ResolveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ipv6/resolve", s.auth(func(w http.ResponseWriter, r *http.Request) {
		expr := strings.TrimSpace(r.URL.Query().Get("expr"))
		if expr == "" {
			writeJSON(w, 422, errBody(errIPv6Resolve, "missing expr", "缺少 expr 查询参数，例如 ?expr=fd00:200:* 或 ?expr=@device:aa:bb:cc:dd:ee:ff"))
			return
		}
		writeJSON(w, 200, s.resolveExpr(expr))
	}))
	mux.HandleFunc("GET /api/v1/ipv6/resolve/candidates", s.auth(func(w http.ResponseWriter, r *http.Request) {
		// 候选清单实现在 ipv6resolve.go：collectResolveCandidates()
		writeJSON(w, 200, s.resolveCandidates())
	}))
	mux.HandleFunc("GET /api/v1/ipv6/resolve/status", s.auth(func(w http.ResponseWriter, r *http.Request) {
		// 看守器状态：变化次数 / 最近变化时间（秒）/ 最近一次采集的候选池大小。
		// 首次访问时懒启动看守器（与 resolveExpr 模式分支共用 sync.Once）。
		s.ensureResolveWatcherStarted()
		writeJSON(w, 200, map[string]interface{}{
			"changes":           resolveWatchChanges.Load(),
			"last_change_at":    resolveWatchLastChange.Load(),
			"candidates":        resolveWatchCount.Load(),
			"reapply_count":     resolveReapplyCount.Load(),
			"reapply_last_at":   resolveReapplyLastAt.Load(),
			"reapply_last_error": func() string {
				if v := resolveReapplyLastErr.Load(); v != nil {
					if s2, ok := v.(string); ok {
						return s2
					}
				}
				return ""
			}(),
		})
	}))
}

// resolveCandidates 返回当前识别层能看到的全部候选（接口地址/邻居/租约），
// 供前端做模糊选择下拉。实现在 ipv6resolve.go。
func (s *Server) resolveCandidates() map[string]interface{} {
	cands, warnings := s.collectResolveCandidates()
	return cands.toMap(warnings)
}
