package portalauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultCodeTTL = 5 * time.Minute
	maxVerifyTries = 5
)

type smsCode struct {
	value    string
	expires  time.Time
	attempts int
}

// SMS 负责下发并校验短信验证码。验证码只在 webhook 真正返回 2xx 后才落库，
// 未送达的码无法通过 Verify —— 不给「假成功」留任何路径。
type SMS struct {
	cfg    Config
	client *http.Client
	now    func() time.Time
	ttl    time.Duration

	mu      sync.Mutex
	pending map[string]smsCode
}

// NewSMS 构造短信网关。cfg 未配置 URL 时所有下发都会返回 10612。
func NewSMS(cfg Config) *SMS {
	return &SMS{
		cfg:     cfg,
		client:  &http.Client{Timeout: cfg.effectiveTimeout()},
		now:     time.Now,
		ttl:     defaultCodeTTL,
		pending: make(map[string]smsCode),
	}
}

// normalizePhone 只做最基本的清洗：去空格/连字符/加号，要求 6-20 位数字。
// 不强行套中国大陆 11 位规则，避免把国际号码或分机场景一刀切死。
func normalizePhone(phone string) (string, error) {
	p := strings.TrimSpace(phone)
	repl := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "+", "")
	p = repl.Replace(p)
	if len(p) < 6 || len(p) > 20 {
		return "", fmt.Errorf("手机号格式不正确")
	}
	for _, r := range p {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("手机号只能包含数字")
		}
	}
	return p, nil
}

func generateCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func (s *SMS) postWebhook(ctx context.Context, phone, code string) error {
	if !s.cfg.SMSConfigured() {
		return newError(CodeSMSNotConfigured, "sms.send",
			"短信网关未配置（config portal."+KeySMSWebhookURL+" 或环境变量 "+EnvSMSWebhookURL+" 为空）")
	}
	payload := struct {
		Phone    string `json:"phone"`
		Code     string `json:"code"`
		Template string `json:"template"`
	}{Phone: phone, Code: code, Template: s.cfg.SMSTemplate}
	body, err := json.Marshal(payload)
	if err != nil {
		return newError(CodeSMSInternal, "sms.send", "请求体编码失败: "+err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.SMSWebhookURL, bytes.NewReader(body))
	if err != nil {
		// url 可能带 token，不能把 err 原样拼出去（*url.Error 会包含完整 URL）。
		return newError(CodeSMSWebhookFailed, "sms.send", "webhook 地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if s.cfg.SMSWebhookToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.SMSWebhookToken)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		// 同理：不包装原始 error，避免把带 token 的 URL 泄露到响应/日志。
		return newError(CodeSMSWebhookFailed, "sms.send", "短信网关不可达或超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return newError(CodeSMSWebhookFailed, "sms.send",
			fmt.Sprintf("短信网关返回 HTTP %d: %s", resp.StatusCode, truncate(string(msg), 200)))
	}
	return nil
}

// SendCodeContext 下发验证码。ctx 用于请求取消/超时。
func (s *SMS) SendCodeContext(ctx context.Context, phone string) error {
	if !s.cfg.SMSConfigured() {
		return newError(CodeSMSNotConfigured, "sms.send",
			"短信网关未配置（config portal."+KeySMSWebhookURL+" 或环境变量 "+EnvSMSWebhookURL+" 为空）")
	}
	p, err := normalizePhone(phone)
	if err != nil {
		return newError(CodeSMSPhoneInvalid, "sms.send", err.Error())
	}
	code, err := generateCode()
	if err != nil {
		return newError(CodeSMSInternal, "sms.send", "验证码生成失败")
	}
	if err := s.postWebhook(ctx, p, code); err != nil {
		return err
	}
	s.mu.Lock()
	s.pending[p] = smsCode{value: code, expires: s.now().Add(s.ttl)}
	s.mu.Unlock()
	return nil
}

// SendCode 是 SendCodeContext 的便捷入口（默认 context）。
func (s *SMS) SendCode(phone string) error {
	return s.SendCodeContext(context.Background(), phone)
}

// Verify 校验验证码：一次性、5 分钟有效、最多错 5 次。
func (s *SMS) Verify(phone, code string) error {
	p, err := normalizePhone(phone)
	if err != nil {
		return newError(CodeSMSPhoneInvalid, "sms.verify", err.Error())
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return newError(CodeSMSCodeInvalid, "sms.verify", "请输入验证码")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.pending[p]
	if !ok {
		return newError(CodeSMSCodeInvalid, "sms.verify", "验证码无效或已过期")
	}
	if now.After(entry.expires) {
		delete(s.pending, p)
		return newError(CodeSMSCodeInvalid, "sms.verify", "验证码已过期，请重新获取")
	}
	if subtle.ConstantTimeCompare([]byte(entry.value), []byte(code)) != 1 {
		entry.attempts++
		if entry.attempts >= maxVerifyTries {
			delete(s.pending, p)
		} else {
			s.pending[p] = entry
		}
		return newError(CodeSMSCodeInvalid, "sms.verify", "验证码不正确")
	}
	delete(s.pending, p)
	return nil
}
