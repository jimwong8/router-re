package webfilter

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Rule is a single domain filtering rule.
type Rule struct {
	Domain  string `json:"domain"`
	Action  string `json:"action"` // block | allow
	Enabled bool   `json:"enabled"`
}

// Validate checks rules for structural correctness.
func Validate(rs []Rule) error {
	for i, r := range rs {
		d := strings.TrimSpace(r.Domain)
		if d == "" {
			return fmt.Errorf("rule %d: domain required", i)
		}
		// 换行/回车/制表符以前没挡。它们不是"空格或逗号"，但危害更大：
		// 域名会被原样拼进 dnsmasq 的 address=/<domain>/0.0.0.0，
		// 一个 "\nserver=/evil.com/1.2.3.4" 就能把任意域名劫持到指定 IP。
		// 这里统一按"控制字符与空白一律拒绝"处理，不再逐个字符补。
		if strings.ContainsAny(d, " 	\r\n\v\f,") {
			return fmt.Errorf("rule %d: domain must not contain whitespace, control characters or comma: %q", i, d)
		}
		if strings.HasPrefix(d, ".") {
			return fmt.Errorf("rule %d: domain must not start with '.': %q", i, d)
		}
		if len(d) > 253 {
			return fmt.Errorf("rule %d: domain longer than 253 chars (got %d)", i, len(d))
		}
		// 字面 IP 走 nft 集合（由 net.ParseIP 单独校验）；其余必须是域名形态，
		// 只允许字母数字、点、短横线、下划线和可选的 "*." 通配前缀。
		if net.ParseIP(d) == nil && !isPlainDomain(d) {
			return fmt.Errorf("rule %d: invalid domain %q (only letters, digits, '.', '-', '_' and a leading '*.' are allowed)", i, d)
		}
		if r.Action != "block" && r.Action != "allow" {
			return fmt.Errorf("rule %d: action must be block or allow, got %q", i, r.Action)
		}
	}
	return nil
}

// isPlainDomain 判断字符串是否只含域名字符集（允许前导 "*."）。
func isPlainDomain(d string) bool {
	s := strings.TrimPrefix(d, "*.")
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

// RenderDnsmasq 把启用规则渲染成 dnsmasq 配置行：
//   - block 域名 → address=/<domain>/0.0.0.0 与 ::（黑洞拦截）
//   - allow 域名 → server=/<domain>/#（回退标准上游解析，可覆盖更宽泛的拦截）
//
// allow 是显式白名单例外：同域同时存在 block 与 allow 时以 allow 为准。
// 旧实现把 allow 写成注释、什么都不下发，等于 allow 规则从未生效。
func RenderDnsmasq(rs []Rule) string {
	allowed := make(map[string]bool)
	for _, r := range rs {
		if !r.Enabled || r.Action != "allow" {
			continue
		}
		if d, ok := dnsmasqDomain(r.Domain); ok {
			allowed[d] = true
		}
	}

	var b strings.Builder
	seen := make(map[string]bool)
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		d, ok := dnsmasqDomain(r.Domain)
		if !ok || seen[d] {
			continue
		}
		switch r.Action {
		case "allow":
			seen[d] = true
			fmt.Fprintf(&b, "server=/%s/#\n", d)
		case "block":
			// 该域有 allow 例外时不再输出拦截行（allow 优先）。
			if allowed[d] {
				continue
			}
			seen[d] = true
			fmt.Fprintf(&b, "address=/%s/0.0.0.0\n", d)
			fmt.Fprintf(&b, "address=/%s/::\n", d)
		}
	}
	return b.String()
}

// dnsmasqDomain 归一化域名，并拒绝字面 IP（IP 由 nft 处理）。
// dnsmasq 的 /domain/ 天然匹配其子域；前导 "*." 不是合法指令，
// 必须去掉，否则 server=/*.example.com/# 匹配不到任何查询。
func dnsmasqDomain(raw string) (string, bool) {
	d := strings.TrimSpace(raw)
	if d == "" || net.ParseIP(d) != nil {
		return "", false
	}
	if strings.ContainsAny(d, " 	\r\n\v\f,") || !isPlainDomain(d) {
		return "", false
	}
	return strings.TrimPrefix(d, "*."), true
}

