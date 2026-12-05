package portmap

// 策略路由的 WAN 故障切换。
//
// 背景（与 iKuai monitor_link_auto_switch 对齐）：策略路由的落地形态是
// `ip rule ... lookup <table>` + 该 table 里一条 `default dev <iface>`。
// 线路断掉时内核会**静默删除**那条默认路由：rule 还在，table 空了，
// 当初绑到这条线上的流量变成 no route —— 界面显示「WAN1 离线」，
// 内核里却是黑洞。
//
// 本文件只做一件事：把「哪条策略表挂在哪条线路、线路现在通不通」
// 翻译成一组可逆的 ip 命令。执行与状态判定在 server 层，便于用 fake runner 验证。
//
// 可逆性的两个支点：
//  1. 把表内默认路由改成 type backup。内核规则：默认路由失败时，普通路由
//     被删除，backup 路由被保留（只是不再用于选路）。这样线路恢复后条目
//     仍在，`ip route replace` 才能把网关/接口精确改回去。
//  2. 主线 main 的默认路由切到备用线路；恢复时 replace 回原线路。
// 所有改动都是 replace/change 语义，不是 del —— 没有任何一步是破坏性的。

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// WanIface 是一条可能承载策略路由的出口。
type WanIface struct {
	Iface   string // 内核接口名，如 eth1 / pppoe-wan
	Gateway string // 下一跳，可为空（直连/PPP）
	Member  string // 所属 MultiWAN 成员名；空串表示与 MultiWAN 无关
}

// FailoverConfig 是切换策略。
type FailoverConfig struct {
	// PrimaryIface 是主线 main 默认路由当前所走的接口；空 = 主线不由本模块管。
	PrimaryIface string
	// NoSwitch 对应 iKuai 的 iface_band=1：线路断线后**不**切到其他线路。
	// 表内默认路由仍打 backup 钉住（避免被内核删掉），但不改 main ——
	// 已经绑定死线的流量宁可黑洞，也不能偷偷走别的线路。
	NoSwitch bool
}

// memberUp 判定一条线路是否可用：优先看 MultiWAN 状态；成员状态未知时
// （例如该线路不由 MultiWAN 管理）视为可用，避免把没监控的线路误判为断线。
func memberUp(ifaces map[string]WanIface, states map[string]bool, iface string) bool {
	w, ok := ifaces[iface]
	if !ok {
		return false
	}
	if w.Member == "" {
		return true
	}
	up, known := states[w.Member]
	if !known {
		return true
	}
	return up
}

// DownSet 返回处于断线状态的接口集合（只含 ifaces 里有的）。
func DownSet(ifaces map[string]WanIface, states map[string]bool) map[string]bool {
	out := map[string]bool{}
	for name := range ifaces {
		if !memberUp(ifaces, states, name) {
			out[name] = true
		}
	}
	return out
}

// UpSet 返回可用的接口集合。
func UpSet(ifaces map[string]WanIface, states map[string]bool) map[string]bool {
	out := map[string]bool{}
	for name := range ifaces {
		if memberUp(ifaces, states, name) {
			out[name] = true
		}
	}
	return out
}

// PickSpareIface 选备用线路：必须是「活着、不是当前的、也不是任何断线接口」的
// 一条。候选按接口名排序，结果与 map 迭代顺序无关。
func PickSpareIface(ifaces map[string]WanIface, down, up map[string]bool, exclude string) (string, bool) {
	var cands []string
	for name := range up {
		if name == exclude || down[name] {
			continue
		}
		cands = append(cands, name)
	}
	sort.Strings(cands)
	if len(cands) == 0 {
		return "", false
	}
	return cands[0], true
}

// defaultRouteCmd 拼 `ip route change|replace default [via GW] dev IF table TBL`。
// 网关为空时只写 dev —— 绝不拼出 `via  dev` 这种会被 ip 当成接口名解析的串。
func defaultRouteCmd(verb string, w WanIface, table string, extra string) string {
	parts := []string{"ip", "route", verb, "default"}
	if w.Gateway != "" {
		parts = append(parts, "via", w.Gateway)
	}
	parts = append(parts, "dev", w.Iface, "table", table)
	if extra != "" {
		parts = append(parts, extra)
	}
	return strings.Join(parts, " ")
}

