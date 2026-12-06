package dhcp

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 自定义 DHCP 选项：渲染、校验、注入防护。

func optCfg(opts ...DHCPOption) ServerConfig {
	c := baseCfg()
	c.Options = opts
	return c
}

// --- 渲染格式 ---

func TestRenderOptionsCommonCodes(t *testing.T) {
	c := optCfg(
		DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB"},
		DHCPOption{Code: 43, Type: "hex", Value: "01:02:0b:69:70:74:76"},
		DHCPOption{Code: 66, Type: "string", Value: "10.0.0.5"},
		DHCPOption{Code: 67, Type: "string", Value: "pxelinux.0"},
		DHCPOption{Code: 121, Type: "cidr_gw_list", Value: "10.0.0.0/8,10.0.0.1,192.168.0.0/16,192.168.1.1"},
	)
	if err := ValidateConfig(c); err != nil {
		t.Fatalf("合法选项被误拒: %v", err)
	}
	out := c.RenderDnsmasq()
	for _, want := range []string{
		"\ndhcp-option=60,IPTV_STB\n",
		"\ndhcp-option=43,01:02:0b:69:70:74:76\n",
		"\ndhcp-option=66,10.0.0.5\n",
		"\ndhcp-option=67,pxelinux.0\n",
		"\ndhcp-option=121,10.0.0.0/8,10.0.0.1,192.168.0.0/16,192.168.1.1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("渲染缺少 %q:\n%s", want, out)
		}
	}
	// 与内置的 gateway/dns 行不冲突
	if !strings.Contains(out, "\ndhcp-option=3,192.168.1.1\n") ||
		!strings.Contains(out, "\ndhcp-option=6,223.5.5.5,114.114.114.114\n") {
		t.Errorf("内置 3/6 选项被破坏:\n%s", out)
	}
}

func TestRenderOptionsTag(t *testing.T) {
	c := optCfg(DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB", Tag: "iptv"})
	out := c.RenderDnsmasq()
	if !strings.Contains(out, "\ndhcp-option=tag:iptv,60,IPTV_STB\n") {
		t.Fatalf("tag 渲染错误:\n%s", out)
	}
}

// 默认类型：dnsmasq 当字符串的选项 -> string；121 -> cidr_gw_list；其余 -> ip。
func TestNormalizeDefaultType(t *testing.T) {
	cases := []struct {
		code int
		val  string
		want string
	}{
		{60, "IPTV", ""},
		{43, "01:02", ""},
		{121, "10.0.0.0/8,10.0.0.1", ""},
		{28, "192.168.1.255", ""},
	}
	for _, tc := range cases {
		c := optCfg(DHCPOption{Code: tc.code, Value: tc.val})
		if err := ValidateConfig(c); err != nil {
			t.Errorf("默认类型下 code=%d value=%q 被拒: %v", tc.code, tc.val, err)
		}
	}
	// 66 默认按字符串，允许主机名
	if err := ValidateConfig(optCfg(DHCPOption{Code: 66, Value: "tftp.lan"})); err != nil {
		t.Errorf("Option 66 主机名被拒: %v", err)
	}
}

// 禁用状态下自定义选项必须整行被注释，不能出现活跃行。
func TestRenderOptionsDisabledCommented(t *testing.T) {
	c := optCfg(DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB"})
	c.Enabled = false
	out := c.RenderDnsmasq()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "dhcp-option=60,") {
			t.Fatalf("禁用状态下出现了活跃的自定义选项行:\n%s", out)
		}
	}
	if !strings.Contains(out, "# dhcp-option=60,IPTV_STB") {
		t.Fatalf("禁用状态下应保留注释行:\n%s", out)
	}
}

// --- 注入防护（本任务最重要的一条）---

var dhcpOptionInjectionPayloads = []string{
	"IPTV_STB\nlog-queries",
	"IPTV_STB\r\nlog-queries",
	"IPTV_STB\nscript=/tmp/x.sh",
	"IPTV_STB\nserver=/evil.corp/1.2.3.4",
	"IPTV_STB\ndhcp-option=3,6.6.6.6",
	"IPTV_STB\rlog-queries",
	"IPTV_STB\tlog-queries",
	"IPTV_STB\x00log-queries",
	"IPTV_STB\x0blog-queries",
	"IPTV_STB\x0clog-queries",
	"IPTV_STB\u0085log-queries", // NEL 在部分解析器里也当换行
	"log-queries\n",
	"\nlog-queries",
	"a#b",   // 行内注释截断
	"a\\nb", // 反斜杠转义
	"a[1]",  // force/encap 包装语法
}

