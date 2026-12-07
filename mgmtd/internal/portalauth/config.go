// Package portalauth implements the outbound gateway half of the captive
// portal's one-click authentication: SMS verification codes delivered through
// a configurable HTTP webhook, and WeChat web authorization (code -> openid).
//
// 设计边界：
//   - 本包只做「真实外呼 + 错误如实返回」，不碰 HTTP 路由、不碰 nft 授权。
//   - 未配置网关时一律返回明确错误（ErrNotConfigured 语义），绝不假成功。
//   - 失败不外泄 secret：网络错误只报超时/不可达，不把带 secret 的 URL
//     或请求体拼进 error；上游错误只透传 errcode/errmsg。
package portalauth

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// 错误码接在 portal 段已用最大值 10611 之后顺序使用。
// （审计要求查已有最大号后接续；10480 起已被 p24 等占用，不能复用。）
const (
	CodeSMSNotConfigured     = 10612
	CodeSMSWebhookFailed     = 10613
	CodeWeChatNotConfigured  = 10614
	CodeWeChatExchangeFailed = 10615
	CodeSMSCodeInvalid       = 10616
	CodeSMSPhoneInvalid      = 10617
	CodeSMSInternal          = 10618
)

// 配置键（存 config store 的 portal 段）。
const (
	KeySMSWebhookURL   = "sms_webhook_url"
	KeySMSWebhookToken = "sms_webhook_token"
	KeySMSTemplate     = "sms_template"
	KeyWeChatAppID     = "wechat_appid"
	KeyWeChatAppSecret = "wechat_appsecret"
	KeyGatewayTimeout  = "gateway_timeout_sec"
)

// 环境变量（config store 未设置时回退读取）。
const (
	EnvSMSWebhookURL   = "PORTAL_SMS_WEBHOOK_URL"
	EnvSMSWebhookToken = "PORTAL_SMS_WEBHOOK_TOKEN"
	EnvSMSTemplate     = "PORTAL_SMS_TEMPLATE"
	EnvWeChatAppID     = "PORTAL_WECHAT_APPID"
	EnvWeChatAppSecret = "PORTAL_WECHAT_APPSECRET"
	EnvGatewayTimeout  = "PORTAL_GATEWAY_TIMEOUT_SEC"
)

const (
	defaultSMSTemplate = "portal-auth"
	defaultTimeout     = 5 * time.Second
	// WeChatTokenURL 是微信网页授权 code 换 openid 的官方端点。
	WeChatTokenURL = "https://api.weixin.qq.com/sns/oauth2/access_token"
)

// Store 是 config store 的最小读接口（internal/config.Store 满足）。
type Store interface {
	Get(section, option string) (string, error)
}

// Config 是两台网关的配置。secret 字段只在进程内使用，不参与任何响应。
type Config struct {
	SMSWebhookURL   string
	SMSWebhookToken string
	SMSTemplate     string

	WeChatAppID     string
	WeChatAppSecret string

	// Timeout 是单次外呼超时；<=0 时用 5s。
	Timeout time.Duration
	// WeChatTokenURL 仅测试注入用；空则用官方端点。
	WeChatTokenURL string
}

// Error 是带稳定错误码的网关错误，handler 层直接把 Code() 回给前端。
type Error struct {
	Code   int
	Op     string
	Detail string
}

func (e *Error) Error() string { return e.Op + ": " + e.Detail }

// CodeOf 返回错误里的业务码；非本包错误返回 0。
func CodeOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

func newError(code int, op, detail string) *Error {
	return &Error{Code: code, Op: op, Detail: detail}
}

// LoadConfig 先读 config store 的 portal 段，再回退环境变量。
// store 可以为 nil（此时只读环境变量）。getenv 可以为 nil（用 os.Getenv）。
func LoadConfig(store Store, getenv func(string) string) Config {
	if getenv == nil {
		getenv = os.Getenv
	}
	pick := func(key, env string) string {
		if store != nil {
			if v, err := store.Get("portal", key); err == nil {
				if v = strings.TrimSpace(v); v != "" {
					return v
				}
			}
		}
		return strings.TrimSpace(getenv(env))
	}

	cfg := Config{
		SMSWebhookURL:   pick(KeySMSWebhookURL, EnvSMSWebhookURL),
		SMSWebhookToken: pick(KeySMSWebhookToken, EnvSMSWebhookToken),
		SMSTemplate:     pick(KeySMSTemplate, EnvSMSTemplate),
		WeChatAppID:     pick(KeyWeChatAppID, EnvWeChatAppID),
		WeChatAppSecret: pick(KeyWeChatAppSecret, EnvWeChatAppSecret),
	}
	if cfg.SMSTemplate == "" {
		cfg.SMSTemplate = defaultSMSTemplate
	}
	if secs, err := strconv.Atoi(pick(KeyGatewayTimeout, EnvGatewayTimeout)); err == nil && secs > 0 && secs <= 120 {
		cfg.Timeout = time.Duration(secs) * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return cfg
}

// SMSConfigured 只表示 URL 是否配置；token 可选。
func (c Config) SMSConfigured() bool { return strings.TrimSpace(c.SMSWebhookURL) != "" }

// WeChatConfigured 要求 appId 与 appSecret 同时存在。
func (c Config) WeChatConfigured() bool {
	return strings.TrimSpace(c.WeChatAppID) != "" && strings.TrimSpace(c.WeChatAppSecret) != ""
}

// Redacted 返回可安全回给管理端的配置摘要：只给「是否设置」，不给 secret。
func (c Config) Redacted() map[string]interface{} {
	return map[string]interface{}{
		"sms_configured":      c.SMSConfigured(),
		"sms_template":        c.SMSTemplate,
		"sms_token_set":       c.SMSWebhookToken != "",
		"wechat_configured":   c.WeChatConfigured(),
		"wechat_appid":        c.WeChatAppID,
		"wechat_secret_set":   c.WeChatAppSecret != "",
		"gateway_timeout_sec": int(c.effectiveTimeout().Seconds()),
	}
}

func (c Config) effectiveTimeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return defaultTimeout
}

func (c Config) tokenURL() string {
	if strings.TrimSpace(c.WeChatTokenURL) != "" {
		return c.WeChatTokenURL
	}
	return WeChatTokenURL
}

// truncate 用于上游响应片段，避免把整页 HTML 或超长错误塞进日志/响应。
func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return fmt.Sprintf("%s…", s[:n])
}
