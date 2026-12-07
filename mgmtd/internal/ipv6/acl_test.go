package ipv6

import (
	"fmt"
	"strings"
	"testing"
)

func TestNormalizeMACThreeFormats(t *testing.T) {
	want := "aa:bb:cc:dd:ee:ff"
	for _, in := range []string{
		"aa:bb:cc:dd:ee:ff",
		"AA-BB-CC-DD-EE-FF",
		"aabb.ccdd.eeff",
	} {
		got, err := NormalizeMAC(in)
		if err != nil {
			t.Fatalf("NormalizeMAC(%q) error: %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeMAC(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeMACInvalid(t *testing.T) {
	for _, in := range []string{"", "aa:bb:cc:dd:ee", "aabbccddeeff", "gg:bb:cc:dd:ee:ff", "aa:bb:cc:dd:ee:ff:00"} {
		if got, err := NormalizeMAC(in); err == nil {
			t.Fatalf("NormalizeMAC(%q) = %q, want error", in, got)
		}
	}
}

func TestValidateMACACLBasic(t *testing.T) {
	if err := ValidateMACACL(MACACL{Mode: "disable"}); err != nil {
		t.Fatalf("disable must allow empty MACs: %v", err)
	}
	if err := ValidateMACACL(MACACL{Mode: "whitelist"}); err == nil {
		t.Fatal("whitelist with no MACs must fail")
	}
	if err := ValidateMACACL(MACACL{Mode: "blacklist", MACs: []string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF"}}); err != nil {
		t.Fatalf("duplicates (case-insensitive) must be accepted: %v", err)
	}
	if err := ValidateMACACL(MACACL{Mode: "allow", MACs: []string{"aa:bb:cc:dd:ee:ff"}}); err == nil {
		t.Fatal("unknown mode must fail")
	}
}

func TestValidateMACACL513(t *testing.T) {
	macs := make([]string, 0, 513)
	for i := 0; i < 513; i++ {
		macs = append(macs, fmt.Sprintf("00:11:22:33:%02x:%02x", i/256, i%256))
	}
	if err := ValidateMACACL(MACACL{Mode: "whitelist", MACs: macs}); err == nil {
		t.Fatal("513 unique MACs must fail (max 512)")
	}
	// 513 input entries but only 512 unique ones must pass.
	if err := ValidateMACACL(MACACL{Mode: "whitelist", MACs: append(macs[:512], macs[511])}); err != nil {
		t.Fatalf("513 entries with one duplicate must pass: %v", err)
	}
}

func TestRenderDHCP6ACLDisable(t *testing.T) {
	cmds, err := RenderDHCP6ACL(MACACL{Mode: "disable"}, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ip6tables -F DHCP6_ACL", "ip6tables -X DHCP6_ACL"}
	if len(cmds) != len(want) {
		t.Fatalf("cmds = %q, want %q", cmds, want)
	}
	for i := range want {
		if cmds[i] != want[i] {
			t.Fatalf("cmds[%d] = %q, want %q", i, cmds[i], want[i])
		}
	}
}

func TestRenderDHCP6ACLWhitelistOrder(t *testing.T) {
	cmds, err := RenderDHCP6ACL(MACACL{Mode: "whitelist", MACs: []string{
		"AA:BB:CC:DD:EE:FF", "11:22:33:44:55:66",
	}}, "br-lan")
	if err != nil {
		t.Fatal(err)
	}
	adds := 0
	accept, drop := -1, -1
	for i, c := range cmds {
		if strings.HasPrefix(c, "ipset add dhcp6_acl ") {
			adds++
		}
		if strings.Contains(c, "-j ACCEPT") {
			accept = i
		}
		if strings.Contains(c, "-j DROP") {
			drop = i
		}
		if strings.Contains(c, "||") {
			t.Fatalf("shell operator must not appear: %q", c)
		}
	}
	if adds != 2 || accept < 0 || drop < 0 || accept >= drop {
		t.Fatalf("adds=%d accept=%d drop=%d cmds=%q", adds, accept, drop, cmds)
	}
	n := len(cmds)
	if cmds[n-2] != "ip6tables -C INPUT -p udp --dport 547 -j DHCP6_ACL" ||
		cmds[n-1] != "ip6tables -I INPUT 1 -p udp --dport 547 -j DHCP6_ACL" {
		t.Fatalf("tail hooks wrong: %q", cmds[n-2:])
	}
	for _, want := range []string{
		"ip6tables -N DHCP6_ACL",
		"ip6tables -F DHCP6_ACL",
		"ipset create dhcp6_acl hash:mac -exist",
		"ipset flush dhcp6_acl",
		"ipset add dhcp6_acl aa:bb:cc:dd:ee:ff -exist",
	} {
		found := false
		for _, c := range cmds {
			if c == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing command %q in %q", want, cmds)
		}
	}
}

func TestRenderDHCP6ACLBlacklistOrder(t *testing.T) {
	cmds, err := RenderDHCP6ACL(MACACL{Mode: "blacklist", MACs: []string{"aa:bb:cc:dd:ee:ff"}}, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	drop, accept := -1, -1
	for i, c := range cmds {
		if strings.Contains(c, "-j DROP") && strings.Contains(c, "--match-set") {
			drop = i
		}
		if strings.Contains(c, "-j ACCEPT") && !strings.Contains(c, "--match-set") {
			accept = i
		}
	}
	if drop < 0 || accept < 0 || drop >= accept {
		t.Fatalf("blacklist order wrong: drop=%d accept=%d cmds=%q", drop, accept, cmds)
	}
}

func TestRenderDHCP6ACLInvalidIface(t *testing.T) {
	if _, err := RenderDHCP6ACL(MACACL{Mode: "disable"}, "eth0 br0"); err == nil {
		t.Fatal("iface with space must fail")
	}
	if _, err := RenderDHCP6ACL(MACACL{Mode: "whitelist", MACs: []string{"aa:bb:cc:dd:ee:ff"}}, ""); err == nil {
		t.Fatal("empty iface must fail")
	}
}
