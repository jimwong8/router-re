package server

// WAN 断线后的策略路由切换（与 iKuai monitor_link_auto_switch 对齐）。
//
// 现状缺陷：applyWANProbeResult 只推进状态机、写 store，从不碰 ip rule / 策略路由表。
// 结果是 MultiWan 页显示「WAN1 离线」，而绑死 WAN1 的策略路由流量照样黑洞：
// rule 还在，table 里的默认路由被内核删了 = no route。
//
// 修法分三步：
//   1. 状态机**翻转**（up→down / down→up）时才动作，普通探测不碰内核；
//   2. 对账（reconcile）：以「内核里还活着的默认路由」为准，清掉配置里已漂移的绑定；
//   3. 下发：断线表打 backup 钉住、main 切备用线；恢复时精确还原。
//
// 可逆性靠两件事保证：表内默认路由只做 change（不 del）——断线时改成 type backup，
// 内核就不会在链路消失时把它删掉；恢复时 RestorePolicyRoute 用
// `ip route replace default dev <iface> table <n>` 把它改回最初形态。

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jimwong/router-re/mgmtd/internal/multiwan"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

const (
	// prPolicyTableIfacesKey 记录 table → 内核接口名，即「这条策略路由实际打在哪条线」。
	// 它是切换的唯一依据：策略规则本身（Policy）只知道 table 号。
	prPolicyTableIfacesKey = "policyroute/table_ifaces"
	// prIfaceBandKey 是断线不切开关，默认 false（等价 iKuai 的 iface_band=1 为 true）。
	prIfaceBandKey = "policyroute/iface_band"
)

// applier 返回执行 ip 命令的 runner（nil 表示不下发，只记录状态）。
func (s *Server) applier() execRun { return s.aclApplier }

// execRun 是 s.aclApplier 的类型别名，避免在文件里到处写 execx.Runner。
type execRun = interface {
	Run(name string, args ...string) (string, error)
	RunWithInput(input, name string, args ...string) (string, error)
}

// policyRouteIfaceBand 读「断线不切」开关。读不到即 false —— 默认要能切，
// 否则一条线路挂了整张策略路由就跟着死。
func (s *Server) policyRouteIfaceBand() bool {
	raw, _ := s.store.Get("policyroute", prIfaceBandKey)
	if raw == "" {
		return false
	}
	var v bool
	if json.Unmarshal([]byte(raw), &v) != nil {
		return false
	}
	return v
}

// resolveTableIfaces 把持久化的 table→接口名映射，与 Policy 的 table 集合求交：
// 只对「当前确实有策略规则绑定」的表下发，避免改到已删策略遗留的表。
func (s *Server) resolveTableIfaces() map[int]string {
	raw, _ := s.store.Get("policyroute", prPolicyTableIfacesKey)
	bound := map[string]string{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &bound)
	}
	inUse := s.policyTablesInUse()
	out := map[int]string{}
	for k, iface := range bound {
		tbl, err := strconv.Atoi(k)
		if err != nil || iface == "" {
			continue
		}
		if inUse != nil && !inUse[tbl] {
			continue
		}
		out[tbl] = iface
	}
	return out
}

