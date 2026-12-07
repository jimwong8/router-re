package ipv6

import (
	"net/netip"
	"strings"
	"testing"
)

func mustPrefix(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatalf("ParsePrefix(%q): %v", s, err)
	}
	return p
}

func TestSubPrefix(t *testing.T) {
	cases := []struct {
		name         string
		delegated    string
		delegatedLen int
		lanIndex     int
		wantPrefix   string
		wantLen      int
	}{
		{"56 lan3", "2409:8a5c:6419:d900::", 56, 3, "2409:8a5c:6419:d930::/60", 60},
		{"56 lan3 with /56 input", "2409:8a5c:6419:d900::/56", 56, 3, "2409:8a5c:6419:d930::/60", 60},
		{"56 lan0", "2409:8a5c:6419:d900::/56", 56, 0, "2409:8a5c:6419:d900::/60", 60},
		{"64 lan2 third /68", "2409:8a5c:6419:d900::/64", 64, 2, "2409:8a5c:6419:d900:2000::/68", 68},
		{"124 lan1 no overflow", "2409:8a5c:6419:d900::/124", 124, 1, "2409:8a5c:6419:d900::1/128", 128},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, gotLen, err := SubPrefix(c.delegated, c.delegatedLen, c.lanIndex)
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if gotLen != c.wantLen {
				t.Fatalf("len: got %d want %d", gotLen, c.wantLen)
			}
			if got != c.wantPrefix {
				t.Fatalf("prefix: got %s want %s", got, c.wantPrefix)
			}
			p := mustPrefix(t, got)
			if p.Addr().Is4() || p != p.Masked() || p.Bits() != c.wantLen {
				t.Fatalf("not a masked IPv6 network: %s", got)
			}
		})
	}
}

func TestSubPrefixErrors(t *testing.T) {
	cases := []struct {
		name         string
		delegated    string
		delegatedLen int
		lanIndex     int
	}{
		{"negative lanIndex", "2409:8a5c:6419:d900::", 56, -1},
		{"zero delegatedLen", "2409:8a5c:6419:d900::", 0, 0},
		{"delegatedLen > 128", "2409:8a5c:6419:d900::", 129, 0},
		{"IPv4 input", "192.168.1.1", 24, 0},
		{"garbage abc", "abc", 56, 0},
		{"lanIndex overflow /56", "2409:8a5c:6419:d900::", 56, 16},
		{"lanIndex overflow /124", "2409:8a5c:6419:d900::", 124, 16},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, err := SubPrefix(c.delegated, c.delegatedLen, c.lanIndex); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestAutoPrefixForLAN(t *testing.T) {
	addr, subLen, err := AutoPrefixForLAN("2409:8a5c:6419:d900::", 56, 3)
	if err != nil {
		t.Fatal(err)
	}
	if subLen != 60 {
		t.Fatalf("subLen: got %d want 60", subLen)
	}
	if !strings.HasSuffix(addr, "::1") {
		t.Fatalf("addr %q does not end with ::1", addr)
	}
	want := "2409:8a5c:6419:d930::1"
	if addr != want {
		t.Fatalf("addr: got %s want %s", addr, want)
	}
	p := mustPrefix(t, "2409:8a5c:6419:d930::/60")
	a, err := netip.ParseAddr(addr)
	if err != nil || !p.Contains(a) {
		t.Fatalf("addr %s not in %s (err=%v)", addr, p, err)
	}
}

func TestAutoPrefixForLANInvalid(t *testing.T) {
	if _, _, err := AutoPrefixForLAN("abc", 56, 3); err == nil {
		t.Fatal("expected error for garbage delegated prefix")
	}
}
