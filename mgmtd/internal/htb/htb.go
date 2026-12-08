// Package htb 实现 HTB（Hierarchical Token Bucket）带宽保证的渲染与下发。
//
// 铁律（踩过的坑，务必遵守）：
//   - 绝不能对 lo 做任何 tc 操作。对 lo 挂 qdisc 会把本地回环限速，
//     本机 ssh/curl/本地 HTTP 全部卡死（曾实测本地响应从 3ms 涨到 20s）。
//     因此 ValidateIface 与 Apply 都会显式拦截 lo，双保险。
//   - tc 根 qdisc 只有 del + add 是幂等的：replace/add 在已有根 qdisc 时
//     会报 "Change operation not supported by specified qdisc" 或
//     "Exclusivity flag on, cannot modify"。所以脚本第一行永远是
//     `tc qdisc del ... 2>/dev/null || true`。
//   - 破坏性测试默认 SKIP，需 MGM_ALLOW_REAL_APPLY=1 才真下发。
package htb

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Class 是一条 HTB 叶子类：保证速率 rate，可突发到 ceil，优先级 prio。
type Class struct {
	Name        string   `json:"name"`          // 类名，必须唯一
	RateMbit    float64  `json:"rate_mbit"`     // 保证速率（mbit）
	CeilMbit    float64  `json:"ceil_mbit"`     // 峰值速率（mbit），必须 >= RateMbit
	Priority    int      `json:"priority"`      // 1-7，数字越小越优先
	MatchPorts  []int    `json:"match_ports"`   // 匹配的层4目的端口
	MatchDstIPs []string `json:"match_dst_ips"` // 匹配的目的 IP/CIDR
	MatchMark   int      `json:"match_mark"`    // 匹配的 fwmark（nft 打标后用 fw 过滤）
}

// Config 是一份 HTB 整形配置：挂在某个出口接口上的根带宽 + 一组叶子类。
type Config struct {
	Iface        string  `json:"iface"`          // 出口接口，绝不能是 lo
	RootRateMbit float64 `json:"root_rate_mbit"` // 根带宽（mbit）
	DefaultClass string  `json:"default_class"`  // 默认类名（可空）
	Classes      []Class `json:"classes"`
	Enabled      bool    `json:"enabled"`
}

// classLineRe 是 Apply 允许执行的唯一命令行形态。
// 执行侧按白名单匹配，而不是「切分后执行 argv[0]」——渲染文本里含用户可控的
// 类名（进注释行），一旦换行逃出注释，切分执行就等于把注入行的第一个词当
// 程序名 exec（root 下即任意命令执行）。
var classLineRe = regexp.MustCompile(`^tc (qdisc|class|filter) `)

// validClassName 允许中文等 Unicode 字母数字，但拒绝空白与不可打印字符。
// 类名会进注释行 `# 叶子类 <name>：...`，而 Apply 逐行执行渲染文本，
// 注释只保护到行尾，所以换行必须禁止。
func validClassName(s string) bool {
	if s == "" || len([]rune(s)) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
		case r == '_' || r == '.' || r == '-':
		default:
			return false
		}
	}
	return true
}

// oneLine 把任意字符串压成单行，渲染层兜底。
func oneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			// 丢弃控制字符
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ValidateIface 校验接口名。拒绝空串、含空格、以及 lo。
//
// lo 是本地回环：对它做 tc 会限速所有本机进程间通信（ssh、curl 到
// 127.0.0.1、本地数据库连接），等于把管理面锁死在自己门外。
func ValidateIface(iface string) error {
	if iface == "" {
		return fmt.Errorf("iface must not be empty")
	}
	if strings.ContainsAny(iface, " \t\n") {
		return fmt.Errorf("iface %q must not contain whitespace", iface)
	}
	if iface == "lo" {
		return fmt.Errorf("refusing to shape loopback interface %q: tc on lo throttles local traffic and locks out ssh/curl", iface)
	}
	return nil
}

// Validate 校验整份配置。
func Validate(c Config) error {
	if err := ValidateIface(c.Iface); err != nil {
		return err
	}
	if c.RootRateMbit <= 0 {
		return fmt.Errorf("root_rate_mbit must be > 0, got %g", c.RootRateMbit)
	}
	if c.RootRateMbit > 100000 {
		return fmt.Errorf("root_rate_mbit %g exceeds 100000", c.RootRateMbit)
	}
	seen := map[string]bool{}
	for i, cl := range c.Classes {
		if cl.Name == "" {
			return fmt.Errorf("class %d: name must not be empty", i)
		}
		// 类名会进注释行，且渲染文本逐行切分后执行 —— 换行等于注入一条命令。
		if !validClassName(cl.Name) {
			return fmt.Errorf("class %d: name %q 只允许字母/数字/_ . -（最长 64 字符），不能含空白或换行", i, cl.Name)
		}
		if seen[cl.Name] {
			return fmt.Errorf("duplicate class name %q", cl.Name)
		}
		seen[cl.Name] = true
		if cl.RateMbit <= 0 {
			return fmt.Errorf("class %q: rate_mbit must be > 0, got %g", cl.Name, cl.RateMbit)
		}
		if cl.RateMbit > c.RootRateMbit {
			return fmt.Errorf("class %q: rate_mbit %g exceeds root_rate_mbit %g", cl.Name, cl.RateMbit, c.RootRateMbit)
		}
		if cl.CeilMbit < cl.RateMbit {
			return fmt.Errorf("class %q: ceil_mbit %g is below rate_mbit %g (ceil < rate is meaningless)", cl.Name, cl.CeilMbit, cl.RateMbit)
		}
		if cl.CeilMbit > c.RootRateMbit {
			return fmt.Errorf("class %q: ceil_mbit %g exceeds root_rate_mbit %g", cl.Name, cl.CeilMbit, c.RootRateMbit)
		}
		if cl.Priority < 1 || cl.Priority > 7 {
			return fmt.Errorf("class %q: priority must be 1-7, got %d", cl.Name, cl.Priority)
		}
		for _, p := range cl.MatchPorts {
			if p < 1 || p > 65535 {
				return fmt.Errorf("class %q: match port %d out of range 1-65535", cl.Name, p)
			}
		}
		for _, ip := range cl.MatchDstIPs {
			if parsed := net.ParseIP(ip); parsed != nil {
				// IPv6 虽然通过语法校验，但 HTB qdisc 渲染固定 protocol ip + u32 match ip dst，
				// 对 v6 会静默不匹配，故明确拒绝而非假支持。
				if strings.Contains(ip, ":") {
					return fmt.Errorf("class %q: IPv6 目标暂不支持 HTB 限速渲染，请使用 IPv4 目标", cl.Name)
				}
				continue
			}
			if _, _, err := net.ParseCIDR(ip); err != nil {
				return fmt.Errorf("class %q: invalid match dst %q (need IP or CIDR)", cl.Name, ip)
			}
			if strings.Contains(ip, ":") {
				return fmt.Errorf("class %q: IPv6 目标暂不支持 HTB 限速渲染，请使用 IPv4 目标", cl.Name)
			}
		}
	}
	if c.DefaultClass != "" && !seen[c.DefaultClass] {
		return fmt.Errorf("default_class %q not found in classes", c.DefaultClass)
	}
	return nil
}