// policyTablesInUse 返回策略规则引用到的 table 集合；无规则时返回 nil（不做交集过滤）。
func (s *Server) policyTablesInUse() map[int]bool {
	raw, _ := s.store.Get("policyroute", prRulesKey)
	var rules []struct {
		Table   int  `json:"table"`
		Enabled bool `json:"enabled"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &rules) != nil || len(rules) == 0 {
		return nil
	}
	out := map[int]bool{}
	for _, r := range rules {
		if r.Enabled {
			out[r.Table] = true
		}
	}
	return out
}

// wanIfaces 由 MultiWAN 成员构造「接口 → 出口信息」表（网关、成员名）。
func (s *Server) wanIfaces() map[string]portmap.WanIface {
	raw, _ := s.store.Get("multiwan", wanMembersKey)
	var members []multiwan.Member
	_ = json.Unmarshal([]byte(raw), &members)
	out := map[string]portmap.WanIface{}
	for _, m := range members {
		if m.Iface == "" {
			continue
		}
		out[m.Iface] = portmap.WanIface{Iface: m.Iface, Gateway: m.Gateway, Member: m.Name}
	}
	return out
}

// memberStates 把状态机里的 State 压成「成员 → 是否在线」。
func memberStates(states map[string]multiwan.State) map[string]bool {
	out := make(map[string]bool, len(states))
	for name, st := range states {
		out[name] = st.Up
	}
	return out
}

// livePolicyTableIfaces 对账：把「配置里的 table→接口」与「内核里活着的默认路由」合并，
// 返回内核仍认可的绑定，并把漂移的条目从 store 中清掉。
//
// 为什么必须对账：用户可能直接改过路由、或者策略表从未真正下发过。若盲目相信配置，
// 切换时会对一条根本不存在默认路由的表下发 backup/unspec，看起来成功而什么也没发生
// —— 正是本仓库反复出现过的那类 bug。
//
// 判定依据：`ip -j route show table <n> dev <iface>` 里是否存在 default 且 rtablelink≠0。
// 只有设备有效（rtablelink 指向有效 linkindex）时该路由才可能被选路。
func (s *Server) livePolicyTableIfaces(configured map[int]string) map[int]string {
	r := s.applier()
	if r == nil {
		return configured
	}
	out := map[int]string{}
	dropped := false
	for tbl, iface := range configured {
		alive := s.tableHasLiveDefault(r, tbl, iface)
		if alive {
			out[tbl] = iface
		} else {
			dropped = true
		}
	}
	// 配置与实际漂移时写回，避免下次又拿来对不存在的对象做操作。
	if dropped {
		clean := map[string]string{}
		for tbl, iface := range out {
			clean[strconv.Itoa(tbl)] = iface
		}
		b, _ := json.Marshal(clean)
		_ = s.store.Set("policyroute", prPolicyTableIfacesKey, string(b))
	}
	return out
}

// tableHasLiveDefault 判断 table 里是否有指向 iface 的活着的默认路由。
// runner 报错或输出不是 JSON 时按「活着」处理（宁可多下发一次，也不要把能用的线路判死）。
func (s *Server) tableHasLiveDefault(r execRun, tbl int, iface string) bool {
	out, err := r.Run("ip", "-j", "route", "show", "table", strconv.Itoa(tbl), "dev", iface)
	if err != nil {
		return true
	}
	var routes []struct {
		Dst        string `json:"dst"`
		Dev        string `json:"dev"`
		RTableLink int    `json:"rtablelink"`
	}
	if json.Unmarshal([]byte(out), &routes) != nil || len(routes) == 0 {
		// 解析失败：保守认为活着；真的没有条目（[]）：这条表已失效。
		return len(routes) != 0 || out != "[]"
	}
	for _, rt := range routes {
		if rt.Dst != "default" {
			continue
		}
		if rt.Dev != "" && rt.Dev != iface {
			continue
		}
		return rt.RTableLink != 0
	}
	return false
}

// policyPrimaryIface 返回「主线路」：MultiWAN 中第一个启用的成员接口。
// 未配置 MultiWAN 时返回空串 —— 不认识的出口不参与 main 切换。
func (s *Server) policyPrimaryIface() string {
	raw, _ := s.store.Get("multiwan", wanMembersKey)
	var members []multiwan.Member
	_ = json.Unmarshal([]byte(raw), &members)
	for _, m := range members {
		if m.Enabled && m.Iface != "" {
			return m.Iface
		}
	}
	return ""
}

// reconcilePolicyRouting 是翻转时调用的入口：对账 + 下发切换/恢复。
func (s *Server) reconcilePolicyRouting(states map[string]bool) error {
	r := s.applier()
	if r == nil {
		return nil
	}
	tableIfaces := s.livePolicyTableIfaces(s.resolveTableIfaces())
	if len(tableIfaces) == 0 {
		return nil
	}
	ifaces := s.wanIfaces()
	cfg := &portmap.FailoverConfig{
		PrimaryIface: s.policyPrimaryIface(),
		NoSwitch:     s.policyRouteIfaceBand(),
	}
	return portmap.ReconcilePolicyRouting(r, tableIfaces, ifaces, cfg, states)
}

// restorePolicyRouting 把已恢复线路的表内默认路由精确还原（取消 backup + 改回原接口/网关）。
func (s *Server) restorePolicyRouting(tableIfaces map[int]string, states map[string]bool) error {
	r := s.applier()
	if r == nil || len(tableIfaces) == 0 {
		return nil
	}
	ifaces := s.wanIfaces()
	if err := portmap.RestorePolicyRoute(r, tableIfaces, ifaces, states); err != nil {
		return err
	}
	return nil
}

// handleGetPolicyRouteIfaceBand / handleSetPolicyRouteIfaceBand 暴露「断线不切」开关。
func (s *Server) handleGetPolicyRouteIfaceBand(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]interface{}{
		"iface_band": s.policyRouteIfaceBand(),
		"detail":     "iface_band=true 表示线路断线后不切换到其他线路（已绑定的策略路由宁可中断也不改道）",
	})
}

func (s *Server) handleSetPolicyRouteIfaceBand(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IfaceBand *bool `json:"iface_band"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.IfaceBand == nil {
		writeJSON(w, 422, errBody(10588, "invalid body", "需要 {\"iface_band\":true|false}"))
		return
	}
	b, _ := json.Marshal(*body.IfaceBand)
	if err := s.store.Set("policyroute", prIfaceBandKey, string(b)); err != nil {
		writeJSON(w, 500, errBody(10126, "save failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"iface_band": *body.IfaceBand})
}
