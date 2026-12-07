package ipv6

import "testing"

func TestNDPRelayValidate(t *testing.T) {
	base := NDPRelayConfig{
		LANIface: "br-lan",
		WANIface: "eth0",
		Prefixes: []string{"2001:db8::/64"},
		Enabled:  true,
		ProxyNDP: true,
	}
	if err := ValidateNDPRelay(base); err != nil {
		t.Fatalf("base valid: %v", err)
	}

	// same iface
	bad := base
	bad.WANIface = bad.LANIface
	if err := ValidateNDPRelay(bad); err == nil {
		t.Fatal("same iface should error")
	}

	// IPv4 prefix
	bad = base
	bad.Prefixes = []string{"192.168.1.0/24"}
	if err := ValidateNDPRelay(bad); err == nil {
		t.Fatal("IPv4 prefix should error")
	}

	// 9 prefixes
	bad = base
	bad.Prefixes = make([]string, 9)
	for i := range bad.Prefixes {
		bad.Prefixes[i] = "2001:db8::/64"
	}
	if err := ValidateNDPRelay(bad); err == nil {
		t.Fatal("9 prefixes should error")
	}
}

func TestNDPRelayPlan(t *testing.T) {
	disabled := NDPRelayConfig{Enabled: false, LANIface: "br-lan", WANIface: "eth0"}
	if plan := RenderNDPRelayPlan(disabled); len(plan.Commands) != 0 {
		t.Fatalf("disabled should have 0 commands, got %d", len(plan.Commands))
	}

	enabled := NDPRelayConfig{
		LANIface: "br-lan",
		WANIface: "eth0",
		Prefixes: []string{"2001:db8::/64"},
		Enabled:  true,
		ProxyNDP: true,
	}
	plan := RenderNDPRelayPlan(enabled)
	joined := ""
	for _, c := range plan.Commands {
		joined += c + "\n"
	}
	if !containsSubstring(joined, "proxy_ndp=1") {
		t.Fatalf("missing proxy_ndp=1: %s", joined)
	}
	if !containsSubstring(joined, "accept_ra=2") {
		t.Fatalf("missing accept_ra=2: %s", joined)
	}
}

func TestParseNDPProxyTable(t *testing.T) {
	text := "2001:db8::5 dev eth0 proxy\ngarbage line here\n"
	got, err := ParseNDPProxyTable(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 valid address, got %d: %v", len(got), got)
	}
}

func containsSubstring(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
