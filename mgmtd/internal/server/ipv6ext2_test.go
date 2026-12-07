package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestIPv6ACLInvalidMode(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/acl", map[string]interface{}{
		"mode": "bogus",
		"macs": []string{"aa:bb:cc:dd:ee:ff"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}

func TestIPv6ACLValidWhitelist(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/acl", map[string]interface{}{
		"mode": "whitelist",
		"macs": []string{"aa:bb:cc:dd:ee:ff"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"applied":false`) {
		t.Fatalf("applied must be false: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "DHCP6_ACL") {
		t.Fatalf("plan must contain DHCP6_ACL: %s", rec.Body.String())
	}
}

func TestIPv6ACLFirstGet(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/acl", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Config struct {
			Mode string `json:"mode"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Config.Mode != "disable" {
		t.Fatalf("mode = %q, want disable: %s", body.Config.Mode, rec.Body.String())
	}
}

func TestIPv6NDPRelaySameIface(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/ndp-relay", map[string]interface{}{
		"lan_iface": "lan0",
		"wan_iface": "lan0",
		"prefixes":  []string{"2409::/60"},
		"enabled":   true,
		"proxy_ndp": true,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}

func TestIPv6NDPRelayValid(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/ndp-relay", map[string]interface{}{
		"lan_iface": "lan0",
		"wan_iface": "eth0",
		"prefixes":  []string{"2409::/60"},
		"enabled":   true,
		"proxy_ndp": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "proxy_ndp") {
		t.Fatalf("plan must contain proxy_ndp-ish: %s", rec.Body.String())
	}
}

func TestIPv6TrafficGet(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/traffic", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Count <= 0 {
		t.Fatalf("count = %d, want >0: %s", body.Count, rec.Body.String())
	}
}

func TestIPv6Ext2Routes(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, pat := range []string{"GET /api/v1/ipv6/acl", "POST /api/v1/ipv6/ndp-relay", "GET /api/v1/ipv6/traffic"} {
		if !strings.Contains(text, pat) {
			t.Fatalf("server.go missing %q", pat)
		}
	}
}
