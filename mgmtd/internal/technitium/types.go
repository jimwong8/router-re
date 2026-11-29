// Package technitium 是 Technitium DNS Server 的 HTTP API 客户端。
//
// 设计要点：
//   - Technitium 是独立的外部 .NET DNS 服务器（默认 Web API 端口各异，本环境是 16888）。
//     router-re 不管理它的进程，只通过 HTTP API 做只读查询 + 有限的管理动作。
//   - token 每次会话获取、内存缓存、过期自动重取；密码只用于登录，绝不出现在响应里。
//   - 与 internal/dnsproxy（dnsmasq 本地转发）并存：两者是上下游关系，互不冲突。
package technitium

// Config 是连接一台 Technitium 实例所需的配置。密码只在服务端使用，永不回显。
type Config struct {
	// Enabled 控制该模块是否可用（关掉则 API 返回 disabled，不发起请求）。
	Enabled bool `json:"enabled"`
	// SystemDNSEnabled 控制是否让 router-re 系统主 DNS 全权交给本机 Technitium。
	// 默认 false；只能由专门的 /system-dns 端点修改，普通连接配置保存不能绕过。
	SystemDNSEnabled bool `json:"system_dns_enabled"`
	// BaseURL 形如 http://127.0.0.1:5380，不带尾斜杠。
	BaseURL string `json:"base_url"`
	// Username/Password 用于 /api/user/login 换 token。
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	// TimeoutSec 单次 HTTP 请求超时，0 用默认 8s。
	TimeoutSec int `json:"timeout_sec"`
}

// Default 返回一份保守的默认配置（未启用、不指向任何实例）。
func Default() Config {
	return Config{Enabled: false, TimeoutSec: 8}
}

// Redacted 返回脱敏副本（密码替换为是否存在标记），供 API 下发前端。
func (c Config) Redacted() Config {
	c.Password = ""
	return c
}

// Zone 是 /api/zones/list 返回的一个区（权威区或纯递归实例下为空）。
type Zone struct {
	Name            string `json:"name"`
	Type            string `json:"type"`
	Disabled        bool   `json:"disabled"`
	Internal        bool   `json:"internal"`
	SoaSerial       int64  `json:"soaSerial"`
	RecordCount     int    `json:"recordCount"`
	DNSSECSigned    bool   `json:"dnssecSigned"`
	LastModified    string `json:"lastModified"`
	LastModifiedUTC string `json:"lastModifiedUtc"`
}

// ServerStatus 是 /api/settings/get + /api/dashboard/stats 合成的实例概要。
type ServerStatus struct {
	Reachable     bool   `json:"reachable"`
	ServerDomain  string `json:"server_domain"`
	Version       string `json:"version"`
	Uptime        string `json:"uptime,omitempty"`
	ZoneCount     int    `json:"zone_count"`
	QueryCount    int64  `json:"query_count,omitempty"`
	Error         string `json:"error,omitempty"`
	FetchedAtUnix int64  `json:"fetched_at_unix,omitempty"`
}

// apiResponse 是 Technitium 通用响应外壳：{"status":"ok|error|invalid-token","response":{...},"errorMessage":"..."}
type apiResponse struct {
	Status       string         `json:"status"`
	ErrorMessage string         `json:"errorMessage"`
	Response     jsonRawMessage `json:"response"`
}

// jsonRawMessage 是 json.RawMessage 的别名，避免在本文件 import encoding/json 仅为一个类型。
type jsonRawMessage = []byte