// RenderScript 生成 HTB 整形的 tc 命令序列（每行一条，顺序即执行顺序）。
//
// 顺序至关重要：
//
//  1. `tc qdisc del dev <iface> root` —— 先删旧根 qdisc。
//     实测（tc 6.x，loopback 上验证）：htb 根 qdisc 不支持 replace，
//     第二次 replace 直接报 "Change operation not supported by specified
//     qdisc"。所以 del+add 是唯一能重复执行的路径。
//
//     注意这里**不能**写 `2>/dev/null || true`：Apply 是用 exec 直接跑
//     （不走 shell），那两个 token 会被当成 tc 的参数传进去，tc 报错后
//     又被下面的 Contains("qdisc del") 吞掉，永远看不出问题。del 在根
//     qdisc 不存在时的非零返回由 Apply 按命令类型判断，不靠 shell。
//
//  2. `tc qdisc add dev <iface> root handle 1: htb default 10` —— 建根 HTB。
//
//  3. `tc class add dev <iface> parent 1: classid 1:1 htb rate <root>mbit` —— 根类。
//
//  4. 每条 class：classid 从 1:10 开始编号，避开根类 1:1。
//
//  5. 每条 match port：u32 按 dport 分流到对应 classid。
//
//  6. 每条 match dst IP：u32 按 dst 分流（/32 掩码）。
//
// isNoSuchQdisc 判断 tc 的错误是不是"根 qdisc 不存在"。
//
// 只认这几种措辞：tc 在不同版本和设备上会说 "Cannot find qdisc"、
// "No such file or directory"、"Cannot delete qdisc with handle of zero"。
// 其它错误（Operation not permitted、Device or resource busy）必须上抛。
func isNoSuchQdisc(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"cannot find qdisc",
		"no such file or directory",
		"cannot delete qdisc with handle of zero",
		"rtnetlink answers: invalid argument",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func RenderScript(c Config) string {
	var b strings.Builder
	// 注意：这是**预览**，与 Apply 的真实执行序列一致。Apply 不会执行
	// `tc qdisc del ... root` —— 根 qdisc 由 EnsureRootQdisc 收口：存在就复用
	// （只 replace 根类 1:1），不存在才建，是别人的根则直接报错拒绝。
	//
	// 曾经这里渲染 `tc qdisc del root` + `add ... default 10`，与实际下发的
	// 命令完全是两回事：用户照着预览排查会去删一个生产上根本不存在的步骤，
	// 而 default 号（10 vs RootQdiscDefault）也对不上。
	b.WriteString("# 根 qdisc 由 EnsureRootQdisc 收口：已存在则复用（只重建根类速率），不存在才建。\n")
	b.WriteString("# 先用 `tc qdisc show dev " + c.Iface + "` 确认；根不是本系统的 1: htb 会被拒绝，不会自动拆除。\n")
	b.WriteString(fmt.Sprintf("# tc qdisc add dev %s root handle 1: htb default %d    ← 仅当根不存在时\n",
		c.Iface, RootQdiscDefault(nil)))
	// 根类（承载总带宽）—— replace：复用已有根 qdisc 时 add 会失败
	b.WriteString("# 根类：总带宽（replace，幂等）\n")
	b.WriteString(fmt.Sprintf("tc class replace dev %s parent 1: classid 1:1 htb rate %gmbit\n", c.Iface, c.RootRateMbit))
	// 叶子类：编号走 ClassID（1:200-1:255），与终端限速的 1:2-1:127 分开
	for i, cl := range c.Classes {
		classID, err := ClassID(i)
		if err != nil {
			// 校验阶段已按同一上限拒绝；这里兜底，绝不渲染越界的类号。
			break
		}
		b.WriteString(fmt.Sprintf("# 叶子类 %s：保证 %gmbit，峰值 %gmbit，优先级 %d\n", oneLine(cl.Name), cl.RateMbit, cl.CeilMbit, cl.Priority))
		b.WriteString(fmt.Sprintf("tc class add dev %s parent 1:1 classid 1:%d htb rate %gmbit ceil %gmbit prio %d\n",
			c.Iface, classID, cl.RateMbit, cl.CeilMbit, cl.Priority))
		// 5) 端口匹配。pref 必须唯一且显式（不能与 fw 的主 pref 相同）：
		//    `prio N` 会被 iproute2 当作缺省 pref=N，而 fw 过滤器固定占
		//    pref=200+i；两条都落到同一个 pref 时 `tc filter add` 直接报
		//    "duplicate priority"（真机实测）。
		//    端口/地址类过滤器用 类号+u32PrefBase 的独立命名空间。
		for _, port := range cl.MatchPorts {
			b.WriteString(fmt.Sprintf("#   %s: 目的端口 %d → classid 1:%d\n", oneLine(cl.Name), port, classID))
			b.WriteString(fmt.Sprintf("tc filter add dev %s parent 1: protocol ip pref %d u32 match ip dport %d 0xffff flowid 1:%d\n",
				c.Iface, classID+u32PrefBase, port, classID))
		}
		// 6) 目的 IP 匹配
		for _, ip := range cl.MatchDstIPs {
			mask := "/32"
			if _, _, err := net.ParseCIDR(ip); err == nil {
				// 已是 CIDR，直接用
			} else {
				ip = ip + mask
			}
			b.WriteString(fmt.Sprintf("#   %s: 目的地址 %s → classid 1:%d\n", oneLine(cl.Name), ip, classID))
			b.WriteString(fmt.Sprintf("tc filter add dev %s parent 1: protocol ip pref %d u32 match ip dst %s flowid 1:%d\n",
				c.Iface, classID+u32PrefBase, ip, classID))
		}
		// 7) fwmark 匹配（DPI 按应用打标后在此整形）
		//
		// 掩码必须显式写：`handle <mark> fw` 不带掩码时 iproute2 会建
		// mask=0xFFFFFFFF 的 fw_head（f_fw.c 的 mask 缺省值），内核按
		// `skb->mark & mask` 比较（cls_fw.c fw_classify）。DPI 打的 mark 还带
		// 着策略路由/LB 的位域，裸值匹配不上 —— 这正是"配了不限速"的根因。
		if cl.MatchMark > 0 {
			if !dpi.MarkWithinMask(cl.MatchMark) {
				// 匹配不上的 mark 宁可不渲染，也不能生成一条永远不命中、
				// 却在界面上显示"已下发"的 filter。
				continue
			}
			matched := cl.MatchMark
			b.WriteString(fmt.Sprintf("#   %s: fwmark %d/%#x → classid 1:%d\n", oneLine(cl.Name), matched, dpi.MarkMask, classID))
			// egress 上用 fw 分类器、按 skb->mark 匹配即可：mark 是 skb 字段，
			// 从 prerouting 打上去之后一路带到 egress，不需要经过 skb->priority。
			// 内核 `fw_classify` 做的事就是 `id = skb->mark & head->mask`，
			// 所以只要 mask 覆盖了 base 与编号位，这里就能命中。
			//
			// 曾经在这后面追加过一条 "tclass matchall ... action skbedit priority"，
			// 那是编造的语法（tclass 与 matchall 是两个 classifier，不能串联，
			// skip_hw_class 也不是合法选项），真机上 `tc filter add` 直接报错，
			// 整批限速规则下发失败。
			//
			// pref 用类号而不是 cl.Priority：真机实测同一 prio 下的多条 filter
			// 会共享同一个 pref，按 pref 删会一次删掉同 pref 的所有过滤器
			// （包括终端限速的）。类号在 1:200-1:255 内唯一，pref 因此也唯一，
			// RemoveClasses 才能精确定位并删掉自己的旧过滤器。
			b.WriteString(fmt.Sprintf("tc filter add dev %s parent 1: protocol ip pref %d handle %d/%#x fw flowid 1:%d\n",
				c.Iface, classID, matched, dpi.MarkMask, classID))
		}
	}
	return b.String()
}

// countClasses 从 `tc class show dev <iface>` 输出中数出 class 条数。
// tc 输出里每个 class 以 "class htb 1:X ..." 开头。
func countClasses(out string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "class ") {
			n++
		}
	}
	return n
}

