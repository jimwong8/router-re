package ipv6

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

// NDPRelayConfig describes an NDP proxy / relay setup (iKuai WAN relay mode).
type NDPRelayConfig struct {
	LANIface  string   `json:"lan_iface"`
	WANIface  string   `json:"wan_iface"`
	Prefixes  []string `json:"prefixes"`
	Enabled   bool     `json:"enabled"`
	ProxyNDP  bool     `json:"proxy_ndp"`
}

// ValidateNDPRelay validates an NDPRelayConfig.
func ValidateNDPRelay(c NDPRelayConfig) error {
	if !validIface(c.LANIface) {
		return fmt.Errorf("lan_iface must match [A-Za-z0-9_.:@-] and be <=15 bytes, got %q", c.LANIface)
	}
	if !validIface(c.WANIface) {
		return fmt.Errorf("wan_iface must match [A-Za-z0-9_.:@-] and be <=15 bytes, got %q", c.WANIface)
	}
	if c.LANIface == "lo" || c.WANIface == "lo" {
		return fmt.Errorf("iface must not be lo")
	}
	if c.LANIface == c.WANIface {
		return fmt.Errorf("lan_iface and wan_iface must differ")
	}
	if len(c.Prefixes) > 8 {
		return fmt.Errorf("prefixes must have at most 8 entries, got %d", len(c.Prefixes))
	}
	for _, p := range c.Prefixes {
		pp, err := netip.ParsePrefix(strings.TrimSpace(p))
		if err != nil {
			return fmt.Errorf("invalid prefix %q: %w", p, err)
		}
		if !pp.Addr().Is6() {
			return fmt.Errorf("prefix must be IPv6, got %q", p)
		}
	}
	return nil
}

// NDPSysctlPlan is the ordered list of commands to apply an NDP relay.
type NDPSysctlPlan struct {
	Commands []string `json:"commands"`
}

// RenderNDPRelayPlan renders the sysctl/ip command plan.
func RenderNDPRelayPlan(c NDPRelayConfig) NDPSysctlPlan {
	plan := NDPSysctlPlan{Commands: []string{}}
	if !c.Enabled {
		return plan
	}
	if c.ProxyNDP {
		plan.Commands = append(plan.Commands, "sysctl -w net.ipv6.conf."+c.LANIface+".proxy_ndp=1")
	}
	plan.Commands = append(plan.Commands, "sysctl -w net.ipv6.conf.all.forwarding=1")
	for _, p := range c.Prefixes {
		plan.Commands = append(plan.Commands, "# proxy for "+p+" （需为每台终端执行 ip -6 neigh add proxy <终端地址> dev "+c.WANIface+"）")
	}
	plan.Commands = append(plan.Commands, "sysctl -w net.ipv6.conf."+c.WANIface+".accept_ra=2")
	return plan
}

// ParseNDPProxyTable parses `ip -6 neigh show proxy` output.
func ParseNDPProxyTable(text string) ([]string, error) {
	var out []string
	re := regexp.MustCompile(`^(\S+)\s+dev\s+\S+\s+proxy`)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := re.FindStringSubmatch(line)
		if m == nil {
			// try generic: first token
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			m = []string{"", fields[0]}
		}
		addr := net.ParseIP(m[1])
		if addr == nil || addr.To4() != nil {
			continue
		}
		out = append(out, addr.String())
	}
	return out, nil
}
