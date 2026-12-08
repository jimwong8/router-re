package server

// w15-err-sanitize 测试：①收口函数本身的语义；②未鉴权/低权限响应面不再回原文；
// ③p9 多拨响应不再回会话文件绝对路径。

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeErrTextStripsAbsolutePath(t *testing.T) {
	in := `open /var/lib/router-re/ac/registry.json: permission denied`
	got := sanitizeErrText(in)
	if strings.Contains(got, "/var/lib") {
		t.Fatalf("绝对路径未被泛化: %q", got)
	}
	if !strings.Contains(got, "registry.json") || !strings.Contains(got, "permission denied") {
		t.Fatalf("应保留基名与错误摘要，实际 %q", got)
	}
}

func TestSanitizeErrTextKeepsURLHostPort(t *testing.T) {
	// URL 里的 "/a/b" 不是文件路径，不能被削成基名，否则排障时无法定位上游。
	in := `Get "http://10.1.2.3:5380/api/user/login?token=x": dial tcp 10.1.2.3:5380: connect: connection refused`
	got := sanitizeErrText(in)
	if !strings.Contains(got, "http://10.1.2.3:5380/api/user/login") {
		t.Fatalf("URL 被误伤: %q", got)
	}
	if !strings.Contains(got, "connection refused") {
		t.Fatalf("摘要丢失: %q", got)
	}
}

func TestSanitizeErrTextStripsStackFrames(t *testing.T) {
	in := "runtime error: index out of range\n\t/usr/local/go/src/runtime/panic.go:770 +0x132\n\t/opt/router-re/mgmtd/internal/x.go:12"
	got := sanitizeErrText(in)
	if strings.Contains(got, "+0x") || strings.Contains(got, "/usr/local/go") {
		t.Fatalf("堆栈未清除: %q", got)
	}
}

func TestSanitizeErrTextTruncates(t *testing.T) {
	got := sanitizeErrText(strings.Repeat("错", 600))
	if n := len([]rune(got)); n > maxErrDetailRunes+1 {
		t.Fatalf("未截断，长度 %d", n)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("截断应带省略号: %q", got)
	}
}

func TestPublicErrTextHidesUpstreamAndHost(t *testing.T) {
	err := errors.New(`Get "http://192.168.88.1:8080/admin/config": dial tcp 192.168.88.1:8080: connect: connection refused`)
	got := publicErrText(err)
	for _, bad := range []string{"192.168.88.1", "8080", "http://"} {
		if strings.Contains(got, bad) {
			t.Fatalf("访客可见响应仍暴露 %q: %q", bad, got)
		}
	}
	if got == "" {
		t.Fatal("publicErrText 不应返回空串")
	}
	if publicErrOr(errors.New(""), "兜底") != "兜底" {
		t.Fatal("空错误应回落到兜底文案")
	}
}

// 守卫：未鉴权（iptv stream / captive portal）与低权限可见的错误文案不得回
// err.Error() 原文。有人再写回去就红。
func TestPublicErrorSurfacesDoNotEchoRawErrors(t *testing.T) {
	for _, f := range []string{"p_iptv.go", "portal_server.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读取 %s: %v", f, err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "err.Error()") && !strings.Contains(line, "publicErrText") && !strings.Contains(line, "//") {
				t.Errorf("%s:%d 未鉴权/低权限响应仍直写错误原文: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// p9 多拨 GET：响应只给会话文件基名，绝不回绝对路径。
func TestMultiDialResponseHidesAbsolutePath(t *testing.T) {
	t.Setenv("MGM_CONFIG_FILE", "")
	s := New(Config{
		Addr:               ":0",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	token := loginToken(t, s)

	req := httptest.NewRequest("GET", "/api/v1/pppoe/multidial", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET multidial = %d, body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	p, _ := out["path"].(string)
	if p != filepath.Base(sessionsPath) {
		t.Fatalf("path = %q，期望基名 %q", p, filepath.Base(sessionsPath))
	}
	if strings.Contains(rec.Body.String(), "/etc/ppp") {
		t.Fatalf("响应泄漏会话文件绝对路径: %s", rec.Body.String())
	}
}
