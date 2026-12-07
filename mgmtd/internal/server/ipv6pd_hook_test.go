package server

import (
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

func TestOnPDPrefixChangedEmpty(t *testing.T) {
	s := &Server{}
	a, err := s.onPDPrefixChanged("", "prefix 2409:8a5c:6419:d990::/60", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !(a.RefreshLANAddress && a.TriggerDDNS && a.UpdateHosts) {
		t.Fatalf("expected all true, got %+v", a)
	}
}

func TestOnPDPrefixChangedChanged(t *testing.T) {
	s := &Server{}
	a, err := s.onPDPrefixChanged("prefix 2409:8a5c:6419:d900::/60", "prefix 2409:8a5c:6419:d990::/60", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !(a.RefreshLANAddress && a.TriggerDDNS && a.UpdateHosts) {
		t.Fatalf("expected all true, got %+v", a)
	}
}

func TestOnPDPrefixChangedSame(t *testing.T) {
	s := &Server{}
	a, err := s.onPDPrefixChanged("prefix 2409:8a5c:6419:d990::/60", "prefix 2409:8a5c:6419:d990::/60", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.RefreshLANAddress || a.TriggerDDNS || a.UpdateHosts {
		t.Fatalf("expected all false, got %+v", a)
	}
}

func TestOnPDPrefixChangedInvalid(t *testing.T) {
	s := &Server{}
	if _, err := s.onPDPrefixChanged("prefix 2409:8a5c:6419:d900::/60", "garbage", "", 0); err == nil {
		t.Fatal("expected error")
	}
}

func TestRunPrefixHook(t *testing.T) {
	s := &Server{}
	a := ipv6.HookActions{TriggerDDNS: true, UpdateHosts: true, Reason: "prefix changed"}
	log := s.runPrefixHook(a, "", ipv6.PrefixState{})
	if len(log) < 2 {
		t.Fatalf("expected at least 2 entries, got %d: %v", len(log), log)
	}
}
