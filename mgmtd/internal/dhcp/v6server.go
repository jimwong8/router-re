package dhcp

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// V6Server 描述一个 DHCPv6 服务端配置（dnsmasq 渲染）。
type V6Server struct {
	Enabled       bool     `json:"enabled"`
	Iface         string   `json:"iface"`
	RangeStart    string   `json:"range_start"`
	RangeEnd      string   `json:"range_end"`
	PrefixLen     int      `json:"prefix_len"`
	LeaseTimeSec  int      `json:"lease_time_sec"`
	DNS           []string `json:"dns"`
	Domain        string   `json:"domain"`
	RAEnabled     bool     `json:"ra_enabled"`
	RALifetimeSec int      `json:"ra_lifetime_sec"`
	RapidCommit   bool     `json:"rapid_commit"`
}

var v6DomainRe = regexp.MustCompile(`^[A-Za-z0-9.-]{0,253}$`)

func formatLease(sec int) string {
	if sec <= 0 {
		return "3600s"
	}
	if sec%86400 == 0 {
		return fmt.Sprintf("%dd", sec/86400)
	}
	if sec%3600 == 0 {
		return fmt.Sprintf("%dh", sec/3600)
	}
	if sec%60 == 0 {
		return fmt.Sprintf("%dm", sec/60)
	}
	return fmt.Sprintf("%ds", sec)
}

func ValidateV6Server(s V6Server) error {
	for _, r := range s.Iface {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' || r == '@' || r == ':'
		if !ok {
			return fmt.Errorf("iface 只能包含字母数字和 _-.:@（发现 %q）", r)
		}
	}
	if len(s.Iface) > 15 {
		return fmt.Errorf("iface 名不能超过 15 字节")
	}
	if !s.Enabled {
		return nil
	}
	start, err := netip.ParseAddr(s.RangeStart)
	if err != nil || !start.Is6() || start.Is4In6() {
		return fmt.Errorf("range_start 必须是 IPv6 地址: %s", s.RangeStart)
	}
	end, err := netip.ParseAddr(s.RangeEnd)
	if err != nil || !end.Is6() || end.Is4In6() {
		return fmt.Errorf("range_end 必须是 IPv6 地址: %s", s.RangeEnd)
	}
	sb := start.As16()
	eb := end.As16()
	for i := 0; i < 8; i++ {
		if sb[i] != eb[i] {
			return fmt.Errorf("range_start/range_end 必须在同一 /64 子网")
		}
	}
	if start.Compare(end) > 0 {
		return fmt.Errorf("range_start %s > range_end %s", s.RangeStart, s.RangeEnd)
	}
	if s.PrefixLen < 0 || s.PrefixLen > 128 {
		return fmt.Errorf("prefix_len %d 超出 0-128", s.PrefixLen)
	}
	if s.LeaseTimeSec < 60 || s.LeaseTimeSec > 2592000 {
		return fmt.Errorf("lease_time_sec 必须在 60..2592000")
	}
	if len(s.DNS) > 4 {
		return fmt.Errorf("dns 最多 4 项")
	}
	for i, d := range s.DNS {
		if _, err := netip.ParseAddr(d); err != nil {
			return fmt.Errorf("dns[%d] 不是合法 IP: %s", i, d)
		}
	}
	if !v6DomainRe.MatchString(s.Domain) {
		return fmt.Errorf("domain 格式无效")
	}
	if s.RALifetimeSec < 0 || s.RALifetimeSec > 86400 {
		return fmt.Errorf("ra_lifetime_sec 必须在 0..86400")
	}
	return nil
}

func RenderDhcpRangeV6(s V6Server) string {
	if !s.Enabled {
		return "# ipv6 dhcp disabled\n"
	}
	clean := func(v string) string {
		v = strings.ReplaceAll(v, "\r", " ")
		v = strings.ReplaceAll(v, "\n", " ")
		return bytefmtLine(v)
	}
	prefixLen := s.PrefixLen
	if prefixLen == 0 {
		prefixLen = 64
	}
	var b strings.Builder
	fmt.Fprintf(&b, "dhcp-range=%s,%s,%s,%d\n", clean(s.RangeStart), clean(s.RangeEnd), formatLease(s.LeaseTimeSec), prefixLen)
	if s.RAEnabled {
		b.WriteString("enable-ra\n")
		if s.RALifetimeSec > 0 {
			fmt.Fprintf(&b, "ra-param=%s,%d,%d\n", clean(s.Iface), s.RALifetimeSec, s.RALifetimeSec/3)
		}
	}
	if len(s.DNS) > 0 {
		var parts []string
		for _, d := range s.DNS {
			parts = append(parts, clean(d))
		}
		b.WriteString("dhcp-option=option6:dns-server," + strings.Join(parts, ",") + "\n")
	}
	if s.Domain != "" {
		b.WriteString("dhcp-option=option6:domain-search," + clean(s.Domain) + "\n")
	}
	if s.RapidCommit {
		b.WriteString("dhcp-rapid-commit\n")
	}
	return b.String()
}

func bytefmtLine(s string) string { return strings.TrimSpace(s) }

func (s V6Server) Warnings() []string {
	var w []string
	if s.Enabled && !s.RAEnabled {
		w = append(w, "DHCPv6 已启用但未开 RA，SLAAC 客户端可能拿不到地址")
	}
	if s.LeaseTimeSec > 0 && s.LeaseTimeSec < 600 {
		w = append(w, "租期过短")
	}
	return w
}
