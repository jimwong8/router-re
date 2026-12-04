package ipsec

import (
	"strings"
	"testing"
)

func validConn() Conn {
	return Conn{
		Name: "site-b", Local: "203.0.113.1", Remote: "198.51.100.2",
		LocalTS: []string{"10.1.0.0/24"}, RemoteTS: []string{"10.2.0.0/24"},
		PSK: "s3cret-shared-key", Enabled: true,
	}
}

func TestValidate(t *testing.T) {
	if err := validConn().Validate(); err != nil {
		t.Fatalf("valid conn rejected: %v", err)
	}
	base := validConn()
	mutate := []func(*Conn){
		func(c *Conn) { c.Name = "" },
		func(c *Conn) { c.Name = "a b" },
		func(c *Conn) { c.Name = "-x" },
		func(c *Conn) { c.Local = "nope" },
		func(c *Conn) { c.Remote = "nope" },
		func(c *Conn) { c.Local, c.Remote = "%any", "%any" },
		func(c *Conn) { c.LocalTS = nil },
		func(c *Conn) { c.RemoteTS = nil },
		func(c *Conn) { c.LocalTS = []string{"10.1.0.0/24\nstart_action = start"} },
		func(c *Conn) { c.IKEVersion = 3 },
		func(c *Conn) { c.Proposals = []string{"AES256 SHA256"} },
		func(c *Conn) { c.PSK = "short" },
		func(c *Conn) { c.PSK = `has"quote-in-it` },
		func(c *Conn) { c.PSK = "has\nnewline" },
	}
	for i, m := range mutate {
		c := base
		c.LocalTS = append([]string{}, base.LocalTS...)
		m(&c)
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d accepted invalid conn: %+v", i, c)
		}
	}
}

func TestRender(t *testing.T) {
	got, err := Render([]Conn{validConn()})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := []string{
		"connections {",
		"  site-b {",
		"    version = 2",
		"    local_addrs = 203.0.113.1",
		"    remote_addrs = 198.51.100.2",
		"    local { auth = psk }",
		"    remote { auth = psk }",
		"    proposals = aes256-sha256-modp2048,aes128-sha256-modp2048",
		"    children {",
		"      site-b {",
		"        local_ts = 10.1.0.0/24",
		"        remote_ts = 10.2.0.0/24",
		"        esp_proposals = aes256gcm128-modp2048,aes128-sha256-modp2048",
		"        start_action = trap",
		"secrets {",
		`  ike-site-b {`,
		`    secret = "s3cret-shared-key"`,
	}
	for _, line := range want {
		if !strings.Contains(got, line) {
			t.Fatalf("rendered config missing %q\n--- got ---\n%s", line, got)
		}
	}
}

func TestRenderSkipsDisabled(t *testing.T) {
	c := validConn()
	c.Enabled = false
	got, err := Render([]Conn{c})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(got, "site-b") {
		t.Fatalf("disabled conn rendered:\n%s", got)
	}
	// A disabled conn is not validated for PSK either: the operator may have
	// saved a placeholder while the tunnel is off.
	if strings.Contains(got, "secrets") {
		t.Fatalf("secrets block emitted with no enabled conn:\n%s", got)
	}
}

func TestRenderRejectsBadConn(t *testing.T) {
	c := validConn()
	c.Remote = "nope"
	if _, err := Render([]Conn{c}); err == nil {
		t.Fatal("render accepted an invalid conn")
	}
}

func TestRenderIKEv1(t *testing.T) {
	c := validConn()
	c.IKEVersion = 1
	got, _ := Render([]Conn{c})
	if !strings.Contains(got, "version = 1") {
		t.Fatalf("ike_version 1 not honoured:\n%s", got)
	}
}

func TestRedacted(t *testing.T) {
	conns := []Conn{validConn()}
	out := Redacted(conns)
	if out[0].PSK == "s3cret-shared-key" {
		t.Fatal("redacted copy still contains the secret")
	}
	if conns[0].PSK != "s3cret-shared-key" {
		t.Fatal("redaction mutated the input")
	}
}
