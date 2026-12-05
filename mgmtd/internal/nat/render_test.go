package nat

import (
	"strings"
	"testing"
)

func TestRenderMasquerade(t *testing.T) {
	rules := []NATRule{
		{Type: "masquerade", Interface: "eth0"},
	}
	out := RenderNftables(rules)
	if !strings.Contains(out, "masquerade") {
		t.Fatalf("expected 'masquerade', got:\n%s", out)
	}
	if !strings.Contains(out, "postrouting") {
		t.Fatalf("expected postrouting chain, got:\n%s", out)
	}
}

// 字段语义（与前端 SecurityPlus.vue 的 NAT Tab 一致）：
//
//	SrcPort = 源端口（SNAT 侧），DstPort = 目的端口（外部访问端口），
//	ToPort  = 映射到内网的端口，DstAddr = 内网目标 IP。
//
// 曾经把 SrcPort 当 dport 用，导致前端把外部端口填在 dst_port 里时匹配不到。
func TestRenderPortForward(t *testing.T) {
	rules := []NATRule{
		{Type: "portforward", Proto: "tcp", DstAddr: "192.168.1.10", DstPort: "8080"},
	}
	out := RenderNftables(rules)
	if !strings.Contains(out, "dnat to") {
		t.Fatalf("expected 'dnat to', got:\n%s", out)
	}
	// dnat target should include the DstAddr
	if !strings.Contains(out, "192.168.1.10") {
		t.Fatalf("expected dst addr in dnat, got:\n%s", out)
	}
	// dport 必须来自 DstPort（外部访问端口），且只出现一次
	if !strings.Contains(out, "tcp dport 8080") {
		t.Fatalf("expected 'tcp dport 8080'（DstPort 作为匹配端口）, got:\n%s", out)
	}
	if strings.Contains(out, "tcp tcp") {
		t.Fatalf("proto duplicated:\n%s", out)
	}
}

func TestRenderPortForwardToPort(t *testing.T) {
	rules := []NATRule{
		{Type: "portforward", Proto: "tcp", DstAddr: "192.168.1.10", DstPort: "8080", ToPort: "8081"},
	}
	out := RenderNftables(rules)
	// ToPort 与匹配端口不同时，作为 dnat 的端口后缀
	if !strings.Contains(out, "dnat to 192.168.1.10:8081") {
		t.Fatalf("expected to-port suffix, got:\n%s", out)
	}
}

func TestRenderEmptyNoRules(t *testing.T) {
	out := RenderNftables(nil)
	// even with no rules, both chains should exist so the hooks are defined
	if !strings.Contains(out, "postrouting") || !strings.Contains(out, "prerouting") {
		t.Fatalf("expected both chains, got:\n%s", out)
	}
	if strings.Contains(out, "masquerade") {
		t.Fatalf("expected no masquerade with zero rules, got:\n%s", out)
	}
	if strings.Contains(out, "dnat to") {
		t.Fatalf("expected no dnat with zero rules, got:\n%s", out)
	}
}