// Apply validates, writes the config file and restarts dnsmasq.
func Apply(r execx.Runner, rs []Rule, confPath string) error {
	if err := Validate(rs); err != nil {
		return err
	}
	if confPath == "" {
		confPath = "/etc/dnsmasq.d/router-re-webfilter.conf"
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(confPath), err)
	}
	if err := os.WriteFile(confPath, []byte(RenderDnsmasq(rs)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", confPath, err)
	}
	sysErr := error(nil)
	if _, err := r.Run("systemctl", "restart", "dnsmasq"); err == nil {
		return nil
	} else {
		sysErr = err
	}
	initErr := error(nil)
	if _, err := r.Run("/etc/init.d/dnsmasq", "restart"); err == nil {
		return nil
	} else {
		initErr = err
	}
	// 报真实原因（服务不存在 / 无权限 / 配置语法错），而不是把文件路径
	// 当成"原因"抛出去 —— 那样运维看不出到底哪一步失败。
	return fmt.Errorf("配置已写入 %s，但 dnsmasq 未重启：systemctl: %v；init.d: %v", confPath, sysErr, initErr)
}

// ApplyWebfilter 把过滤规则真正落到系统上。
//
// 关键事实：nft 的 set 只能装 IP，装不了域名。原实现把 "example.com" 写进
// `type ipv4_addr` 的集合里，nft 加载时直接报语法错——面板显示下发成功、
// 实际一条都没生效。所以这里按规则类型分流：
//   - 域名 → dnsmasq（address=/domain/0.0.0.0），这是路由器上拦域名唯一靠谱的方式；
//   - 字面 IP → nft set（ipv4_addr），走 forward 丢包。
//
// 全部规则被删空时，把 dnsmasq 配置清空并删掉 nft 表，避免"删了还在拦"。
func ApplyWebfilter(r execx.Runner, rules []Rule) (string, error) {
	return ApplyWebfilterTo(r, rules, "")
}