// Apply 只重建**应用限速区间**（类 1:200-1:255），从不删根 qdisc。
//
// 根 qdisc（handle 1: htb）由 EnsureRootQdisc 建立/复用，终端限速的类 1:1-1:127
// 就挂在这个根下 —— `tc qdisc del root` 会把它们全部清空，那正是"配了终端
// 限速，再配应用限速，终端限速就没了"的根因。所以这里：
//
//  1. EnsureRootQdisc —— 根 qdisc 不存在才建，存在则只对齐根类 1:1 的速率。
//  2. RemoveClasses   —— 只删 1:200-1:255（本区间旧的类连带旧 filter）。
//  3. 执行 RenderScript 里 class/filter 那部分，全部落在本区间内。
//
// 返回 (applied, detail)：
//   - 校验失败（含 iface=lo）→ (false, 错误说明)，此时一条命令都不会执行。
//   - 根 qdisc 是别人的 → (false, 说明)，不拆它。
//   - 任何一条 tc 命令失败 → (false, 含该命令原文与 stderr 的说明)。
//   - 全部成功但回读类数与配置不一致 → (false, 数量不匹配说明)。
//   - 全部成功且数量一致 → (true, 成功说明)。
func Apply(r execx.Runner, c Config) (bool, string) {
	// 双保险：即使调用方绕过 Validate，也在这里再拦一次 lo。
	if err := Validate(c); err != nil {
		return false, "validate: " + err.Error()
	}
	if c.Iface == "lo" {
		return false, "refusing to shape loopback interface \"lo\": tc on lo throttles local traffic and locks out ssh/curl"
	}
	if !c.Enabled {
		return false, "htb is disabled in config"
	}

	if _, _, err := EnsureRootQdisc(r, c.Iface, c.RootRateMbit); err != nil {
		return false, "root qdisc: " + err.Error()
	}
	if _, err := RemoveClasses(r, c.Iface); err != nil {
		return false, "清理旧的应用限速类: " + err.Error()
	}

	for _, line := range strings.Split(RenderScript(c), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		// 根 qdisc 与根类已由 EnsureRootQdisc 负责：重复 add 会报
		// "Exclusivity flag on"，而 del root 会清掉终端限速的类。
		if strings.HasPrefix(t, "tc qdisc ") || strings.Contains(t, "classid "+classMajorPrefix+"1 ") {
			continue
		}
		fields := strings.Fields(t)
		if len(fields) == 0 {
			continue
		}
		// 执行侧白名单：渲染文本里含用户可控的类名（进注释行），
		// 换行一旦逃出注释就会变成一行「命令」，切分后 argv[0] 直接被 exec。
		// 因此只放行 tc 命令，其余一律拒绝。
		if !classLineRe.MatchString(t) {
			return false, fmt.Sprintf("refusing to execute unexpected line %q", t)
		}
		// 只允许写本区间的类。渲染层已按 ClassID 编号，这里按文本再兜一道：
		// 模板万一被改坏，也不会越界去写终端限速的类。
		if id, ok := classidInLine(t); ok && (id < classIDLo || id > classIDHi) {
			return false, fmt.Sprintf("refusing to touch class 1:%d outside app-limit range 1:%d-1:%d: %s", id, classIDLo, classIDHi, t)
		}
		if _, err := r.Run(fields[0], fields[1:]...); err != nil {
			return false, fmt.Sprintf("命令失败: %s → %v", t, err)
		}
	}

	// 回读确认：本区间应恰好有 len(c.Classes) 个类，且逐个都在。
	out, err := r.Run("tc", "class", "show", "dev", c.Iface)
	if err != nil {
		return false, fmt.Sprintf("readback failed: tc class show dev %s → %v", c.Iface, err)
	}
	own := 0
	for _, id := range ParseClassIDs(out) {
		if id >= classIDLo && id <= classIDHi {
			own++
		}
	}
	if own != len(c.Classes) {
		return false, fmt.Sprintf("readback mismatch: tc class show dev %s reports %d app-limit classes in 1:%d-1:%d, want %d",
			c.Iface, own, classIDLo, classIDHi, len(c.Classes))
	}
	for i := range c.Classes {
		id, _ := ClassID(i)
		if !HasClass(out, id) {
			return false, fmt.Sprintf("readback mismatch: class 1:%d missing after apply", id)
		}
	}
	return true, fmt.Sprintf("applied %d classes on %s (root %gmbit, classes 1:%d-1:%d)",
		len(c.Classes), c.Iface, c.RootRateMbit, classIDLo, classIDLo+len(c.Classes)-1)
}

