package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/authportal"
)

// 认证方式的语义必须逐项钉死：没实现的要明确拒绝，不能"看起来通过"。
// 一个能用的假认证比一个不能用的真认证危险得多——用户以为自己在受保护。
func TestPortalCheckCredential(t *testing.T) {
	cases := []struct {
		name     string
		kind     string
		password string
		form     map[string]string
		wantErr  bool
		errHint  string
	}{
		{
			name: "onepress 无需凭证",
			kind: "onepress",
		},
		{
			name:    "wechat 未配置网关必须拒绝",
			kind:    "wechat",
			wantErr: true,
			errHint: "未配置微信授权",
		},
		{
			name:     "password 正确",
			kind:     "password",
			password: "s3cret",
			form:     map[string]string{"credential": "s3cret"},
		},
		{
			name:     "password 错误",
			kind:     "password",
			password: "s3cret",
			form:     map[string]string{"credential": "wrong"},
			wantErr:  true,
			errHint:  "密码不正确",
		},
		{
			name:    "password 未配置必须拒绝而不是放行",
			kind:    "password",
			form:    map[string]string{"credential": ""},
			wantErr: true,
			errHint: "未配置认证密码",
		},
		{
			name:    "voucher 未实现要明说",
			kind:    "voucher",
			wantErr: true,
			errHint: "尚未配置",
		},
		{
			name:    "sms 未配置网关要明说",
			kind:    "sms",
			wantErr: true,
			errHint: "未配置短信服务",
		},
		{
			name:    "未知方式要拒绝",
			kind:    "totp",
			wantErr: true,
			errHint: "不支持",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ps := &portalService{password: c.password}
			req := httptest.NewRequest(http.MethodPost, "/portal/auth", nil)
			if c.form != nil {
				req.PostForm = make(map[string][]string, len(c.form))
				for k, v := range c.form {
					req.PostForm[k] = []string{v}
				}
			}
			err := func() error {
				_, e := ps.checkCredential(authportal.Template{Kind: c.kind}, req)
				return e
			}()
			if c.wantErr {
				if err == nil {
					t.Fatalf("应拒绝，实际通过了")
				}
				if c.errHint != "" && !strings.Contains(err.Error(), c.errHint) {
					t.Errorf("错误信息应包含 %q，实际 %q", c.errHint, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("应通过，实际: %v", err)
			}
		})
	}
}

// 表单里的 redirect 是用户可提交的，必须挡住 javascript: 这类协议。
// 模板配置的 redirect_url 有校验，但表单字段没有——这是两个入口。
func TestPortalRedirectValidation(t *testing.T) {
	bad := []string{"javascript:alert(1)", "data:text/html,x", "vbscript:msgbox", "//evil.com"}
	for _, u := range bad {
		if authportal.ValidateRedirect(u) == nil {
			t.Errorf("%q 应被拒绝", u)
		}
	}
	good := []string{"", "https://example.com/ok", "http://192.168.1.1/"}
	for _, u := range good {
		if err := authportal.ValidateRedirect(u); err != nil {
			t.Errorf("%q 应通过，实际: %v", u, err)
		}
	}
}

// 认证页只能服务根路径，其它路径一律 404，不给探测者额外信息。
func TestPortalPageOnlyServesRoot(t *testing.T) {
	ps := &portalService{}
	h := ps.handlePage(nil) // handlePage 用不到 s（除了 loadPortalTemplate）

	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("非根路径应 404，实际 %d", rec.Code)
	}
}

// 只接受 POST。GET 打这个端点通常是爬虫或探测。
func TestPortalAuthRejectsGet(t *testing.T) {
	ps := &portalService{limiter: newLoginLimiter(10, 60)}
	h := ps.handleAuth(nil)

	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/portal/auth", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET 应 405，实际 %d", rec.Code)
	}
}
