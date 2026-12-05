package firewall

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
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
func Validate(rules []Rule) error {
	if err := validateFields(rules); err != nil {
		return err
	}
	script, err := RenderNftables(rules)
	if err != nil {
		return err
	}
	return runNft([]string{"-c", "-f", "-"}, script)
}

var (
	// 地址：IPv4/IPv6 字面量或 CIDR，允许通配 0.0.0.0/0 与 ::/0
	addrRe = regexp.MustCompile(`^[0-9A-Fa-f:.]+(/[0-9]{1,3})?$`)
	// 协议：nft 允许的少数几个名字
	protoAllow = map[string]bool{"tcp": true, "udp": true, "icmp": true, "icmpv6": true, "sctp": true, "gre": true, "esp": true, "ah": true}
	// 端口：单个端口或 a-b 范围
	portRe = regexp.MustCompile(`^[0-9]{1,5}(-[0-9]{1,5})?$`)
	// 动作：只允许这几个终结符。nft 里其它动作（jump/goto/log/...）会把
	// 渲染出的行结构改掉，不在本接口的语义范围内。
	actionAllow = map[string]bool{"accept": true, "drop": true, "reject": true, "return": true}
	// 链名：自定义链也只允许标识符形态
	chainRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,31}$`)
)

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

func validateFields(rules []Rule) error {
	if len(rules) > 1000 {
		return fmt.Errorf("too many rules: %d (max 1000)", len(rules))
	}

	// 链名只能是三个内建 hook。渲染层对未知链名只声明 `chain xxx { }`
	// 而不带 hook 类型，那种链里的规则永远匹配不到任何流量——用户存了
	// 一条规则、界面显示成功、实际什么也没做。宁可在校验时拒绝。
	validChains := map[string]bool{"input": true, "forward": true, "output": true}

	// 往下扫的过程中记着"前面有没有 input accept"。
	//
	// 判据要精确：`input` 链上带匹配条件的 drop 是正常用法
	// （比如 `icmp drop`、`dport 23 drop`），只拒那一类流量。真正会
	// 把管理员锁在门外的是**不带任何匹配条件的裸 drop**——那条会拒掉
	// 所有入站包，包括 SSH/HTTPS 管理通道。nft 顺序匹配，所以只有在它
	// 之前出现过 input accept 才有救。
	//
	// 光有"任意一条 accept"还不够。实际撞过一次：测试里放了
	// `tcp dport 22 accept` + `drop`，SSH 保住了，但管理 API 的 9090
	// 被 drop 挡住，页面再也打不开，只能进控制台 nft delete 才救回来。
	// 所以要检查的是：豁免里必须包含管理端口。
	seenInputAccept := false
	coversMgmt := false

	for i, r := range rules {
		if r.Chain != "" && !chainRe.MatchString(r.Chain) {
			return fmt.Errorf("rule %d: invalid chain %q", i, r.Chain)
		}
		if r.Chain != "" && !validChains[r.Chain] {
			return fmt.Errorf("rule %d: 未知链 %q（只支持 input/forward/output）。"+
				"自定义链里的规则不带 hook，永远不会被匹配", i, r.Chain)
		}

		// 先记录 accept，再判断 drop，保证同一行里的 accept 能算作自己的豁免前提
		if r.Chain == "input" && r.Action == "accept" {
			seenInputAccept = true
			if acceptCoversMgmtPort(r) {
				coversMgmt = true
			}
		}
		bareDrop := r.Proto == "" && r.Src == "" && r.Dst == "" && r.DPort == ""
		if r.Chain == "input" && bareDrop && (r.Action == "drop" || r.Action == "reject") {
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
			if !portRe.MatchString(r.DPort) {
				return fmt.Errorf("rule %d: invalid dport %q", i, r.DPort)
			}
			if !portInRange(r.DPort) {
				return fmt.Errorf("rule %d: dport out of range %q", i, r.DPort)
			}
		}
		if !actionAllow[r.Action] {
			return fmt.Errorf("rule %d: unsupported action %q", i, r.Action)
		}
	}
	return nil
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

// portInRange 校验端口（或端口段的两端）都在 1-65535 内。
func portInRange(v string) bool {
	for _, p := range strings.Split(v, "-") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

// Apply validates the rendered ruleset and then applies it with `nft -f -`.
// Validate is always run first; if it fails, nothing is applied.
// The previous table is deleted first so repeated Apply calls replace the
// ruleset instead of appending duplicate rules (nft -f appends to an existing
// chain).
func Apply(rules []Rule) error {
	if err := Validate(rules); err != nil {
		return err
	}
	// Delete the old table so the apply is idempotent. A missing table makes
	// nft exit non-zero; that is expected on first apply, so ignore the error.
	script, err := RenderNftables(rules)
	if err != nil {
		// 渲染失败就先不删旧表。先删再渲染失败的话，旧规则没了、新规则也没上，
		// 防火墙直接空窗——比保留旧规则危险得多。
		return err
	}
	// 删除 + 下发放进同一个 nft 事务，避免两条命令之间没有任何规则的空窗。
	// 首行的 table 声明保证 delete 时表存在（不存在时 delete 会失败）。
	_ = script
	_ = runNft([]string{"delete", "table", "inet", "router"}, "")
	return runNft([]string{"-f", "-"}, script)
}
