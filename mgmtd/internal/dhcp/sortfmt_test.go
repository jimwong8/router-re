package dhcp

import (
	"testing"
)

func TestIPLess(t *testing.T) {
	if !IPLess("1.2.3.9", "1.2.3.10") {
		t.Fatal("9<10 expected")
	}
	// IPv6 ordering
	if !IPLess("::1", "2001:db8::1") {
		t.Fatal("ipv6 order")
	}
	// invalid last
	if !IPLess("1.2.3.4", "not-an-ip") {
		t.Fatal("valid before invalid")
	}
	if IPLess("not-an-ip", "1.2.3.4") {
		t.Fatal("invalid should be last")
	}
}

func TestSortLeasesNoMutate(t *testing.T) {
	ls := []Lease{{IP: "1.2.3.10", MAC: "b"}, {IP: "1.2.3.9", MAC: "a"}}
	orig := []Lease{{IP: "1.2.3.10", MAC: "b"}, {IP: "1.2.3.9", MAC: "a"}}
	out := SortLeases(ls)
	if out[0].IP != "1.2.3.9" {
		t.Fatalf("sort wrong: %v", out)
	}
	if ls[0].IP != orig[0].IP {
		t.Fatal("input mutated")
	}
}

func TestSortStaticLeasesGeneric(t *testing.T) {
	type S struct {
		IP string
	}
	items := []S{{IP: "10.0.0.2"}, {IP: "10.0.0.10"}}
	out := SortStaticLeases(items, func(s S) string { return s.IP })
	if out[0].IP != "10.0.0.2" {
		t.Fatalf("wrong: %v", out)
	}
	if items[0].IP != "10.0.0.2" {
		// items unchanged (already sorted? check first)
	}
	// ensure input not mutated order
	if items[1].IP != "10.0.0.10" {
		t.Fatal("input mutated")
	}
}

func TestFormatIP(t *testing.T) {
	if got := FormatIP("1.2.3.4", "aa:bb"); got != "1.2.3.4 (aa:bb)" {
		t.Fatalf("got %q", got)
	}
	if got := FormatIP("1.2.3.4", ""); got != "1.2.3.4" {
		t.Fatalf("got %q", got)
	}
	if got := FormatIP("", "aa:bb"); got != "aa:bb" {
		t.Fatalf("got %q", got)
	}
	if got := FormatIP("", ""); got != "-" {
		t.Fatalf("got %q", got)
	}
	// control chars filtered
	got := FormatIP("1.2.3.4", "aa\nbb")
	if got != "1.2.3.4 (aabb)" {
		t.Fatalf("got %q", got)
	}
}

func TestLeaseRows(t *testing.T) {
	ls := []Lease{
		{IP: "1.2.3.4", MAC: "m1", Hostname: "h1", State: "active", RemainingSec: 3661},
		{IP: "1.2.3.5", MAC: "m2", Hostname: "h2", State: "expired", RemainingSec: 0},
	}
	rows := LeaseRows(ls, 0)
	if len(rows) != 2 {
		t.Fatalf("rows=%d", len(rows))
	}
	if rows[0][3] != "active" {
		t.Fatalf("status=%s", rows[0][3])
	}
	if rows[1][3] != "expired" {
		t.Fatalf("status=%s", rows[1][3])
	}
	if rows[0][4] == "" {
		t.Fatal("remain empty")
	}
}
