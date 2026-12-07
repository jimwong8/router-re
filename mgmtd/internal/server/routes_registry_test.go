package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// routeSrcPattern 匹配源码里的路由注册：HandleFunc("METHOD /api/v1/...", ...)
// 也匹配不带方法的写法（backup 那种）。
var routeSrcPattern = regexp.MustCompile(`HandleFunc\(\s*"(?:(GET|POST|PUT|DELETE|PATCH)\s+)?(/api/v1/[^"\s]*)"`)

// TestAllSourceRoutesAreRegistered 是「路由被删」的永久防护。
//
// 由来：并行 worker 各自改 server.go 时，曾把 attachBackupRoutesServer /
// registerBackupRoutes 两行整体抹掉，编译通过、单测全绿，但 /api/v1/backup/*
// 在生产上直接 404/405。这类回归只有「运行时探测」才能抓到。
//
// 做法：扫描 internal/server 下所有非测试 .go 文件里的 HandleFunc 字面量，
// 对每条向真实 mux 发一次请求，断言不是 404（404 = 该 pattern 从未注册）。
// 允许 401/403/422/500 —— 我们只关心「路由是否存在于 mux 里」。
func TestAllSourceRoutesAreRegistered(t *testing.T) {
	// New() 会构建完整 mux 并注册全部路由；但重活（读盘/探测）在 handler 里，
	// 所以这里只发请求拿状态码，不关心业务结果。
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	type route struct{ method, path, src string }
	seen := map[string]bool{}
	var routes []route
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, m := range routeSrcPattern.FindAllStringSubmatch(string(b), -1) {
			method, path := m[1], m[2]
			if method == "" {
				method = http.MethodGet
			}
			// 去掉 Go 1.22 的路径变量段 {id} 之类的模板，换成占位值
			p := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, "1")
			key := method + " " + p
			if seen[key] {
				continue
			}
			seen[key] = true
			routes = append(routes, route{method: method, path: p, src: filepath.Base(f)})
		}
	}

	if len(routes) < 100 {
		// 路由数量明显偏少 = 正则或文件读取出问题，别静默通过
		t.Fatalf("只提取到 %d 条路由，预期 >100，扫描逻辑可能坏了", len(routes))
	}

	var missing []string
	for _, rt := range routes {
		req := httptest.NewRequest(rt.method, rt.path, nil)
		rec := httptest.NewRecorder()
		s.mux.ServeHTTP(rec, req)
		// 关键：区分「mux 没这个路由」和「handler 自己返 404」。
		// Go 的 http.ServeMux 在无匹配模式时返回纯文本 "404 page not found"；
		// 业务 handler 的 404 是 writeJSON 出来的 JSON。只听前者。
		if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "404 page not found") {
			missing = append(missing, rt.method+" "+rt.path+" (from "+rt.src+")")
		}
	}
	if len(missing) > 0 {
		t.Fatalf("%d 条源码里注册的路由在运行时不翼而飞（404）：\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
	t.Logf("已校验 %d 条路由全部真实注册", len(routes))
}
