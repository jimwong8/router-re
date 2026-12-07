package dhcp

import (
	"strings"
	"testing"
)

func validV6Server() V6Server {
	return V6Server{
		Enabled:       true,
		Iface:         "br-lan",
		RangeStart:    "fd00::100",
		RangeEnd:      "fd00::200",
		PrefixLen:     64,
		LeaseTimeSec:  43200,
		DNS:           []string{"fd00::1"},
		Domain:        "lab.local",
		RAEnabled:     true,
		RALifetimeSec: 3600,
		RapidCommit:   true,
	}
}

func TestV6ServerValidAndRender(t *testing.T) {
	s := validV6Server()
	if err := ValidateV6Server(s); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	out := RenderDhcpRangeV6(s)
	for _, want := range []string{"dhcp-range=", "enable-ra", "option6:dns-server"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestV6ServerDifferent64(t *testing.T) {
	s := validV6Server()
	s.RangeEnd = "fd01::200"
	if err := ValidateV6Server(s); err == nil {
		t.Fatalf("expected error for different /64")
	}
}

func TestV6ServerStartGtEnd(t *testing.T) {
	s := validV6Server()
	s.RangeStart, s.RangeEnd = s.RangeEnd, s.RangeStart
	if err := ValidateV6Server(s); err == nil {
		t.Fatalf("expected error for start>end")
	}
}

func TestV6ServerPrefixLen200(t *testing.T) {
	s := validV6Server()
	s.PrefixLen = 200
	if err := ValidateV6Server(s); err == nil {
		t.Fatalf("expected error for prefix_len 200")
	}
}

func TestV6ServerLeaseTooShort(t *testing.T) {
	s := validV6Server()
	s.LeaseTimeSec = 10
	if err := ValidateV6Server(s); err == nil {
		t.Fatalf("expected error for lease 10")
	}
}

func TestV6ServerDisabledEmpty(t *testing.T) {
	s := V6Server{}
	if err := ValidateV6Server(s); err != nil {
		t.Fatalf("disabled empty should pass: %v", err)
	}
	out := RenderDhcpRangeV6(s)
	if out != "# ipv6 dhcp disabled\n" {
		t.Fatalf("got %q", out)
	}
}

func TestV6ServerDNSInject(t *testing.T) {
	s := validV6Server()
	s.DNS = []string{"1.2.3.4\nreboot"}
	if err := ValidateV6Server(s); err == nil {
		t.Fatalf("expected error for dns injection")
	}
}

func TestV6ServerWarningsNoRA(t *testing.T) {
	s := validV6Server()
	s.RAEnabled = false
	if len(s.Warnings()) == 0 {
		t.Fatalf("expected warnings without RA")
	}
}
