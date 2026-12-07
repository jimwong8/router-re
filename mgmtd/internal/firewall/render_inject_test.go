package firewall

import (
	"strings"
	"testing"
)

// 这些 payload 曾经能被原样写进 nft 脚本。渲染层现在按字段类型严格校验，
// 正确结果是“渲染直接报错”，而不是“把注入片段吞掉后照常出脚本”——后者仍
// 可能把语义悄悄改宽。这里两者都禁止：既要报错，输出里也不能出现注入内容。
func TestRenderNftablesNoInjection(t *testing.T) {
	const evil = "x\nflush ruleset"
	cases := []struct {
		name string
		rule Rule
	}{
		{"dst", Rule{Chain: "forward", Src: "10.0.0.0/8", Dst: evil, Proto: "tcp", DPort: "22", Action: "accept"}},
		{"src", Rule{Chain: "forward", Src: evil, Proto: "tcp", DPort: "22", Action: "accept"}},
		{"dport", Rule{Chain: "forward", Proto: "tcp", DPort: evil, Action: "accept"}},
		{"chain", Rule{Chain: "forward\nflush ruleset", Proto: "tcp", DPort: "22", Action: "accept"}},
		{"action", Rule{Chain: "forward", Proto: "tcp", DPort: "22", Action: "accept\nflush ruleset"}},
		{"proto", Rule{Chain: "forward", Proto: "tcp\nflush ruleset", DPort: "22", Action: "accept"}},
	}
	for _, c := range cases {
		out, err := RenderNftables([]Rule{c.rule})
		if strings.Contains(out, "flush ruleset") {
			t.Errorf("%s: 注入内容进入了渲染结果:\n%s", c.name, out)
		}
		if err == nil {
			t.Errorf("%s: 含注入字段应返回错误，实际接收", c.name)
		}
	}
}

// 合法规则必须照常渲染，白名单不能误伤。
func TestRenderNftablesAcceptsLegitRules(t *testing.T) {
	out, _ := RenderNftables([]Rule{
		{Chain: "forward", Src: "10.0.0.0/8", Dst: "192.168.1.0/24", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Proto: "udp", DPort: "53", Action: "accept"},
		{Chain: "forward", Proto: "icmp", Action: "drop"},
		{Chain: "forward", Src: "::1/128", Proto: "tcp", DPort: "8000-8100", Action: "accept"},
	})
	for _, want := range []string{
		"ip saddr 10.0.0.0/8 ip daddr 192.168.1.0/24 tcp dport 22 accept",
		"udp dport 53 accept",
		"icmp drop",
		// IPv6 地址必须用 ip6 前缀：nft 拿到 `ip saddr ::1/128` 会直接报
		// "Address family for hostname not supported"，这条规则永远存不进内核。
		"ip6 saddr ::1/128 tcp dport 8000-8100 accept",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("合法规则未正确渲染，期望包含 %q\n实际:\n%s", want, out)
		}
	}
}

// Validate 的字段级白名单：这些必须在调用 nft 之前就被拒。
func TestValidateRejectsMalformedFields(t *testing.T) {
	bad := []Rule{
		{Chain: "forward", Dst: "1.2.3.4; flush ruleset", Action: "accept"},
		{Chain: "forward; drop", DPort: "22", Action: "accept"},
		{Chain: "forward", Proto: "tcp", DPort: "99999", Action: "accept"},
		{Chain: "forward", Proto: "tcp", DPort: "22-", Action: "accept"},
		{Chain: "forward", Proto: "evil", Action: "accept"},
		{Chain: "forward", Action: "jump evil"},
		{Chain: "forward", Dst: "not-an-ip", Action: "accept"},
	}
	for i, r := range bad {
		if err := validateFields([]Rule{r}); err == nil {
			t.Errorf("第 %d 条非法规则未被拒绝: %+v", i, r)
		}
	}
}

func TestValidateFieldsAcceptsLegit(t *testing.T) {
	ok := []Rule{
		{Chain: "forward", Src: "192.168.0.0/16", Dst: "8.8.8.8", Proto: "tcp", DPort: "443", Action: "accept"},
		// 带匹配条件的 input drop 是正常用法，只拒 ICMP
		{Chain: "input", Proto: "icmp", Action: "drop"},
		// 先放行管理口、再默认拒绝，这是正确写法
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Action: "drop"},
		// 空 chain 默认归 forward
		{Proto: "tcp", DPort: "22", Action: "reject"},
	}
	if err := validateFields(ok); err != nil {
		t.Fatalf("合法规则被误拒: %v", err)
	}
}

