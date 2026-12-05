package ddns

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Provider updates a DNS record to point at ip.
type Provider interface {
	Name() string
	Update(cfg Config, ip string) error
}

// Config describes DDNS provider settings.
type Config struct {
	Provider  string `json:"provider"`
	Domain    string `json:"domain"`
	Subdomain string `json:"subdomain"`
	Token     string `json:"token"`
	RecordID  string `json:"record_id"`
	ZoneID    string `json:"zone_id"`
	Enabled   bool   `json:"enabled"`
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}

// CloudflareProvider implements the Cloudflare v4 DNS API.
type CloudflareProvider struct {
	// baseURL overrides the API endpoint (tests). Default: official.
	baseURL string
}

func (CloudflareProvider) Name() string { return "cloudflare" }

func (p CloudflareProvider) Update(cfg Config, ip string) error {
	if cfg.ZoneID == "" || cfg.RecordID == "" || cfg.Token == "" {
		return fmt.Errorf("cloudflare requires zone_id, record_id and token")
	}
	base := p.baseURL
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	body, _ := json.Marshal(map[string]interface{}{
		"type":    "A",
		"name":    cfg.Subdomain,
		"content": ip,
		"ttl":     120,
	})
	u := fmt.Sprintf("%s/zones/%s/dns_records/%s", base, url.PathEscape(cfg.ZoneID), url.PathEscape(cfg.RecordID))
	req, err := http.NewRequest(http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	// 与 alidns 同理：状态码先看，解析失败不能当成功。
	// 这里原来是 `_ = json.Unmarshal`，上游返回 HTML 错误页时 parsed 是零值，
	// Success=false，报出来的是 "cloudflare update failed: null"——错误列表
	// 是空的，等于只说"失败了"不说为什么。
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("cloudflare HTTP %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var parsed struct {
		Success bool          `json:"success"`
		Errors  []interface{} `json:"errors"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf("cloudflare 返回无法解析（HTTP %d）: %s", resp.StatusCode, truncate(string(data), 200))
	}
	if !parsed.Success {
		errs, _ := json.Marshal(parsed.Errors)
		return fmt.Errorf("cloudflare update failed: %s", string(errs))
	}
	return nil
}

// AliDNSProvider implements Aliyun DNS via signed HTTP API (simplified).
type AliDNSProvider struct{}

func (AliDNSProvider) Name() string { return "alidns" }

// AliDNSSign signs Aliyun RPC-style params per RFC 2104 (HMAC-SHA1).
func AliDNSSign(secret, method string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(url.QueryEscape(k))
		b.WriteString("=")
		b.WriteString(url.QueryEscape(params[k]))
		b.WriteString("&")
	}
	qs := strings.TrimSuffix(b.String(), "&")
	// canonical: HTTPMethod & percentEncode("/") & percentEncode(canonicalizedQueryString)
	canonical := method + "&" + url.QueryEscape("/") + "&" + url.QueryEscape(qs)
	mac := hmac.New(sha1.New, []byte(secret+"&"))
	mac.Write([]byte(canonical))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (p AliDNSProvider) Update(cfg Config, ip string) error {
	return alidnsUpdate(aliDNSEndpoint, cfg, ip)
}

// aliDNSEndpoint is overrideable for tests (default official).
var aliDNSEndpoint = "https://alidns.aliyuncs.com/"

func alidnsUpdate(base string, cfg Config, ip string) error {
	if cfg.Domain == "" || cfg.Token == "" || cfg.RecordID == "" {
		return fmt.Errorf("alidns requires domain, token (AccessKeySecret) and record_id")
	}
	params := map[string]string{
		"Format":           "JSON",
		"Version":          "2015-01-09",
		"AccessKeyId":      cfg.Subdomain, // reuse subdomain as AKID placeholder
		"SignatureMethod":  "HMAC-SHA1",
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"SignatureVersion": "1.0",
		"Action":           "UpdateDomainRecord",
		"RecordId":         cfg.RecordID,
		"RR":               cfg.Subdomain,
		"Type":             "A",
		"Value":            ip,
	}
	sig := AliDNSSign(cfg.Token, "POST", params)
	params["Signature"] = sig
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	req, err := http.NewRequest(http.MethodPost, base, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	// HTTP 状态先看。上游 401/429/5xx 返回的往往是 HTML 错误页而不是 JSON，
	// 那种响应喂给 Unmarshal 会失败，parsed.Code 保持空串，下面的判断
	// 全部跳过，函数 return nil —— 服务端于是报「DNS record updated」，
	// 实际记录一个字节都没改。
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("alidns HTTP %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var parsed struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		// 解析不了就不能当作成功。宁可报错让人看到真实响应，
		// 也不要让一次失败的更新显示成成功。
		return fmt.Errorf("alidns 返回无法解析（HTTP %d）: %s", resp.StatusCode, truncate(string(data), 200))
	}
	if parsed.Code != "" && parsed.Code != "OK" {
		return fmt.Errorf("alidns update failed: %s %s", parsed.Code, parsed.Message)
	}
	return nil
}

// truncate 截断过长的响应体，避免把整个错误页塞进日志/界面。
func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
