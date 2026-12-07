package route

import (
	"strings"
	"testing"
)

func TestRenderStaticCommands(t *testing.T) {
	routes := []StaticRoute{
		{Dest: "10.0.0.0/8", Gateway: "192.168.1.1", Device: "eth0", Metric: 100},
		{Dest: "0.0.0.0/0", Gateway: "192.168.1.254", Device: "wan0"},
	}
	cmds := RenderStaticCommands(routes)
	if len(cmds) != 2 {
		t.Fatalf("expected 2 commands, got %d", len(cmds))
	}
	if !strings.Contains(cmds[0], "ip route replace 10.0.0.0/8") {
		t.Fatalf("unexpected first command: %s", cmds[0])
	}
	if !strings.Contains(cmds[0], "via 192.168.1.1") {
		t.Fatalf("expected gateway via, got %s", cmds[0])
	}
	if !strings.Contains(cmds[0], "dev eth0") {
		t.Fatalf("expected device, got %s", cmds[0])
	}
	if !strings.Contains(cmds[0], "metric 100") {
		t.Fatalf("expected metric, got %s", cmds[0])
	}
}

func TestRenderStaticCommandsIPv6(t *testing.T) {
	routes := []StaticRoute{
		{Dest: "fd00:200::/64", Gateway: "fd00:200::1", Device: "eth0", Metric: 100},
		{Dest: "::/0", Gateway: "fe80::1", Device: "wan0"},
	}
	cmds := RenderStaticCommands(routes)
	if len(cmds) != 2 {
		t.Fatalf("expected 2 commands, got %d: %v", len(cmds), cmds)
	}
	if cmds[0] != "ip -6 route replace fd00:200::/64 via fd00:200::1 dev eth0 metric 100" {
		t.Fatalf("v6 static command mismatch: %s", cmds[0])
	}
	if !strings.HasPrefix(cmds[1], "ip -6 route replace ::/0 via fe80::1 dev wan0") {
		t.Fatalf("v6 default static command mismatch: %s", cmds[1])
	}
}

func TestRenderStaticCommandsMixedFamilyKeptAsIs(t *testing.T) {
	// Dest v6 + Gateway v4：渲染层保持原样（ip -6 + v4 网关），下发时 ip 报错由 handler 返回 500，
	// 见 RenderStaticCommands 函数注释——不能在渲染层静默改写或吞掉。
	cmds := RenderStaticCommands([]StaticRoute{{Dest: "fd00::/64", Gateway: "192.168.1.1", Device: "eth0"}})
	if len(cmds) != 1 || cmds[0] != "ip -6 route replace fd00::/64 via 192.168.1.1 dev eth0" {
		t.Fatalf("mixed family must render as-is: %v", cmds)
	}
}

func TestSplitPriorityOrder(t *testing.T) {
	priority := []string{"static_route", "domain", "port", "protocol", "multilink", "default_gateway"}
	if len(SplitPriority) != len(priority) {
		t.Fatalf("expected %d priorities, got %d", len(priority), len(SplitPriority))
	}
	for i := range priority {
		if SplitPriority[i] != priority[i] {
			t.Fatalf("priority %d expected %s, got %s", i, priority[i], SplitPriority[i])
		}
	}
}
