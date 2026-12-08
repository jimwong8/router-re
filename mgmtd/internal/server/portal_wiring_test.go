package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/authportal"
	"github.com/jimwong/router-re/mgmtd/internal/portalauth"
)

// 接线集成测试：portalService.checkCredential 的 sms 分支必须走真实
// portalauth 校验（webhook 下发 → 一次性校验），wechat 未配置必须拒绝。
func TestPortalSMSCheckCredentialWiring(t *testing.T) {
	var mu sync.Mutex
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = map[string]string{}
		_ = json.Unmarshal(body, &got)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	ps := &portalService{sms: portalauth.NewSMS(portalauth.Config{SMSWebhookURL: srv.URL})}
	if err := ps.sms.SendCodeContext(context.Background(), "13800138000"); err != nil {
		t.Fatalf("下发验证码失败: %v", err)
	}
	mu.Lock()
	code, phone := got["code"], got["phone"]
	mu.Unlock()
	if code == "" || phone != "13800138000" {
		t.Fatalf("webhook 未收到预期下发: %v", got)
	}

	formReq := func(vals url.Values) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/portal/auth", strings.NewReader(vals.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_ = r.ParseForm()
		return r
	}
	tmpl := authportal.Template{Kind: "sms"}

	if _, err := ps.checkCredential(tmpl, formReq(url.Values{"phone": {"13800138000"}, "code": {"000000"}})); err == nil {
		t.Fatalf("错误验证码应被拒绝")
	}
	if _, err := ps.checkCredential(tmpl, formReq(url.Values{"phone": {"13800138000"}, "code": {code}})); err != nil {
		t.Fatalf("正确验证码应通过: %v", err)
	}
	if _, err := ps.checkCredential(tmpl, formReq(url.Values{"phone": {"13800138000"}, "code": {code}})); err == nil {
		t.Fatalf("验证码应为一次性，第二次复用必须拒绝")
	}
}

func TestPortalWeChatUnconfiguredRejects(t *testing.T) {
	ps := &portalService{wx: portalauth.NewWeChat(portalauth.Config{})}
	r := httptest.NewRequest(http.MethodPost, "/portal/auth", strings.NewReader(url.Values{"code": {"anycode"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_ = r.ParseForm()
	_, err := ps.checkCredential(authportal.Template{Kind: "wechat"}, r)
	if err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Fatalf("微信未配置必须明确拒绝，实际: %v", err)
	}
}
