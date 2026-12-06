package server

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

// htbStoreKey 保存最近一次配置，供 GET 回显与再次 apply。
const htbStoreKey = "htb/config"

// GET /api/v1/htb/config
func (s *Server) handleGetHTBConfig(w http.ResponseWriter, r *http.Request) {
	s.htbMu.Lock()
	defer s.htbMu.Unlock()
	raw, _ := s.store.Get("htb", htbStoreKey)
	if raw == "" {
		writeJSON(w, 200, map[string]interface{}{
			"config":  htb.Config{},
			"applied": false,
		})
		return
	}
	var cfg htb.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		writeJSON(w, 500, errBody(10180, "config unmarshal error", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg, "applied": true})
}

// POST /api/v1/htb/config —— 只持久化配置，不下发（下发走 /htb/apply 且需 confirm）。
func (s *Server) handleSetHTBConfig(w http.ResponseWriter, r *http.Request) {
	var cfg htb.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 422, errBody(10181, "invalid body", err.Error()))
		return
	}
	if err := htb.Validate(cfg); err != nil {
		writeJSON(w, 422, errBody(10593, "invalid htb config", err.Error()))
		return
	}
	b, _ := json.Marshal(cfg)
	// p95: 与 handleHTBApply 的「读存档 → 下发 → 回写存档」串行化：不加锁时 apply
	// 回写读到的旧存档会盖掉本处刚写入的新配置（rmw_concurrency_test.go 第 4 例）。
	s.htbMu.Lock()
	s.store.Set("htb", htbStoreKey, string(b))
	s.htbMu.Unlock()
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"script": htb.RenderScript(cfg),
	})
}

