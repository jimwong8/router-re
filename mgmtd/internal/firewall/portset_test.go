package firewall

import (
	"strings"
	"testing"
)

// TestParsePortSetValid 覆盖所有合法形态，并断言归一化输出。
func TestParsePortSetValid(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"80", []string{"80"}},
		{"80,443", []string{"80", "443"}},
		{"443,80", []string{"80", "443"}}, // 排序
		{"8000-8100", []string{"8000-8100"}},
		{"80,443,8000-8100", []string{"80", "443", "8000-8100"}},
		{" 80 , 443 ", []string{"80", "443"}}, // 去空白
		{"80,443,80", []string{"80", "443"}},  // 去重
		{"1", []string{"1"}},
		{"65535", []string{"65535"}},
		{"1-65535", []string{"1-65535"}},
		{"22,80,443,8080,8443", []string{"22", "80", "443", "8080", "8443"}},
		// 区间合并：重叠
		{"80-90,85-100", []string{"80-100"}},
		// 区间合并：相邻（首尾相接）
		{"80-100,101-200", []string{"80-200"}},
		// 单端口落入区间
		{"85,80-90", []string{"80-90"}},
		// 两个不相邻区间保持分离
		{"80-90,100-110", []string{"80-90", "100-110"}},
		// 混写 + 合并
		{"443,80-90,85,1000", []string{"80-90", "443", "1000"}},
	}
	for _, c := range cases {
		got, err := ParsePortSet(c.in)
		if err != nil {
			t.Errorf("ParsePortSet(%q) 意外报错: %v", c.in, err)
			continue
		}
		if !equalStrings(got, c.want) {
			t.Errorf("ParsePortSet(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestParsePortSetInvalid 是这份解析器的安全边界：每个非法输入都必须报错，
// 且报错要带具体段位置和原因，不能"尽量解析"后返回一个看起来正常的结果。
func TestParsePortSetInvalid(t *testing.T) {
	cases := []struct {
		in       string
		wantSubs []string // 错误信息里必须出现的片段
	}{
		// 空元素
		{"80,,443", []string{"第 2 段", "为空"}},
		{",80", []string{"第 1 段", "为空"}},
		{"80,", []string{"第 2 段", "为空"}},
		{"", []string{"第 1 段", "为空"}},
		{"   ", []string{"第 1 段", "为空"}},
		{",", []string{"第 1 段", "为空"}},
		// 非数字
		{"abc", []string{"第 1 段", "不是纯数字"}},
		{"80,abc", []string{"第 2 段", "不是纯数字"}},
		{"80,8O", []string{"第 2 段", "不是纯数字"}},   // 字母 O
		{"80,4 43", []string{"第 2 段", "不是纯数字"}}, // 内部空格（去空白后仍是 "4 43"）
		{"0x50", []string{"第 1 段", "不是纯数字"}},    // 十六进制
		{"+80", []string{"第 1 段", "不是纯数字"}},
		{"80.0", []string{"第 1 段", "不是纯数字"}},
		// 越界
		{"0", []string{"第 1 段", "超出范围"}},
		{"65536", []string{"第 1 段", "超出范围"}},
		{"80,99999", []string{"第 2 段", "超出范围"}},
		{"70000-80000", []string{"第 1 段", "超出范围"}},
		{"80-65536", []string{"第 1 段", "超出范围"}},
		// 区间残缺
		{"80-", []string{"第 1 段", "格式不对"}},
		{"-80", []string{"第 1 段", "格式不对"}},
		{"-", []string{"第 1 段", "格式不对"}},
		{"1-2-3", []string{"第 1 段", "只允许一个"}},
		// 区间反了
		{"443-80", []string{"第 1 段", "区间反了"}},
		{"80,9000-8000", []string{"第 2 段", "区间反了"}},
		// 注入
		{"80}; drop all; {", []string{"第 1 段", "不是纯数字"}},
		{"80\nflush ruleset", []string{"第 1 段"}},
		{"80, { 1, 2 }", []string{"第 2 段", "不是纯数字"}},
		{"tcp dport 80", []string{"第 1 段"}},
		{"80;", []string{"第 1 段", "不是纯数字"}},
	}
	for _, c := range cases {
		got, err := ParsePortSet(c.in)
		if err == nil {
			t.Errorf("ParsePortSet(%q) 应报错，却返回 %v", c.in, got)
			continue
		}
		if got != nil {
			t.Errorf("ParsePortSet(%q) 报错时不应返回部分结果，得到 %v", c.in, got)
		}
		for _, sub := range c.wantSubs {
			if !strings.Contains(err.Error(), sub) {
				t.Errorf("ParsePortSet(%q) 错误信息应含 %q，实际 %q", c.in, sub, err.Error())
			}
		}
	}
}

// TestRenderPortSetShapes 断言渲染形态：单值裸写、多值用集合、区间原样。
func TestRenderPortSetShapes(t *testing.T) {
	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"80"}, "80"},
		{[]string{"8000-8100"}, "8000-8100"},
		{[]string{"80", "443"}, "{ 80, 443 }"},
		{[]string{"80", "443", "8000-8100"}, "{ 80, 443, 8000-8100 }"},
	}
	for _, c := range cases {
		if got := renderPortSet(c.parts); got != c.want {
			t.Errorf("renderPortSet(%v) = %q, want %q", c.parts, got, c.want)
		}
	}
}

