package ipv6

import "testing"

func TestRAAdvancedInheritRAMTU(t *testing.T) {
	if got := InheritRAMTU(nil); got != 0 {
		t.Fatalf("nil: got %d want 0", got)
	}
	if got := InheritRAMTU([]ParentWAN{}); got != 0 {
		t.Fatalf("empty: got %d want 0", got)
	}
	if got := InheritRAMTU([]ParentWAN{{Iface: "a", RAMTU: 1500}, {Iface: "b", RAMTU: 1420}}); got != 1420 {
		t.Fatalf("min: got %d want 1420", got)
	}
	if got := InheritRAMTU([]ParentWAN{{Iface: "a", RAMTU: 0}}); got != 0 {
		t.Fatalf("zero: got %d want 0", got)
	}
}

func TestRAAdvancedValidate(t *testing.T) {
	base := RAAdvanced{
		Iface:             "eth0",
		RAFlags:           0,
		DNS:               []string{"2400:3200::1"},
		RAMTU:             1500,
		LeaseTime:         300,
		ValidLifetime:     3600,
		PreferredLifetime: 1800,
		Prefix:            "2001:db8::",
		PrefixLen:         64,
	}
	if err := ValidateRAAdvanced(base); err != nil {
		t.Fatalf("base valid: %v", err)
	}

	// RAMTU out of range
	bad := base
	bad.RAMTU = 1200
	if err := ValidateRAAdvanced(bad); err == nil {
		t.Fatal("RAMTU=1200 should error")
	}

	// DNS contains IPv4
	bad = base
	bad.DNS = []string{"8.8.8.8"}
	if err := ValidateRAAdvanced(bad); err == nil {
		t.Fatal("IPv4 DNS should error")
	}

	// DHCPv6 cross /64
	bad = base
	bad.DHCPv6Enabled = true
	bad.DHCPv6Start = "2001:db8::10"
	bad.DHCPv6End = "2001:db9::20"
	if err := ValidateRAAdvanced(bad); err == nil {
		t.Fatal("cross /64 should error")
	}

	// iface with newline
	bad = base
	bad.Iface = "eth0\n"
	if err := ValidateRAAdvanced(bad); err == nil {
		t.Fatal("iface with newline should error")
	}
}

func TestRAAdvancedRenderFlags(t *testing.T) {
	cases := []struct {
		flag int
		want string
	}{
		{0, "option ra_flags 'none'"},
		{1, "option ra_flags 'managed-config'"},
		{2, "option ra_flags 'managed-config other-config'"},
	}
	for _, tc := range cases {
		c := RAAdvanced{
			Iface:             "eth0",
			Enabled:           true,
			RAFlags:           tc.flag,
			DNS:               []string{"2400:3200::1", "240e::1"},
			RAMTU:             1500,
			LeaseTime:         300,
			ValidLifetime:     3600,
			PreferredLifetime: 1800,
			Prefix:            "2001:db8::",
			PrefixLen:         64,
		}
		out := RenderOdhcpd(c, 0)
		if !containsStr2(out, tc.want) {
			t.Fatalf("flag %d: output missing %q:\n%s", tc.flag, tc.want, out)
		}
	}
}

func containsStr2(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
