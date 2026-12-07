package server

// IPv6 地址识别层实现：候选采集（接口地址/邻居/租约）+ 纯函数解析
// （resolveExprAgainst）+ 候选看守器（30s 周期感知配置变化）。
//
// 分工：ipv6resolve_routes.go 是冻结契约与路由桩（registerIPv6ResolveRoutes
// / IsPatternExpr / resolveAddrs 不在这里动），本文件实现
// resolveExpr / resolveCandidates 的函数体背后的逻辑。
//
// 设计要点：
//   - 采集（collectResolveCandidates）与解析（resolveExprAgainst）分离：
//     解析是纯函数，候选从哪来不影响它，单测直接构造候选表驱动。
//   - 任何采集失败都降级成 warning + 空候选，绝不 panic、绝不中断解析。
//   - 看守器只读采集、只更新包内快照计数，不写任何配置。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/ipmatch"
	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

// ---- 候选数据结构 ----

type resolveIfaceAddr struct {
	Addr      string `json:"addr"`
	PrefixLen int    `json:"prefix_len"`
	Scope     string `json:"scope"`
}

type resolveNeighborEntry struct {
	Addr  string `json:"addr"`
	MAC   string `json:"mac"`
	Iface string `json:"iface"`
}

type resolveLeaseEntry struct {
	Addr      string `json:"addr"`
	MAC       string `json:"mac"`
	Hostname  string `json:"hostname"`
	DUID      string `json:"duid"`
	ExpiresAt string `json:"expires_at"`
}

// resolveCand 是识别层一次采集到的全部候选（纯函数解析的输入）。
type resolveCand struct {
	Ifaces    map[string][]resolveIfaceAddr
	Neighbors []resolveNeighborEntry
	Leases    []resolveLeaseEntry
}