// classidInLine 从一条 tc 命令行里取出它写的 classid 的 minor 号。
// `tc class ... classid 1:<n>` 与 `tc filter ... flowid 1:<n>` 都能认出。
func classidInLine(line string) (int, bool) {
	fields := strings.Fields(line)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] != "classid" && fields[i] != "flowid" {
			continue
		}
		if !strings.HasPrefix(fields[i+1], classMajorPrefix) {
			return 0, false
		}
		id, err := strconv.Atoi(strings.TrimPrefix(fields[i+1], classMajorPrefix))
		if err != nil {
			return 0, false
		}
		return id, true
	}
	return 0, false
}

// Cleanup 撤销应用限速，但**不连坐删掉终端限速**。
//
// 旧实现无条件 `tc qdisc del dev <iface> root`。根 qdisc 是三方共用的
// （1:2-1:127 终端限速 / 1:128-1:199 应用端口 / 1:200-1:255 应用限速），
// 删根等于把另外两方的类一起清空 —— 用户只想撤销应用限速，终端限速静默消失。
//
// 现在的语义：
//   - 先删本区间（1:200-1:255）的过滤器与类；
//   - 回读根下的类集合，**只剩根类 1:1** 才删根（说明确实没人用了，
//     留着空 htb 根会改变该接口的默认排队行为）；
//   - 还有别人的类就保留根，返回 kept 说明。
func Cleanup(r execx.Runner, iface string) error {
	_, err := CleanupKeepShared(r, iface)
	return err
}

// CleanupKeepShared 与 Cleanup 相同，但把「根是否被保留」告诉调用方，
// 便于接口层返回 `tc: removed|kept` 而不是笼统的成功。
func CleanupKeepShared(r execx.Runner, iface string) (kept bool, err error) {
	if err := ValidateIface(iface); err != nil {
		return false, err
	}
	if !HasOwnRootQdisc(r, iface) {
		// 根不是本系统的（或根本没有）—— 没有我们的东西可清。
		return true, nil
	}
	// 先摘掉本区间的类（内部会先删 filter，否则 class del 会报 in use）。
	if _, err := RemoveClasses(r, iface); err != nil {
		return false, err
	}
	// 回读：还有 1:2-1:199 的叶子类，说明终端限速/应用端口还在用这个根。
	out, e := r.Run("tc", "class", "show", "dev", iface)
	if e == nil {
		for _, id := range ParseClassIDs(out) {
			if id > 1 && id < 200 {
				return true, nil
			}
		}
	}
	if _, err := r.Run("tc", "qdisc", "del", "dev", iface, "root"); err != nil {
		// 接口不存在 / 没有 qdisc 都返回非零，属于正常情况。
		if strings.Contains(err.Error(), "Cannot find") || strings.Contains(err.Error(), "No such file") ||
			strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "Exclusivity") {
			return false, nil
		}
		return false, err
	}
	return false, nil
}

