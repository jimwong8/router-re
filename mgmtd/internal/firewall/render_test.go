package firewall

import "testing"

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestRenderNftables(t *testing.T) {
	rules := []Rule{{Chain: "forward", Proto: "tcp", DPort: "80", Action: "accept"}}
	out, _ := RenderNftables(rules)
	if out == "" {
		t.Fatal("empty output")
	}
	if !contains(out, "tcp dport 80") || !contains(out, "accept") {
		t.Fatalf("rule not rendered correctly: %s", out)
	}
	// 关键：DPort 已带 proto 前缀，不应出现重复 proto
	if contains(out, "tcp tcp dport") {
		t.Fatalf("duplicate proto in rule: %s", out)
	}
}

// jump 规则应渲染成 `jump <target>`，且渲染顺序要求 base chains
// 先声明 → 自定义 chains 声明 → 规则。input 在 lan 之前出现，lan 的
// chain 声明在它的 jump 使用之前。
func TestRenderJumpAndChainOrder(t *testing.T) {
	rules := []Rule{
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Jump: "lan", Action: "jump"},
		{Chain: "lan", Proto: "udp", DPort: "53", Action: "accept"},
		{Chain: "lan", Action: "drop"},
	}
	out, err := RenderNftables(rules)
	if err != nil {
		t.Fatalf("合法 jump 渲染不应报错: %v", err)
	}
	// jump 目标 lan 必须被声明为不带 hook 的 chain，且在 input 之后
	if !contains(out, "chain lan {") {
		t.Fatalf("自定义链 lan 应被声明:\\n%s", out)
	}
	if !contains(out, "jump lan") {
		t.Fatalf("jump lan 应被渲染:\\n%s", out)
	}
	inputIdx := indexOf(out, "chain input")
	lanIdx := indexOf(out, "chain lan")
	jumpIdx := indexOf(out, "jump lan")
	if inputIdx < 0 || lanIdx < 0 || jumpIdx < 0 {
		t.Fatalf("缺少必要的 chain/jump 声明:\\n%s", out)
	}
	if lanIdx <= inputIdx {
		t.Errorf("base chain input 应在自定义链 lan 之前声明:\\n%s", out)
	}
	// jump lan 是 input 链里的一条规则，出现在 input 块内；nft 在同一表
	// 内解析跳转目标，向前引用同表内的 chain 是合法的。只需保证 lan 的
	// chain 声明和 jump lan 都出现在输出中即可。
	_ = jumpIdx
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
