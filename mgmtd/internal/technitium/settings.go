package technitium

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// Settings 是 Technitium /api/settings/get 里对路由场景最相关的可配置项子集。
// 只暴露能安全在线修改的字段；131 个字段里其余保持服务端默认。
type Settings struct {
	Forwarders                 []string `json:"forwarders"`
	ForwarderProtocol          string   `json:"forwarder_protocol"`
	DNSSECValidation           bool     `json:"dnssec_validation"`
	RecursionDesired           bool     `json:"recursion_desired"`
	CacheMaximumEntries        int      `json:"cache_maximum_entries"`
	CacheMinimumRecordTTL      int      `json:"cache_minimum_record_ttl"`
	CacheMaximumRecordTTL      int      `json:"cache_maximum_record_ttl"`
	ServeStale                 bool     `json:"serve_stale"`
	EnableBlocking             bool     `json:"enable_blocking"`
	BlockListURLs              []string `json:"block_list_urls"`
	BlockListUpdateIntervalHrs int      `json:"block_list_update_interval_hrs"`
	// 只读：DNS 服务端口（本机实例默认 0.0.0.0:53）
	LocalEndpoints []string `json:"local_endpoints,omitempty"`
	ServerDomain   string   `json:"server_domain,omitempty"`
	Version        string   `json:"version,omitempty"`
}

// rawSettings 是 settings/get 返回的原始结构（字段与本结构一一映射但类型更宽松）。
type rawSettings struct {
	Forwarders                 []string `json:"forwarders"`
	ForwarderProtocol          string   `json:"forwarderProtocol"`
	DNSSECValidation           bool     `json:"dnssecValidation"`
	RecursionDesired           bool     `json:"recursionDesired"`
	CacheMaximumEntries        int      `json:"cacheMaximumEntries"`
	CacheMinimumRecordTTL      int      `json:"cacheMinimumRecordTTL"`
	CacheMaximumRecordTTL      int      `json:"cacheMaximumRecordTTL"`
	ServeStale                 bool     `json:"serveStale"`
	EnableBlocking             bool     `json:"enableBlocking"`
	BlockListURLs              []string `json:"blockListUrls"`
	BlockListUpdateIntervalHrs int      `json:"blockListUpdateIntervalHours"`
	DNSServerLocalEndpoints    []string `json:"dnsServerLocalEndPoints"`
	DNSServerDomain            string   `json:"dnsServerDomain"`
	Version                    string   `json:"version"`
}

// GetSettings 读取当前设置并映射成 Settings。
func (c *Client) GetSettings() (Settings, error) {
	body, err := c.get("/api/settings/get", nil)
	if err != nil {
		return Settings{}, err
	}
	var r struct {
		Status   string      `json:"status"`
		Response rawSettings `json:"response"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return Settings{}, fmt.Errorf("settings/get: invalid response: %w", err)
	}
	if r.Status != "ok" {
		return Settings{}, fmt.Errorf("settings/get: %s", r.Status)
	}
	return Settings{
		Forwarders:                 r.Response.Forwarders,
		ForwarderProtocol:          r.Response.ForwarderProtocol,
		DNSSECValidation:           r.Response.DNSSECValidation,
		RecursionDesired:           r.Response.RecursionDesired,
		CacheMaximumEntries:        r.Response.CacheMaximumEntries,
		CacheMinimumRecordTTL:      r.Response.CacheMinimumRecordTTL,
		CacheMaximumRecordTTL:      r.Response.CacheMaximumRecordTTL,
		ServeStale:                 r.Response.ServeStale,
		EnableBlocking:             r.Response.EnableBlocking,
		BlockListURLs:              r.Response.BlockListURLs,
		BlockListUpdateIntervalHrs: r.Response.BlockListUpdateIntervalHrs,
		LocalEndpoints:             r.Response.DNSServerLocalEndpoints,
		ServerDomain:               r.Response.DNSServerDomain,
		Version:                    r.Response.Version,
	}, nil
}

// UpdateSettings 只下发传入的字段（Technitium 的 settings/set 是"只改你提供的 key"），
// 未提供的字段保持不变。这避免了"读全量→改写→回写"覆盖掉服务端其它 100+ 设置。
func (c *Client) UpdateSettings(s Settings, forwardersSet, blockingSet bool) error {
	q := url.Values{}
	if forwardersSet {
		q.Set("forwarders", strings.Join(s.Forwarders, ","))
		if s.ForwarderProtocol != "" {
			q.Set("forwarderProtocol", s.ForwarderProtocol)
		}
	}
	// 缓存/校验类：总是下发（前端表单完整展示）
	q.Set("dnssecValidation", boolStr(s.DNSSECValidation))
	q.Set("recursionDesired", boolStr(s.RecursionDesired))
	if s.CacheMaximumEntries > 0 {
		q.Set("cacheMaximumEntries", fmt.Sprintf("%d", s.CacheMaximumEntries))
	}
	if s.CacheMinimumRecordTTL >= 0 {
		q.Set("cacheMinimumRecordTTL", fmt.Sprintf("%d", s.CacheMinimumRecordTTL))
	}
	if s.CacheMaximumRecordTTL > 0 {
		q.Set("cacheMaximumRecordTTL", fmt.Sprintf("%d", s.CacheMaximumRecordTTL))
	}
	q.Set("serveStale", boolStr(s.ServeStale))
	if blockingSet {
		q.Set("enableBlocking", boolStr(s.EnableBlocking))
		q.Set("blockListUrls", strings.Join(s.BlockListURLs, ","))
		if s.BlockListUpdateIntervalHrs > 0 {
			q.Set("blockListUpdateIntervalHours", fmt.Sprintf("%d", s.BlockListUpdateIntervalHrs))
		}
	}
	_, err := c.postForm("/api/settings/set", q)
	return err
}

// postForm 带 token POST 一个表单查询串（Technitium 写接口也用 query string）。
func (c *Client) postForm(path string, q url.Values) ([]byte, error) {
	token, err := c.acquireToken(false)
	if err != nil {
		return nil, err
	}
	do := func(tok string) ([]byte, error) {
		qq := url.Values{}
		for k, v := range q {
			qq[k] = v
		}
		qq.Set("token", tok)
		resp, err := c.http.Post(c.base()+path+"?"+qq.Encode(), "application/x-www-form-urlencoded", nil)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	}
	body, err := do(token)
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(body), `"invalid-token"`) {
		token, err = c.acquireToken(true)
		if err != nil {
			return nil, err
		}
		body, err = do(token)
		if err != nil {
			return nil, err
		}
	}
	var r struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("%s: invalid response: %w", path, err)
	}
	if r.Status != "ok" {
		return nil, fmt.Errorf("%s: %s %s", path, r.Status, r.ErrorMessage)
	}
	return body, nil
}

// ChangePassword 改管理员密码（Technitium 首次登录会提示改默认密码）。
func (c *Client) ChangePassword(oldPass, newPass string) error {
	token, err := c.acquireToken(false)
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("token", token)
	q.Set("pass", oldPass)
	q.Set("newPass", newPass)
	resp, err := c.http.Post(c.base()+"/api/user/changePassword?"+q.Encode(), "application/x-www-form-urlencoded", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("changePassword: invalid response: %w", err)
	}
	if r.Status != "ok" {
		return fmt.Errorf("changePassword: %s %s", r.Status, r.ErrorMessage)
	}
	// 改密后旧 token 仍有效；下次 acquire 会重登用新密码（需上层更新配置里的密码）
	return nil
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