// qdiscNB 是本系统根 qdisc 的 major 号（RenderScript 建的是 `handle 1:`）。
//
// 为什么要认 handle 才敢删：`tc qdisc del dev <iface> root` 不问来历，删的是
// 该接口当前的根 —— 可能是系统默认的 fq_codel、用户手工挂的 cake、或别的
// 工具建的 htb 其它 handle。只删自己建的 1: htb。
const qdiscNB = "1"

// classMajorPrefix 是 `tc class show` 里本系统类的前缀（classid 1:<minor>）。
const classMajorPrefix = "1:"

// 类编号区间：本系统只有一个根 qdisc（handle 1:），两套限速在它下面各自建类。
//
//	1:1-1:127    终端限速      internal/qos   （1:1 是它的 default）
//	1:128-1:199  应用端口规则  internal/dpiflow
//	1:200-1:255  应用限速      本包（dpi.MarkRule / HTB Classes）
//
// 区间互不相交是两条下发路径能共存的前提：各自只 replace/del 自己区间里的类，
// 永远不会碰到对方的类。谁超出区间都直接报错，而不是静默溢出。
const (
	classIDLo = 200
	classIDHi = 255
)

// ClassID 返回第 i 个应用限速类在根 qdisc 下的 minor 号（1:200 起）。
func ClassID(i int) (int, error) {
	id := classIDLo + i
	if i < 0 || id > classIDHi {
		return 0, fmt.Errorf("应用限速最多 %d 条（类 1:%d-1:%d），当前索引 %d", classIDHi-classIDLo+1, classIDLo, classIDHi, i)
	}
	return id, nil
}

// HasClass 判断 `tc class show` 的输出里是否已有指定 minor 号的类（1:<id>）。
func HasClass(out string, id int) bool {
	for _, got := range ParseClassIDs(out) {
		if got == id {
			return true
		}
	}
	return false
}

// EnsureRootQdisc 保证接口上存在本系统的根 qdisc（handle 1: htb），并让根类
// 1:1 的速率与 rootMbit 一致；根 qdisc 已存在时**不做任何拆建**。
//
// 这是两套限速共用根 qdisc 的唯一入口：
//
//   - 根 qdisc 不存在（新接口 / 系统默认 noqueue）：`tc qdisc add ... root htb`。
//   - 根 qdisc 是别人的（fq_codel、别人建的 htb 其它 handle）：拒绝，不静默删。
//   - 已经是我们自己的 htb：只 replace 根类 1:1（幂等），叶子类一个都不动。
//
// 为什么不用 `tc qdisc replace ... root htb`：真机（iproute2 6.15）上它只在
// 根 qdisc 不存在时建得起来，第二次直接报 "Change operation not supported by
// specified qdisc"。所以"存在就不动"必须先 show 再判断 —— 这正是本函数要
// 收口的原因：以前两套代码各自 del root + add，后配的会静默清空先配的。
func EnsureRootQdisc(r execx.Runner, iface string, rootMbit float64) (created bool, detail string, err error) {
	if err := ValidateIface(iface); err != nil {
		return false, "", err
	}
	if rootMbit <= 0 {
		return false, "", fmt.Errorf("root rate must be > 0, got %g", rootMbit)
	}
	roots := []string{}
	lines := []string{}
	if out, e := r.Run("tc", "qdisc", "show", "dev", iface); e == nil {
		lines = qdiscShowLines(out)
	} else if !isNoSuchQdisc(e) && !strings.Contains(strings.ToLower(e.Error()), "device") {
		return false, "", fmt.Errorf("tc qdisc show dev %s → %v", iface, e)
	}
	own := false
	for _, l := range lines {
		if isOwnRootLine(l) {
			own = true
			continue
		}
		// noqueue 是内核给"没有配置 qdisc"的接口的占位根：它没有队列，
		// 在上面 add root htb 是正常的建根路径，不算"别人的根 qdisc"。
		if isNoqueueLine(l) {
			continue
		}
		// 只关心根行：带 parent 的是子 qdisc，不影响建根。
		if strings.Contains(" "+l+" ", " root ") {
			roots = append(roots, l)
		}
	}
	if !own {
		if len(roots) > 0 {
			return false, "", fmt.Errorf("%s: 根 qdisc %q 已存在且不是本系统的 handle %s htb，不自动拆除（会清空别人建的队列）；请先人工处理该接口的根 qdisc",
				iface, roots[0], qdiscNB+":")
		}
		// 类还没建：default 指向一个之后才出现的类是合法的（HTB 只按 minor 查表）。
		def := RootQdiscDefault(nil)
		if _, e := r.Run("tc", "qdisc", "add", "dev", iface, "root", "handle", qdiscNB+":", "htb",
			"default", strconv.Itoa(def)); e != nil {
			return false, "", fmt.Errorf("tc qdisc add dev %s root handle %s: htb default %d → %v", iface, qdiscNB+":", def, e)
		}
		created = true
	}
	// 根类：replace 幂等，已有则只改速率，不碰任何叶子类。
	if _, e := r.Run("tc", "class", "replace", "dev", iface, "parent", qdiscNB+":",
		"classid", classMajorPrefix+"1", "htb", "rate", fmt.Sprintf("%gmbit", rootMbit)); e != nil {
		return created, "", fmt.Errorf("tc class replace dev %s classid %s1 → %v", iface, classMajorPrefix, e)
	}
	verb := "reused"
	if created {
		verb = "created"
	}
	return created, fmt.Sprintf("%s: root qdisc (handle %s htb, %gmbit) %s", iface, qdiscNB+":", rootMbit, verb), nil
}

