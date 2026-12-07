package server

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/firewall"
)

// fakeResolve 按表达式返回固定展开结果（不依赖真实识别层与本机网络状态）。
func fakeResolve(m map[string][]string) func(...string) ([]string, []string) {
	return func(exprs ...string) ([]string, []string) {
		var out []string
		for _, e := range exprs {
			out = append(out, m[e]...)
		}
		return out, nil
	}
}

func TestExpandFirewallPlainCIDRUnchanged(t *testing.T) {
	rules := []firewall.Rule{{Chain: "forward", Src: "10.0.0.0/8", Dst: "192.168.1.0/24", Action: "accept", Comment: "plain"}}
	expanded, warnings := expandFirewallPatterns(rules, fakeResolve(nil))
	if len(expanded) != 1 || expanded[0].Src != "10.0.0.0/8" || expanded[0].Dst != "192.168.1.0/24" || expanded[0].Comment != "plain" {
		t.Fatalf("expanded=%+v", expanded)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings=%v", warnings)
	}
}

func TestExpandFirewallPatternCartesian(t *testing.T) {
	resolve := fakeResolve(map[string][]string{
		"fd00:200:*":    {"fd00:200::1", "fd00:200::2"},
		"@device:aa:bb": {"fd00:200::9"},
	})
	rules := []firewall.Rule{{Chain: "forward", Src: "fd00:200:*", Dst: "@device:aa:bb", Action: "drop", Comment: "v6"}}
	expanded, warnings := expandFirewallPatterns(rules, resolve)
	if len(warnings) != 0 {
		t.Fatalf("warnings=%v", warnings)
	}
	if len(expanded) != 2 {
		t.Fatalf("expanded=%d want 2: %+v", len(expanded), expanded)
	}
	if expanded[0].Src != "fd00:200::1" || expanded[1].Src != "fd00:200::2" {
		t.Fatalf("srcs=%q,%q", expanded[0].Src, expanded[1].Src)
	}
	for _, r := range expanded {
		if r.Dst != "fd00:200::9" || r.Comment != "v6" || r.Action != "drop" {
			t.Fatalf("rule=%+v", r)
		}
	}
}

func TestExpandFirewallEmptyResultDropped(t *testing.T) {
	rules := []firewall.Rule{
		{Chain: "forward", Src: "fd00:999:*", Dst: "10.0.0.1", Action: "drop"},
		{Chain: "forward", Src: "10.0.0.2", Action: "accept"},
	}
	expanded, warnings := expandFirewallPatterns(rules, fakeResolve(nil))
	if len(expanded) != 1 || expanded[0].Src != "10.0.0.2" {
		t.Fatalf("expanded=%+v", expanded)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "#0") || !strings.Contains(joined, "fd00:999:*") {
		t.Fatalf("warnings 缺序号/表达式: %v", warnings)
	}
}

func TestExpandFirewallCap64(t *testing.T) {
	addrs := make([]string, 0, 32)
	for i := 0; i < 32; i++ {
		addrs = append(addrs, "fd00::"+itoa(i))
	}
	// 32 个源 × 32 个目的 = 1024，须截断到 64
	m := map[string][]string{"fd00:*": addrs, "fd01:*": addrs}
	resolve := fakeResolve(m)
	rules := []firewall.Rule{{Chain: "forward", Src: "fd00:*", Dst: "fd01:*", Action: "drop"}}
	expanded, warnings := expandFirewallPatterns(rules, resolve)
	if len(expanded) != 64 {
		t.Fatalf("expanded=%d want 64", len(expanded))
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "64") {
		t.Fatalf("warnings 应说明截断: %v", warnings)
	}
}

func TestExpandFirewallGroupRefPassthrough(t *testing.T) {
	rules := []firewall.Rule{{Chain: "forward", Src: "@group:办公网", Dst: "10.0.0.0/8", Action: "accept"}}
	expanded, warnings := expandFirewallPatterns(rules, fakeResolve(nil))
	if len(expanded) != 1 || expanded[0].Src != "@group:办公网" || len(warnings) != 0 {
		t.Fatalf("expanded=%+v warnings=%v", expanded, warnings)
	}
}
