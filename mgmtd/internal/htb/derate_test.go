package htb

import (
	"strings"
	"testing"
)

func TestDerateFactorAll(t *testing.T) {
	cases := map[string]float64{
		"fiber":    0.98,
		"ethernet": 0.95,
		"pppoe":    0.90,
		"mobile":   0.85,
		"unknown":  0.95,
	}
	for m, want := range cases {
		got, err := DerateFactor(m)
		if err != nil {
			t.Fatalf("%s: %v", m, err)
		}
		if got != want {
			t.Fatalf("%s: got %v want %v", m, got, want)
		}
	}
	if _, err := DerateFactor("wifi"); err == nil {
		t.Fatal("expected error for unknown media")
	}
}

func TestUsableRatePPPoE(t *testing.T) {
	got, err := UsableRate(100, "pppoe")
	if err != nil {
		t.Fatal(err)
	}
	if got != 90.00 {
		t.Fatalf("got %v want 90.00", got)
	}
}

func TestUsableRateZero(t *testing.T) {
	if _, err := UsableRate(0, "fiber"); err == nil {
		t.Fatal("expected error")
	}
}

func TestUsableRateTooHigh(t *testing.T) {
	if _, err := UsableRate(100001, "fiber"); err == nil {
		t.Fatal("expected error")
	}
}

func TestRootRateMbitEmptyName(t *testing.T) {
	p := LinkProfile{Name: "", RatedMbit: 100, Media: "fiber"}
	if _, err := p.RootRateMbit(); err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestExplainDerateContains(t *testing.T) {
	s := ExplainDerate(100, "pppoe")
	if !strings.Contains(s, "折算") {
		t.Fatalf("missing 折算: %s", s)
	}
	if !strings.Contains(s, "90.00") {
		t.Fatalf("missing 90.00: %s", s)
	}
}

func TestExplainDerateUnsupported(t *testing.T) {
	s := ExplainDerate(100, "wifi")
	if !strings.Contains(s, "不支持") {
		t.Fatalf("missing 不支持: %s", s)
	}
}