package portalauth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSMSUnconfiguredRejects(t *testing.T) {
	s := NewSMS(Config{})
	err := s.SendCodeContext(context.Background(), "13800138000")
	if CodeOf(err) != CodeSMSNotConfigured {
		t.Fatalf("未配置应返回 %d，实际 %v", CodeSMSNotConfigured, err)
	}
	if err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Fatalf("错误信息应明确说明未配置: %v", err)
	}
}

func TestSMSWebhookSuccessAndVerify(t *testing.T) {
	var mu sync.Mutex
	var got map[string]string
	var gotAuth, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	s := NewSMS(Config{SMSWebhookURL: srv.URL, SMSWebhookToken: "tkn", SMSTemplate: "tpl"})
	if err := s.SendCodeContext(context.Background(), "138-0013-8000"); err != nil {
		t.Fatalf("下发失败: %v", err)
	}
	mu.Lock()
	phone, code, tpl := got["phone"], got["code"], got["template"]
	auth, ct := gotAuth, gotCT
	mu.Unlock()
	if phone != "13800138000" || code == "" || len(code) != 6 || tpl != "tpl" {
		t.Fatalf("webhook 请求体不符: %v", got)
	}
	if auth != "Bearer tkn" {
		t.Fatalf("Authorization = %q，期望 Bearer tkn", auth)
	}
	if !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if err := s.Verify(phone, code); err != nil {
		t.Fatalf("正确验证码应通过: %v", err)
	}
	if err := s.Verify(phone, code); CodeOf(err) != CodeSMSCodeInvalid {
		t.Fatalf("验证码应一次性，第二次实际 %v", err)
	}
}

func TestSMSWebhookFailureDoesNotStoreCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gateway down", http.StatusBadGateway)
	}))
	defer srv.Close()

	s := NewSMS(Config{SMSWebhookURL: srv.URL})
	err := s.SendCodeContext(context.Background(), "13800138000")
	if CodeOf(err) != CodeSMSWebhookFailed {
		t.Fatalf("非 2xx 应返回 %d，实际 %v", CodeSMSWebhookFailed, err)
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("错误应含上游状态码: %v", err)
	}
	if err := s.Verify("13800138000", "123456"); CodeOf(err) != CodeSMSCodeInvalid {
		t.Fatalf("下发失败后不应存在可验证的码，实际 %v", err)
	}
}

func TestSMSWebhookTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	s := NewSMS(Config{SMSWebhookURL: srv.URL, Timeout: 30 * time.Millisecond})
	start := time.Now()
	err := s.SendCodeContext(context.Background(), "13800138000")
	if CodeOf(err) != CodeSMSWebhookFailed {
		t.Fatalf("超时应返回 %d，实际 %v", CodeSMSWebhookFailed, err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("超时未生效，耗时 %s", time.Since(start))
	}
}

func TestSMSInvalidPhone(t *testing.T) {
	s := NewSMS(Config{SMSWebhookURL: "http://127.0.0.1:1"})
	err := s.SendCodeContext(context.Background(), "12ab")
	if CodeOf(err) != CodeSMSPhoneInvalid {
		t.Fatalf("非法手机号应返回 %d，实际 %v", CodeSMSPhoneInvalid, err)
	}
}