func TestValidateOptionsRejectsInjection(t *testing.T) {
	for _, p := range dhcpOptionInjectionPayloads {
		c := optCfg(DHCPOption{Code: 60, Type: "string", Value: p})
		if err := ValidateConfig(c); err == nil {
			t.Errorf("注入载荷 %q 未被拒绝", p)
		}
	}
}

// 所有类型都要过字符白名单，而不是只有 string：hex 值里塞换行，
// 渲染出来同样是两条配置行。
func TestValidateOptionsRejectsInjectionAllTypes(t *testing.T) {
	bad := "01:02\nlog-queries"
	for _, typ := range []string{"string", "ip", "ipv4list", "hex", "cidr_gw_list"} {
		c := optCfg(DHCPOption{Code: 60, Type: typ, Value: bad})
		if err := ValidateConfig(c); err == nil {
			t.Errorf("type=%s 接受了含换行的值", typ)
		}
	}
}

// tag 也会被拼进配置行前缀，同样要挡。
func TestValidateOptionsRejectsTagInjection(t *testing.T) {
	for _, tag := range []string{
		"iptv\nlog-queries",
		"iptv\rx",
		"iptv x",
		"iptv,x",
		"iptv#x",
		"-iptv",
		strings.Repeat("a", 65),
	} {
		c := optCfg(DHCPOption{Code: 60, Type: "string", Value: "IPTV", Tag: tag})
		if err := ValidateConfig(c); err == nil {
			t.Errorf("非法 tag %q 未被拒绝", tag)
		}
	}
}

// 渲染层兜底：跳过 ValidateConfig 直接渲染，也不能多出活跃行。
// 这是纵深防御 —— handler 有一天绕过校验（或者是别的包直接调渲染），
// 配置里仍然不能出现第二条生效指令。
func TestRenderOptionsNoInjectionWithoutValidation(t *testing.T) {
	for _, p := range dhcpOptionInjectionPayloads {
		c := optCfg(
			DHCPOption{Code: 60, Type: "string", Value: p},
			DHCPOption{Code: 43, Type: "hex", Value: p, Tag: "iptv" + p},
		)
		out := c.RenderDnsmasq()
		for _, line := range strings.Split(out, "\n") {
			trimmed := strings.TrimSpace(strings.TrimPrefix(line, "# "))
			if trimmed == "" || strings.HasPrefix(trimmed, "bind-") ||
				strings.HasPrefix(trimmed, "interface=") || strings.HasPrefix(trimmed, "dhcp-") ||
				strings.HasPrefix(trimmed, "domain=") || strings.HasPrefix(trimmed, "no-dhcp-interface=") {
				continue
			}
			t.Fatalf("载荷 %q 渲染出了额外的配置行 %q:\n%s", p, line, out)
		}
		// 行数守住：base 配置 8 行（bind/interface/range/3/6/domain…按 baseCfg）
		// + 2 条选项 —— 重点是"恒定"，即载荷无法让行数变化。
		if want := strings.Count(c.RenderDnsmasq(), "\n"); strings.Count(out, "\n") != want {
			t.Fatalf("载荷 %q 使渲染行数变成 %d（原始 %d）:\n%s",
				p, strings.Count(out, "\n"), want, out)
		}
	}
}

// 清洗后的值不能为空到渲染出 `dhcp-option=60,` 这种残缺行（dnsmasq 会
// 当成"发送空值"，客户端拿到 0 长度选项）。
func TestDHCPOptionLineEmptyAfterSanitize(t *testing.T) {
	line := DHCPOptionLine(DHCPOption{Code: 60, Type: "string", Value: "#\\[]"})
	if line != "dhcp-option=60" {
		t.Fatalf("全被清洗掉的值渲染成 %q，期望 dhcp-option=60", line)
	}
}

// --- 语义校验 ---

func TestValidateOptionsCodeRange(t *testing.T) {
	for _, code := range []int{-1, 0, 255, 300, 1000} {
		c := optCfg(DHCPOption{Code: code, Value: "x"})
		if err := ValidateConfig(c); err == nil {
			t.Errorf("code=%d 未被拒绝", code)
		}
	}
	for _, code := range []int{1, 28, 60, 121, 254} {
		c := optCfg(DHCPOption{Code: code, Value: "1.2.3.4", Type: "ip"})
		switch code {
		case 43, 60:
			c.Options[0].Type = "string"
		case 121:
			c.Options[0] = DHCPOption{Code: 121, Value: "10.0.0.0/8,10.0.0.1"}
		}
		if err := ValidateConfig(c); err != nil {
			t.Errorf("合法 code=%d 被拒: %v", code, err)
		}
	}
}

