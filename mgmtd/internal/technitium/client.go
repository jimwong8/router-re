package technitium

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client 持有登录 token 的内存缓存，可安全并发使用。
type Client struct {
	cfg  Config
	http *http.Client

	mu        sync.Mutex
	token     string
	tokenTime time.Time
}

// tokenTTL 是本地缓存的 token 有效期。Technitium 默认 session 较长，但保守起见
// 每 10 分钟主动重登一次，避免长时间空闲后首个请求拿到 invalid-token。
const tokenTTL = 10 * time.Minute

// NewClient 构造一个客户端。cfg.BaseURL 必须已由调用方校验过合法性。
func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: timeout},
	}
}

// base 返回去掉尾斜杠的 base URL。
func (c *Client) base() string {
	return strings.TrimRight(c.cfg.BaseURL, "/")
}

// login 换一个新 token。调用方需持锁（外部入口 acquireToken 已持锁）。
func (c *Client) loginLocked() error {
	u := fmt.Sprintf("%s/api/user/login?user=%s&pass=%s",
		c.base(), url.QueryEscape(c.cfg.Username), url.QueryEscape(c.cfg.Password))
	resp, err := c.http.Get(u)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var lr struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
		Token        string `json:"token"`
	}
	if err := json.Unmarshal(body, &lr); err != nil {
		return fmt.Errorf("login: invalid response: %w", err)
	}
	if lr.Status != "ok" || lr.Token == "" {
		if lr.ErrorMessage != "" {
			return fmt.Errorf("login failed: %s", lr.ErrorMessage)
		}
		return fmt.Errorf("login failed: status=%s", lr.Status)
	}
	c.token = lr.Token
	c.tokenTime = time.Now()
	return nil
}

// acquireToken 返回一个有效 token；缓存过期或为空时自动重登。
func (c *Client) acquireToken(refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && c.token != "" && time.Since(c.tokenTime) < tokenTTL {
		return c.token, nil
	}
	if err := c.loginLocked(); err != nil {
		return "", err
	}
	return c.token, nil
}

// get 带 token 发起 GET；遇 invalid-token 自动重登一次再试。
func (c *Client) get(path string, query url.Values) ([]byte, error) {
	token, err := c.acquireToken(false)
	if err != nil {
		return nil, err
	}
	doGet := func(tok string) (*http.Response, []byte, error) {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("token", tok)
		u := c.base() + path + "?" + q.Encode()
		resp, err := c.http.Get(u)
		if err != nil {
			return nil, nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		return resp, body, nil
	}
	_, body, err := doGet(token)
	if err != nil {
		return nil, err
	}
	// 探测 invalid-token：重登一次。
	if strings.Contains(string(body), `"invalid-token"`) {
		token, err = c.acquireToken(true)
		if err != nil {
			return nil, err
		}
		_, body, err = doGet(token)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}

// Status 拉取实例概要：settings/get（域名/版本）+ zones/list（区数量）。
func (c *Client) Status() (ServerStatus, error) {
	st := ServerStatus{FetchedAtUnix: time.Now().Unix()}

	setBody, err := c.get("/api/settings/get", nil)
	if err != nil {
		st.Error = err.Error()
		return st, err
	}
	var setResp struct {
		Status   string `json:"status"`
		Response struct {
			Version         string `json:"version"`
			DNSserverDomain string `json:"dnsServerDomain"`
			Uptime          string `json:"uptime"`
		} `json:"response"`
	}
	if err := json.Unmarshal(setBody, &setResp); err != nil {
		st.Error = "settings/get: invalid response"
		return st, fmt.Errorf("settings/get: invalid response: %w", err)
	}
	if setResp.Status != "ok" {
		st.Error = "settings/get: " + setResp.Status
		return st, fmt.Errorf("settings/get: %s", setResp.Status)
	}
	st.Reachable = true
	st.Version = setResp.Response.Version
	st.ServerDomain = setResp.Response.DNSserverDomain
	st.Uptime = setResp.Response.Uptime

	// zones/list 失败不影响可达性判断（0 区是纯递归实例的正常状态）。
	if zones, err := c.Zones(); err == nil {
		st.ZoneCount = len(zones)
	}
	return st, nil
}

// Zones 拉取权威区列表。
func (c *Client) Zones() ([]Zone, error) {
	body, err := c.get("/api/zones/list", nil)
	if err != nil {
		return nil, err
	}
	var zr struct {
		Status   string `json:"status"`
		Response struct {
			Zones []Zone `json:"zones"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &zr); err != nil {
		return nil, fmt.Errorf("zones/list: invalid response: %w", err)
	}
	if zr.Status != "ok" {
		return nil, fmt.Errorf("zones/list: %s", zr.Status)
	}
	return zr.Response.Zones, nil
}

// QueryLogs 拉取最近的查询日志（只读，用于 UI 展示 DNS 查询趋势）。
// 返回原始 JSON 响应体的 response 段，交由上层按需解析（字段多且随版本变化）。
// ErrQueryLogsAppMissing 表示服务器没安装 Query Logs (Sqlite) 应用。
// 这不是上游故障，调用方应降级为空日志而不是报 502。
var ErrQueryLogsAppMissing = errors.New("Query Logs (Sqlite) app not installed")

func (c *Client) QueryLogs(classPath string, page int, perPage int) (json.RawMessage, error) {
	if classPath == "" {
		classPath = "QueryLogsSqlite.App"
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 || perPage > 100 {
		perPage = 25
	}
	q := url.Values{}
	// name 是应用的显示名，classPath 才是程序集路径；只传 name=QueryLogsApp
	// 即使应用存在也会报 "application was not found"。
	q.Set("name", "Query Logs (Sqlite)")
	q.Set("classPath", classPath)
	q.Set("pageNumber", fmt.Sprintf("%d", page))
	q.Set("entriesPerPage", fmt.Sprintf("%d", perPage))
	body, err := c.get("/api/logs/query", q)
	if err != nil {
		return nil, err
	}
	var lr struct {
		Status       string          `json:"status"`
		Response     json.RawMessage `json:"response"`
		ErrorMessage string          `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &lr); err != nil {
		return nil, fmt.Errorf("logs/query: invalid response: %w", err)
	}
	if lr.Status != "ok" {
		if strings.Contains(lr.ErrorMessage, "application was not found") {
			return nil, ErrQueryLogsAppMissing
		}
		if lr.ErrorMessage != "" {
			return nil, fmt.Errorf("logs/query: %s", lr.ErrorMessage)
		}
		return nil, fmt.Errorf("logs/query: %s", lr.Status)
	}
	return lr.Response, nil
}