// 自定义链现在合法：只要出现在某条规则的 Chain 字段里，就会被声明为
// 不带 hook 的普通 chain。不再在校验时拒绝“未知链”。
func TestValidateFieldsAcceptsCustomChain(t *testing.T) {
	if err := validateFields([]Rule{
		{Chain: "lan", Proto: "udp", DPort: "53", Action: "accept"},
	}); err != nil {
		t.Fatalf("自定义链应被接受: %v", err)
	}
}

// jump 到已声明的自定义链应当通过校验。
func TestValidateFieldsAcceptsJump(t *testing.T) {
	rules := []Rule{
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Jump: "lan", Action: "jump"},
		{Chain: "lan", Proto: "udp", DPort: "53", Action: "accept"},
		{Chain: "lan", Action: "drop"},
	}
	if err := validateFields(rules); err != nil {
		t.Fatalf("合法 jump 应该通过: %v", err)
	}
}

// jump 目标链必须已声明（至少有一条规则把它当作自己的 chain）。
func TestValidateFieldsRejectsJumpToUndeclared(t *testing.T) {
	err := validateFields([]Rule{
		{Chain: "input", Jump: "nonexistent", Action: "jump"},
	})
	if err == nil {
		t.Fatal("jump 到未声明的链应被拒绝")
	}
	if !strings.Contains(err.Error(), "未声明") {
		t.Errorf("错误信息应说明目标链未声明: %v", err)
	}
}

// jump 路径不能有环：A→B→A 应被拒绝。
func TestValidateFieldsRejectsJumpLoop(t *testing.T) {
	err := validateFields([]Rule{
		{Chain: "a", Jump: "b", Action: "jump"},
		{Chain: "b", Jump: "a", Action: "jump"},
	})
	if err == nil {
		t.Fatal("jump 环路应被拒绝")
	}
	if !strings.Contains(err.Error(), "环路") {
		t.Errorf("错误信息应说明存在环路: %v", err)
	}
}

// 自链环 A→A 也应被拒绝。
func TestValidateFieldsRejectsSelfJumpLoop(t *testing.T) {
	err := validateFields([]Rule{
		{Chain: "a", Jump: "a", Action: "jump"},
	})
	if err == nil {
		t.Fatal("自环 jump 应被拒绝")
	}
}

// 多层跳转无环应当通过：input→lan→dmz。
func TestValidateFieldsAcceptsMultiHopJump(t *testing.T) {
	rules := []Rule{
		{Chain: "input", Jump: "lan", Action: "jump"},
		{Chain: "lan", Jump: "dmz", Action: "jump"},
		{Chain: "dmz", Proto: "tcp", DPort: "80", Action: "accept"},
	}
	if err := validateFields(rules); err != nil {
		t.Fatalf("无环的多层 jump 应该通过: %v", err)
	}
}

// jump 规则的动作必须是 jump 或为空，不能和其它动作冲突。
func TestValidateFieldsRejectsJumpWithConflictingAction(t *testing.T) {
	err := validateFields([]Rule{
		{Chain: "input", Jump: "lan", Action: "drop"},
	})
	if err == nil {
		t.Fatal("jump 字段和 drop 动作冲突应被拒绝")
	}
}

// 裸 drop（无任何匹配条件）会切断管理通道，必须要求先有 input accept。
func TestValidateFieldsRejectsBareInputDrop(t *testing.T) {
	// 没有前置 accept → 拒绝
	err := validateFields([]Rule{{Chain: "input", Action: "drop"}})
	if err == nil {
		t.Fatal("无豁免的裸 input drop 应被拒绝")
	}
	if !strings.Contains(err.Error(), "管理通道") {
		t.Errorf("错误信息应说明会切断管理通道: %v", err)
	}

	// accept 排在 drop 之后 → 仍然拒绝（nft 顺序匹配，来不及）
	err = validateFields([]Rule{
		{Chain: "input", Action: "drop"},
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
	})
	if err == nil {
		t.Fatal("accept 排在 drop 之后应仍然被拒绝")
	}

	// 带匹配条件的 drop 不受限制
	if err := validateFields([]Rule{{Chain: "input", DPort: "23", Action: "drop"}}); err != nil {
		t.Errorf("带 dport 条件的 drop 不该被拒: %v", err)
	}
}

// 规则条数上限，防止一次请求让渲染与 nft 解析爆炸。
func TestValidateFieldsRejectsTooManyRules(t *testing.T) {
	rules := make([]Rule, 1001)
	for i := range rules {
		rules[i] = Rule{Proto: "tcp", DPort: "22", Action: "accept"}
	}
	if err := validateFields(rules); err == nil {
		t.Fatal("超过上限的规则数应被拒绝")
	}
}
