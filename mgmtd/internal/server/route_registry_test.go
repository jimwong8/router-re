package server

import (
	"os"
	"regexp"
	"testing"
)

// p122: ServeMux 对同一 (method, path) 重复 HandleFunc 会在 New/启动时 panic。
// 这个缺陷在 p122 返工中被验收点名（POST /api/v1/htb 被注册两次），但
// `go build` 不会报错、单测也可能随机顺序才触发，所以用一条静态守卫钉死：
// 直接读 server.go 的 routes() 源码，任何 (method, path) 出现两次即失败。
//
// 只统计 routes() 里的 s.mux.HandleFunc，忽略注释行。
func TestRoutesHaveNoDuplicatePatterns(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatalf("read server.go: %v", err)
	}

	// 匹配 s.mux.HandleFunc("METHOD /path" 或 s.mux.HandleFunc("/path"
	re := regexp.MustCompile(`s\.mux\.HandleFunc\(\s*"([^"]+)"`)
	seen := map[string]int{}
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		seen[m[1]]++
	}

	for pattern, n := range seen {
		if n > 1 {
			t.Errorf("重复注册路由 %q 共 %d 次（ServeMux 会 panic）", pattern, n)
		}
	}
	if len(seen) == 0 {
		t.Fatal("未在 server.go 中扫到任何 HandleFunc，守卫失效")
	}

	// 额外确认验收点名的别名端点只注册一次。
	if n := seen["POST /api/v1/htb"]; n != 1 {
		t.Fatalf("POST /api/v1/htb 注册 %d 次，应为 1", n)
	}
}

// New() 会执行 routes()；若存在重复注册，这里直接 panic 而不是静默通过。
func TestNewRoutesDoNotPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("New() 注册路由时 panic: %v", r)
		}
	}()
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	if s.mux == nil {
		t.Fatal("mux 为空")
	}
}