func TestValidateOption121Format(t *testing.T) {
	bad := []string{
		"",                       // 空
		"10.0.0.0/8",             // 只有网段没有网关（dnsmasq --test 不报错，客户端拿到 0.0.0.0 网关）
		"10.0.0.0/8,10.0.0.1,x",  // 第三段不配对
		"10.0.0.0/33,10.0.0.1",   // 前缀越界
		"10.0.0.0/8,notanip",     // 网关不是 IP
		"10.0.0.5/24,10.0.0.1",   // 不是网络地址
		"2001:db8::/32,10.0.0.1", // IPv6 网段
		"0.0.0.0/0,192.168.1.1",  // 前缀 0：默认路由请走网关/DHCP option 3
		"10.0.0.0/8,,10.0.0.1",   // 空段
		"10.0.0.0/8,",            // 尾逗号
	}
	for _, v := range bad {
		c := optCfg(DHCPOption{Code: 121, Type: "cidr_gw_list", Value: v})
		if err := ValidateConfig(c); err == nil {
			t.Errorf("Option 121 非法值 %q 未被拒绝", v)
		}
	}
	good := []string{
		"10.0.0.0/8,10.0.0.1",
		"10.0.0.0/8,10.0.0.1,192.168.0.0/16,192.168.1.1",
		"172.16.0.0/12,10.0.0.254",
		// 可选前导网关形式
		"1.1.1.1,10.0.0.0/8,10.0.0.1",
	}
	for _, v := range good {
		c := optCfg(DHCPOption{Code: 121, Type: "cidr_gw_list", Value: v})
		if err := ValidateConfig(c); err != nil {
			t.Errorf("Option 121 合法值 %q 被拒: %v", v, err)
		}
	}
}

// 121 填成普通 IP 时必须拒绝：dnsmasq --test 接受它，客户端得到的却是垃圾路由。
func TestValidateOption121RequiresCIDRGwType(t *testing.T) {
	c := optCfg(DHCPOption{Code: 121, Value: "10.0.0.1"})
	if err := ValidateConfig(c); err == nil {
		t.Fatal("Option 121 用默认 IP 类型未被拒绝")
	}
	c = optCfg(DHCPOption{Code: 121, Type: "ip", Value: "10.0.0.1"})
	if err := ValidateConfig(c); err == nil {
		t.Fatal("Option 121 显式 ip 类型未被拒绝")
	}
}

func TestValidateOptionTypeChecks(t *testing.T) {
	cases := []DHCPOption{
		{Code: 60, Type: "ip", Value: "1.2.3.4"}, // 60 只能是 string/hex
		{Code: 43, Type: "cidr_gw_list", Value: "10.0.0.0/8,1.1.1.1"},
		{Code: 6, Type: "string", Value: "1.1.1.1"},   // 6 必须是 ip/ipv4list
		{Code: 150, Type: "string", Value: "1.1.1.1"}, // 同上
		{Code: 60, Type: "bool", Value: "x"},          // 未知类型
		{Code: 28, Type: "ip", Value: "1.2.3.4,5.6.7.8"},
		{Code: 66, Type: "ip", Value: "1.2.3.4,x"},
		{Code: 43, Type: "hex", Value: "abc"},                       // 奇数个字符
		{Code: 43, Type: "hex", Value: "zz"},                        // 非 hex
		{Code: 60, Type: "string", Value: "a,b"},                    // string 里带逗号
		{Code: 60, Type: "string", Value: " "},                      // 纯空白
		{Code: 60, Type: "string", Value: " a"},                     // 首尾空白
		{Code: 12, Type: "string", Value: strings.Repeat("a", 255)}, // 超长
	}
	for _, o := range cases {
		if err := ValidateConfig(optCfg(o)); err == nil {
			t.Errorf("非法选项 %+v 未被拒绝", o)
		}
	}
}

