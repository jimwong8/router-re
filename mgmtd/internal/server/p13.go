package server

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/multiwan"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
	"github.com/jimwong/router-re/mgmtd/internal/webadmin"
)

const (
	webadminStoreKey = "webadmin/listen"
	identityStoreKey = "webadmin/identity"
	wanMembersKey    = "multiwan/members"
	wanProbeKey      = "multiwan/probe"
	wanStatesKey     = "multiwan/states"
)

// ---------- Web 管理端口 ----------

func (s *Server) handleGetWebAdmin(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get("webadmin", webadminStoreKey)
	var cfg webadmin.ListenConfig
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg, "nginx": webadmin.RenderNginx(cfg)})
}

func (s *Server) handleSetWebAdmin(w http.ResponseWriter, r *http.Request) {
	var cfg webadmin.ListenConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 422, errBody(10360, "invalid body", err.Error()))
		return
	}
	if err := webadmin.ValidateListen(cfg); err != nil {
		writeJSON(w, 422, errBody(10361, "invalid listen config", err.Error()))
		return
	}
	b, _ := json.Marshal(cfg)
	s.store.Set("webadmin", webadminStoreKey, string(b))
	writeJSON(w, 200, map[string]interface{}{
		"config": cfg, "nginx": webadmin.RenderNginx(cfg),
		"detail": "配置已保存。实际生效需要重新加载 nginx（本接口不会重启服务，避免把自己锁在外面）。",
	})
}

func (s *Server) handleGetIdentity(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get("webadmin", identityStoreKey)
	var id webadmin.Identity
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &id)
	}
	writeJSON(w, 200, map[string]interface{}{"identity": id})
}

func (s *Server) handleSetIdentity(w http.ResponseWriter, r *http.Request) {
	var id webadmin.Identity
	if err := json.NewDecoder(r.Body).Decode(&id); err != nil {
		writeJSON(w, 422, errBody(10362, "invalid body", err.Error()))
		return
	}
	if err := webadmin.ValidateIdentity(id); err != nil {
		writeJSON(w, 422, errBody(10363, "invalid identity", err.Error()))
		return
	}
	ok, detail := webadmin.ApplyIdentity(execx.DefaultRunner{}, id)
	if ok {
		b, _ := json.Marshal(id)
		s.store.Set("webadmin", identityStoreKey, string(b))
	}
	writeJSON(w, 200, map[string]interface{}{"applied": ok, "identity": id, "detail": detail})
}

// ---------- 多 WAN 健康检查 ----------

func (s *Server) handleGetMultiWAN(w http.ResponseWriter, r *http.Request) {
	rawM, _ := s.store.Get("multiwan", wanMembersKey)
	var members []multiwan.Member
	if rawM != "" {
		_ = json.Unmarshal([]byte(rawM), &members)
	}
	rawP, _ := s.store.Get("multiwan", wanProbeKey)
	var probe multiwan.Probe
	if rawP != "" {
		_ = json.Unmarshal([]byte(rawP), &probe)
	}
	rawS, _ := s.store.Get("multiwan", wanStatesKey)
	states := map[string]multiwan.State{}
	if rawS != "" {
		_ = json.Unmarshal([]byte(rawS), &states)
	}
	writeJSON(w, 200, map[string]interface{}{
		"members": members, "probe": probe, "states": states,
		"count": len(members),
	})
}

