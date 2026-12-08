package server

// w18-v6-frontend：IPv6 防火墙最小 CRUD 单测。
// 存储沿用中央 "firewall" 命名空间；测试环境 New() 落 MockStore（无盘副作用）。

import (
	"net/http"
	"strings"
	"testing"
)

func seedFwRule(t *testing.T, s *Server, idx int, chain, src, action string) {
	t.Helper()
	for f, v := range map[string]string{"chain": chain, "src": src, "dst": "", "proto": "", "dport": "", "action": action, "jump": "", "comment": ""} {
		if err := s.store.Set("firewall", itoa(idx)+"."+f, v); err != nil {
			t.Fatalf("seed store: %v", err)
		}
	}
}

func TestIPv6FwRuleAddListDeleteRoundTrip(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	seedFwRule(t, s, 0, "input", "192.168.1.0/24", "accept") // v4 规则，v6 页不应列出

	// 新增 v6 规则
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/firewall/rules", map[string]string{
		"chain": "forward", "src": "fd00:200::/48", "dst": "", "proto": "tcp", "dport": "22", "action": "drop", "comment": "w18-test",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("add v6 rule: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "\"id\":1") {
		t.Fatalf("追加应得 id=1（不动 v4 的索引 0）: %s", rec.Body.String())
	}

	// 列表：只含 v6 条目
	rec = ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/firewall/rules", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "fd00:200::/48") || strings.Contains(rec.Body.String(), "192.168.1.0/24") {
		t.Fatalf("列表应只含 v6 条目: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "\"count\":1") {
		t.Fatalf("count 应为 1: %s", rec.Body.String())
	}

	// 删除
	rec = ipv6ExtDo(t, s, http.MethodDelete, "/api/v1/ipv6/firewall/rules/1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	// 删后 store 里 v4 规则原样保留
	if v, _ := s.store.Get("firewall", "0.src"); v != "192.168.1.0/24" {
		t.Fatalf("v4 规则应原样保留, got src=%q", v)
	}
	if v, _ := s.store.Get("firewall", "1.chain"); v != "" {
		t.Fatalf("删除后的槽位应清空（幽灵清理）, got chain=%q", v)
	}
	rec = ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/firewall/rules", nil)
	if !strings.Contains(rec.Body.String(), "\"count\":0") {
		t.Fatalf("删后列表应为空: %s", rec.Body.String())
	}
}

func TestIPv6FwRuleAddRejectsV4Only(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/firewall/rules", map[string]string{
		"chain": "input", "src": "10.0.0.0/8", "action": "accept",
	})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "13984") {
		t.Fatalf("v4-only 应 422/13984: %d %s", rec.Code, rec.Body.String())
	}
}

func TestIPv6FwRuleAddRejectsReplaceListShape(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/firewall/rules", map[string]interface{}{
		"rules": []map[string]string{{"chain": "input", "src": "fd00::/16", "action": "drop"}},
	})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "13984") {
		t.Fatalf("整份替换形态应 422/13984: %d %s", rec.Code, rec.Body.String())
	}
	// 且未写入任何规则
	if v, _ := s.store.Get("firewall", "0.chain"); v != "" {
		t.Fatalf("拒绝后不应落库, got chain=%q", v)
	}
}

func TestIPv6FwRuleDeleteProtectsV4Rule(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	seedFwRule(t, s, 0, "input", "192.168.1.0/24", "accept")
	rec := ipv6ExtDo(t, s, http.MethodDelete, "/api/v1/ipv6/firewall/rules/0", nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "13985") {
		t.Fatalf("删 v4 规则应 422/13985: %d %s", rec.Code, rec.Body.String())
	}
	if v, _ := s.store.Get("firewall", "0.src"); v != "192.168.1.0/24" {
		t.Fatalf("v4 规则不应被删, got src=%q", v)
	}
}

func TestIPv6FwRuleDeleteNotFound(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodDelete, "/api/v1/ipv6/firewall/rules/99", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "13985") {
		t.Fatalf("不存在 id 应 404/13985: %d %s", rec.Code, rec.Body.String())
	}
}

func TestIPv6FwRuleAddJumpRequiresTarget(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/firewall/rules", map[string]string{
		"chain": "forward", "src": "fd00:200::/48", "action": "jump",
	})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "jump") {
		t.Fatalf("action=jump 缺目标应 422: %d %s", rec.Code, rec.Body.String())
	}
}
