package server

// DHCP 自定义选项（Option 60/43/66/67/121…）的 HTTP 接口。
//
// 为什么单独一个文件：server.go 正被并行任务改动，在路由聚合处加一行会
// 冲突。本文件只提供注册函数，由 New() 里加一行挂上：
//
//	s.registerDHCPOptionsRoutes(s.mux)
//
// 存储：与 /dhcp/server、/dhcp/config、/dhcp/v6 同一个 store 键
// （dhcp/server 里的 ServerConfig JSON）。选项放在 ServerConfig.DHCPConfig.Options，
// 所以三个既有入口读回时都带着它，改完这里的列表也不会被别的页面保存一次清掉。
//
// 取值语义（与内嵌选项 3/6 的关系）：
//   - 用户可以覆盖内置的 3（网关）/ 6（DNS）：同 code 的 dhcp-option 行里
//     后出现的优先，自定义行渲染在内置行之后，所以以用户配置为准。
//     响应里的 overrides 字段会列出被覆盖的 code，不静默。
//   - Option 43 的原始格式是 TLV（子选项号+长度+数据）。前端通常直接给
//     十六进制 `01:02:0b:69:70:74:76`，用 type=hex 提交。

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// maxDHCPOptionsBody 是选项请求体上限。选项值本身 ≤254 字节，但页面可能
// 一次提交几十条（每个 tag 一组 60/43/66/67），64 KiB 足够且可以挡掉
// 上传大体积垃圾请求。
const maxDHCPOptionsBody = 64 << 10

// registerDHCPOptionsRoutes 挂载自定义选项端点。
//
//	GET  /api/v1/dhcp/options   读当前选项 + 渲染出的 dhcp-option= 行 + 内置覆盖情况
//	POST /api/v1/dhcp/options   整体替换选项列表（空数组 = 清空），校验后下发并持久化
//
// 写操作与 /dhcp/server 一样走 s.auth + s.auditWrap，并通过 dhcpApplier
// 真正写 /etc/dnsmasq.d/router-re.conf 并重启 dnsmasq（失败回滚）。
func (s *Server) registerDHCPOptionsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/dhcp/options", s.auth(s.handleGetDHCPOptions))
	mux.HandleFunc("POST /api/v1/dhcp/options",
		s.auth(s.auditWrap("dhcp.options.set", s.handleSetDHCPOptions)))
}

// dhcpOptionsReq 是 POST /dhcp/options 的请求体。
// 用指针是为了把「没提交 options」与「提交了空数组（清空）」区分开：
// 整体替换语义下，忘了带字段的多半是前端 bug，静默清空所有选项最坏
// （IPTV 机顶盒立刻不工作）。
type dhcpOptionsReq struct {
	Options *[]dhcp.DHCPOption `json:"options"`
}

// handleGetDHCPOptions 返回当前存储的选项、它们的 dnsmasq 行、以及覆盖情况。
func (s *Server) handleGetDHCPOptions(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.loadDHCPServerConfig()
	opts := cfg.Options
	lines := dhcp.RenderOptions(opts)
	writeJSON(w, 200, map[string]interface{}{
		"options":    opts,
		"count":      len(opts),
		"dnsmasq":    lines,
		"overrides":  dhcpOptionsOverrides(opts),
		"builtin":    builtinDHCPOptionCodes(),
		"configured": cfg.Interface != "",
	})
}