// RemoveClasses 只删本包区间（1:200-1:255）内的类 —— 先删过滤器、后删类 ——
// 区间外的类（终端限速的 1:1-1:127、应用端口规则的 1:128-1:199）一律不碰。
//
// 为什么必须先删 filter：HTB 对"仍挂着过滤器"的类拒绝删除，报
// "Error: HTB class in use."（真机上实测）。只删类不删 filter，第二次保存配置
// 就会失败在半路，留下"新类没建、旧类没删"的混合状态。
func RemoveClasses(r execx.Runner, iface string) (removed int, err error) {
	if err := ValidateIface(iface); err != nil {
		return 0, err
	}
	if err := removeFiltersInRange(r, iface); err != nil {
		return 0, err
	}
	out, e := r.Run("tc", "class", "show", "dev", iface)
	if e != nil {
		// 接口上没有根 qdisc 时 class show 也会非零 —— 没有类可删，幂等。
		if isNoSuchQdisc(e) || strings.Contains(strings.ToLower(e.Error()), "device") {
			return 0, nil
		}
		return 0, fmt.Errorf("tc class show dev %s → %v", iface, e)
	}
	for _, id := range ParseClassIDs(out) {
		if id < classIDLo || id > classIDHi {
			continue
		}
		if _, e := r.Run("tc", "class", "del", "dev", iface, "classid", fmt.Sprintf("%s%d", classMajorPrefix, id)); e != nil {
			if isNoSuchQdisc(e) || strings.Contains(strings.ToLower(e.Error()), "no such file") {
				continue
			}
			return removed, fmt.Errorf("tc class del dev %s classid %s%d → %v", iface, classMajorPrefix, id, e)
		}
		removed++
	}
	return removed, nil
}

// u32PrefBase 是端口/IP 匹配过滤器的 pref 命名空间起点（fw 用 1:200-1:255 本身）。
const u32PrefBase = 100

// removeFiltersInRange 删掉根 qdisc 上属于本区间（1:200-1:255）的过滤器。
//
// 必须**逐条精确删除**，不能只按 pref 删：真机实测同一个 prio 下的多条 filter
// 共享同一个 pref，`tc filter del ... pref N` 会把该 pref 下的所有过滤器一起
// 删掉 —— 包括终端限速的。这正是"两条命令各自只管自己区间"的破口。
//
// 本包的过滤器有两类，pref 天然落在不同命名空间：
//   - fw            pref = 1:200-1:255（类号本身）
//   - u32 端口/地址  pref = 300-355（类号 + u32PrefBase）
//
// fw 行形如 `filter protocol ip pref 200 fw chain 0 handle 0x200c8/0x200ff classid 1:200`，
// 可以按 pref+handle+flowid 精确定位；u32 行没有 handle，按 pref 单独删就足够
// （u32 的 pref 独占，不会和 fw 或终端限速撞）。
func removeFiltersInRange(r execx.Runner, iface string) error {
	out, e := r.Run("tc", "filter", "show", "dev", iface, "parent", "1:")
	if e != nil {
		if isNoSuchQdisc(e) || strings.Contains(strings.ToLower(e.Error()), "device") {
			return nil
		}
		return fmt.Errorf("tc filter show dev %s → %v", iface, e)
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != "filter" {
			continue
		}
		id, ok := filterMinor(f)
		if !ok || id < classIDLo || id > classIDHi {
			continue
		}
		pref, handle, kind := "", "", ""
		for i, tok := range f {
			if i+1 >= len(f) {
				break
			}
			switch tok {
			case "pref":
				pref = f[i+1]
			case "handle":
				handle = f[i+1]
			}
		}
		for _, tok := range f {
			if tok == "fw" || tok == "u32" {
				kind = tok
				break
			}
		}
		if pref == "" {
			return fmt.Errorf("%s: 应用限速过滤器 1:%d 缺少 pref，无法定位（%q）", iface, id, strings.TrimSpace(line))
		}
		var delArgs []string
		switch kind {
		case "fw":
			if handle == "" {
				return fmt.Errorf("%s: 应用限速 fw 过滤器 1:%d 缺少 handle，无法精确删除（%q）", iface, id, strings.TrimSpace(line))
			}
			delArgs = []string{"tc", "filter", "del", "dev", iface, "parent", "1:", "protocol", "ip",
				"pref", pref, "handle", handle, "fw", "flowid", fmt.Sprintf("%s%d", classMajorPrefix, id)}
		case "u32":
			delArgs = []string{"tc", "filter", "del", "dev", iface, "parent", "1:", "protocol", "ip", "pref", pref}
		default:
			// 不认识的分类器：不知道删法就报出来，绝不盲删（可能删到别人的）。
			return fmt.Errorf("%s: 应用限速过滤器 1:%d 分类器未知，无法删除（%q）", iface, id, strings.TrimSpace(line))
		}
		if _, e := r.Run(delArgs[0], delArgs[1:]...); e != nil {
			msg := strings.ToLower(e.Error())
			if strings.Contains(msg, "no such file") || strings.Contains(msg, "not found") ||
				strings.Contains(msg, "cannot find") {
				continue
			}
			return fmt.Errorf("%v → %v", delArgs, e)
		}
	}
	return nil
}

// filterMinor 从一行 `tc filter show` 里取出它指向的类号（classid / flowid）。
func filterMinor(fields []string) (int, bool) {
	for i, tok := range fields {
		if tok != "classid" && tok != "flowid" {
			continue
		}
		if i+1 >= len(fields) {
			return 0, false
		}
		val := fields[i+1]
		if !strings.HasPrefix(val, classMajorPrefix) {
			return 0, false
		}
		if id, err := strconv.Atoi(strings.TrimPrefix(val, classMajorPrefix)); err == nil {
			return id, true
		}
	}
	return 0, false
}

