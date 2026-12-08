package server

// DHCP 租约的扩展操作：一键回收（强制断开）与一键加入静态。
//
// 为什么单独一个文件：server.go 正在被并行任务改动，路由聚合处加一行
// s.registerDHCPLeaseRoutes(s.mux) 会跟它冲突。本文件只提供注册函数，
// 由调用方（New() 里像 s.gre()/s.iptv() 那样）加一行即可挂上：
//
//	s.registerDHCPLeaseRoutes(s.mux)
//
// 与同批的 dhcp_options_ext.go 用的是同一个约定（registerXxxRoutes(mux)）。
//
// 数据源与格式（审计用）：
//   - 租约行：dnsmasq 租约文件，每行 <过期unix秒> <MAC> <IP> <主机名|*> <客户端ID|*>，
//     默认 /var/lib/misc/dnsmasq.leases，经 dhcp.LeaseFilePath(s.dhcpApplier) 取实际路径。
//   - 静态保留：store 键 dhcp/server 里 ServerConfig.static_leases，
//     渲染成 dnsmasq 的 dhcp-host=<mac>,<ip>[,<hostname>]。

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// registerDHCPLeaseRoutes 挂载两个租约写操作端点。
//
// 全部走 s.auth + s.auditWrap，与既有 DHCP 端点一致：
//   - POST /api/v1/dhcp/leases/reclaim  强制断开一条租约
//   - POST /api/v1/dhcp/leases/static   从一条租约直接生成静态保留
func (s *Server) registerDHCPLeaseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/dhcp/leases/reclaim",
		s.auth(s.auditWrap("dhcp.lease.reclaim", s.handleReclaimDHCPLease)))
	mux.HandleFunc("POST /api/v1/dhcp/leases/static",
		s.auth(s.auditWrap("dhcp.lease.static", s.handleStaticFromDHCPLease)))
}

// reclaimReq 是回收请求体：给 mac 或 ip 至少一个。
type reclaimReq struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
}

// handleReclaimDHCPLease 处理 POST /api/v1/dhcp/leases/reclaim。
//
// 做两件真实生效的事：从租约文件删掉匹配行（路由器侧释放 IP），再 ip neigh del
// 清邻居表项。dnsmasq 不支持 DHCPFORCERENEW，客户端会在下次续租时才换地址——
// 响应里的 note / forced_renew 如实说明，不假装「已强制断开」。
func (s *Server) handleReclaimDHCPLease(w http.ResponseWriter, r *http.Request) {
	if s.dhcpApplier == nil {
		writeJSON(w, 500, errBody(12052, "dhcp applier not initialized", ""))
		return
	}
	var req reclaimReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10012, "invalid body", sanitizeErrDetail(err)))
		return
	}
	if req.MAC == "" && req.IP == "" {
		writeJSON(w, 422, errBody(12050, "missing mac or ip", "回收需要 mac 或 ip 定位租约"))
		return
	}
	res, err := dhcp.ReclaimLease(dhcp.LeaseFilePath(s.dhcpApplier), req.MAC, req.IP, s.dhcpApplier.R)
	if err != nil {
		s.logAudit(r, "dhcp.lease.reclaim", req.IP+"/"+req.MAC, "fail", err.Error())
		writeJSON(w, 500, errBody(12051, "reclaim lease failed", sanitizeErrDetail(err)))
		return
	}
	// 租约不存在不算服务端错误：返回 200 + lease_removed=false，前端据 note 提示。
	writeJSON(w, 200, map[string]interface{}{
		"ok":     res.LeaseRemoved,
		"result": res,
	})
}

// staticFromLeaseReq 是从租约生成静态保留的请求体。
type staticFromLeaseReq struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
}