// handleSetDHCPOptions 整体替换选项列表。
//
// 流程与 /dhcp/server 保持一致：
//  1. 读当前配置（只改 Options，其余字段原样保留——选项页保存一次不能
//     把地址池、静态租约、v6 清掉）；
//  2. 合并后走完整 dhcp.ValidateConfig（不是只校验选项：Interface/Range/
//     租约也可能因历史数据变得不合法，下发一份坏配置会让 dnsmasq 起不来）；
//  3. 下发失败 -> 回滚 store 到上一版并返回 500；
//  4. 下发成功但持久化失败 -> 返回 500 并说明"重启后回退"，不报 applied:true。
func (s *Server) handleSetDHCPOptions(w http.ResponseWriter, r *http.Request) {
	if s.dhcpApplier == nil || s.dhcpApplier.R == nil {
		writeJSON(w, 500, errBody(10011, "dhcp runner not initialized", ""))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxDHCPOptionsBody+1))
	if err != nil {
		writeJSON(w, 422, errBody(12061, "read body failed", sanitizeErrDetail(err)))
		return
	}
	if len(body) > maxDHCPOptionsBody {
		writeJSON(w, 413, errBody(12060, "body too large",
			fmt.Sprintf("请求体超过 %d 字节", maxDHCPOptionsBody)))
		return
	}
	var req dhcpOptionsReq
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, 422, errBody(12062, "invalid body", sanitizeErrDetail(err)))
		return
	}
	if req.Options == nil {
		// 50413 专指「缺 options 字段」。与「选项值非法」(12042) 分开，
		// 前端据此提示"请求格式错误"而不是"选项填错了"。
		writeJSON(w, 422, errBody(50413, "missing options field",
			"请求体必须是 {\"options\": [...]}；清空请提交空数组"))
		return
	}
	// 快照：校验与下发之间请求体里的切片不会再变，但快照让"校验的值"
	// 与"写进配置的值"在类型上也明确是同一条。
	opts := dhcp.NewOptionsSnapshot(*req.Options)

	cur, _ := s.loadDHCPServerConfig()
	next := cur
	next.Options = append([]dhcp.DHCPOption(nil), opts...)

	// 只校验用户新提交的选项时，给出"第几项、哪个 code"的精确错误；
	// 再跑整份 ValidateConfig 兜住 Interface/地址池等历史问题。
	if verr := opts.Validate(); verr != nil {
		s.logAudit(r, "dhcp.options.set", cur.Interface, "fail", "validate: "+verr.Error())
		writeJSON(w, 422, errBody(12042, "dhcp option invalid", sanitizeErrDetail(verr)))
		return
	}
	if verr := dhcp.ValidateConfig(next); verr != nil {
		s.logAudit(r, "dhcp.options.set", cur.Interface, "fail", "validate: "+verr.Error())
		writeJSON(w, 422, errBody(12042, "dhcp option invalid", sanitizeErrDetail(verr)))
		return
	}

	// 下发到 dnsmasq。Applier.ApplyServer 内部：写 conf -> restart，
	// 失败自动把 conf 回滚到上一版。store 只在重启成功后写，避免
	// "磁盘上是新配置、进程里还是旧配置"。
	if applyErr := s.dhcpApplier.ApplyServer(next); applyErr != nil {
		s.logAudit(r, "dhcp.options.set", cur.Interface, "fail", "apply: "+applyErr.Error())
		writeJSON(w, 500, errBody(12043, "dhcp option apply failed", applyErr.Error()))
		return
	}

	b, merr := json.Marshal(next)
	if merr != nil {
		writeJSON(w, 500, errBody(12044, "persist failed", sanitizeErrDetail(merr)))
		return
	}
	if serr := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); serr != nil {
		// 已经重启成功（运行态是新配置），但磁盘上还是旧配置。如实报告，
		// 不返回 applied:true 让用户以为稳了。
		s.logAudit(r, "dhcp.options.set", cur.Interface, "fail", "persist: "+serr.Error())
		writeJSON(w, 500, map[string]interface{}{
			"code":    "12044",
			"message": "已下发到 dnsmasq，但持久化失败（重启后会回退）",
			"detail":  sanitizeErrDetail(serr),
			"applied": false,
		})
		return
	}

	s.logAudit(r, "dhcp.options.set", cur.Interface, "ok", fmt.Sprintf("%d options", len(opts)))
	writeJSON(w, 200, map[string]interface{}{
		"applied":   true,
		"count":     len(opts),
		"options":   next.Options,
		"dnsmasq":   dhcp.RenderOptions(next.Options),
		"overrides": dhcpOptionsOverrides(next.Options),
	})
}

// builtinDHCPOptionCodes 返回由地址池/网关/DNS 字段自动生成、用户还可以
// 用自定义选项覆盖的 code。3 = Gateway，6 = DNS。
func builtinDHCPOptionCodes() []int { return []int{3, 6} }

// dhcpOptionsOverrides 列出被自定义选项覆盖的内置 code（3/6）。
// 一个都不覆盖时返回空切片（不是 nil，方便 JSON 端直接 length 判断）。
func dhcpOptionsOverrides(opts []dhcp.DHCPOption) []int {
	out := []int{}
	for _, o := range opts {
		// 带 tag 的选项只发给打了标签的客户端，不构成"全局覆盖"。
		if o.Tag != "" {
			continue
		}
		if o.Code == 3 || o.Code == 6 {
			dup := false
			for _, x := range out {
				if x == o.Code {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, o.Code)
			}
		}
	}
	return out
}
