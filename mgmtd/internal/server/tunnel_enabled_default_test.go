package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// An omitted "enabled" must mean enabled.
//
// Tunnel.Enabled and Conn.Enabled are plain bools, so JSON that just names a
// tunnel and a peer address decodes to Enabled=false. Without the special
// case in the handler that stores the tunnel disabled, apply deletes the link
// it was just asked to create, and nothing anywhere reports a problem.
func TestGreSetDefaultsToEnabled(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	body := `[{"name":"gre-x","remote":"10.0.0.9"}]`
	req := httptest.NewRequest("POST", "/api/v1/tunnel/gre", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)

	if rr.Code != 200 {
		t.Fatalf("POST 失败: %d %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		Tunnels []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"tunnels"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Tunnels) != 1 {
		t.Fatalf("期望 1 条隧道，得到 %d", len(resp.Tunnels))
	}
	if !resp.Tunnels[0].Enabled {
		t.Error("省略 enabled 时应存为启用状态，否则 apply 只会删链路")
	}
}

// The same rule for IPsec, where a disabled connection is also left out of
// the generated swanctl.conf — so it fails silently rather than loudly.
func TestIpsecSetDefaultsToEnabled(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	body := `[{"name":"c1","role":"initiator","local":"10.0.0.1","remote":"10.0.0.2",
	           "local_ts":["10.1.0.0/24"],"remote_ts":["10.2.0.0/24"],"psk":"at-least-eight"}]`
	req := httptest.NewRequest("POST", "/api/v1/tunnel/ipsec", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)

	if rr.Code != 200 {
		t.Fatalf("POST 失败: %d %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		Conns []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"conns"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Conns) != 1 || !resp.Conns[0].Enabled {
		t.Error("省略 enabled 时应存为启用状态")
	}
}

// An explicit false must still be honoured — that is how an operator turns a
// tunnel off without deleting its definition.
func TestGreSetHonoursExplicitDisabled(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	body := `[{"name":"gre-y","remote":"10.0.0.9","enabled":false}]`
	req := httptest.NewRequest("POST", "/api/v1/tunnel/gre", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)

	var resp struct {
		Tunnels []struct {
			Enabled bool `json:"enabled"`
		} `json:"tunnels"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Tunnels) != 1 || resp.Tunnels[0].Enabled {
		t.Error("显式 enabled:false 必须保留，否则无法停用隧道")
	}
}
