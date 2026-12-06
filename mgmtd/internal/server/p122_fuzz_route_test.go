package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// p122: /api/v1/security/mac 是 acl/mac-filter 的兼容别名，必须读写同一份状态。
func TestSecurityMacAliasSharesState(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	s.aclApplier = &arpBindStubRunner{}
	token := loginToken(t, s)

	body := `{"mode":"whitelist","macs":["aa:bb:cc:dd:ee:01"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/security/mac", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /security/mac = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/acl/mac-filter", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /acl/mac-filter = %d, want 200", rec.Code)
	}
	var out struct {
		Config struct {
			Mode string   `json:"mode"`
			MACs []string `json:"macs"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Config.Mode != "whitelist" || len(out.Config.MACs) != 1 || out.Config.MACs[0] != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("alias 未共享状态: %+v", out.Config)
	}
}

// p122: HA 配置里非 http(s) 的 peer_url 必须当场 422，而不是存下来等同步期 502。
func TestHASetConfigRejectsBadPeerURL(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := loginToken(t, s)

	cases := []string{
		`{"peer_url":"not a url"}`,
		`{"peer_url":"ftp://10.0.0.2:8080"}`,
		`{"peer_url":"10.0.0.2:8080"}`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ha/config", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s => %d, want 422: %s", body, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "11020") {
			t.Fatalf("%s 缺少错误码 11020: %s", body, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ha/config", strings.NewReader(`{"peer_url":"https://10.0.0.2:9443"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法 peer_url 被拒: %d %s", rec.Code, rec.Body.String())
	}
}
