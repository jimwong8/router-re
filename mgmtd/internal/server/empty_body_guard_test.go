package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 空请求体守卫的核心行为。重点不在"{} 被拒"，而在**放行时 body 必须完整**：
// 守卫为了判空要读一遍 body，如果没拼回去，所有写端点的请求体都会变成空，
// 而且症状是"参数全丢"而不是报错，极难定位。
func TestEmptyBodyGuard(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		want   int // 0 表示"放行"
	}{
		{"空对象被拒", "POST", "/api/v1/objects/groups", `{}`, 422},
		{"带空白的空对象被拒", "POST", "/api/v1/policy/domain-rules", "  {  }  ", 422},
		{"null 被拒", "POST", "/api/v1/behavior/exempt", `null`, 422},
		{"空 body 被拒", "POST", "/api/v1/l3-apps", ``, 422},
		{"显式空数组放行", "POST", "/api/v1/objects/groups", `{"groups":[]}`, 0},
		{"有字段放行", "POST", "/api/v1/objects/groups", `{"groups":[{"name":"x"}]}`, 0},
		{"白名单动作端点放行", "POST", "/api/v1/l7/apply", `{}`, 0},
		{"白名单动作端点空 body 放行", "POST", "/api/v1/frp/stop", ``, 0},
		{"GET 不看 body", "GET", "/api/v1/objects/groups", ``, 0},
		{"DELETE 不看 body", "DELETE", "/api/v1/ddns/records/1", ``, 0},
		{"数组交给 handler", "POST", "/api/v1/objects/groups", `[]`, 0},
		{"非法 JSON 交给 handler", "POST", "/api/v1/objects/groups", `{bad`, 0},
		{"PUT 同样校验", "PUT", "/api/v1/docker/compose/project", `{}`, 422},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotBody string
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				gotBody = string(b)
				w.WriteHeader(200)
			})
			wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if rejectEmptyWriteBody(w, r) {
					h(w, r)
				}
			})
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			rec := httptest.NewRecorder()
			wrapped(rec, req)

			if c.want == 0 {
				if rec.Code != 200 {
					t.Fatalf("应放行，实际 %d: %s", rec.Code, rec.Body.String())
				}
				// 放行时 handler 必须读到和原始完全一致的 body
				if gotBody != c.body {
					t.Fatalf("body 被截断：handler 读到 %q，原始 %q", gotBody, c.body)
				}
			} else {
				if rec.Code != c.want {
					t.Fatalf("应 %d，实际 %d: %s", c.want, rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), "empty request body") {
					t.Fatalf("错误体应说明原因，实际: %s", rec.Body.String())
				}
			}
		})
	}
}

// 超过 1MiB 的 body 不判空（一定非空），且内容不能受损。
func TestEmptyBodyGuardLargeBodyIntact(t *testing.T) {
	big := `{"payload":"` + strings.Repeat("a", 2<<20) + `"}`
	var got int
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = len(b)
		w.WriteHeader(200)
	})
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectEmptyWriteBody(w, r) {
			h(w, r)
		}
	})
	req := httptest.NewRequest("POST", "/api/v1/objects/groups", bytes.NewReader([]byte(big)))
	rec := httptest.NewRecorder()
	wrapped(rec, req)
	if rec.Code != 200 {
		t.Fatalf("大 body 应放行，实际 %d", rec.Code)
	}
	if got != len(big) {
		t.Fatalf("大 body 被截断：读到 %d 字节，原始 %d", got, len(big))
	}
}