// POST /api/v1/htb/apply —— 破坏性操作：默认 dry-run，必须 confirm=true 才真下发。
//
// 为什么默认 dry-run：apply 会重建该接口上应用限速的整棵子树，
// 现存的应用限速规则会被替换掉。误点一次就等于把线上应用限速全丢了。
//
// 根 qdisc 不在此列：Apply 复用已有的 handle 1: htb（EnsureRootQdisc），
// 终端限速的类 1:1-1:127 不受影响。
func (s *Server) handleHTBApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm bool       `json:"confirm"`
		Config  htb.Config `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10183, "invalid body", err.Error()))
		return
	}
	// p95: 「读存档 → 下发 → 回写存档」须与 handleSetHTBConfig 串行化：若 set 落在
	// 读与回写之间，回写会用旧存档盖掉刚写入的新配置（rmw_concurrency_test.go 第 4 例）。
	s.htbMu.Lock()
	defer s.htbMu.Unlock()
	if req.Config.Iface == "" {
		// 允许不传 config，直接用已保存的
		if raw, _ := s.store.Get("htb", htbStoreKey); raw != "" {
			_ = json.Unmarshal([]byte(raw), &req.Config)
		}
	}
	if err := htb.Validate(req.Config); err != nil {
		writeJSON(w, 422, errBody(10184, "invalid htb config", err.Error()))
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 500, errBody(10185, "exec runner not initialized", ""))
		return
	}

	script := htb.RenderScript(req.Config)
	if !req.Confirm {
		writeJSON(w, 200, map[string]interface{}{
			"applied": false,
			"dry_run": true,
			"script":  script,
			"detail":  "dry-run：未下发。要用同一份 config 真正应用，请带 confirm=true。这会重建该接口的应用限速类（终端限速不受影响）。",
		})
		return
	}

	// p95: 走 s.aclApplier（生产即 execx.DefaultRunner{}，行为不变；测试可注入
	// fake runner，见 rmw_concurrency_test.go 第 4 例）。
	applied, detail := htb.Apply(s.aclApplier, req.Config)
	if applied {
		b, _ := json.Marshal(req.Config)
		s.store.Set("htb", htbStoreKey, string(b))
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": applied,
		"dry_run": false,
		"script":  script,
		"detail":  detail,
	})
}

// POST /api/v1/htb/cleanup —— 同样需要 confirm。
func (s *Server) handleHTBCleanup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm bool   `json:"confirm"`
		Iface   string `json:"iface"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10186, "invalid body", err.Error()))
		return
	}
	if err := htb.ValidateIface(req.Iface); err != nil {
		writeJSON(w, 422, errBody(10187, "invalid iface", err.Error()))
		return
	}
	if !req.Confirm {
		writeJSON(w, 200, map[string]interface{}{
			"applied": false,
			"dry_run": true,
			"detail":  "dry-run：未清理。要真正删除该接口的根 qdisc，请带 confirm=true。",
		})
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 500, errBody(10188, "exec runner not initialized", ""))
		return
	}
	if err := htb.Cleanup(execx.DefaultRunner{}, req.Iface); err != nil {
		writeJSON(w, 500, errBody(10594, "cleanup failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"applied": true, "iface": req.Iface})
}

// GET /api/v1/htb/show?iface=ens18 —— 真实 tc 输出。
func (s *Server) handleHTBShow(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if err := htb.ValidateIface(iface); err != nil {
		writeJSON(w, 422, errBody(10190, "invalid iface", err.Error()))
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 500, errBody(10191, "exec runner not initialized", ""))
		return
	}
	out, err := htb.Show(execx.DefaultRunner{}, iface)
	if err != nil {
		// 接口没有 qdisc 不算服务故障，如实返回原因
		writeJSON(w, 200, map[string]interface{}{
			"iface": iface,
			"raw":   "",
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, 200, map[string]interface{}{"iface": iface, "raw": out})
}

// GET /api/v1/htb/report —— 渲染当前保存的配置的层级说明。
func (s *Server) handleHTBReport(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get("htb", htbStoreKey)
	var cfg htb.Config
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg,
		"script": htb.RenderScript(cfg),
	})
}

// -------- /api/v1/htb —— 终端限速面板简写端点 --------
//
// POST /api/v1/htb 的 body 是 {iface, root_mbit, classes, confirm}。
// 此前只有 /htb/apply 与 /htb/cleanup，面板只发 POST /htb 于是拿到 405，
// 根 qdisc 就永远撤不掉。

// 405 时把真实存在的端点列出来，免得前端再猜。
func writeHTBMethodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "POST")
	writeJSON(w, http.StatusMethodNotAllowed, errBody(10597, "method not allowed",
		"use POST /api/v1/htb (or the explicit /api/v1/htb/apply, /api/v1/htb/cleanup)"))
}

func (s *Server) handleHTBAliasMethod(w http.ResponseWriter, r *http.Request) {
	writeHTBMethodNotAllowed(w)
}

