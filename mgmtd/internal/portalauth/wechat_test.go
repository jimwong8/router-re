package portalauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWeChatUnconfiguredRejects(t *testing.T) {
	w := NewWeChat(Config{})
	if _, err := w.ExchangeCode(context.Background(), "code-1"); CodeOf(err) != CodeWeChatNotConfigured {
		t.Fatalf("未配置换 openid 应返回 %d，实际 %v", CodeWeChatNotConfigured, err)
	}
	if _, err := w.AuthorizeURL("https://gw.example/portal/wechat/callback", "st"); CodeOf(err) != CodeWeChatNotConfigured {
		t.Fatalf("未配置授权 URL 应返回 %d，实际 %v", CodeWeChatNotConfigured, err)
	}
}

func TestWeChatExchangeSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("appid") != "wx-app" || q.Get("secret") != "wx-secret" {
			t.Errorf("appid/secret 传递错误: %s", r.URL.RawQuery)
		}
		if q.Get("code") != "code-ok" || q.Get("grant_type") != "authorization_code" {
			t.Errorf("code/grant_type 传递错误: %s", r.URL.RawQuery)
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"access_token":"at","openid":"openid-1","scope":"snsapi_base"}`))
	}))
	defer srv.Close()

	w := NewWeChat(Config{WeChatAppID: "wx-app", WeChatAppSecret: "wx-secret", WeChatTokenURL: srv.URL})
	openid, err := w.ExchangeCode(context.Background(), "code-ok")
	if err != nil {
		t.Fatalf("换 openid 失败: %v", err)
	}
	if openid != "openid-1" {
		t.Fatalf("openid = %q", openid)
	}
}

func TestWeChatErrcodePassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = rw.Write([]byte(`{"errcode":40029,"errmsg":"invalid code"}`))
	}))
	defer srv.Close()

	w := NewWeChat(Config{WeChatAppID: "wx-app", WeChatAppSecret: "top-secret", WeChatTokenURL: srv.URL})
	_, err := w.ExchangeCode(context.Background(), "bad")
	if CodeOf(err) != CodeWeChatExchangeFailed {
		t.Fatalf("上游 errcode 应返回 %d，实际 %v", CodeWeChatExchangeFailed, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "40029") || !strings.Contains(msg, "invalid code") {
		t.Fatalf("应透传微信 errcode/errmsg: %v", err)
	}
	if strings.Contains(msg, "top-secret") {
		t.Fatalf("错误文本泄露了 appSecret: %v", err)
	}
}

func TestWeChatHTTPFailurePassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Error(rw, "upstream exploded", http.StatusBadGateway)
	}))
	defer srv.Close()

	w := NewWeChat(Config{WeChatAppID: "wx-app", WeChatAppSecret: "top-secret", WeChatTokenURL: srv.URL})
	_, err := w.ExchangeCode(context.Background(), "code")
	if CodeOf(err) != CodeWeChatExchangeFailed {
		t.Fatalf("HTTP 502 应返回 %d，实际 %v", CodeWeChatExchangeFailed, err)
	}
	if !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "upstream exploded") {
		t.Fatalf("应透传状态码与响应片段: %v", err)
	}
	if strings.Contains(err.Error(), "top-secret") {
		t.Fatalf("错误文本泄露了 appSecret: %v", err)
	}
}

func TestWeChatAuthorizeURL(t *testing.T) {
	w := NewWeChat(Config{WeChatAppID: "wx-app", WeChatAppSecret: "s"})
	u, err := w.AuthorizeURL("https://gw.example/portal/wechat/callback?x=1", "state-1")
	if err != nil {
		t.Fatalf("生成授权 URL 失败: %v", err)
	}
	for _, want := range []string{
		"open.weixin.qq.com/connect/oauth2/authorize",
		"appid=wx-app",
		"scope=snsapi_base",
		"state=state-1",
		"redirect_uri=https%3A%2F%2Fgw.example%2Fportal%2Fwechat%2Fcallback%3Fx%3D1",
	} {
		if !strings.Contains(u, want) {
			t.Fatalf("授权 URL 缺少 %q: %s", want, u)
		}
	}
}
