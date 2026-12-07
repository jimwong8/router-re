package ipv6

import (
	"fmt"
	"testing"
)

func TestDiffPrefixChanged(t *testing.T) {
	old := PrefixState{Prefix: "2409:8a5c::", PrefixLen: 60, LANIndex: 0}
	new := PrefixState{Prefix: "2409:8a5c:1::", PrefixLen: 60, LANIndex: 0}
	a, err := DiffPrefix(old, new)
	if err != nil {
		t.Fatal(err)
	}
	if !a.RefreshLANAddress || !a.TriggerDDNS || !a.UpdateHosts {
		t.Fatalf("expected all true, got %+v", a)
	}
	if a.Reason != "prefix changed" {
		t.Fatalf("reason: %s", a.Reason)
	}
}

func TestDiffPrefixLANIndex(t *testing.T) {
	old := PrefixState{Prefix: "2409:8a5c::", PrefixLen: 60, LANIndex: 0}
	new := PrefixState{Prefix: "2409:8a5c::", PrefixLen: 60, LANIndex: 2}
	a, err := DiffPrefix(old, new)
	if err != nil {
		t.Fatal(err)
	}
	if !a.RefreshLANAddress {
		t.Fatalf("expected refresh true")
	}
	if a.TriggerDDNS || a.UpdateHosts {
		t.Fatalf("expected only refresh, got %+v", a)
	}
	if a.Reason != "lan index changed" {
		t.Fatalf("reason: %s", a.Reason)
	}
}

func TestDiffPrefixUnchanged(t *testing.T) {
	st := PrefixState{Prefix: "2409:8a5c::", PrefixLen: 60, LANIndex: 1}
	a, err := DiffPrefix(st, st)
	if err != nil {
		t.Fatal(err)
	}
	if a.RefreshLANAddress || a.TriggerDDNS || a.UpdateHosts {
		t.Fatalf("expected all false, got %+v", a)
	}
	if a.Reason != "unchanged" {
		t.Fatalf("reason: %s", a.Reason)
	}
}

func TestDiffPrefixInvalid(t *testing.T) {
	old := PrefixState{Prefix: "2409:8a5c::", PrefixLen: 60}
	cases := []PrefixState{
		{Prefix: "not-an-ip", PrefixLen: 60},
		{Prefix: "192.168.1.1", PrefixLen: 60},
		{Prefix: "2409:8a5c::", PrefixLen: 0},
		{Prefix: "2409:8a5c::", PrefixLen: 129},
		{Prefix: "2409:8a5c::", PrefixLen: 60, LANIface: "eth0\n"},
	}
	for _, c := range cases {
		if _, err := DiffPrefix(old, c); err == nil {
			t.Fatalf("expected error for %+v", c)
		}
	}
}

func TestParseDelegatedPrefixChange(t *testing.T) {
	oldRaw := "prefix 2409:8a5c:6419:d990::/60"
	newRaw := "prefix 2409:8a5c:6419:d991::/60"
	o, n, err := ParseDelegatedPrefixChange(oldRaw, newRaw)
	if err != nil {
		t.Fatal(err)
	}
	if o.Prefix != "2409:8a5c:6419:d990::" || o.PrefixLen != 60 {
		t.Fatalf("old: %+v", o)
	}
	if n.Prefix != "2409:8a5c:6419:d991::" || n.PrefixLen != 60 {
		t.Fatalf("new: %+v", n)
	}
}

func TestParseDelegatedPrefixChangeMissing(t *testing.T) {
	_, _, err := ParseDelegatedPrefixChange("no prefix here", "prefix 2409::/60")
	if err == nil {
		t.Fatal("expected error")
	}
	_, _, err = ParseDelegatedPrefixChange("prefix 2409::/60", "no prefix here")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestHookRunner(t *testing.T) {
	calls := 0
	h := HookRunner{
		DDNS: func(iface string) error {
			calls++
			return fmt.Errorf("ddns fail")
		},
		Hosts: func(prefix string, idx int) error {
			calls++
			return fmt.Errorf("hosts fail")
		},
	}
	// need fmt
	_ = calls
	a := HookActions{TriggerDDNS: true, UpdateHosts: true, Reason: "prefix changed"}
	errs := h.Run(a, "eth0", PrefixState{Prefix: "2409::", PrefixLen: 60})
	if len(errs) != 2 {
		t.Fatalf("expected 2 errors, got %d", len(errs))
	}
	if calls != 2 {
		t.Fatalf("expected both called, calls=%d", calls)
	}
	// success returns nil
	h2 := HookRunner{
		DDNS:  func(string) error { return nil },
		Hosts: func(string, int) error { return nil },
	}
	if r := h2.Run(a, "eth0", PrefixState{Prefix: "2409::", PrefixLen: 60}); r != nil {
		t.Fatalf("expected nil, got %v", r)
	}
}

func TestCanChain(t *testing.T) {
	if !CanChain(1) {
		t.Fatal("CanChain(1) should be true")
	}
	if CanChain(2) {
		t.Fatal("CanChain(2) should be false")
	}
}
