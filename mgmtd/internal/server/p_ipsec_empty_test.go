package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// w9-vpn-verify: a failed frontend load produces an empty form. POSTing that
// form used to wipe every saved IPsec tunnel; the empty array must be rejected
// without touching the store.
func TestIpsecSetRejectsEmptyArray(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	seed := `[{"name":"c1","local":"10.0.0.1","remote":"10.0.0.2",` +
		`"local_ts":["10.1.0.0/24"],"remote_ts":["10.2.0.0/24"],"psk":"at-least-eight"}]`
	req := httptest.NewRequest("POST", "/api/v1/tunnel/ipsec", strings.NewReader(seed))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("seed POST failed: %d %s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest("POST", "/api/v1/tunnel/ipsec", strings.NewReader(`[]`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 422 {
		t.Fatalf("empty array must be 422, got %d %s", rr.Code, rr.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad error body: %v", err)
	}
	if body["code"] != "11022" {
		t.Fatalf("expected code 11022 as string, got %q", body["code"])
	}

	req = httptest.NewRequest("GET", "/api/v1/tunnel/ipsec", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	var got struct {
		Conns []struct {
			Name string `json:"name"`
		} `json:"conns"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad GET body: %v", err)
	}
	if len(got.Conns) != 1 || got.Conns[0].Name != "c1" {
		t.Fatalf("empty POST wiped saved tunnels: %s", rr.Body.String())
	}

	// The replacement path offered in the 422 detail must actually work.
	req = httptest.NewRequest("POST", "/api/v1/tunnel/ipsec", strings.NewReader(`{"clear":true}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("explicit clear must be 200, got %d %s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/v1/tunnel/ipsec", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad GET body after clear: %v", err)
	}
	if len(got.Conns) != 0 {
		t.Fatalf("explicit clear did not clear tunnels: %s", rr.Body.String())
	}
}