// ifacePrefixes 返回某接口 global 地址按其实际 prefixlen 掩码后的前缀列表（去重排序）。
func (c resolveCand) ifacePrefixes(iface string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range c.Ifaces[iface] {
		if !strings.EqualFold(strings.TrimSpace(e.Scope), "global") {
			continue
		}
		addrStr := stripAddrLen(e.Addr)
		addr, err := netip.ParseAddr(addrStr)
		if err != nil || e.PrefixLen <= 0 || e.PrefixLen > 128 {
			continue
		}
		p := netip.PrefixFrom(addr, e.PrefixLen).Masked()
		if s := p.String(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// poolAddrs 返回模式匹配用的候选地址池（接口 ∪ 邻居 ∪ 租约，去重）。
func (c resolveCand) poolAddrs() []netip.Addr {
	seen := map[netip.Addr]bool{}
	var out []netip.Addr
	add := func(s string) {
		a, err := netip.ParseAddr(stripAddrLen(s))
		if err != nil || !a.Is6() {
			return
		}
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	for _, entries := range c.Ifaces {
		for _, e := range entries {
			add(e.Addr)
		}
	}
	for _, n := range c.Neighbors {
		add(n.Addr)
	}
	for _, l := range c.Leases {
		add(l.Addr)
	}
	return out
}

// stripAddrLen 去掉地址字符串上可能带的 /len 后缀，返回纯地址部分。
func stripAddrLen(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "/"); i >= 0 {
		return s[:i]
	}
	return s
}

// ---- 纯函数解析 ----

// resolveExprAgainst 把单个表达式对着一份候选表解析成具体地址列表。
// 不做任何 IO、不启动看守器；解析不到返回空 Resolved + 中文 Warnings，绝不报错中断。
func resolveExprAgainst(expr string, cands resolveCand) ResolveResult {
	res := ResolveResult{Expr: expr, Resolved: []string{}, Warnings: []string{}}
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		res.Warnings = append(res.Warnings, "表达式为空，没有可解析的内容")
		return res
	}
	if !IsPatternExpr(trimmed) {
		// 纯地址 / 纯 CIDR：原样透传。
		res.Resolved = []string{trimmed}
		return res
	}

	if strings.HasPrefix(trimmed, "@") {
		resolveAtExpr(&res, trimmed, cands)
		return res
	}

	// '*' 通配模式：交给 ipmatch 引擎对候选池做匹配与收敛。
	pat, err := ipmatch.Parse(trimmed)
	if err != nil {
		res.Warnings = append(res.Warnings, "模式解析失败："+err.Error())
		return res
	}
	pool := cands.poolAddrs()
	for _, p := range ipmatch.Resolve(pat, pool) {
		res.Resolved = append(res.Resolved, p.String())
	}
	if len(res.Resolved) == 0 {
		if len(pool) == 0 {
			res.Warnings = append(res.Warnings, "候选地址池为空（接口/邻居/租约都未采集到地址），模式无法解析")
		} else {
			res.Warnings = append(res.Warnings, fmt.Sprintf("模式「%s」未命中任何当前地址（候选池共 %d 个）", trimmed, len(pool)))
		}
	}
	return res
}

// resolveAtExpr 处理 @iface: / @iface-prefix: / @device: 三种符号引用。
func resolveAtExpr(res *ResolveResult, expr string, cands resolveCand) {
	rest := expr[1:]

	// @iface-prefix:<name> 必须在 @iface: 之前判断（前缀包含关系）。
	if name, ok := strings.CutPrefix(rest, "iface-prefix:"); ok {
		name = strings.TrimSpace(name)
		if name == "" {
			res.Warnings = append(res.Warnings, "@iface-prefix 缺少接口名，写法为 @iface-prefix:<name>")
			return
		}
		entries, known := cands.Ifaces[name]
		if !known {
			res.Warnings = append(res.Warnings, fmt.Sprintf("未找到接口「%s」的地址（当前接口：%s）", name, strings.Join(sortedIfaceNames(cands), ", ")))
			return
		}
		res.Resolved = append(res.Resolved, cands.ifacePrefixes(name)...)
		if len(entries) > 0 && len(res.Resolved) == 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("接口「%s」没有 global 地址，无法给出前缀", name))
		}
		return
	}

	if name, ok := strings.CutPrefix(rest, "iface:"); ok {
		name = strings.TrimSpace(name)
		if name == "" {
			res.Warnings = append(res.Warnings, "@iface 缺少接口名，写法为 @iface:<name>")
			return
		}
		entries, known := cands.Ifaces[name]
		if !known {
			res.Warnings = append(res.Warnings, fmt.Sprintf("未找到接口「%s」的地址（当前接口：%s）", name, strings.Join(sortedIfaceNames(cands), ", ")))
			return
		}
		seen := map[string]bool{}
		for _, e := range entries {
			host := stripAddrLen(e.Addr) + "/128"
			if !seen[host] {
				seen[host] = true
				res.Resolved = append(res.Resolved, host)
			}
		}
		sort.Strings(res.Resolved)
		return
	}

	if mac, ok := strings.CutPrefix(rest, "device:"); ok {
		query := normalizeResolveMAC(mac)
		if query == "" {
			res.Warnings = append(res.Warnings, "@device 缺少 MAC 地址，写法为 @device:<mac>，如 @device:aa:bb:cc:dd:ee:ff")
			return
		}
		seen := map[string]bool{}
		add := func(addr string) {
			a := stripAddrLen(addr)
			if a != "" && !seen[a] {
				seen[a] = true
				res.Resolved = append(res.Resolved, a)
			}
		}
		for _, n := range cands.Neighbors {
			if normalizeResolveMAC(n.MAC) == query && query != "" {
				add(n.Addr)
			}
		}
		for _, l := range cands.Leases {
			if normalizeResolveMAC(l.MAC) == query && query != "" {
				add(l.Addr)
			}
		}
		if len(res.Resolved) == 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("邻居表与租约表中没有 MAC 为「%s」的设备地址", strings.TrimSpace(mac)))
			return
		}
		sort.Strings(res.Resolved)
		return
	}

	res.Warnings = append(res.Warnings, fmt.Sprintf("不支持的符号引用「%s」：支持的形式为 @iface:<name>、@iface-prefix:<name>、@device:<mac>", expr))
}

// normalizeResolveMAC 把 MAC 归一成小写纯十六进制（去冒号/连字符/点），
// 大小写与常见分隔符差异都不影响比对。
func normalizeResolveMAC(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r := strings.NewReplacer(":", "", "-", "", ".", "", " ", "")
	return r.Replace(s)
}