// ReconcilePolicyRouting 根据每条策略表当前绑定的出口和线路状态，下发切换/恢复命令。
//
//   - ifaceByTable：table → 内核接口名（实际落地 XOR 配置的唯一可信来源）。
//     **不要**用"绑定配置"里的接口名：它在真机上会与实际内核状态漂移。
//   - states：MultiWAN 成员 → 是否在线。
//
// 断线表的处理顺序（顺序重要）：先钉住（backup），再改 main。钉住失败也继续改 main ——
// 一次性 EINVAL 不能成为流量继续黑洞的理由。
//
// 恢复时反向：先清 backup 标记（unspec），再由调用方用 ApplyPolicy/ReplaceDefaultRoute
// 把表内默认路由 replace 回原网关/接口。
func ReconcilePolicyRouting(r execx.Runner, tableIfaces map[int]string, ifaces map[string]WanIface,
	cfg *FailoverConfig, states map[string]bool) error {
	// 一张表都没绑接口 = 没配策略路由，不许碰任何东西。
	if len(tableIfaces) == 0 {
		return nil
	}
	// 安全红线：内核保留表（253/254/255）绝不可触碰。
	for tbl := range tableIfaces {
		if tbl < 1 || tbl > 252 {
			return fmt.Errorf("table %d 超出 1-252（253/254/255 是内核保留表），拒绝下发策略路由切换", tbl)
		}
	}
	keys := make([]int, 0, len(tableIfaces))
	for tbl := range tableIfaces {
		keys = append(keys, tbl)
	}
	sort.Ints(keys)

	down := DownSet(ifaces, states)
	up := UpSet(ifaces, states)

	// 主线当前的出口：只在下发的接口集合里认。切换只动 main 的 default，不碰其它路由。
	primary := ""
	if cfg != nil {
		primary = cfg.PrimaryIface
	}
	primaryIsOurs := primary != ""
	if primaryIsOurs {
		if _, ok := ifaces[primary]; !ok {
			primaryIsOurs = false // 不认识的接口不参与切换，避免改错 main
		}
	}

	var errs []string
	// --- 第一遍：断线表的默认路由钉成 backup（可逆：条目保留而非被删） ---
	downIfaces := map[string]bool{}
	for _, tbl := range keys {
		iface := tableIfaces[tbl]
		if !down[iface] {
			continue
		}
		w := ifaces[iface]
		if w.Iface == "" {
			w.Iface = iface
		}
		downIfaces[iface] = true
		cmd := defaultRouteCmd("change", w, fmt.Sprintf("%d", tbl), "type backup")
		if _, err := r.Run("ip", strings.Fields(cmd)[1:]...); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", cmd, err))
		}
	}

	// --- 第二遍：main 切换（断线且允许切换、且有活着的备用线路才动） ---
	if primaryIsOurs && !(cfg != nil && cfg.NoSwitch) && down[primary] {
		if spare, ok := PickSpareIface(ifaces, down, up, primary); ok {
			w := ifaces[spare]
			cmd := defaultRouteCmd("replace", w, "main", "")
			if _, err := r.Run("ip", strings.Fields(cmd)[1:]...); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", cmd, err))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("策略路由切换：%s", strings.Join(errs, "; "))
	}
	return nil
}

// RestorePolicyRoute 是 ReconcilePolicyRouting 的逆操作：把表内默认路由取消 backup 标记、
// 再把原始的 `default dev <iface>` 用 replace 放回。两者合起来才构成完整、可逆的一次切换。
//
// 注意这里刻意不做 `ip route change ... type unspec`：真机上变更 RouteType 常被拒
// （EINVAL），而 replace 一个同 dev 的普通默认路由本身就是 type unspec —— 一条命令
// 同时完成「取消标记」和「精确还原」，且失败面更小。
// 只对 tableIfaces 里的表生效；表里绑的是断线接口时，不"恢复"——保持 backup 即可。
func RestorePolicyRoute(r execx.Runner, tableIfaces map[int]string, ifaces map[string]WanIface,
	states map[string]bool) error {
	down := DownSet(ifaces, states)
	keys := make([]int, 0, len(tableIfaces))
	for tbl := range tableIfaces {
		keys = append(keys, tbl)
	}
	sort.Ints(keys)
	var errs []string
	for _, tbl := range keys {
		iface := tableIfaces[tbl]
		if down[iface] {
			continue
		}
		// 恢复成策略路由初始落地时的形态：default dev <iface>（无 via），
		// 与 ApplyPolicy/RenderCommands 生成的那条完全一致。
		w := WanIface{Iface: iface}
		cmd := defaultRouteCmd("replace", w, fmt.Sprintf("%d", tbl), "")
		if _, err := r.Run("ip", strings.Fields(cmd)[1:]...); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", cmd, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("策略路由恢复：%s", strings.Join(errs, "; "))
	}
	return nil
}

// ReplaceDefaultRoute 把某张表（通常是 "main"）的默认路由 replace 成指定出口。
// 切换（去备用线）和恢复（回主线路）共用它，保证两条路径形态一致。
func ReplaceDefaultRoute(r execx.Runner, w WanIface, table string) error {
	cmd := defaultRouteCmd("replace", w, table, "")
	if _, err := r.Run("ip", strings.Fields(cmd)[1:]...); err != nil {
		return fmt.Errorf("%s: %w", cmd, err)
	}
	return nil
}
