package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// p126: GET /api/v1/docs/consistency 必须真实读两份文档并给出判定，
// 缺批次/过期 ❌ 都要落到 missing_batches / stale_marks 上。
func TestDocsConsistencyRoute(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(docs, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("remaining-work.md", "# 剩余\n\n## 已清零\n\n| p99-p120 | ok |\n")
	write("ikuai-vs-routerre-feature-comparison.md", `## 二、逐模块详细对比

### 6. 无线服务

| 功能 | iKuai | router-re | 说明 |
|---|---|---|---|
| AP 管理 | ✅ | ❌ **已取消** | 设计取消 |
| SSID | ✅ | ❌ | 无 |
`)
	write("CHANGELOG-20261029.md", "# CHANGELOG\n\n- p99-p124 全批次落地\n")

	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := loginToken(t, s)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/docs/consistency?root="+root, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("非 JSON: %v (%s)", err, rec.Body.String())
	}
	if body["consistent"] != false {
		t.Fatalf("应判不一致，实得 %v", body["consistent"])
	}
	miss, _ := body["missing_batches"].([]interface{})
	if len(miss) != 4 {
		t.Fatalf("missing_batches 应有 4 项(121..124)，实得 %v", body["missing_batches"])
	}
	stale, _ := body["stale_marks"].([]interface{})
	if len(stale) != 1 {
		t.Fatalf("stale_marks 应有 1 项（已取消那条不算），实得 %v", body["stale_marks"])
	}
}

// root 指向不存在的位置时必须报错而不是返回「一致」。
func TestDocsConsistencyBadRoot(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := loginToken(t, s)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/docs/consistency?root=/nonexistent-router-re-root", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("非 JSON: %v", err)
	}
	if body["code"] != "13024" {
		t.Fatalf("code = %q, want 13024", body["code"])
	}
}