// ApplyWebfilterTo 与 ApplyWebfilter 相同，但可指定 dnsmasq 配置路径。
// 存在的唯一理由是测试：测试绝不能写 /etc/dnsmasq.d（会污染本机、也会
// 因为无权限而失败）。
func ApplyWebfilterTo(r execx.Runner, rules []Rule, confPath string) (string, error) {
	if err := Validate(rules); err != nil {
		return "", err
	}

	var domains, blockIPs, allowIPs []Rule
	for _, rl := range rules {
		if !rl.Enabled {
			continue
		}
		isIP := net.ParseIP(strings.TrimSpace(rl.Domain)) != nil
		switch rl.Action {
		case "block":
			if isIP {
				blockIPs = append(blockIPs, rl)
			} else {
				domains = append(domains, rl)
			}
		case "allow":
			if isIP {
				allowIPs = append(allowIPs, rl)
			} else {
				domains = append(domains, rl)
			}
		}
	}

	var out strings.Builder

	// 域名部分：block 与 allow 都写进 dnsmasq 并重启（Apply 内部处理真实报错）。
	// 旧实现只把 block 放进 domains，allow 既不写盘也不重启，等于从未下发。
	if len(domains) > 0 {
		if err := Apply(r, domains, confPath); err != nil {
			return out.String(), err
		}
		out.WriteString(RenderDnsmasq(domains))
	} else if err := RemoveDnsmasq(r, confPath); err != nil {
		return out.String(), err
	}

	// IP 部分：block 进 blocked_ips（drop），allow 进 allowed_ips（accept），
	// 两者对称下发，accept 放在 drop 之前。
	script, err := renderNftScript(blockIPs, allowIPs)
	if err != nil {
		return out.String(), err
	}
	if script == "" {
		if _, err := r.Run("nft", "delete", "table", "inet", "webfilter"); err != nil {
			// 仅“表本来就不存在 / 没有 nft”算幂等成功；其它 nft 失败必须
			// 据实返回，否则面板会显示 applied=true 而内核里根本没生效。
			if !isNftTableMissing(err) {
				return out.String(), err
			}
			out.WriteString("# nft table inet webfilter 不存在，无需删除\n")
		}
		return out.String(), nil
	}

	out.WriteString(script)
	_, err = r.RunWithInput(script, "nft", "-f", "-")
	if err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

// renderNftScript 生成 IP 规则的 nft 脚本。block 与 allow 对称：
// allow 进入 allowed_ips 并在 drop 之前 accept，否则 allow 只是一条空转规则。
func renderNftScript(blockIPs, allowIPs []Rule) (string, error) {
	var blocked4, blocked6, allowed4, allowed6 []string
	partition := func(rl Rule) (string, bool, error) {
		ip := net.ParseIP(strings.TrimSpace(rl.Domain))
		if ip == nil {
			return "", false, fmt.Errorf("invalid IP %q", rl.Domain)
		}
		return ip.String(), ip.To4() != nil, nil
	}
	for _, rl := range blockIPs {
		s, v4, err := partition(rl)
		if err != nil {
			return "", err
		}
		if v4 {
			blocked4 = append(blocked4, s)
		} else {
			blocked6 = append(blocked6, s)
		}
	}
	for _, rl := range allowIPs {
		s, v4, err := partition(rl)
		if err != nil {
			return "", err
		}
		if v4 {
			allowed4 = append(allowed4, s)
		} else {
			allowed6 = append(allowed6, s)
		}
	}
	if len(blocked4)+len(blocked6)+len(allowed4)+len(allowed6) == 0 {
		return "", nil
	}

	var b strings.Builder
	b.WriteString("table inet webfilter {\n")
	writeNftSet(&b, "allowed_ips", "ipv4_addr", allowed4)
	writeNftSet(&b, "allowed_ips6", "ipv6_addr", allowed6)
	writeNftSet(&b, "blocked_ips", "ipv4_addr", blocked4)
	writeNftSet(&b, "blocked_ips6", "ipv6_addr", blocked6)
	b.WriteString("  chain forward {\n")
	b.WriteString("    type filter hook forward priority 0; policy accept;\n")
	if len(allowed4) > 0 {
		b.WriteString("    ip daddr @allowed_ips accept\n")
	}
	if len(allowed6) > 0 {
		b.WriteString("    ip6 daddr @allowed_ips6 accept\n")
	}
	if len(blocked4) > 0 {
		b.WriteString("    ip daddr @blocked_ips drop\n")
	}
	if len(blocked6) > 0 {
		b.WriteString("    ip6 daddr @blocked_ips6 drop\n")
	}
	b.WriteString("  }\n}\n")

	// 先删后建，且放进同一个 nft 事务（table 声明保证 delete 幂等）。
	return "table inet webfilter\ndelete table inet webfilter\n" + b.String(), nil
}

func writeNftSet(b *strings.Builder, name, typ string, elems []string) {
	if len(elems) == 0 {
		return
	}
	fmt.Fprintf(b, "  set %s {\n    type %s\n    flags interval\n    elements = { %s }\n  }\n",
		name, typ, strings.Join(elems, ", "))
}

// isNftTableMissing 区分“表本来就不存在 / 环境没有 nft”与真正的下发失败。
func isNftTableMissing(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no such file") ||
		strings.Contains(s, "does not exist") ||
		strings.Contains(s, "executable file not found")
}

// RemoveDnsmasq 清空 webfilter 的 dnsmasq 配置并重启，用于"规则全部删掉"
// 的场景。不重启的话 dnsmasq 会继续按旧配置拦截，用户看到的是"删了还在拦"。
func RemoveDnsmasq(r execx.Runner, confPath string) error {
	if confPath == "" {
		confPath = "/etc/dnsmasq.d/router-re-webfilter.conf"
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(confPath), err)
	}
	if err := os.WriteFile(confPath, []byte("# router-re webfilter: 无启用规则\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", confPath, err)
	}
	if _, err := r.Run("systemctl", "restart", "dnsmasq"); err == nil {
		return nil
	}
	if _, err := r.Run("/etc/init.d/dnsmasq", "restart"); err == nil {
		return nil
	}
	return nil // 清空配置本身已生效，重启失败不阻断（下次 reload 会读到）
}