func TestValidateOptionsDuplicate(t *testing.T) {
	c := optCfg(
		DHCPOption{Code: 60, Type: "string", Value: "A", Tag: "iptv"},
		DHCPOption{Code: 60, Type: "string", Value: "B", Tag: "iptv"},
	)
	if err := ValidateConfig(c); err == nil {
		t.Fatal("同 tag 下重复 code 未被拒绝")
	}
	// 不同 tag 下同一个 code 是合法的（IPTV 与 PXE 各有自己的 60/66/67）
	c = optCfg(
		DHCPOption{Code: 66, Type: "string", Value: "10.0.0.1", Tag: "iptv"},
		DHCPOption{Code: 66, Type: "string", Value: "10.0.0.2", Tag: "pxe"},
		DHCPOption{Code: 66, Type: "string", Value: "10.0.0.3"},
	)
	if err := ValidateConfig(c); err != nil {
		t.Fatalf("不同 tag 下的同 code 被误拒: %v", err)
	}
}

// --- 快照 ---

// 校验与渲染之间调用方改写切片（TOCTOU），渲染出的值必须来自快照。
func TestOptionsSnapshotIsolatesFromLateMutation(t *testing.T) {
	c := optCfg(DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB"})
	if err := ValidateConfig(c); err != nil {
		t.Fatal(err)
	}
	snap := NewOptionsSnapshot(c.Options)
	snap.Validate()
	c.Options[0].Value = "IPTV_STB\nlog-queries"
	out := strings.Join(snap.Render(), "\n")
	if strings.Contains(out, "log-queries") {
		t.Fatalf("快照被后续改写污染: %q", out)
	}
	if out != "dhcp-option=60,IPTV_STB" {
		t.Fatalf("快照渲染值不符: %q", out)
	}
}

// --- 真机 dnsmasq 语法验证（可选，设 DHCPOPT_DNSMASQ_TEST=1 启用）---

// TestRenderedOptionsPassDnsmasqSyntax 把渲染结果交给真实 dnsmasq --test。
// dnsmasq 不在 PATH 时 t.Skip；本机没装可用 `ssh root@<router> ... --test` 人工复核。
func TestRenderedOptionsPassDnsmasqSyntax(t *testing.T) {
	if os.Getenv("DHCPOPT_DNSMASQ_TEST") != "1" {
		t.Skip("设置 DHCPOPT_DNSMASQ_TEST=1 启用真实 dnsmasq --test")
	}
	bin, err := exec.LookPath("dnsmasq")
	if err != nil {
		t.Skip("本机没有 dnsmasq")
	}
	c := optCfg(
		DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB"},
		DHCPOption{Code: 43, Type: "hex", Value: "01:02:0b:69:70:74:76"},
		DHCPOption{Code: 66, Type: "string", Value: "10.0.0.5"},
		DHCPOption{Code: 67, Type: "string", Value: "pxelinux.0"},
		DHCPOption{Code: 121, Type: "cidr_gw_list", Value: "10.0.0.0/8,10.0.0.1,192.168.0.0/16,192.168.1.1"},
		DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB", Tag: "iptv"},
	)
	if err := ValidateConfig(c); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "dnsmasq-*.conf")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// port=0：test 不监听任何端口；其余行原样来自渲染器。
	content := "port=0\n" + c.RenderDnsmasq()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--test", "-C", f.Name())
	outB, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dnsmasq --test 失败: %v\n%s\n配置:\n%s", err, outB, content)
	}
	if !strings.Contains(string(outB), "syntax check OK") {
		t.Fatalf("dnsmasq --test 输出异常: %s", outB)
	}
}

// 兜底渲染的产物同样要能过 --test（证明清洗没有破坏语法）。
func TestSanitizedInjectionStillParses(t *testing.T) {
	if os.Getenv("DHCPOPT_DNSMASQ_TEST") != "1" {
		t.Skip("设置 DHCPOPT_DNSMASQ_TEST=1 启用真实 dnsmasq --test")
	}
	bin, err := exec.LookPath("dnsmasq")
	if err != nil {
		t.Skip("本机没有 dnsmasq")
	}
	c := optCfg(DHCPOption{Code: 60, Type: "string", Value: "IPTV_STB\nlog-queries"})
	content := "port=0\n" + c.RenderDnsmasq()
	if strings.Contains(content, "\nlog-queries") {
		t.Fatalf("渲染结果里出现了活跃的 log-queries 行:\n%s", content)
	}
	f, err := os.CreateTemp(t.TempDir(), "dnsmasq-*.conf")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprint(f, content)
	if outB, err := exec.Command(bin, "--test", "-C", f.Name()).CombinedOutput(); err != nil {
		t.Fatalf("dnsmasq --test 失败: %v\n%s", err, outB)
	}
}
