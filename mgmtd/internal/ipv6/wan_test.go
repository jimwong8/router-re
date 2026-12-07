package ipv6

import (
	"strings"
	"testing"
)

func TestValidateWANStaticOK(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeStatic, Enabled: true, Metric: 100,
		StaticAddr: "2001:db8::2", StaticPrefixLen: 64, StaticGateway: "2001:db8::1", MTU: 1500,
	}
	if err := ValidateWAN(c); err != nil {
		t.Fatalf("valid static rejected: %v", err)
	}
	out := RenderWAN(c)
	for _, kw := range []string{"ip -6 addr replace", "ip -6 route replace default via"} {
		if !strings.Contains(out, kw) {
			t.Errorf("RenderWAN missing %q:\n%s", kw, out)
		}
	}
}

func TestValidateWANDHCP(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeDHCP, Enabled: true,
		RequestPD: true, PDLength: 48, MTU: 0,
	}
	if err := ValidateWAN(c); err != nil {
		t.Fatalf("valid dhcp rejected: %v", err)
	}
	out := RenderWAN(c)
	for _, kw := range []string{"sysctl net.ipv6.conf.eth0.accept_ra=2", "dhcp6c"} {
		if !strings.Contains(out, kw) {
			t.Errorf("RenderWAN missing %q:\n%s", kw, out)
		}
	}
}

func TestValidateWANRelay(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeRelay, Enabled: true,
		RelayUpstream: "eth1", MTU: 0,
	}
	if err := ValidateWAN(c); err != nil {
		t.Fatalf("valid relay rejected: %v", err)
	}
	out := RenderWAN(c)
	for _, kw := range []string{"ip -6 route add fe80::/64 dev eth1", "ndppd"} {
		if !strings.Contains(out, kw) {
			t.Errorf("RenderWAN missing %q:\n%s", kw, out)
		}
	}
}

func TestValidateWANStaticIPv4Addr(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeStatic, Enabled: true, Metric: 100,
		StaticAddr: "192.168.1.2", StaticPrefixLen: 64, StaticGateway: "2001:db8::1",
	}
	if err := ValidateWAN(c); err == nil {
		t.Fatal("IPv4 static_addr must be rejected")
	}
}

func TestValidateWANDHCPPDLength70(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeDHCP, Enabled: true,
		RequestPD: true, PDLength: 70,
	}
	if err := ValidateWAN(c); err == nil {
		t.Fatal("PDLength=70 must be rejected")
	}
}

func TestValidateWANRelaySelf(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeRelay, Enabled: true,
		RelayUpstream: "eth0",
	}
	if err := ValidateWAN(c); err == nil {
		t.Fatal("relay upstream=self must be rejected")
	}
}

func TestValidateWANIfaceNewline(t *testing.T) {
	c := WANConfig{
		Iface: "eth0\n", Mode: WANModeDHCP, Enabled: true,
	}
	if err := ValidateWAN(c); err == nil {
		t.Fatal("iface with newline must be rejected")
	}
}

func TestRenderWAN(t *testing.T) {
	static := WANConfig{
		Iface: "eth0", Mode: WANModeStatic, Enabled: true, Metric: 100,
		StaticAddr: "2001:db8::2", StaticPrefixLen: 64, StaticGateway: "2001:db8::1",
	}
	if out := RenderWAN(static); !strings.Contains(out, "ip -6 addr replace") {
		t.Fatalf("static render missing keyword:\n%s", out)
	}

	dhcp := WANConfig{
		Iface: "eth0", Mode: WANModeDHCP, Enabled: true,
		RequestPD: true, PDLength: 48,
	}
	if out := RenderWAN(dhcp); !strings.Contains(out, "dhcp6c") {
		t.Fatalf("dhcp render missing keyword:\n%s", out)
	}

	relay := WANConfig{
		Iface: "eth0", Mode: WANModeRelay, Enabled: true,
		RelayUpstream: "eth1",
	}
	if out := RenderWAN(relay); !strings.Contains(out, "ndppd") {
		t.Fatalf("relay render missing keyword:\n%s", out)
	}

	disabled := static
	disabled.Enabled = false
	out := RenderWAN(disabled)
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "# ") {
			t.Fatalf("disabled render has uncommented line: %q\n%s", line, out)
		}
	}
}
func TestValidateWANMTU1200(t *testing.T) {
	c := WANConfig{
		Iface: "eth0", Mode: WANModeDHCP, Enabled: true, MTU: 1200,
	}
	if err := ValidateWAN(c); err == nil {
		t.Fatal("MTU=1200 must be rejected")
	}
}