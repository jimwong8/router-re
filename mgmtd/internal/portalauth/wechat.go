package portalauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// WeChat 负责微信网页授权：生成授权跳转 URL，并用 code 换 openid。
// appSecret 只出现在发往微信的查询串里，绝不进入返回值或错误文本。
type WeChat struct {
	cfg    Config
	client *http.Client
}

// NewWeChat 构造微信网关。cfg 缺少 appId/appSecret 时调用会返回 10614。
func NewWeChat(cfg Config) *WeChat {
	return &WeChat{cfg: cfg, client: &http.Client{Timeout: cfg.effectiveTimeout()}}
}

func (w *WeChat) configuredError(op string) error {
	return newError(CodeWeChatNotConfigured, op,
		"微信网页授权未配置（config portal."+KeyWeChatAppID+"/"+KeyWeChatAppSecret+
			" 或环境变量 "+EnvWeChatAppID+"/"+EnvWeChatAppSecret+" 为空）")
}

// AuthorizeURL 生成微信网页授权跳转地址（snsapi_base 静默授权）。
// redirectURI 必须是微信后台配置过的域名下的绝对地址；state 原样带回。
func (w *WeChat) AuthorizeURL(redirectURI, state string) (string, error) {
	if !w.cfg.WeChatConfigured() {
		return "", w.configuredError("wechat.authorize_url")
	}
	if strings.TrimSpace(redirectURI) == "" {
		return "", newError(CodeWeChatExchangeFailed, "wechat.authorize_url", "redirect_uri 不能为空")
	}
	q := url.Values{}
	q.Set("appid", w.cfg.WeChatAppID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "snsapi_base")
	q.Set("state", state)
	return "https://open.weixin.qq.com/connect/oauth2/authorize?" + q.Encode() + "#wechat_redirect", nil
}

type wechatTokenResp struct {
	AccessToken string `json:"access_token"`
	OpenID      string `json:"openid"`
	Scope       string `json:"scope"`
	ErrCode     int    `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
}

// ExchangeCode 用网页授权 code 换 openid。
// 上游 errcode 非 0、HTTP 非 2xx、网络失败、openid 为空都返回 10615，
// 并把微信的 errcode/errmsg 如实带出（便于管理员判断是配置错还是 code 过期）。
func (w *WeChat) ExchangeCode(ctx context.Context, code string) (string, error) {
	const op = "wechat.exchange_code"
	if !w.cfg.WeChatConfigured() {
		return "", w.configuredError(op)
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return "", newError(CodeWeChatExchangeFailed, op, "code 不能为空")
	}

	q := url.Values{}
	q.Set("appid", w.cfg.WeChatAppID)
	q.Set("secret", w.cfg.WeChatAppSecret)
	q.Set("code", code)
	q.Set("grant_type", "authorization_code")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.cfg.tokenURL()+"?"+q.Encode(), nil)
	if err != nil {
		// 不包装原始错误：*url.Error 会带含 secret 的完整 URL。
		return "", newError(CodeWeChatExchangeFailed, op, "微信接口地址无效")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := w.client.Do(req)
	if err != nil {
		return "", newError(CodeWeChatExchangeFailed, op, "微信接口不可达或超时")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", newError(CodeWeChatExchangeFailed, op,
			fmt.Sprintf("微信接口返回 HTTP %d: %s", resp.StatusCode, truncate(string(body), 200)))
	}

	var tr wechatTokenResp
	if err := json.Unmarshal(body, &tr); err != nil {
		return "", newError(CodeWeChatExchangeFailed, op, "微信接口返回无法解析: "+truncate(string(body), 120))
	}
	if tr.ErrCode != 0 {
		msg := tr.ErrMsg
		if msg == "" {
			msg = "未知错误"
		}
		return "", newError(CodeWeChatExchangeFailed, op,
			fmt.Sprintf("微信 errcode=%d: %s", tr.ErrCode, truncate(msg, 200)))
	}
	if strings.TrimSpace(tr.OpenID) == "" {
		return "", newError(CodeWeChatExchangeFailed, op, "微信响应缺少 openid")
	}
	return tr.OpenID, nil
}
