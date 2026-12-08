package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExportRoutes4xx(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	// 13701 format invalid
	req := httptest.NewRequest("GET", "/api/v1/alerts/export?format=xml", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 422 {
		t.Fatalf("alerts format: got %d", rr.Code)
	}
	var b map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if code, _ := b["code"].(string); code != "13701" {
		t.Fatalf("code=%v", b["code"])
	}

	// 13702 missing field
	body := `{"access_key_id":"LTAI5t1234567890abcd","domain":"example.com"}`
	req = httptest.NewRequest("POST", "/api/v1/ddns/ali-preview", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 422 {
		t.Fatalf("ddns missing: got %d", rr.Code)
	}
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if code, _ := b["code"].(string); code != "13702" {
		t.Fatalf("code=%v", b["code"])
	}

	// 13704 empty id
	req = httptest.NewRequest("GET", "/api/v1/firewall/rule-comments", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 422 {
		t.Fatalf("rule-comments empty: got %d", rr.Code)
	}
	_ = json.NewDecoder(rr.Body).Decode(&b)
	if code, _ := b["code"].(string); code != "13704" {
		t.Fatalf("code=%v", b["code"])
	}
}

func TestExportRoutesUnauth(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	req := httptest.NewRequest("GET", "/api/v1/dpi/plan", nil)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth: got %d", rr.Code)
	}
}