// handleStaticFromDHCPLease 处理 POST /api/v1/dhcp/leases/static。
//
// 从租约行直接拼一条 dhcp-host，追加到 store 的 static_leases 后走既有
// 「整份 ServerConfig 下发」路径应用（ApplyServer + 失败回滚），前端不用手抄 MAC。
// 已存在同 MAC 的静态保留时幂等返回（不重复写、不重复重启 dnsmasq）。
func (s *Server) handleStaticFromDHCPLease(w http.ResponseWriter, r *http.Request) {
	if s.dhcpApplier == nil || s.dhcpApplier.R == nil {
		writeJSON(w, 500, errBody(10011, "dhcp runner not initialized", ""))
		return
	}
	var req staticFromLeaseReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10012, "invalid body", sanitizeErrDetail(err)))
		return
	}
	sl, err := dhcp.BuildStaticFromLease(req.MAC, req.IP, req.Hostname)
	if err != nil {
		writeJSON(w, 422, errBody(10017, "invalid lease for static binding", sanitizeErrDetail(err)))
		return
	}

	cfg, had := s.loadDHCPServerConfig()
	if !had {
		// 没有任何 DHCP 服务端配置时，生成的 dhcp-host 落进一个空地址池配置里
		// 不会真正生效（没有 dhcp-range 就没有 DHCP）。如实拒绝，不写一条
		// 看起来成功、实际不起作用的静态保留。
		writeJSON(w, 409, errBody(10018, "dhcp server not configured",
			"尚未配置 DHCP 服务端（地址池），静态保留不会生效；请先在 DHCP 服务端页配置地址池"))
		return
	}

	// 幂等：同 MAC 已存在 → 直接返回，不重复写、不重复重启 dnsmasq。
	for _, e := range cfg.StaticLeases {
		if dhcp.NormalizeMACForCompare(e.MAC) == dhcp.NormalizeMACForCompare(sl.MAC) {
			writeJSON(w, 200, map[string]interface{}{
				"applied":  false,
				"appended": false,
				"detail":   "该 MAC 已有静态保留，未重复添加",
				"static":   e,
				"config":   cfg,
			})
			return
		}
	}

	cfg.StaticLeases = append(cfg.StaticLeases, sl)
	if err := dhcp.ValidateConfig(cfg); err != nil {
		// 典型：租约 IP 落在动态池内，dnsmasq 不接受这种 dhcp-host。
		// 这是用户可修正的输入问题，返回 422 并把原因说清楚。
		s.logAudit(r, "dhcp.lease.static", sl.MAC, "fail", "validate: "+err.Error())
		writeJSON(w, 422, errBody(10019, "static binding rejected", sanitizeErrDetail(err)))
		return
	}

	prevRaw, _ := s.store.Get("dhcp", dhcpServerStoreKey)
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); err != nil {
		s.logAudit(r, "dhcp.lease.static", sl.MAC, "fail", "persist: "+err.Error())
		writeJSON(w, 500, errBody(10529, "persist failed", sanitizeErrDetail(err)))
		return
	}
	// 走 ApplyServer：它用 s.dhcpApplier.ConfPath（生产默认
	// /etc/dnsmasq.d/router-re.conf，测试可注入临时路径），并自带重启失败回滚。
	if applyErr := s.dhcpApplier.ApplyServer(cfg); applyErr != nil {
		// ApplyServer 已在内部回滚磁盘配置；这里把 store 也回滚，保持一致。
		if prevRaw != "" {
			_ = s.store.Set("dhcp", dhcpServerStoreKey, prevRaw)
		} else {
			_ = s.store.Set("dhcp", dhcpServerStoreKey, "")
		}
		s.logAudit(r, "dhcp.lease.static", sl.MAC, "fail", "apply: "+applyErr.Error())
		writeJSON(w, 500, errBody(10571, "dhcp apply failed", applyErr.Error()+"（配置已回滚）"))
		return
	}
	if _, berr := s.dhcpApplier.BackupLeasesOnce(""); berr != nil {
		s.logAudit(r, "dhcp.lease.static", sl.MAC, "warn", "leases backup: "+berr.Error())
	}
	s.logAudit(r, "dhcp.lease.static", sl.MAC, "ok", sl.IP)
	writeJSON(w, 200, map[string]interface{}{
		"applied":  true,
		"appended": true,
		"static":   sl,
		"config":   cfg,
		"dnsmasq":  cfg.RenderDnsmasq(),
	})
}