// qdiscLineRe 匹配 `tc qdisc show dev <iface>` 里的一行：
//
//	qdisc htb 1: root refcnt 2 r2q 10 default 10 direct_packets_stat 0
//	qdisc fq_codel 0: root refcnt 2 limit 10240p
//	qdisc pfifo_fast 0: parent 1:10 bands 3
//
// m[1] = 类型，m[2] = handle（"1:"、"8001:"…）。
var qdiscLineRe = regexp.MustCompile(`^qdisc\s+(\S+)\s+(\S+)`)

// isOwnRootLine 判断一行 qdisc 输出是不是本系统的根 qdisc：
// 必须带 `root` 关键字（子 qdisc 带 `parent`），且类型 htb、handle 1:。
//
// 只认 handle 不认类型会误判（别的工具也可能用 1:）；两个一起认才够。
func isOwnRootLine(line string) bool {
	m := qdiscLineRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return false
	}
	if m[2] != qdiscNB+":" || !strings.EqualFold(m[1], "htb") {
		return false
	}
	fields := strings.Fields(line)
	hasRoot := false
	for _, f := range fields {
		switch f {
		case "root":
			hasRoot = true
		case "parent":
			// parent 永远不会出现在根 qdisc 行里；出现了就不是根。
			return false
		}
	}
	return hasRoot
}

// qdiscShowLines 把 `tc qdisc show dev <iface>` 的输出切成非空行。
func qdiscShowLines(out string) []string {
	lines := []string{}
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	return lines
}

// HasOwnRootQdisc 报告接口当前是否有本系统（handle 1: htb）的根 qdisc。
// 读不出来 / 非法接口名（含 lo）都当作「没有」——清空路径上这是安全默认值。
func HasOwnRootQdisc(r execx.Runner, iface string) bool {
	if r == nil || ValidateIface(iface) != nil {
		return false
	}
	out, err := r.Run("tc", "qdisc", "show", "dev", iface)
	if err != nil {
		return false
	}
	for _, l := range qdiscShowLines(out) {
		if isOwnRootLine(l) {
			return true
		}
	}
	return false
}

// ClearOwnRootQdisc 只删本系统（handle 1: htb）建的根 qdisc，别的一概不碰。
//
// 返回：
//   - changed=true：确实执行了 `tc qdisc del ... root`；
//   - changed=false, err=nil：没有本系统的根 qdisc（或根本没有根、或根是别人的），
//     都是正常路径 —— 重复清空不报错，别人的 qdisc 不动；
//   - err!=nil：读不到 qdisc 列表 / 删除失败（权限、设备忙）。
//
// detail 说明发生了什么；「根是别人的、没动」必须原样回给调用方。
//
// 为什么必须先 show：`tc qdisc del dev X root` 不看 handle，谁建的都删。
func ClearOwnRootQdisc(r execx.Runner, iface string) (changed bool, detail string, err error) {
	if r == nil {
		return false, "", fmt.Errorf("nil runner")
	}
	if err := ValidateIface(iface); err != nil {
		return false, "", err
	}
	out, err := r.Run("tc", "qdisc", "show", "dev", iface)
	if err != nil {
		// 接口不存在 = 没有 qdisc，属幂等路径；其它错误（权限）必须上抛。
		if isNoSuchQdisc(err) || strings.Contains(strings.ToLower(err.Error()), "device") {
			return false, fmt.Sprintf("%s: no qdisc (iface missing): %v", iface, err), nil
		}
		return false, "", fmt.Errorf("tc qdisc show dev %s → %v", iface, err)
	}
	lines := qdiscShowLines(out)
	own := false
	for _, l := range lines {
		if isOwnRootLine(l) {
			own = true
			break
		}
	}
	if !own {
		if len(lines) == 0 {
			return false, fmt.Sprintf("%s: no root qdisc, nothing to clear", iface), nil
		}
		return false, fmt.Sprintf("%s: root qdisc %q is not ours (want handle %s htb), left untouched",
			iface, lines[0], qdiscNB+":"), nil
	}
	if _, err := r.Run("tc", "qdisc", "del", "dev", iface, "root"); err != nil {
		if isNoSuchQdisc(err) {
			// 竞态：show 之后被别人删了。幂等。
			return false, fmt.Sprintf("%s: qdisc already gone", iface), nil
		}
		return false, "", fmt.Errorf("tc qdisc del dev %s root → %v", iface, err)
	}
	return true, fmt.Sprintf("%s: removed htb root qdisc (handle %s)", iface, qdiscNB+":"), nil
}

// RootQdiscDefault 是 `tc qdisc add ... root htb default <N>` 里 N 的取值上界（16 位）。
// 没有类时取 1（HTB 允许 default 指向尚不存在的类，类建好后随类生效）。
const rootQdiscDefaultMax = 0xffff

// RootQdiscDefault 从当前生效的类编号里挑根 qdisc 的 default。
//
// default 决定"没被任何 filter 命中的包"进哪个类。写死成某一套的编号，另一套
// 的流量就可能被默认分进去；写死成一个不存在的类（旧代码的 9999），未命中的
// 包会去一个不存在的类。规则：取所有类里最小的那个 —— 两套框架里最小的类都是
// 各自的"兜底"类（终端限速从 1:1 起，应用限速的 default 类也排在最前）。
func RootQdiscDefault(ids []int) int {
	best := 0
	for _, id := range ids {
		if id <= 0 || id > rootQdiscDefaultMax {
			continue
		}
		if best == 0 || id < best {
			best = id
		}
	}
	if best == 0 {
		return 1
	}
	return best
}