func (s *Server) handleSetMultiWAN(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Members []multiwan.Member `json:"members"`
		Probe   multiwan.Probe    `json:"probe"`
		Confirm bool              `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 422, errBody(10364, "invalid body", err.Error()))
		return
	}
	// 空成员列表必须显式 confirm:true 才放行——与 wan/links 保持一致的约定。
	// 清空全部成员会令多 WAN 选路退化为无线路可用，必须显式确认。
	if len(body.Members) == 0 && !body.Confirm {
		writeJSON(w, 422, errBody(10369, "members 不能为空",
			"清空全部 MultiWAN 成员请显式发送 {\"members\":[],\"confirm\":true}"))
		return
	}
	// 集合级校验：权重范围、名称重复、接口重复。
	// 这些是单成员 ValidateMember 无法发现的交叉问题：
	//   - 同名 members 导致状态机键冲突；
	//   - 同 iface 会让加权轮询把同一张网卡的流量算两次，路由表也冲突。
	// 权重在此提前拦截（负数或超过 100），赋予 10372，区别于单成员 10365。
	seenNames := make(map[string]int)
	seenIfaces := make(map[string]int)
	for i, m := range body.Members {
		if m.Weight < 0 || m.Weight > 100 {
			writeJSON(w, 422, errBody(10372, "invalid weight",
				"members["+itoa(i)+"].weight 必须为 0-100（负数或超过 100 为非法），实际 "+itoa(m.Weight)))
			return
		}
		if prev, ok := seenNames[m.Name]; ok {
			writeJSON(w, 422, errBody(10370, "duplicate member name",
				"成员名称 \""+m.Name+"\" 重复（members["+itoa(prev)+"] 和 members["+itoa(i)+"]）"))
			return
		}
		seenNames[m.Name] = i
		if m.Iface != "" {
			if prev, ok := seenIfaces[m.Iface]; ok {
				writeJSON(w, 422, errBody(10371, "duplicate interface",
					"接口 \""+m.Iface+"\" 在多个成员中重复（members["+itoa(prev)+"] 和 members["+itoa(i)+"]），会造成权重重复计算和路由表冲突"))
				return
			}
			seenIfaces[m.Iface] = i
		}
	}
	for i, m := range body.Members {
		if err := multiwan.ValidateMember(m); err != nil {
			writeJSON(w, 422, errBody(10365, "invalid member",
				"members["+itoa(i)+"] "+m.Name+": "+err.Error()))
			return
		}
	}
	if err := multiwan.ValidateProbe(body.Probe); err != nil {
		writeJSON(w, 422, errBody(10366, "invalid probe", err.Error()))
		return
	}
	b1, _ := json.Marshal(body.Members)
	b2, _ := json.Marshal(body.Probe)
	s.store.Set("multiwan", wanMembersKey, string(b1))
	s.store.Set("multiwan", wanProbeKey, string(b2))
	writeJSON(w, 200, map[string]interface{}{
		"members": body.Members, "probe": body.Probe, "count": len(body.Members),
	})
}

// POST /api/v1/multiwan/probe —— 记录一次探测结果并推动状态机。
//
// 这个接口收到的是"探测结果"，不是"探测动作" —— 真正的探测（ping/http）
// 由部署侧的探针组件执行后回报，这样管理进程不需要为每条线路起 goroutine。
// applyWANProbeResult 在锁内完成「读整份 states → 推进一个成员的状态机 → 写回」。
// 返回该成员的新状态和写回后的整份 map（handler 要用它算 usable 列表）。
func (s *Server) applyWANProbeResult(member string, success bool, errMsg string, now int64) (multiwan.State, map[string]multiwan.State, error) {
	s.multiwanMu.Lock()
	defer s.multiwanMu.Unlock()

	rawP, _ := s.store.Get("multiwan", wanProbeKey)
	var probe multiwan.Probe
	_ = json.Unmarshal([]byte(rawP), &probe)

	rawS, _ := s.store.Get("multiwan", wanStatesKey)
	states := map[string]multiwan.State{}
	if rawS != "" {
		_ = json.Unmarshal([]byte(rawS), &states)
	}
	st, ok := states[member]
	if !ok {
		st = multiwan.State{Name: member, Up: true}
	}
	prevUp := st.Up
	st = multiwan.Update(st, success, errMsg, now, probe)
	states[member] = st

	b, _ := json.Marshal(states)
	if err := s.store.Set("multiwan", wanStatesKey, string(b)); err != nil {
		return st, states, err
	}
	// 只有状态**翻转**才碰内核：普通探测只更新统计，绝不能每次都重下路由。
	if ok && prevUp != st.Up {
		s.onWANStateFlip(member, prevUp, st.Up, states)
	}
	return st, states, nil
}

// onWANStateFlip 在一条线路 up↔down 翻转时同步策略路由。
//
// 线上（down→up）：main 回到该线路（它若原本是主线），表内默认路由取消 backup、
// 改回原网关/接口。
// 下线（up→down）：对账后下发切换（钉住断线表 + 必要时改 main）。
//
// 失败不回滚状态机：界面必须如实显示链路状态，路由下发的问题走日志与返回体，
// 下一次翻转或手工重下发还能纠正。绝不能因为一条 ip 命令失败就让用户看到「在线」。
func (s *Server) onWANStateFlip(member string, wasUp, nowUp bool, states map[string]multiwan.State) {
	bools := memberStates(states)
	if !nowUp {
		if err := s.reconcilePolicyRouting(bools); err != nil {
			log.Printf("mgmtd: 策略路由切换失败（WAN 下线）: member=%s err=%v", member, err)
		}
		return
	}
	// 恢复：先还原表内默认路由，再把 main 还给它（如果它是主线路）。
	tableIfaces := s.livePolicyTableIfaces(s.resolveTableIfaces())
	if err := s.restorePolicyRouting(tableIfaces, bools); err != nil {
		log.Printf("mgmtd: 策略路由恢复失败: member=%s err=%v", member, err)
	}
	if err := s.restoreMainDefault(); err != nil {
		log.Printf("mgmtd: main 默认路由回切失败: member=%s err=%v", member, err)
	}
}

// restoreMainDefault 把 main 的默认路由改回主线路（MultiWAN 第一个启用成员）。
// 只在主线路在线时执行：回切到一条断掉的线路上毫无意义。
func (s *Server) restoreMainDefault() error {
	r := s.applier()
	if r == nil {
		return nil
	}
	primary := s.policyPrimaryIface()
	if primary == "" {
		return nil
	}
	rawS, _ := s.store.Get("multiwan", wanStatesKey)
	var states map[string]multiwan.State
	_ = json.Unmarshal([]byte(rawS), &states)
	ifaces := s.wanIfaces()
	w, ok := ifaces[primary]
	if !ok || !portmap.UpSet(ifaces, memberStates(states))[primary] {
		return nil
	}
	// main 的默认路由在策略路由由本模块接管时才改；没有策略路由就不插手 main。
	if len(s.resolveTableIfaces()) == 0 {
		return nil
	}
	return portmap.ReplaceDefaultRoute(r, w, "main")
}

func (s *Server) handleMultiWANProbeResult(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Member  string `json:"member"`
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 422, errBody(10367, "invalid body", err.Error()))
		return
	}
	if body.Member == "" {
		writeJSON(w, 422, errBody(10368, "缺少 member 参数", ""))
		return
	}
	st, states, err := s.applyWANProbeResult(body.Member, body.Success, body.Error, time.Now().Unix())
	if err != nil {
		writeJSON(w, 500, errBody(10369, "save failed", err.Error()))
		return
	}

	rawM, _ := s.store.Get("multiwan", wanMembersKey)
	var members []multiwan.Member
	_ = json.Unmarshal([]byte(rawM), &members)
	usable := multiwan.PickMembers(members, states, 0)

	resp := map[string]interface{}{
		"state": st, "usable": usable, "usable_count": len(usable),
	}
	// 全 down 时必须明确说出来：这时候流量无处可走
	if len(usable) == 0 && len(members) > 0 {
		resp["warning"] = "所有 WAN 线路都不可用，流量无法出网。检查物理链路和上游。"
	}
	writeJSON(w, 200, resp)
}
