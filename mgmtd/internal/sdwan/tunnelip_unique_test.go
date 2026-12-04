package sdwan

import (
	"strings"
	"testing"
)

// Two sites sharing a tunnel address must be rejected by name.
//
// This is what a copy-pasted site row looks like, and it is invisible in the
// generated config: each tunnel carries the *local* site's tunnel_ip as a /32,
// so a duplicate only shows up later as an address conflict on the wire.
func TestValidateRejectsDuplicateTunnelIP(t *testing.T) {
	m := Mesh{
		Name:      "wan",
		Transport: TransportGRE,
		Sites: []Site{
			{Name: "hq", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}, TunnelIP: "10.255.0.1"},
			{Name: "branch-a", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}, TunnelIP: "10.255.0.9"},
			{Name: "branch-b", PublicIP: "192.0.2.3", Subnets: []string{"10.3.0.0/24"}, TunnelIP: "10.255.0.9"},
		},
	}
	err := m.Validate()
	if err == nil {
		t.Fatal("重复的 tunnel_ip 应被拒绝")
	}
	if !strings.Contains(err.Error(), "branch-a") || !strings.Contains(err.Error(), "branch-b") {
		t.Errorf("错误信息应点名两个站点，实际: %v", err)
	}
}

// Distinct tunnel addresses must still pass — the check must not reject a
// valid mesh.
func TestValidateAcceptsDistinctTunnelIP(t *testing.T) {
	m := Mesh{
		Name:      "wan",
		Transport: TransportGRE,
		Sites: []Site{
			{Name: "hq", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}, TunnelIP: "10.255.0.1"},
			{Name: "branch-a", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}, TunnelIP: "10.255.0.2"},
		},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("合法 mesh 不应被拒: %v", err)
	}
}

// IPsec has no tunnel_ip, so the same duplicate must not trip the check.
func TestValidateIgnoresTunnelIPForIPsec(t *testing.T) {
	m := Mesh{
		Name:      "wan",
		Transport: TransportIPsec,
		PSK:       "at-least-eight",
		Sites: []Site{
			{Name: "hq", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}},
			{Name: "branch-a", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}},
		},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("IPsec mesh 不应因 tunnel_ip 被拒: %v", err)
	}
}
