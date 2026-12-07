package vpn

import (
	"encoding/base64"
	"strings"
	"testing"
)

const testServerPub = "SERVERPUBKEY0000000000000000000000000000000000="

func TestNewClientPeerValid(t *testing.T) {
	c, err := NewClientPeer("phone-1", testServerPub, "vpn.example.com:51820",
		"10.8.0.2/32", []string{"1.1.1.1", "8.8.8.8"}, nil)
	if err != nil {
		t.Fatalf("NewClientPeer: %v", err)
	}
	if c.PublicKey == "" || c.PrivateKey == "" {
		t.Fatalf("keys must be non-empty: pub=%q priv=%q", c.PublicKey, c.PrivateKey)
	}
	if c.PublicKey == c.PrivateKey {
		t.Fatalf("public and private key must differ")
	}
	if c.PersistentKeepalive != 25 {
		t.Fatalf("keepalive default = %d, want 25", c.PersistentKeepalive)
	}
	if c.MTU != 1420 {
		t.Fatalf("mtu default = %d, want 1420", c.MTU)
	}
	if len(c.AllowedIPs) != 2 || c.AllowedIPs[0] != "0.0.0.0/0" || c.AllowedIPs[1] != "::/0" {
		t.Fatalf("allowed ips default = %v", c.AllowedIPs)
	}
	if c.peerPublicKey != testServerPub {
		t.Fatalf("peer public key not stored: %q", c.peerPublicKey)
	}

	out := RenderClientConfig(c)
	for _, want := range []string{"[Interface]", "[Peer]", "AllowedIPs = 0.0.0.0/0",
		"PrivateKey = " + c.PrivateKey, "Endpoint = vpn.example.com:51820",
		"PublicKey = " + testServerPub, "PersistentKeepalive = 25"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered config missing %q\n%s", want, out)
		}
	}
}

func TestNewClientPeerIPv6(t *testing.T) {
	c, err := NewClientPeer("phone6", testServerPub, "[2001:db8::1]:51820",
		"fd00::2/128", []string{"2606:4700:4700::1111"}, []string{"::/0"})
	if err != nil {
		t.Fatalf("NewClientPeer ipv6: %v", err)
	}
	out := RenderClientConfig(c)
	if !strings.Contains(out, "Address = fd00::2/128") {
		t.Fatalf("missing ipv6 address:\n%s", out)
	}
	if !strings.Contains(out, "Endpoint = [2001:db8::1]:51820") {
		t.Fatalf("missing ipv6 endpoint:\n%s", out)
	}
}

func TestNewClientPeerBadName(t *testing.T) {
	if _, err := NewClientPeer("bad/name", testServerPub, "1.2.3.4:51820", "10.8.0.2/32", nil, nil); err == nil {
		t.Fatal("name with slash should fail")
	}
}

func TestNewClientPeerBadAddr(t *testing.T) {
	if _, err := NewClientPeer("ok", testServerPub, "1.2.3.4:51820", "10.8.0.2", nil, nil); err == nil {
		t.Fatal("address without prefix should fail")
	}
}

func TestNewClientPeerBadEndpoint(t *testing.T) {
	if _, err := NewClientPeer("ok", testServerPub, "example.com", "10.8.0.2/32", nil, nil); err == nil {
		t.Fatal("endpoint without port should fail")
	}
	if _, err := NewClientPeer("ok", testServerPub, "example.com:0", "10.8.0.2/32", nil, nil); err == nil {
		t.Fatal("endpoint with port 0 should fail")
	}
}

func TestNewClientPeerBadDNSAndAllowedIP(t *testing.T) {
	if _, err := NewClientPeer("ok", testServerPub, "1.2.3.4:51820", "10.8.0.2/32", []string{"not-an-ip"}, nil); err == nil {
		t.Fatal("bad dns should fail")
	}
	if _, err := NewClientPeer("ok", testServerPub, "1.2.3.4:51820", "10.8.0.2/32", nil, []string{"10.0.0.0"}); err == nil {
		t.Fatal("allowed ip without prefix should fail")
	}
}

func TestRenderClientConfigMTUDefault(t *testing.T) {
	c := ClientConfig{
		Address:    "10.8.0.2/32",
		PrivateKey: "priv",
		PublicKey:  "peerpub",
	}
	out := RenderClientConfig(c)
	if !strings.Contains(out, "MTU = 1420") {
		t.Fatalf("MTU=0 should render 1420:\n%s", out)
	}
}

func TestRenderClientConfigFiltersNewlines(t *testing.T) {
	c := ClientConfig{
		Address:    "10.0.0.2/32\nPush \"route 0.0.0.0/0\"",
		PrivateKey: "k\r\nx",
		PublicKey:  "p\nx",
		Endpoint:   "host:1\nPostUp evil",
		AllowedIPs: []string{"0.0.0.0/0\n"},
		DNS:        []string{"1.1.1.1\n"},
	}
	out := RenderClientConfig(c)
	for _, bad := range []string{"\nPostUp", "\r", "\nPush"} {
		if strings.Contains(out, bad) {
			t.Fatalf("newline injection not filtered, found %q:\n%s", bad, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "PostUp") || strings.HasPrefix(line, "Push") {
			t.Fatalf("injected directive became its own line: %q", line)
		}
	}
}

func TestConfigAsURL(t *testing.T) {
	c, err := NewClientPeer("phone", testServerPub, "1.2.3.4:51820", "10.8.0.2/32", nil, nil)
	if err != nil {
		t.Fatalf("NewClientPeer: %v", err)
	}
	u := ConfigAsURL(c)
	if !strings.HasPrefix(u, "wireguard://") {
		t.Fatalf("url missing scheme: %q", u)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(u, "wireguard://"))
	if err != nil {
		t.Fatalf("base64url decode: %v", err)
	}
	if string(raw) != RenderClientConfig(c) {
		t.Fatalf("decoded url != rendered config")
	}
}

func TestRenderQRSVGUnavailable(t *testing.T) {
	if _, err := RenderQRSVG("x", 256); err == nil {
		t.Fatal("RenderQRSVG should report unavailable")
	}
}
