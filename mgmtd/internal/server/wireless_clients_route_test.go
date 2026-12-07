package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

// w9-cloudfix 永久防护：cloud 只读白名单里的 /api/v1/wireless/clients 必须真的
// 挂到 mux 上，否则云端隧道执行到这一步就是 404（第八波审计抓到的问题）。
// 该端点没有独立的无线采集逻辑，按任务要求复用 /api/v1/clients 的合并数据
// （ip neigh + DHCP 租约），因此这里同时断言两者响应形状一致。
func TestWirelessClientsRouteRegistered(t *testing.T) {
	t.Setenv("MGM_CONFIG_FILE", "")
	s := New(Config{
		Addr:               ":0",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})

	// 未登录：必须是鉴权层的 JSON 401，而不是 ServeMux 的纯文本 404。
	req := httptest.NewRequest(http.MethodGet, "/api/v1/wireless/clients", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "404 page not found") {
		t.Fatalf("路由未注册（mux 404）: %s", rec.Body.String())
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录状态码 = %d，期望 401（路由已注册且鉴权生效）", rec.Code)
	}

	token := loginToken(t, s)
	get := func(path string) (int, map[string]interface{}) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		var body map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}

	code, want := get("/api/v1/clients")
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/clients = %d", code)
	}
	code, got := get("/api/v1/wireless/clients")
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/wireless/clients = %d，期望 200", code)
	}

	if _, ok := got["clients"].([]interface{}); !ok {
		t.Fatalf("wireless/clients 缺少 clients 数组: %v", got)
	}
	n, ok := got["count"].(float64)
	if !ok {
		t.Fatalf("wireless/clients 缺少 count: %v", got)
	}
	if int(n) != len(got["clients"].([]interface{})) {
		t.Fatalf("count=%d 与 clients 数量 %d 不一致", int(n), len(got["clients"].([]interface{})))
	}

	keys := func(m map[string]interface{}) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	if strings.Join(keys(got), ",") != strings.Join(keys(want), ",") {
		t.Fatalf("响应字段与 /api/v1/clients 不一致: wireless=%v clients=%v", keys(got), keys(want))
	}
}
