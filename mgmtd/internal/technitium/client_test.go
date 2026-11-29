package technitium

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeTechnitium 起一个最小 mock：登录发 token，其余端点校验 token。
func fakeTechnitium(t *testing.T, password string) (*httptest.Server, *int32) {
	t.Helper()
	var logins int32
	var validToken = "tok-abc"
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/login", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&logins, 1)
		if r.URL.Query().Get("pass") != password {
			json.NewEncoder(w).Encode(map[string]any{"status": "error", "errorMessage": "invalid credentials"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": validToken})
	})
	auth := func(next func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("token") != validToken {
				json.NewEncoder(w).Encode(map[string]any{"status": "invalid-token", "errorMessage": "Invalid token or session expired."})
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("/api/settings/get", auth(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "ok",
			"response": map[string]any{"version": "15.4", "dnsServerDomain": "dns.test"},
		})
	}))
	mux.HandleFunc("/api/zones/list", auth(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"response": map[string]any{"zones": []map[string]any{
				{"name": "example.com", "type": "Primary", "recordCount": 5},
			}},
		})
	}))
	return httptest.NewServer(mux), &logins
}

func TestStatusLoginAndFetch(t *testing.T) {
	srv, logins := fakeTechnitium(t, "secret")
	defer srv.Close()

	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "secret"})
	st, err := c.Status()
	if err != nil {
		t.Fatalf("Status error: %v", err)
	}
	if !st.Reachable || st.Version != "15.4" || st.ServerDomain != "dns.test" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if st.ZoneCount != 1 {
		t.Fatalf("expected 1 zone, got %d", st.ZoneCount)
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("expected 1 login, got %d", *logins)
	}
	// 第二次调用应复用缓存 token，不再登录。
	if _, err := c.Status(); err != nil {
		t.Fatalf("second Status error: %v", err)
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("token cache broken: logins=%d (expected still 1)", *logins)
	}
}

func TestBadCredentials(t *testing.T) {
	srv, _ := fakeTechnitium(t, "secret")
	defer srv.Close()

	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "wrong"})
	_, err := c.Status()
	if err == nil || !strings.Contains(err.Error(), "login failed") {
		t.Fatalf("expected login failure, got %v", err)
	}
}

func TestInvalidTokenRetry(t *testing.T) {
	srv, logins := fakeTechnitium(t, "secret")
	defer srv.Close()

	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "secret"})
	// 先登录拿到 token
	if _, err := c.Status(); err != nil {
		t.Fatalf("initial Status: %v", err)
	}
	// 手动把缓存 token 改成无效值，模拟会话过期
	c.mu.Lock()
	c.token = "stale-token"
	c.mu.Unlock()

	st, err := c.Status()
	if err != nil {
		t.Fatalf("Status after stale token: %v", err)
	}
	if !st.Reachable {
		t.Fatalf("expected recovery via re-login, got %+v", st)
	}
	// 初始 1 次 + 重登 1 次 = 2
	if atomic.LoadInt32(logins) != 2 {
		t.Fatalf("expected 2 logins (initial+refresh), got %d", *logins)
	}
}

func TestRedactedHidesPassword(t *testing.T) {
	c := Config{Enabled: true, BaseURL: "http://x", Username: "admin", Password: "topsecret"}
	r := c.Redacted()
	if r.Password != "" {
		t.Fatalf("Redacted must clear password, got %q", r.Password)
	}
	if r.BaseURL != c.BaseURL || r.Username != c.Username {
		t.Fatalf("Redacted must preserve non-secret fields")
	}
}

func TestQueryLogsSendsDisplayNameAndClassPath(t *testing.T) {
	var gotName, gotClass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/login" {
			json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "tok"})
			return
		}
		gotName = r.URL.Query().Get("name")
		gotClass = r.URL.Query().Get("classPath")
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{"entries": []any{}}})
	}))
	defer srv.Close()
	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "x"})
	if _, err := c.QueryLogs("", 1, 10); err != nil {
		t.Fatal(err)
	}
	if gotName != "Query Logs (Sqlite)" || gotClass != "QueryLogsSqlite.App" {
		t.Fatalf("wrong query params: name=%q classPath=%q", gotName, gotClass)
	}
}

func TestQueryLogsAppMissingSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/login" {
			json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "tok"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "error", "errorMessage": "DNS application was not found: Query Logs (Sqlite)"})
	}))
	defer srv.Close()
	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "x"})
	_, err := c.QueryLogs("", 1, 10)
	if !errors.Is(err, ErrQueryLogsAppMissing) {
		t.Fatalf("want ErrQueryLogsAppMissing, got %v", err)
	}
}

func TestQueryLogsRequiresName(t *testing.T) {
	srv, _ := fakeTechnitium(t, "secret")
	defer srv.Close()
	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, Username: "admin", Password: "secret"})
	// mock 未注册 /api/logs/query → 会 fall through 到 mux 的 404，不应 panic。
	if _, err := c.QueryLogs("", 1, 10); err == nil {
		// 404 会被 status!=ok 或 parse error 捕获；这里只要求不 panic、返回 error 或空。
		t.Logf("QueryLogs returned nil error (acceptable if mock routes)")
	}
}
