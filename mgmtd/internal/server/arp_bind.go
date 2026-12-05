package server

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/acl"
)

// ARP / IP-MAC 绑定：查看在线终端（含未绑定）+ 一键批量绑定 / 解绑。
//
// 与 /api/v1/security/arp（sysctl 反欺骗）和 /api/v1/nac/neighbors（MAC 准入）
// 是三个不同概念，路由刻意分开挂在 /api/v1/arp/bindings 下。

// arpBindMaxPerRequest 是单次批量上限。终端表通常 < 1000 行，超过这个数
// 几乎一定是误操作（或者想拿端点当批量执行器）。
const arpBindMaxPerRequest = 512

type arpBindReq struct {
	Bindings []acl.Binding `json:"bindings"`
}

// arpBindReq 是 POST/DELETE /api/v1/arp/bindings 的请求体。
// DELETE 时 mac 字段被忽略。
func (s *Server) handleListArpBindings(w http.ResponseWriter, r *http.Request) {
	if s.aclApplier == nil {
		writeJSON(w, 503, errBody(10585, "no runner", ""))
		return
	}
	rows, err := acl.ListBindings(s.aclApplier)
	if err != nil {
		writeJSON(w, 500, errBody(10586, "arp bindings read failed", err.Error()))
		return
	}
	bound := 0
	for _, row := range rows {
		if row.Bound {
			bound++
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"bindings": rows,
		"count":    len(rows),
		"bound":    bound,
		"online":   len(rows) - bound,
	})
}

// handleBindArpBindings 批量绑定。语义：
//   - 请求体编译失败/为空 → 400/422
//   - 单条校验失败 → 只影响该条（ok=false + error），其余照常执行
//   - 全部失败 → 422（方便前端一眼看出整体没成功）；部分成功 → 200
func (s *Server) handleBindArpBindings(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeArpBindReq(w, r)
	if !ok {
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 503, errBody(10585, "no runner", ""))
		return
	}
	results := acl.BindMany(s.aclApplier, req.Bindings, arpBindMaxPerRequest)
	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		}
	}
	code := 200
	if okCount == 0 {
		code = 422
	}
	writeJSON(w, code, map[string]interface{}{
		"results": results,
		"ok":      okCount,
		"failed":  len(results) - okCount,
	})
}

// handleUnbindArpBindings 批量解绑。
func (s *Server) handleUnbindArpBindings(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeArpBindReq(w, r)
	if !ok {
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 503, errBody(10585, "no runner", ""))
		return
	}
	results := acl.UnbindMany(s.aclApplier, req.Bindings, arpBindMaxPerRequest)
	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		}
	}
	code := 200
	if okCount == 0 {
		code = 422
	}
	writeJSON(w, code, map[string]interface{}{
		"results": results,
		"ok":      okCount,
		"failed":  len(results) - okCount,
	})
}

// decodeArpBindReq 解析并做“形状”级校验（非空 / 条数上限）。
// 字段级校验（IP/MAC/iface 白名单）在 acl 包里逐条做，错误按条返回，
// 这样批量里一条坏数据不会让整批白跑。
func decodeArpBindReq(w http.ResponseWriter, r *http.Request) (arpBindReq, bool) {
	var req arpBindReq
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10583, "invalid body", err.Error()))
		return req, false
	}
	if len(req.Bindings) == 0 {
		writeJSON(w, 422, errBody(10584, "empty bindings", "bindings 数组不能为空"))
		return req, false
	}
	if len(req.Bindings) > arpBindMaxPerRequest {
		writeJSON(w, 422, errBody(10587, "too many bindings",
			"单次最多 512 条"))
		return req, false
	}
	return req, true
}