func sortedIfaceNames(c resolveCand) []string {
	names := make([]string, 0, len(c.Ifaces))
	for name := range c.Ifaces {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ---- 候选采集 ----

// resolveRunner 取命令执行器：与 ipv6ext 同一取法（aclApplier 非 nil 时用它）。
func (s *Server) resolveRunner() execx.Runner {
	if s.aclApplier != nil {
		return s.aclApplier
	}
	return execx.DefaultRunner{}
}

// collectResolveCandidates 采集接口地址、邻居表、租约表三路候选。
// 任何一路失败都只记 warning 并留空，绝不 panic。
func (s *Server) collectResolveCandidates() (resolveCand, []string) {
	cands := resolveCand{Ifaces: map[string][]resolveIfaceAddr{}}
	var warnings []string

	runner := s.resolveRunner()

	// ① 接口 v6 地址：ip -j -6 addr show
	if out, err := runner.Run("ip", "-j", "-6", "addr", "show"); err != nil {
		warnings = append(warnings, "接口地址采集失败（ip -6 addr show）："+err.Error())
	} else {
		var entries []struct {
			Ifname   string `json:"ifname"`
			AddrInfo []struct {
				Local     string `json:"local"`
				PrefixLen int    `json:"prefixlen"`
				Scope     string `json:"scope"`
			} `json:"addr_info"`
		}
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			warnings = append(warnings, "接口地址解析失败（ip -6 addr show 输出不是合法 JSON）："+err.Error())
		}
		for _, e := range entries {
			if strings.TrimSpace(e.Ifname) == "" {
				continue
			}
			seen := map[string]bool{}
			for _, existed := range cands.Ifaces[e.Ifname] {
				seen[existed.Addr+"|"+fmt.Sprint(existed.PrefixLen)+"|"+existed.Scope] = true
			}
			for _, ai := range e.AddrInfo {
				local := strings.TrimSpace(ai.Local)
				if local == "" {
					continue
				}
				key := local + "|" + fmt.Sprint(ai.PrefixLen) + "|" + ai.Scope
				if seen[key] {
					continue
				}
				seen[key] = true
				cands.Ifaces[e.Ifname] = append(cands.Ifaces[e.Ifname], resolveIfaceAddr{
					Addr:      local,
					PrefixLen: ai.PrefixLen,
					Scope:     ai.Scope,
				})
			}
			if list, ok := cands.Ifaces[e.Ifname]; ok {
				sort.Slice(list, func(i, j int) bool { return list[i].Addr < list[j].Addr })
				cands.Ifaces[e.Ifname] = list
			}
		}
		// 接口条目存在但没有 v6 地址的接口也保留为空列表，
		// 让 @iface:<name> 能区分「接口不存在」与「接口没有 v6 地址」。
		for _, e := range entries {
			if _, ok := cands.Ifaces[e.Ifname]; !ok && strings.TrimSpace(e.Ifname) != "" {
				cands.Ifaces[e.Ifname] = []resolveIfaceAddr{}
			}
		}
	}

	// ② 邻居表：ip -6 neighbor show
	if out, err := runner.Run("ip", "-6", "neighbor", "show"); err != nil {
		warnings = append(warnings, "邻居表采集失败（ip -6 neighbor show）："+err.Error())
	} else {
		for _, n := range ipv6.ParseIPv6Neighbors(out) {
			if strings.TrimSpace(n.Address) == "" {
				continue
			}
			cands.Neighbors = append(cands.Neighbors, resolveNeighborEntry{
				Addr:  n.Address,
				MAC:   n.MAC,
				Iface: n.Iface,
			})
		}
	}

	// ③ DHCPv6 租约：dnsmasq 租约文件
	raw, err := os.ReadFile(dhcpV6LeaseFile)
	if err != nil {
		warnings = append(warnings, "租约采集失败（租约文件不可读）："+err.Error())
	} else if leases, err := ipv6.ParseDnsmasqDhcpv6Leases(string(raw)); err != nil {
		warnings = append(warnings, "租约解析失败："+err.Error())
	} else {
		for _, l := range leases {
			if strings.TrimSpace(l.Address) == "" {
				continue
			}
			cands.Leases = append(cands.Leases, resolveLeaseEntry{
				Addr:      l.Address,
				MAC:       l.MAC,
				Hostname:  l.Hostname,
				DUID:      l.DUID,
				ExpiresAt: l.ExpiresAt,
			})
		}
	}

	return cands, warnings
}

// toMap 把采集结果组装成 resolveCandidates 接口的返回结构。
// ifaces/prefixes 的键为接口名：ifaces 是该接口全部 v6 地址（纯地址字符串），
// prefixes 是其 global 地址按实际 prefixlen 掩码后的 CIDR 列表。
func (c resolveCand) toMap(warnings []string) map[string]interface{} {
	ifaces := make(map[string][]string, len(c.Ifaces))
	prefixes := make(map[string][]string, len(c.Ifaces))
	for _, name := range sortedIfaceNames(c) {
		addrs := []string{}
		for _, e := range c.Ifaces[name] {
			addrs = append(addrs, stripAddrLen(e.Addr))
		}
		ifaces[name] = addrs
		pfx := c.ifacePrefixes(name)
		if pfx == nil {
			pfx = []string{}
		}
		prefixes[name] = pfx
	}
	neighbors := make([]resolveNeighborEntry, 0, len(c.Neighbors))
	neighbors = append(neighbors, c.Neighbors...)
	leases := make([]resolveLeaseEntry, 0, len(c.Leases))
	leases = append(leases, c.Leases...)
	if warnings == nil {
		warnings = []string{}
	}
	return map[string]interface{}{
		"ifaces":    ifaces,
		"prefixes":  prefixes,
		"neighbors": neighbors,
		"leases":    leases,
		"warnings":  warnings,
	}
}

// ---- 看守器：周期采集候选、指纹比对、变化计数 ----

var (
	resolveWatchOnce        sync.Once
	resolveWatchMu          sync.Mutex
	resolveWatchFingerprint string
	resolveWatchChanges     atomic.Int64
	resolveWatchLastChange  atomic.Int64 // unix 秒，0 = 尚未检测到变化
	resolveWatchCount       atomic.Int64 // 最近一次采集的候选池大小（去重后地址数）
)

// ensureResolveWatcherStarted 进程内只起一个 30s ticker（模式解析首次被调用时懒启动）。
func (s *Server) ensureResolveWatcherStarted() {
	resolveWatchOnce.Do(func() {
		go func() {
			resolveWatchTick(s)
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for range t.C {
				resolveWatchTick(s)
			}
		}()
	})
}

// resolveWatchTick 采集一次候选并与上次指纹比对：不同则计数 + 更新快照，
// 并触发含模式策略按当前真实地址重下发（动态前缀跟随）。
// 首次 tick 只建立基线指纹，不算「变化」。
func resolveWatchTick(s *Server) {
	cands, _ := s.collectResolveCandidates()
	fp := resolveCandidatesFingerprint(cands)
	resolveWatchCount.Store(int64(len(cands.poolAddrs())))

	changed := false
	resolveWatchMu.Lock()
	if resolveWatchFingerprint == "" {
		resolveWatchFingerprint = fp
	} else if fp != resolveWatchFingerprint {
		resolveWatchFingerprint = fp
		resolveWatchChanges.Add(1)
		resolveWatchLastChange.Store(time.Now().Unix())
		changed = true
	}
	resolveWatchMu.Unlock()

	if changed {
		// 锁外执行：重下发要跑 nft/tc/ip 命令，不能占着指纹锁拖住识别请求。
		s.reapplyResolvedPolicies()
	}
}

// resolveCandidatesFingerprint 把候选集合拼成稳定字符串再取 sha256。
func resolveCandidatesFingerprint(c resolveCand) string {
	var b strings.Builder
	for _, name := range sortedIfaceNames(c) {
		fmt.Fprintf(&b, "iface %s\n", name)
		for _, e := range c.Ifaces[name] {
			fmt.Fprintf(&b, " %s/%d %s\n", e.Addr, e.PrefixLen, e.Scope)
		}
	}
	neigh := append([]resolveNeighborEntry{}, c.Neighbors...)
	sort.Slice(neigh, func(i, j int) bool {
		if neigh[i].Addr != neigh[j].Addr {
			return neigh[i].Addr < neigh[j].Addr
		}
		return neigh[i].MAC < neigh[j].MAC
	})
	for _, n := range neigh {
		fmt.Fprintf(&b, "neigh %s %s %s\n", n.Addr, n.MAC, n.Iface)
	}
	leases := append([]resolveLeaseEntry{}, c.Leases...)
	sort.Slice(leases, func(i, j int) bool { return leases[i].Addr < leases[j].Addr })
	for _, l := range leases {
		fmt.Fprintf(&b, "lease %s %s\n", l.Addr, l.MAC)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