// TestRenderNftablesPortList 端到端：逗号列表/区间混写要渲染成 nft 端口集合。
func TestRenderNftablesPortList(t *testing.T) {
	out, err := RenderNftables([]Rule{
		{Chain: "forward", Proto: "tcp", DPort: "80,443", Action: "accept"},
		{Chain: "forward", Proto: "tcp", DPort: "8000-8100", Action: "accept"},
		{Chain: "forward", Proto: "udp", DPort: "53,123,5000-5100", Action: "accept"},
	})
	if err != nil {
		t.Fatalf("合法端口集合不应报错: %v", err)
	}
	for _, want := range []string{
		"tcp dport { 80, 443 } accept",
		"tcp dport 8000-8100 accept",
		"udp dport { 53, 123, 5000-5100 } accept",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("渲染结果缺少 %q:\n%s", want, out)
		}
	}
}

// TestRenderNftablesPortInjection 注入串不能进入渲染结果。
func TestRenderNftablesPortInjection(t *testing.T) {
	payloads := []string{
		"80}; drop all; {",
		"80\nflush ruleset",
		"80, 443 } accept; drop all; #",
	}
	for _, p := range payloads {
		out, err := RenderNftables([]Rule{{Chain: "forward", Proto: "tcp", DPort: p, Action: "accept"}})
		if err == nil {
			t.Errorf("注入串 %q 应被 RenderNftables 拒绝，却渲染出:\n%s", p, out)
		}
	}
}

// TestValidateFieldsPortSet 断言 Validate 层对非法端口给出带段位置的报错，
// 对合法端口集合放行。
func TestValidateFieldsPortSet(t *testing.T) {
	// 合法
	if err := validateFields([]Rule{
		{Chain: "forward", Proto: "tcp", DPort: "80,443,8000-8100", Action: "accept"},
	}); err != nil {
		t.Fatalf("合法端口集合被拒: %v", err)
	}

	// 非法：报错须带 rule 索引、原始值、段位置
	cases := []struct {
		dport string
		subs  []string
	}{
		{"99999", []string{"invalid dport", "第 1 段", "超出范围"}},
		{"80,,443", []string{"第 2 段", "为空"}},
		{"80,65536", []string{"第 2 段", "超出范围"}},
		{"443-80", []string{"第 1 段", "区间反了"}},
		{"80}; drop all; {", []string{"第 1 段", "不是纯数字"}},
	}
	for _, c := range cases {
		err := validateFields([]Rule{
			{Chain: "forward", Proto: "tcp", DPort: "22", Action: "accept"},
			{Chain: "forward", Proto: "tcp", DPort: c.dport, Action: "accept"},
		})
		if err == nil {
			t.Errorf("dport=%q 应被 validateFields 拒绝", c.dport)
			continue
		}
		if !strings.Contains(err.Error(), "rule 1") {
			t.Errorf("dport=%q 错误应指出 rule 1，实际 %q", c.dport, err.Error())
		}
		for _, sub := range c.subs {
			if !strings.Contains(err.Error(), sub) {
				t.Errorf("dport=%q 错误应含 %q，实际 %q", c.dport, sub, err.Error())
			}
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
