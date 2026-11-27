package exitpool

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

// Cache 是出口池的内存缓存：定时从远端拉取，失败时用旧数据。
type Cache struct {
	mu        chan struct{}
	cfg       Config
	exits     []Exit
	poolInfo  map[string]interface{}
	lastFetch time.Time
	lastErr   string
	fetcher   *Fetcher
}

func NewCache(cfg Config) *Cache {
	return &Cache{
		mu:       make(chan struct{}, 1),
		cfg:      cfg,
		exits:    []Exit{},
		poolInfo: map[string]interface{}{},
		fetcher:  NewFetcher(cfg.SourceURL),
	}
}

// Refresh 立即拉取一次；失败保留旧数据并记录错误。
func (c *Cache) Refresh() error {
	select {
	case c.mu <- struct{}{}:
		defer func() { <-c.mu }()
	default:
		return fmt.Errorf("refresh already in progress")
	}
	if !c.cfg.Enabled {
		return nil
	}
	exits, err := c.fetcher.Fetch()
	if err != nil {
		c.lastErr = err.Error()
		return err
	}
	if !c.cfg.IPv6Enabled {
		filtered := exits[:0]
		for _, e := range exits {
			if e.Family != FamilyIPv6 {
				filtered = append(filtered, e)
			}
		}
		exits = filtered
	}
	// 合并静态出口
	for _, e := range c.cfg.Exits {
		if err := e.Validate(); err == nil {
			exits = append(exits, e)
		}
	}
	sort.Slice(exits, func(i, j int) bool {
		if exits[i].Family != exits[j].Family {
			return exits[i].Family < exits[j].Family
		}
		return exits[i].Name < exits[j].Name
	})
	c.exits = exits
	c.lastFetch = time.Now()
	c.lastErr = ""
	// pool 汇总（失败不影响 exits）
	if p, perr := c.fetcher.FetchPool(); perr == nil {
		c.poolInfo = p
	}
	return nil
}

// Snapshot 返回当前缓存的只读快照。
func (c *Cache) Snapshot() (exits []Exit, pool map[string]interface{}, lastFetch time.Time, lastErr string) {
	select {
	case c.mu <- struct{}{}:
		defer func() { <-c.mu }()
	default:
		// 正在刷新时返回旧数据（slice 不可变语义：Refresh 整体替换）
	}
	out := make([]Exit, len(c.exits))
	copy(out, c.exits)
	pi := make(map[string]interface{}, len(c.poolInfo))
	for k, v := range c.poolInfo {
		pi[k] = v
	}
	return out, pi, c.lastFetch, c.lastErr
}

// MaybeRefresh 若超过 refresh_sec 则刷新。
func (c *Cache) MaybeRefresh() {
	sec := c.cfg.RefreshSec
	if sec <= 0 {
		sec = 60
	}
	_, _, last, _ := c.Snapshot()
	if time.Since(last) >= time.Duration(sec)*time.Second {
		_ = c.Refresh()
	}
}

// FamilyCount 统计各地址族出口数量。
func FamilyCount(exits []Exit) (ipv4, ipv6 int) {
	for _, e := range exits {
		if e.Family == FamilyIPv6 {
			ipv6++
		} else {
			ipv4++
		}
	}
	return
}

// RenderPolicyCommands 为选中的出口生成 ip rule / route 命令（仅渲染，不下发）。
// 场景：让指定来源网段 (srcCIDR) 走某个出口的代理隧道。这里只生成注释+占位，
// 真正的代理转发由 3proxy/sing-box 承担，router-re 不碰 L7 数据面。
func RenderPolicyCommands(exits []Exit, srcCIDR string, table int) []string {
	if table <= 0 {
		table = 100
	}
	out := []string{
		fmt.Sprintf("# exitpool policy routing (table %d, src %s)", table, srcCIDR),
	}
	for _, e := range exits {
		if !e.Enabled {
			continue
		}
		addr := e.Address
		if e.Port > 0 && !strings.Contains(addr, ":") {
			addr = fmt.Sprintf("%s:%d", addr, e.Port)
		}
		// exit_ip 是公网出口；这里给出标记规则，不直接写 default route
		out = append(out, fmt.Sprintf(
			"# %s [%s] exit_ip=%s via %s proxy=%s",
			e.Name, e.Family, e.ExitIP, addr, e.Kind))
	}
	out = append(out, fmt.Sprintf("# to apply: ip rule add from %s lookup %d", srcCIDR, table))
	return out
}

// FormatExitsText 给 UI 预览用的一行一出口文本。
func FormatExitsText(exits []Exit) string {
	var b strings.Builder
	for _, e := range exits {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", e.Name, e.ExitIP, e.Family, e.Kind)
	}
	return b.String()
}

// ParseConfig / MarshalConfig 供 store 使用。
func ParseConfig(raw string) Config {
	cfg := Default()
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	_ = json.Unmarshal([]byte(raw), &cfg)
	return cfg
}

func MarshalConfig(cfg Config) string {
	b, _ := json.Marshal(cfg)
	return string(b)
}

// ValidCIDR 校验 CIDR（ip rule 的 from 网段）。
func ValidCIDR(s string) bool {
	if strings.TrimSpace(s) == "" {
		return true
	}
	_, _, err := net.ParseCIDR(strings.TrimSpace(s))
	return err == nil
}
