package exitpool

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Family 是出口 IP 的地址族。
type Family string

const (
	FamilyIPv4 Family = "ipv4"
	FamilyIPv6 Family = "ipv6"
)

// Kind 是出口的传输类型。
type Kind string

const (
	KindSocks5    Kind = "socks5"
	KindHTTP      Kind = "http"
	KindWireGuard Kind = "wireguard"
	KindDirect    Kind = "direct"
)

// Health 是出口的健康状态。
type Health string

const (
	HealthUnknown Health = "unknown"
	HealthOK      Health = "ok"
	HealthFail    Health = "fail"
)

// Exit 是一个多出口池中的单个出口节点。
type Exit struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Family    Family    `json:"family"`
	Kind      Kind      `json:"kind"`
	Address   string    `json:"address"` // host 或 host:port
	Port      int       `json:"port,omitempty"`
	ExitIP    string    `json:"exit_ip"`
	Country   string    `json:"country,omitempty"`
	ISP       string    `json:"isp,omitempty"`
	Source    string    `json:"source"` // vgpool.live / vgpool.direct / hk87.ipv6 / static
	Score     *float64  `json:"score,omitempty"`
	LatencyMs *float64  `json:"latency_ms,omitempty"`
	Enabled   bool      `json:"enabled"`
	Health    Health    `json:"health"`
	LastCheck time.Time `json:"last_check,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// AddressHostPort 返回 host 和 port（若 Address 已含端口则拆分）。
func (e Exit) AddressHostPort() (string, int) {
	if strings.Contains(e.Address, ":") && !strings.Contains(e.Address, "::") {
		// ipv4:port
		host, portStr, err := net.SplitHostPort(e.Address)
		if err == nil {
			p, _ := strconv.Atoi(portStr)
			return host, p
		}
	}
	if e.Port > 0 {
		return e.Address, e.Port
	}
	return e.Address, 0
}

// Validate 校验出口字段。
func (e *Exit) Validate() error {
	if strings.TrimSpace(e.Name) == "" {
		return fmt.Errorf("exit name must not be empty")
	}
	if e.Family != FamilyIPv4 && e.Family != FamilyIPv6 {
		return fmt.Errorf("family must be ipv4 or ipv6, got %q", e.Family)
	}
	if e.Kind != KindSocks5 && e.Kind != KindHTTP && e.Kind != KindWireGuard && e.Kind != KindDirect {
		return fmt.Errorf("kind must be socks5/http/wireguard/direct, got %q", e.Kind)
	}
	if strings.TrimSpace(e.Address) == "" {
		return fmt.Errorf("address must not be empty")
	}
	if strings.TrimSpace(e.ExitIP) == "" {
		return fmt.Errorf("exit_ip must not be empty")
	}
	if ip := net.ParseIP(strings.TrimSpace(e.ExitIP)); ip == nil {
		return fmt.Errorf("exit_ip %q is not a valid IP", e.ExitIP)
	}
	if e.Health == "" {
		e.Health = HealthUnknown
	}
	return nil
}

// Config 是出口池的配置。
type Config struct {
	Enabled     bool   `json:"enabled"`
	SourceURL   string `json:"source_url"` // vgpool exit API base, e.g. http://10.100.1.18:18082
	RefreshSec  int    `json:"refresh_sec"`
	IPv6Enabled bool   `json:"ipv6_enabled"`
	Exits       []Exit `json:"exits,omitempty"` // 手动/静态出口
}

// Default 返回默认配置。
func Default() Config {
	return Config{
		Enabled:     true,
		SourceURL:   "http://10.100.1.18:18082",
		RefreshSec:  60,
		IPv6Enabled: true,
		Exits:       []Exit{},
	}
}

// Validate 校验配置。
func (c Config) Validate() error {
	if c.SourceURL != "" {
		u, err := url.Parse(c.SourceURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("source_url must be http/https, got %q", c.SourceURL)
		}
	}
	if c.RefreshSec < 0 || c.RefreshSec > 3600 {
		return fmt.Errorf("refresh_sec must be 0-3600, got %d", c.RefreshSec)
	}
	for i := range c.Exits {
		if err := c.Exits[i].Validate(); err != nil {
			return fmt.Errorf("exit[%d]: %w", i, err)
		}
	}
	return nil
}

// ParseAPIResponse 把 vgpool API 的 /api/exits 响应解析为 []Exit。
func ParseAPIResponse(body []byte) ([]Exit, error) {
	var resp struct {
		Exits []struct {
			Name      string   `json:"name"`
			ExitIP    string   `json:"exit_ip"`
			Family    string   `json:"family"`
			Type      string   `json:"type"`
			Proxy     string   `json:"proxy"`
			ProxyType string   `json:"proxy_type"`
			Country   string   `json:"country"`
			ISP       string   `json:"isp"`
			Score     *float64 `json:"score"`
			LatencyMs *float64 `json:"latency_ms"`
			Source    string   `json:"source"`
		} `json:"exits"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode api response: %w", err)
	}
	out := make([]Exit, 0, len(resp.Exits))
	for i, e := range resp.Exits {
		fam := Family(e.Family)
		if fam != FamilyIPv4 && fam != FamilyIPv6 {
			if strings.Contains(e.ExitIP, ":") {
				fam = FamilyIPv6
			} else {
				fam = FamilyIPv4
			}
		}
		kind := Kind(e.ProxyType)
		if kind == "" {
			kind = Kind(e.Type)
		}
		if kind == "" {
			kind = KindHTTP
		}
		host, port := "", 0
		if e.Proxy != "" {
			if strings.Contains(e.Proxy, ":") {
				h, p, err := net.SplitHostPort(e.Proxy)
				if err == nil {
					host, port = h, atoi(p)
				} else {
					host = e.Proxy
				}
			} else {
				host = e.Proxy
			}
		}
		addr := e.Proxy
		if addr == "" {
			addr = e.ExitIP
		}
		out = append(out, Exit{
			ID:        fmt.Sprintf("api-%d", i),
			Name:      e.Name,
			Family:    fam,
			Kind:      kind,
			Address:   addr,
			Port:      port,
			ExitIP:    e.ExitIP,
			Country:   e.Country,
			ISP:       e.ISP,
			Source:    e.Source,
			Score:     e.Score,
			LatencyMs: e.LatencyMs,
			Enabled:   true,
			Health:    HealthUnknown,
			UpdatedAt: time.Now(),
		})
		_ = host
	}
	return out, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
