package firewall

import (
	"strings"
	"testing"
)

// 渲染层绝不能"丢掉写错的字段继续渲染"。
//
// 丢掉一个条件的后果是规则变宽，而不是规则消失：
//
//	{src: "写错的地址", action: "drop"}  →  无条件 drop
//
// 前者只掐一个网段，后者掐掉整个转发流量，而界面上两条长得一模一样。
func TestRenderRejectsInvalidFieldsInsteadOfDropping(t *testing.T) {
	cases := []struct {
		name string
		rule Rule
		want string // 期望错误里出现的关键词
	}{
		{"源地址写错", Rule{Chain: "forward", Src: "192.168.1.999", Action: "drop"}, "源地址"},
		{"目标地址写错", Rule{Chain: "forward", Dst: "not-an-ip", Action: "drop"}, "目标地址"},
		{"协议不认识", Rule{Chain: "forward", Proto: "evil", Action: "drop"}, "协议"},
		{"端口写错", Rule{Chain: "forward", Proto: "tcp", DPort: "99999x", Action: "drop"}, "端口"},
		{"有端口没协议", Rule{Chain: "forward", DPort: "22", Action: "accept"}, "没有协议"},
		{"动作不认识", Rule{Chain: "forward", Action: "jump evil"}, "动作"},
	}
	for _, c := range cases {
		_, err := RenderNftables([]Rule{c.rule})
		if err == nil {
			t.Errorf("%s: 应返回错误而不是静默丢弃，rule=%+v", c.name, c.rule)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 错误信息应提到 %q，实际 %q", c.name, c.want, err.Error())
		}
	}
}

// 合法规则必须照常渲染，不能因为加了校验就拒掉正常用法。
func TestRenderAcceptsNormalRules(t *testing.T) {
	rules := []Rule{
		{Chain: "forward", Src: "192.168.1.0/24", Proto: "tcp", DPort: "443", Action: "accept"},
		{Chain: "input", Proto: "icmp", Action: "drop"},
		{Chain: "forward", Dst: "1.1.1.1", Action: "reject"},
	}
	out, err := RenderNftables(rules)
	if err != nil {
		t.Fatalf("合法规则被拒: %v", err)
	}
	for _, want := range []string{"ip saddr 192.168.1.0/24", "tcp dport 443", "icmp drop", "ip daddr 1.1.1.1 reject"} {
		if !strings.Contains(out, want) {
			t.Errorf("渲染结果缺少 %q:\n%s", want, out)
		}
	}
}
