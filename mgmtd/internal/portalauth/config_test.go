package portalauth

import (
	"strings"
	"testing"
	"time"
)

type mapStore map[string]string

func (m mapStore) Get(section, option string) (string, error) {
	return m[section+"."+option], nil
}

func TestLoadConfigPrecedenceAndTimeout(t *testing.T) {
	store := mapStore{
		"portal." + KeySMSWebhookURL:   "https://store.example/sms",
		"portal." + KeyWeChatAppID:     "wx-store",
		"portal." + KeyWeChatAppSecret: "secret-store",
		"portal." + KeyGatewayTimeout:  "9",
	}
	env := func(k string) string {
		switch k {
		case EnvSMSWebhookURL:
			return "https://env.example/sms"
		case EnvSMSTemplate:
			return "env-tpl"
		case EnvWeChatAppID:
			return "wx-env"
		}
		return ""
	}
	cfg := LoadConfig(store, env)
	if cfg.SMSWebhookURL != "https://store.example/sms" {
		t.Fatalf("store 应覆盖 env: %q", cfg.SMSWebhookURL)
	}
	if cfg.SMSTemplate != "env-tpl" {
		t.Fatalf("store 未设时应回退 env: %q", cfg.SMSTemplate)
	}
	if cfg.WeChatAppID != "wx-store" || cfg.WeChatAppSecret != "secret-store" {
		t.Fatalf("微信配置读取错误: %+v", cfg)
	}
	if cfg.Timeout != 9*time.Second {
		t.Fatalf("timeout = %s", cfg.Timeout)
	}
	red := cfg.Redacted()
	for _, v := range red {
		if s, ok := v.(string); ok && (s == "secret-store" || s == "https://store.example/sms") {
			t.Fatalf("Redacted 泄露了 secret/url: %v", red)
		}
	}
	if red["wechat_secret_set"] != true || red["wechat_appid"] != "wx-store" {
		t.Fatalf("Redacted 配置摘要错误: %v", red)
	}
	if !cfg.SMSConfigured() || !cfg.WeChatConfigured() {
		t.Fatal("配置齐全时应判定 configured")
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg := LoadConfig(nil, func(string) string { return "" })
	if cfg.SMSTemplate != defaultSMSTemplate {
		t.Fatalf("默认模板 = %q", cfg.SMSTemplate)
	}
	if cfg.Timeout != defaultTimeout {
		t.Fatalf("默认超时 = %s", cfg.Timeout)
	}
	if cfg.SMSConfigured() || cfg.WeChatConfigured() {
		t.Fatal("空配置不应判定 configured")
	}
	if strings.Contains(cfg.tokenURL(), "secret") {
		t.Fatal("默认 token URL 不应含 secret")
	}
}
