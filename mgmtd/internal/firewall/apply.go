package firewall

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// nftBin returns the nftables binary path; falls back to "nft" in PATH.
func nftBin() string {
	for _, p := range []string{"/usr/sbin/nft", "/usr/bin/nft", "/sbin/nft"} {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	return "nft"
}

// nftRunner 是 runNft 的间接层：测试把它换成假实现，用来断言下发用的是
// 「一份脚本、一次 nft -f -」，而不是「先删表再下发」两条命令。
var nftRunner = runNft

// runNft executes nft with the given args, feeding ruleset to stdin.
// It first tries the binary directly; on permission errors it retries with
// `sudo -n` (non-interactive). A final permission failure is returned as an
// error containing the marker "permission" so callers/tests can distinguish
// it from real syntax errors.
func runNft(args []string, ruleset string) error {
	bin := nftBin()
	run := func(argv []string) (string, error) {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin = strings.NewReader(ruleset)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	out, err := run(append([]string{bin}, args...))
	if err == nil {
		return nil
	}
	lower := strings.ToLower(out + " " + err.Error())
	if strings.Contains(lower, "operation not permitted") ||
		strings.Contains(lower, "permission denied") {
		// Retry with sudo -n
		if sudoBin, e := exec.LookPath("sudo"); e == nil {
			out2, err2 := run(append([]string{sudoBin, "-n", bin}, args...))
			if err2 == nil {
				return nil
			}
			lower2 := strings.ToLower(out2 + " " + err2.Error())
			if strings.Contains(lower2, "operation not permitted") ||
				strings.Contains(lower2, "permission denied") ||
				strings.Contains(lower2, "password") {
				return fmt.Errorf("nft permission denied (need root): %s", out2)
			}
			return fmt.Errorf("nft failed: %s", out2)
		}
		return fmt.Errorf("nft permission denied (need root): %s", out)
	}
	if out == "" {
		out = err.Error()
	}
	return fmt.Errorf("nft failed: %s", out)
}

// Validate 先做字段级白名单校验，再用 `nft -c -f -` 做语法检查。
//
// 白名单是必需的，不能只靠 nft -c：解释器能挡住"语法错误"的注入，但挡不住
// **语法合法**的注入。例如 Dst="1.1.1.1 counter accept; ip daddr 2.2.2.2"
// 渲染出来仍是一段合法的 nft 脚本——等于让调用方追加任意规则，把防火墙
// 改成自己想要的形状。先把每个字段限制成"看起来只能是它本来的东西"。
//
// 等价于 ValidateGroups(rules, nil)：引用分组但没有分组表时直接报错。
func Validate(rules []Rule) error {
	return ValidateGroups(rules, nil)
}

// ValidateGroups 是带分组表的校验：结构校验 → 分组引用校验（存在 / 类型 /
// 非空）→ 渲染 → `nft -c -f -` 语法检查。
//
// 分组引用不能用 nft -c 代替：空组在结构上是合法的（`ip saddr @set`），
// 只是永远不命中；nft -c 只会说「语法没问题」。
func ValidateGroups(rules []Rule, groups []netgroup.Group) error {
	if err := validateFields(rules); err != nil {
		return err
	}
	script, err := RenderNftablesGroups(rules, groups)
	if err != nil {
		return err
	}
	return nftRunner([]string{"-c", "-f", "-"}, script)
}

var (
	// 地址：IPv4/IPv6 字面量或 CIDR，允许通配 0.0.0.0/0 与 ::/0
	addrRe = regexp.MustCompile(`^[0-9A-Fa-f:.]+(/[0-9]{1,3})?$`)
	// 协议：nft 允许的少数几个名字
	protoAllow = map[string]bool{"tcp": true, "udp": true, "icmp": true, "icmpv6": true, "sctp": true, "gre": true, "esp": true, "ah": true}
	// 动作：只允许这几个终结符。nft 里其它动作（jump/goto/log/...）会把
	// 渲染出的行结构改掉，不在本接口的语义范围内。
	actionAllow = map[string]bool{"accept": true, "drop": true, "reject": true, "return": true}
	// 链名：自定义链也只允许标识符形态
	chainRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,31}$`)
)

// isPatternAddrExpr 判断 src/dst 值是否为识别层模式表达式（与 server.IsPatternExpr
// 同语义：含 '*' 或以 '@' 开头）。firewall 包不能反向 import server，故保持一份等价实现。
// 仅用于 validateFields 放行格式校验，不参与渲染。
func isPatternAddrExpr(v string) bool {
	v = strings.TrimSpace(v)
	return v != "" && (strings.Contains(v, "*") || strings.HasPrefix(v, "@"))
}

// MgmtPort 是管理 API 监听的端口，由 server 启动时设置。
//
// 用途：挡住"默认拒绝一切入站"这种会把自己锁死的配置。只要求"前面有一条
// accept"不够——实测过一条 `tcp dport 22 accept` + `drop`，SSH 通了但
// 9090 被挡，网页管理界面直接失联，只能进控制台 nft delete 才救回来。
// 0 表示未设置（不做这项检查）。
var MgmtPort int

// acceptCoversMgmtPort 判断一条 accept 规则是否放行了管理端口。
//
// 三种写法都算：指定了该端口的 dport；dport 是包含它的范围/列表；
// 根本没写 dport（放行该协议的所有端口）。
func acceptCoversMgmtPort(r Rule) bool {
	if r.Action != "accept" {
		return false
	}
	if r.DPort == "" {
		// 没写 dport，只要有 proto 就是放行该协议全部端口；
		// 连 proto 都没写就是放行一切（最宽松，也算覆盖）
		return true
	}
	for _, seg := range strings.Split(r.DPort, ",") {
		seg = strings.TrimSpace(seg)
		if lo, hi, ok := strings.Cut(seg, "-"); ok {
			l, e1 := strconv.Atoi(strings.TrimSpace(lo))
			h, e2 := strconv.Atoi(strings.TrimSpace(hi))
			if e1 == nil && e2 == nil && MgmtPort >= l && MgmtPort <= h {
				return true
			}
			continue
		}
		if n, err := strconv.Atoi(seg); err == nil && n == MgmtPort {
			return true
		}
	}
	return false
}

// baseChains 是三个带 hook 的内建链，只有它们才能出现在规则的 Chain 字段里
// 作为入口；其它链名都是用户自定义链（不带 hook 的普通 chain）。
var baseChains = []string{"input", "forward", "output"}

// validateFields 先做字段级白名单校验，再处理自定义链 + jump 的跨规则约束：
//
//  1. 链名只允许标识符形态；input/forward/output 是 base chain，其它匹配
//     chainRe 的名字都视为用户自定义链（chain lan { ... }，不带 hook）。
//  2. base chain 里的规则可用 Jump 字段跳到自定义链；目标链必须已声明
//     （即至少有一条规则的 Chain 等于那个名字），否则报「jump 到不存在的链」。
//  3. DFS 检测跳转图里的环（A→B→A），有环直接报错。
//  4. input 链上的裸 drop 仍然要求管理端口豁免（MgmtPort 联动，保留上一轮行为）。
//
// 自定义链内部如果含裸 drop 且最终会 jump 回 input，这条裸 drop 会绕过
// input 链的管理端口豁免检查。这种跨链联动目前暂不校验（见 remaining_unknowns），
// 不假装做了。
func validateFields(rules []Rule) error {
	if len(rules) > 1000 {
		return fmt.Errorf("too many rules: %d (max 1000)", len(rules))
	}

	// 声明的链名集合：base chains 永远算已声明；自定义链只要出现在某条规则的
	// Chain 字段里就算声明了（渲染层会把它声明为不带 hook 的 chain）。
	declared := map[string]bool{}
	for _, b := range baseChains {
		declared[b] = true
	}
	for i, r := range rules {
		ch := r.Chain
		if ch == "" {
			ch = "forward" // 空 chain 默认归 forward
		}
		if !chainRe.MatchString(ch) {
			return fmt.Errorf("rule %d: 非法链名 %q（只允许字母数字下划线，且不能以数字或连字符开头）", i, ch)
		}
		declared[ch] = true
	}

	// 跳转图：源链 -> 跳转目标链。只统计 Jump 非空的规则。
	jumpTargets := map[string][]string{} // chain -> []target

	// input 链裸 drop 检查用的状态。
	// 判据要精确：只有「不带任何匹配条件的裸 drop/reject」才会把管理员
	// 锁在门外；带 proto/dport/src/dst 的 drop 是正常用法，不受限。
	// 只有在裸 drop 之前出现过覆盖管理端口的 input accept 才放行。
	seenInputAccept := false
	coversMgmt := false

	for i, r := range rules {
		ch := r.Chain
		if ch == "" {
			ch = "forward"
		}

		// 链名形态已在上面统一校验；这里不再做「未知链」拒绝——自定义链
		// 现在是合法的，渲染层会把它声明为不带 hook 的 chain。

		// jump 字段处理：目标链必须已声明，否则拒绝（防悬空目标）。
		if r.Jump != "" {
			if !declared[r.Jump] {
				return fmt.Errorf("rule %d: jump 目标链 %q 未声明（没有任何规则把 %q 声明为 chain），跳转目标不存在", i, r.Jump, r.Jump)
			}
			if r.Action != "" && r.Action != "jump" {
				return fmt.Errorf("rule %d: action %q 与 jump 字段 %q 冲突（jump 规则的动作应为 jump 或为空）", i, r.Action, r.Jump)
			}
			jumpTargets[ch] = append(jumpTargets[ch], r.Jump)
		}

		// 先记录 accept，再判断 drop，保证同一行里的 accept 能算作自己的豁免前提。
		if ch == "input" && r.Action == "accept" {
			seenInputAccept = true
			if acceptCoversMgmtPort(r) {
				coversMgmt = true
			}
		}
		bareDrop := r.Proto == "" && r.Src == "" && r.Dst == "" && r.DPort == ""
		if ch == "input" && bareDrop && (r.Action == "drop" || r.Action == "reject") {
			if !seenInputAccept {
				return fmt.Errorf("rule %d: 这条 input 规则没有任何匹配条件，会拒掉所有入站流量，"+
					"包括你自己的 SSH/HTTPS 管理通道，而且再也没法从网页上改回来。"+
					"如果确实要默认拒绝，请先加一条放行管理口的 accept 规则排在它前面"+
					"（nft 是顺序匹配）。只拒绝某类流量的话，加上 proto/dport/src 条件即可", i)
			}
			if MgmtPort > 0 && !coversMgmt {
				return fmt.Errorf("rule %d: 前面那条 accept 没有覆盖管理端口 %d，"+
					"这条默认拒绝会把网页管理界面一起挡掉，之后就改不回来了。"+
					"请加一条 {chain:input, proto:tcp, dport:%d, action:accept} 排在 drop 之前",
					i, MgmtPort, MgmtPort)
			}
		}

		for name, v := range map[string]string{"src": r.Src, "dst": r.Dst} {
			if v == "" {
				continue
			}
			// 模式表达式（fd00:200:*、@iface-prefix:br-lan、@group:…）存量只放行格式：
			// 具体地址由 server 侧识别层/分组渲染在下发时展开，这里不按字面地址校验，
			// 否则带模式的规则永远存不进来。空串已在上面 continue，不在此放行。
			if isPatternAddrExpr(v) {
				continue
			}
			if !addrRe.MatchString(v) {
				return fmt.Errorf("rule %d: invalid %s address %q", i, name, v)
			}
			if _, _, err := net.ParseCIDR(normalizeCIDR(v)); err != nil {
				if net.ParseIP(v) == nil {
					return fmt.Errorf("rule %d: invalid %s address %q", i, name, v)
				}
			}
		}
		if r.Proto != "" && !protoAllow[strings.ToLower(r.Proto)] {
			return fmt.Errorf("rule %d: unsupported proto %q", i, r.Proto)
		}
		if r.DPort != "" {
			if _, err := ParsePortSet(r.DPort); err != nil {
				return fmt.Errorf("rule %d: invalid dport %q: %w", i, r.DPort, err)
			}
		}
		// jump 规则的动作由 jump 字段决定，不再走 actionAllow 白名单；
		// 非 jump 规则的动作必须在白名单里。
		if r.Jump == "" && !actionAllow[r.Action] {
			return fmt.Errorf("rule %d: unsupported action %q", i, r.Action)
		}
	}

	// 防环：DFS 三色标记，0=未访问，1=在栈中，2=已完成。遇到在栈中的节点
	// 说明有回边，即存在 jump 环（A→B→A）。
	if hasJumpLoop(jumpTargets) {
		return fmt.Errorf("jump 路径存在环路（A→B→A），会导致包无限跳转，请检查各链的 jump 目标")
	}

	return nil
}

// hasJumpLoop 用 DFS 检测跳转图里是否有环。state: 0=未访问, 1=在递归栈中,
// 2=已完全访问。遇到状态为 1 的节点说明找到回边，即存在环。
// 这里使用显式递归实现真正的 DFS 环检测，不靠递归深度限制糊弄。
func hasJumpLoop(jumpTargets map[string][]string) bool {
	state := map[string]int{} // 0/1/2，默认 0 = 未访问

	var dfs func(node string) bool
	dfs = func(node string) bool {
		if state[node] == 1 {
			return true // 回边 → 成环
		}
		if state[node] == 2 {
			return false // 已处理过，无环
		}
		state[node] = 1 // 入栈
		for _, nb := range jumpTargets[node] {
			if dfs(nb) {
				return true
			}
		}
		state[node] = 2 // 出栈，标记完成
		return false
	}

	for node := range jumpTargets {
		if state[node] == 0 {
			if dfs(node) {
				return true
			}
		}
	}
	return false
}

// normalizeCIDR 把裸 IP 补成 /32 或 /128，供 ParseCIDR 校验。
func normalizeCIDR(v string) string {
	if strings.Contains(v, "/") {
		return v
	}
	if strings.Contains(v, ":") {
		return v + "/128"
	}
	return v + "/32"
}

// portInRange 已由 ParsePortSet（portset.go）取代：旧实现只支持单段且不校验
// 端点顺序，现统一走端口集合解析器。

// Apply validates the rendered ruleset and then applies it with a single
// `nft -f -`. Validate is always run first; if it fails, nothing is applied.
//
// 幂等性靠脚本里先 `delete table inet router` 再建表；原子性靠**这两步在同
// 一个 -f 文件里**。nft 会把整个文件解析完后作为一条 netlink 事务提交：
// 任何一条指令（包括 delete 所在的同一事务里的建表）语义上失败，整批撤销，
// 内核里原有的 router 表原样保留。如果拆成两条命令，第一步 delete 已经提交，
// 第二步失败时内核里就没有 router 表了——旧规则全丢、新规则没上。
//
// 也不再回读一份 `table inet router` 写进去的旧写法：只要 nft -f 失败就返回
// 错误，调用方（server.handleSetFirewallRules）本来就是在 Apply 成功之后
// 才写 store，失败路径不需要额外处理。
func Apply(rules []Rule) error {
	return ApplyGroups(rules, nil)
}

// ApplyGroups 是带分组表的 Apply：先校验（含分组引用），再一次性下发。
//
// 引用 `@group:<组名>` 的规则在这里展开成命名集合；空组 / 不存在的组在前面的
// 校验阶段就返回错误，内核里的旧规则集原样保留（delete 与建表在同一个
// `nft -f -` 事务里，任何失败都整体回滚）。
func ApplyGroups(rules []Rule, groups []netgroup.Group) error {
	if err := ValidateGroups(rules, groups); err != nil {
		return err
	}
	rendered, err := RenderNftablesGroups(rules, groups)
	if err != nil {
		// 渲染失败就什么都不下发。渲染层此时还没有动过内核，旧表自然还在。
		return err
	}
	// table 声明 + delete + 新表，同一个事务：
	//   - 首行 table 声明让「目标表不存在」（首次下发 / 表被外部删掉）时
	//     delete 也成功，避免首次应用永远失败；
	//   - 声明不改变已有表，所以旧规则要等到 delete 生效才有变化，而 delete
	//     和建表在任何失败下要么全生效要么全不生效。
	script := "table inet router\ndelete table inet router\n" + rendered
	if err := nftRunner([]string{"-f", "-"}, script); err != nil {
		return fmt.Errorf("firewall apply failed: %w (previous ruleset left untouched)", err)
	}
	return nil
}