// POST /api/v1/htb —— classes 非空等价于 /htb/apply；classes 为空 = 只删根 qdisc 不建。
//
//   - iface 必填，绝不能是 lo（两处拦截：这里 422、htb 层再拦一次）；
//   - classes 显式给 [] → 清空：删本系统的根 qdisc（handle 1: htb），
//     不建新树，并清 htb/config —— 否则重启 reconcile 会把限速装回来；
//   - 什么都没给（classes 缺省 = null）→ 422，不把空 body 当清空命令执行；
//   - 与 /htb/apply 一致，默认 dry-run，必须 confirm=true 才下发（会删重建整棵树，
//     误点一次等于把线上限速全丢掉）；
//   - 幂等：重复清空返回 200，根 qdisc 不存在/是别人的都不是错误。
func (s *Server) handleHTBAlias(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Iface     string      `json:"iface"`
		RootMbit  float64     `json:"root_rate_mbit"`
		RootMbit2 float64     `json:"root_mbit"`
		Classes   []htb.Class `json:"classes"`
		Confirm   bool        `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10181, "invalid body", err.Error()))
		return
	}
	if err := htb.ValidateIface(req.Iface); err != nil {
		writeJSON(w, 422, errBody(10187, "invalid iface", err.Error()))
		return
	}

	if req.Classes == nil {
		writeJSON(w, 422, errBody(10182, "invalid body",
			`classes is required: give [] to clear this interface, or a list of classes to shape`))
		return
	}
	if len(req.Classes) == 0 {
		s.clearHTBAlias(w, r, req.Iface, req.Confirm)
		return
	}

	root := req.RootMbit
	if root <= 0 {
		root = req.RootMbit2
	}
	if root <= 0 {
		root = 1000
	}
	cfg := htb.Config{
		Iface:        req.Iface,
		RootRateMbit: root,
		Classes:      req.Classes,
		Enabled:      true,
	}
	if err := htb.Validate(cfg); err != nil {
		writeJSON(w, 422, errBody(10184, "invalid htb config", err.Error()))
		return
	}
	script := htb.RenderScript(cfg)
	if !req.Confirm {
		writeJSON(w, 200, map[string]interface{}{
			"applied": false,
			"cleared": false,
			"dry_run": true,
			"script":  script,
			"detail":  "dry-run：未下发。带 confirm=true 才会重建该接口的 qdisc。",
		})
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 500, errBody(10185, "exec runner not initialized", ""))
		return
	}
	s.htbMu.Lock()
	defer s.htbMu.Unlock()
	// 与 /htb/apply 不同：这里不能无条件 del root —— 那会清掉共用根树上
	// 别人的类。先确认根是本系统的 1: htb（或是 noqueue/不存在），不是就拒绝。
	if ok, detail := htb.CheckRootQdiscOurs(s.aclApplier, req.Iface); !ok {
		writeJSON(w, 409, errBody(10184, "invalid htb config", detail))
		return
	}
	applied, detail := htb.Apply(s.aclApplier, cfg)
	if applied {
		b, _ := json.Marshal(cfg)
		_ = s.store.Set("htb", htbStoreKey, string(b))
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": applied,
		"cleared": false,
		"dry_run": false,
		"script":  script,
		"detail":  detail,
	})
}

// clearHTBAlias 清空某个接口上本系统的根 qdisc 并清掉 htb/config 存档。
// 幂等：没有 qdisc、或根 qdisc 是别人的，都返回 200（cleared=true，qdisc_removed=false）。
func (s *Server) clearHTBAlias(w http.ResponseWriter, r *http.Request, iface string, confirm bool) {
	if !confirm {
		writeJSON(w, 200, map[string]interface{}{
			"applied": false,
			"cleared": false,
			"dry_run": true,
			"detail":  "dry-run：未清理。要删除该接口本系统的根 qdisc，请带 confirm=true。",
		})
		return
	}
	if s.aclApplier == nil {
		writeJSON(w, 500, errBody(10185, "exec runner not initialized", ""))
		return
	}
	s.htbMu.Lock()
	defer s.htbMu.Unlock()
	changed, qdetail, err := htb.ClearOwnRootQdisc(s.aclApplier, iface)
	if err != nil {
		writeJSON(w, 500, errBody(10595, "clear failed", err.Error()))
		return
	}
	// 无论如何都清存档：内核里没有 qdisc 了，存档留着的话重启后 reconcile
	// 会拿旧配置把限速重新装回来。
	if err := s.store.Unset("htb", htbStoreKey); err != nil {
		writeJSON(w, 500, errBody(10595, "clear failed",
			"qdisc handled but store unset failed: "+err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":       true,
		"cleared":       true,
		"dry_run":       false,
		"iface":         iface,
		"qdisc_removed": changed,
		"detail":        qdetail,
	})
}

// handleHTBLimitRules exposes LimitRulesToHTB as an HTTP endpoint.
func (s *Server) handleHTBLimitRules(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "eth0"
	}
	var rootMbit float64 = 100
	cfg := htb.LimitRulesToHTB(nil, iface, rootMbit)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(cfg)
}
