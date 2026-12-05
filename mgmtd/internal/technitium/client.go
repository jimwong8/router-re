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

// sessionTimeout 是底层连接空闲回收窗口。每个 server handler 都新建 client，
// 所以共享 client 的 Transport 是复用 TCP 连接、避免每次重握手的关键。
const sessionTimeout = 90 * time.Second

// shared 按「BaseURL + Username」缓存 client。server 每个 handler 都调用
// NewClient，若每次都新建，连接池和 token 缓存全部作废——上游 4.9ms 的接口
// 会退化成每次重新 TCP 握手 + 重新取 token 的 90ms。共享后同一实例复用连接
// 与 token，server 侧无需改动。
var shared sync.Map // map[string]*Client

// configKey 只取能区分实例的字段：BaseURL 归一化尾斜杠，Username 区分账号。
// 密码/超时变更由一个独立锁闸统一处理，见 NewClient。
func configKey(cfg Config) string {
	return strings.TrimRight(cfg.BaseURL, "/") + "\x00" + cfg.Username
}

// configMu 串行化「配置变更 → 作废旧实例」这一步。不加锁的话，两个并发请求
// 分别携带新旧配置时会互相作废对方刚存进去的实例，导致缓存永远不命中。
var configMu sync.Mutex

// NewClient 返回与 cfg 对应的共享客户端；同一 BaseURL+Username 的调用拿到同一
// 实例，从而复用底层 TCP 连接和 token。cfg.BaseURL 必须已由调用方校验过合法性。
//
// 配置变更（base_url / 账号 / 密码 / 超时）时旧实例会失效：内置字段与入参不一致，
// 就替换为新实例（新实例 token 为空，下次请求自然重新登录，不会沿用旧凭据）。
func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	key := configKey(cfg)

	configMu.Lock()
	defer configMu.Unlock()

	if v, ok := shared.Load(key); ok {
		c := v.(*Client)
		c.mu.Lock()
		upToDate := c.cfg.BaseURL == cfg.BaseURL &&
			c.cfg.Username == cfg.Username &&
			c.cfg.Password == cfg.Password &&
			c.http.Timeout == timeout
		c.mu.Unlock()
		if upToDate {
			return c
		}
	}

	c := &Client{
		cfg:  cfg,
		http: newTransportClient(timeout),
	}
	shared.Store(key, c)
	return c
}

// newTransportClient 建一个带连接池共享 Transport 的 http.Client。
// 所有实例共用 DefaultTransport 的连接池语义（Keep-Alive + 空闲复用），
// 只是超时逐实例独立。
func newTransportClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: sharedTransport}
}

// sharedTransport 是进程级单例 Transport：空闲连接池在所有 client 之间共享，
// 关闭空闲连接由 Transport 自己回收，无需额外逻辑。
var sharedTransport = func() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 64
	tr.MaxIdleConnsPerHost = 16
	tr.IdleConnTimeout = sessionTimeout
	return tr
}()

// base 返回去掉尾斜杠的 base URL。cfg 在 client 构造后不再被写，无需持锁。
func (c *Client) base() string {
	u := c.cfg.BaseURL
	return strings.TrimRight(u, "/")
}

// loginLocked 换一个新 token。调用方需持锁（外部入口 acquireToken 已持锁）。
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

// acquireTokenFresh 返回一个 token，调用方刚收到 reject 这个 token 的 invalid-token。
// client 现在是全进程共享的，多个并发请求可能同时撞上同一个过期 token：第一个重登后，
// 其余请求再无条件"强制刷新"就会把刚发下的新 token 作废，形成重登风暴。所以仅当缓存
// 里的 token 还是被拒的那个（tokenTime 仍等于 rejectAt）时才真正重登，否则复用新 token。
func (c *Client) acquireTokenFresh(reject string, rejectAt time.Time) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if reject != "" && c.token != "" && c.token != reject && c.tokenTime.After(rejectAt) &&
		time.Since(c.tokenTime) < tokenTTL {
		return c.token, nil
	}
	if c.token == reject || c.token == "" {
		c.token = "" // 被拒的 token 必须作废，不能在被 acquireTokenLocked 复用
	}
	return c.acquireTokenLocked()
}

// acquireToken 取 token；refresh=true 表示调用方判定当前 token 已失效，强制重登。
func (c *Client) acquireToken(refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if refresh {
		c.token = ""
	}
	return c.acquireTokenLocked()
}

// acquireTokenLocked 是持锁下的取 token 逻辑，需在锁内重新检查缓存。
func (c *Client) acquireTokenLocked() (string, error) {
	if c.token != "" && time.Since(c.tokenTime) < tokenTTL {
		return c.token, nil
	}
	if err := c.loginLocked(); err != nil {
		return "", err
	}
	return c.token, nil
}

// get 带 token 发起 GET；遇 invalid-token 自动重登一次再试。
func (c *Client) get(path string, query url.Values) ([]byte, error) {
	c.mu.Lock()
	token, tokenAt := c.token, c.tokenTime
	c.mu.Unlock()
	var err error
	if token == "" || time.Since(tokenAt) >= tokenTTL {
		token, err = c.acquireToken(false)
		if err != nil {
			return nil, err
		}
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
		token, err = c.acquireTokenFresh(token, tokenAt)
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
