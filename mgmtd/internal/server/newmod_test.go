package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func newModDo(t *testing.T, s *Server, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(b))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Authorization", "Bearer "+getAdminToken(t, s))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestNewModRolePresetValid(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodPost, "/api/v1/ipsec/role-preset", map[string]interface{}{
		"role":        "hub",
		"local_addr":  "",
		"remote_addr": "1.2.3.4",
		"behind_nat":  false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "swanctl") {
		t.Fatalf("missing swanctl: %s", rec.Body.String())
	}
}

func TestNewModRolePresetEmptyRemote(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodPost, "/api/v1/ipsec/role-preset", map[string]interface{}{
		"role":        "hub",
		"local_addr":  "",
		"remote_addr": "",
		"behind_nat":  false,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}

func TestNewModWGClientValid(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodPost, "/api/v1/wg/client", map[string]interface{}{
		"name":          "phone",
		"server_pubkey": "abc",
		"endpoint":      "1.2.3.4:51820",
		"client_addr":   "10.9.0.2/32",
		"dns":           []string{"1.1.1.1"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "[Interface]") {
		t.Fatalf("missing [Interface]: %s", rec.Body.String())
	}
}

func TestNewModVoucherURL(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodPost, "/api/v1/voucher/url", map[string]interface{}{
		"base_url": "https://gw.lan",
		"code":     "ABCD1234",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "/portal?code=") {
		t.Fatalf("missing portal path: %s", rec.Body.String())
	}
}

func TestNewModVoucherBatchDuplicate(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodPost, "/api/v1/voucher/batch-validate", map[string]interface{}{
		"codes": []string{"A1B2", "A1B2"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}

func TestNewModDHCPv6ServerFirstGet(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := newModDo(t, s, http.MethodGet, "/api/v1/dhcpv6/server", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestNewModRoutes(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, pat := range []string{
		"GET /api/v1/ovpn/revoked",
		"POST /api/v1/ovpn/revoke",
		"GET /api/v1/ovpn/crl",
		"GET /api/v1/dhcpv6/server",
		"POST /api/v1/dhcpv6/server",
		"POST /api/v1/ipsec/role-preset",
		"POST /api/v1/wg/client",
		"POST /api/v1/timesched/match",
		"POST /api/v1/voucher/url",
		"POST /api/v1/voucher/batch-validate",
	} {
		if !strings.Contains(text, pat) {
			t.Fatalf("server.go missing %q", pat)
		}
	}
}
