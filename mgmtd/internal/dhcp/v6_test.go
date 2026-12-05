package dhcp

import (
	"strings"
	"testing"
)

func TestV6RenderContainsRangeAndRA(t *testing.T) {
	c := ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "br-lan",
			RangeStart: "192.168.1.100",
			RangeEnd:   "192.168.1.200",
			Netmask:    "255.255.255.0",
		},
		Enabled:      true,
		V6RangeStart: "fd00::100",
		V6RangeEnd:   "fd00::200",
		V6PrefixLen:  64,
		EnableRA:     true,
	}
	out := c.RenderDnsmasq()
	if !contains(out, "dhcp-range=fd00::100,fd00::200,64,12h") {
		t.Fatalf("missing v6 range line: %s", out)
	}
	if !contains(out, "enable-ra") {
		t.Fatalf("missing enable-ra: %s", out)
	}
}

// TestV6LeaseTimeUsesConfig 验证 v6 租期沿用 c.LeaseTime，空则回落 12h。
func TestV6LeaseTimeUsesConfig(t *testing.T) {
	// 设置 LeaseTime="8h"，v6 行应带 ,8h 而非硬编码的 ,12h
	c := ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "br-lan",
			LeaseTime:  "8h",
		},
		Enabled:      true,
		V6RangeStart: "fd00::100",
		V6RangeEnd:   "fd00::200",
		V6PrefixLen:  64,
	}
	out := c.RenderDnsmasq()
	if !contains(out, "dhcp-range=fd00::100,fd00::200,64,8h") {
		t.Fatalf("expected v6 lease 8h, got:\n%s", out)
	}

	// LeaseTime 为空时应回落 12h
	c2 := c
	c2.LeaseTime = ""
	out2 := c2.RenderDnsmasq()
	if !contains(out2, "dhcp-range=fd00::100,fd00::200,64,12h") {
		t.Fatalf("expected v6 lease fallback 12h, got:\n%s", out2)
	}
}

func TestV6PrefixLenInvalid(t *testing.T) {
	base := ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "br-lan",
			RangeStart: "192.168.1.100",
			RangeEnd:   "192.168.1.200",
			Netmask:    "255.255.255.0",
		},
		Enabled:      true,
		V6RangeStart: "fd00::100",
		V6RangeEnd:   "fd00::200",
	}
	for _, plen := range []int{0, 129} {
		c := base
		c.V6PrefixLen = plen
		if err := ValidateConfig(c); err == nil {
			t.Fatalf("expected error for %d", plen)
		}
	}
}

func TestV6EmptyPoolNoRender(t *testing.T) {
	c := ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "br-lan",
			RangeStart: "192.168.1.100",
			RangeEnd:   "192.168.1.200",
			Netmask:    "255.255.255.0",
		},
		Enabled: true,
	}
	out := c.RenderDnsmasq()
	if contains(out, "fd00::") {
		t.Fatalf("unexpected v6 line: %s", out)
	}
}

func TestV6ValidatePure(t *testing.T) {
	c := ServerConfig{
		DHCPConfig:   DHCPConfig{Interface: "eth1"},
		V6RangeStart: "fd00::100",
		V6RangeEnd:   "fd00::200",
		V6PrefixLen:  64,
		EnableRA:     true,
	}
	if err := ValidateV6Config(c); err != nil {
		t.Fatalf("pure v6 config should pass: %v", err)
	}
}

// TestNoDhcpInterfaceDisabled 禁用时若 Interface 非空必须输出 no-dhcp-interface；
// 启用时或 Interface 为空时不得输出。
func TestNoDhcpInterfaceDisabled(t *testing.T) {
	// 启用：不应出现 no-dhcp-interface
	enabled := baseCfg()
	out := enabled.RenderDnsmasq()
	if strings.Contains(out, "no-dhcp-interface") {
		t.Fatalf("启用时不应出现 no-dhcp-interface:\n%s", out)
	}

	// 禁用且 Interface 非空：应出现激活的 no-dhcp-interface=lan
	disabled := baseCfg()
	disabled.Enabled = false
	out = disabled.RenderDnsmasq()
	if !strings.Contains(out, "no-dhcp-interface=lan") {
		t.Fatalf("禁用且 Interface 非空应输出 no-dhcp-interface=lan:\n%s", out)
	}

	// 禁用但 Interface 为空：不应出现 no-dhcp-interface
	noIface := baseCfg()
	noIface.Enabled = false
	noIface.Interface = ""
	out = noIface.RenderDnsmasq()
	if strings.Contains(out, "no-dhcp-interface") {
		t.Fatalf("Interface 为空时不应出现 no-dhcp-interface:\n%s", out)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// p131 validate