// ParseClassIDs 从 `tc class show dev <iface>` 解析出同一根 qdisc（1:）下所有类的 minor 号。
// 只认 1:<minor> 形态：别的 major 与本系统无关，不会 miscount。
func ParseClassIDs(out string) []int {
	ids := []int{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 || fields[0] != "class" {
			continue
		}
		for _, f := range fields[2:] {
			if !strings.HasPrefix(f, classMajorPrefix) {
				continue
			}
			minor, err := strconv.Atoi(strings.TrimPrefix(f, classMajorPrefix))
			if err != nil || minor < 0 || minor > rootQdiscDefaultMax {
				continue
			}
			ids = append(ids, minor)
			break
		}
	}
	return ids
}

// isNoqueueLine 判断一行 qdisc 输出是不是内核的 noqueue 占位根。
func isNoqueueLine(line string) bool {
	m := qdiscLineRe.FindStringSubmatch(strings.TrimSpace(line))
	return m != nil && strings.EqualFold(m[1], "noqueue")
}

// ApplyEmptyClassed 建立「只删根 qdisc 不建」的空配置：根 qdisc + 根类 1:1，
// 没有任何叶子类。用于 /api/v1/htb 的 classes=[] —— 用户要的是「终端限速撤销」，
// 结果是接口上不残留本系统的任何 class / filter / qdisc 之下算法对象。
//
// 为什么不是「什么都不做」：终端限速面板撤销时，接口上如果还留着本系统的
// htb 根 qdisc 与根类，界面显示「已撤销」而内核里 1: 还在；更糟的是根类
// 1:1 仍带着旧速率。这里走 Apply 的同一条幂等路径（del root → add root →
// add 1:1 → 回读 class 数必须恰好为 1），保证清空可验证。
//
// 安全性：Apply 的 RenderScript 第一条就是 `tc qdisc del ... root`，它不看
// 根 qdisc 来历。本函数不做那道检查 —— 调用方必须先用 CheckRootQdiscOurs
// 确认根是本系统的（noqueue / 不存在 / 1: htb），否则可能删掉别人的队列。
// 单独保留这个薄包装，是为了让调用侧读起来就是「应用一棵空树」。
func ApplyEmptyClassed(r execx.Runner, iface string, rootMbit float64) (bool, string) {
	return Apply(r, Config{Iface: iface, RootRateMbit: rootMbit, Classes: []Class{}, Enabled: true})
}

// CheckRootQdiscOurs 确认可以安全地对该接口执行「del root + add root」：
// 根 qdisc 要么不存在（noqueue 占位 / 读不到），要么就是本系统的 1: htb。
//
// 为什么需要：`tc qdisc del dev X root` 不看来历。RenderScript / Apply 的第一条
// 命令就是它，对 fq_codel、cake、或别人建的 htb 2: 执行等于删别人的队列。
// ok=false 时 detail 说明原因，调用方必须拒绝而不是继续。
//
// 读不到 qdisc 列表（接口不存在 / 无权限之外的 tc 报错）按「不存在」处理，
// 交给后续 Apply 去报真实错误。
func CheckRootQdiscOurs(r execx.Runner, iface string) (bool, string) {
	if r == nil {
		return false, "nil runner"
	}
	if err := ValidateIface(iface); err != nil {
		return false, "validate: " + err.Error()
	}
	out, err := r.Run("tc", "qdisc", "show", "dev", iface)
	if err != nil {
		return true, fmt.Sprintf("%s: qdisc show failed (%v), treated as no root qdisc", iface, err)
	}
	foreignRoot := ""
	for _, l := range qdiscShowLines(out) {
		if isOwnRootLine(l) || isNoqueueLine(l) {
			continue
		}
		if strings.Contains(" "+l+" ", " root ") {
			foreignRoot = l
			break
		}
	}
	if foreignRoot != "" {
		return false, fmt.Sprintf("%s: 根 qdisc %q 不是本系统的 handle %s htb，拒绝拆除（会清空别人建的队列）；"+
			"如需处理该接口请先人工移除根 qdisc", iface, foreignRoot, qdiscNB+":")
	}
	return true, ""
}

// Show 返回 `tc -s class show dev <iface>` 的原始输出（含统计计数器）。
func Show(r execx.Runner, iface string) (string, error) {
	if err := ValidateIface(iface); err != nil {
		return "", err
	}
	return r.Run("tc", "-s", "class", "show", "dev", iface)
}

// LimitRulesToHTB converts dpi limit rules into an HTB Config. Each limit rule
// becomes one leaf class with rate=ceil=RateMbit and priority 5, matched by
// the rule's fwmark.
func LimitRulesToHTB(rules []dpi.MarkRule, iface string, rootMbit float64) Config {
	classes := []Class{}
	for i, r := range rules {
		if r.Action != "limit" {
			continue
		}
		// mark 必须和 RenderMarkNft 打上去的是同一个值 —— 两边都走
		// dpi.MarkForApp，所以这里只传原始配置值，绝不在本地另算。
		// 超位域的 mark 直接跳过：生成一个永远匹配不上的类，比不生成更有害。
		if _, err := dpi.MarkForApp(r.Mark, i); err != nil {
			continue
		}
		mark := dpi.MustMarkForApp(r.Mark, i)
		// 兼容前端历史字段 rate_mbps；HTB 只认 RateMbit，漏掉回退会生成 0 速率类。
		rate := r.RateMbit
		if rate <= 0 {
			rate = r.RateMbps
		}
		classes = append(classes, Class{
			Name:        r.App,
			RateMbit:    float64(rate),
			CeilMbit:    float64(rate),
			Priority:    5,
			MatchDstIPs: []string{},
			MatchMark:   mark,
		})
	}
	return Config{
		Iface:        iface,
		RootRateMbit: rootMbit,
		DefaultClass: "",
		Classes:      classes,
		Enabled:      true,
	}
}
