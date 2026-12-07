package ipv6

import (
	"fmt"
	"net"
	"strings"
)

// WANMode is the IPv6 WAN operating mode.
type WANMode string

const (
	WANModeStatic WANMode = "static"
	WANModeDHCP   WANMode = "dhcp"
	WANModeRelay  WANMode = "relay"
)

// WANConfig describes an IPv6 WAN configuration.
type WANConfig struct {
	Iface           string  `json:"iface"`
	Mode            WANMode `json:"mode"`
	Enabled         bool    `json:"enabled"`
	Metric          int     `json:"metric"`
	StaticAddr      string  `json:"static_addr"`
	StaticPrefixLen int     `json:"static_prefix_len"`
	StaticGateway   string  `json:"static_gateway"`
	RequestPD       bool    `json:"request_pd"`
	PDLength        int     `json:"pd_length"`
	RelayUpstream   string  `json:"relay_upstream"`
	MTU             int     `json:"mtu"`
}

// validIfaceName checks the iface whitelist: [A-Za-z0-9_.:@-], <=15 bytes, not "lo".
func validIfaceName(name string) bool {
	if name == "" || name == "lo" {
		return false
	}
	if len(name) > 15 {
		return false
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' ||
			r == '@' || r == ':' 
		if !ok {
			return false
		}
	}
	return true
}

// ValidateWAN validates a WANConfig.
func ValidateWAN(c WANConfig) error {
	if !validIfaceName(c.Iface) {
		return fmt.Errorf("iface must match [A-Za-z0-9_.:@-], be <=15 bytes and not 'lo', got %q", c.Iface)
	}
	switch c.Mode {
	case WANModeStatic, WANModeDHCP, WANModeRelay:
	default:
		return fmt.Errorf("mode must be one of static/dhcp/relay, got %q", c.Mode)
	}

	switch c.Mode {
	case WANModeStatic:
		addr := strings.TrimSpace(c.StaticAddr)
		gw := strings.TrimSpace(c.StaticGateway)
		ip := net.ParseIP(addr)
		if ip == nil || ip.To4() != nil {
			return fmt.Errorf("static_addr must be an IPv6 address, got %q", c.StaticAddr)
		}
		gip := net.ParseIP(gw)
		if gip == nil || gip.To4() != nil {
			return fmt.Errorf("static_gateway must be an IPv6 address, got %q", c.StaticGateway)
		}
		if c.StaticPrefixLen < 1 || c.StaticPrefixLen > 128 {
			return fmt.Errorf("static_prefix_len must be in [1,128], got %d", c.StaticPrefixLen)
		}
		if c.Metric < 1 || c.Metric > 9999 {
			return fmt.Errorf("metric must be in [1,9999], got %d", c.Metric)
		}
	case WANModeDHCP:
		if c.RequestPD {
			if c.PDLength < 32 || c.PDLength > 64 {
				return fmt.Errorf("pd_length must be in [32,64] when request_pd, got %d", c.PDLength)
			}
		} else {
			if c.PDLength != 0 {
				return fmt.Errorf("pd_length must be 0 when request_pd is false, got %d", c.PDLength)
			}
		}
	case WANModeRelay:
		up := strings.TrimSpace(c.RelayUpstream)
		if up == "" {
			return fmt.Errorf("relay_upstream required")
		}
		if up == c.Iface {
			return fmt.Errorf("relay_upstream (%s) must differ from iface", up)
		}
		if up == "lo" {
			return fmt.Errorf("relay_upstream must not be loopback (lo)")
		}
		if !validIfaceName(up) {
			return fmt.Errorf("relay_upstream must match [A-Za-z0-9_.:@-], be <=15 bytes and not 'lo', got %q", up)
		}
	}

	if c.MTU != 0 && (c.MTU < 1280 || c.MTU > 65535) {
		return fmt.Errorf("mtu must be 0 or in [1280,65535], got %d", c.MTU)
	}
	return nil
}

// RenderWAN produces a plain-text executable plan (not applied).
func RenderWAN(c WANConfig) string {
	pfx := ""
	if !c.Enabled {
		pfx = "# "
	}
	iface := oneLine(c.Iface)
	var b strings.Builder
	switch c.Mode {
	case WANModeStatic:
		addr := oneLine(strings.TrimSpace(c.StaticAddr))
		gw := oneLine(strings.TrimSpace(c.StaticGateway))
		fmt.Fprintf(&b, "%sip -6 addr replace %s/%d dev %s\n", pfx, addr, c.StaticPrefixLen, iface)
		fmt.Fprintf(&b, "%sip -6 route replace default via %s dev %s metric %d\n", pfx, gw, iface, c.Metric)
	case WANModeDHCP:
		fmt.Fprintf(&b, "%ssysctl net.ipv6.conf.%s.accept_ra=2\n", pfx, iface)
		if c.RequestPD {
			fmt.Fprintf(&b, "%s# pd_length=%d\n", pfx, c.PDLength)
			fmt.Fprintf(&b, "%sdhcp6c -p /run/dhcp6c-%s.pid -c /etc/dhcp6c-%s.conf %s\n", pfx, iface, iface, iface)
		}
	case WANModeRelay:
		up := oneLine(strings.TrimSpace(c.RelayUpstream))
		fmt.Fprintf(&b, "%sip -6 route add fe80::/64 dev %s\n", pfx, up)
		fmt.Fprintf(&b, "%sndppd -d -c /etc/ndppd-%s.conf\n", pfx, iface)
		fmt.Fprintf(&b, "%s# ndppd must be installed\n", pfx)
	}
	return b.String()
}