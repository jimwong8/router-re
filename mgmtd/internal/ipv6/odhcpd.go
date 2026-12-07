package ipv6

import (
	"fmt"
	"net"
	"strings"
)

// RAAdvanced mirrors iKuai's odhcpd-style RA/DHCPv6 advanced settings.
type RAAdvanced struct {
	Iface             string   `json:"iface"`
	Enabled           bool     `json:"enabled"`
	RAFlags           int      `json:"ra_flags"` // 0=SLAAC only,1=managed,2=managed+other
	DNS               []string `json:"dns"`
	RAMTU             int      `json:"ra_mtu"`
	LeaseTime         int      `json:"leasetime"`
	ValidLifetime     int      `json:"valid_lifetime"`
	PreferredLifetime int      `json:"preferred_lifetime"`
	Prefix            string   `json:"prefix"`
	PrefixLen         int      `json:"prefix_len"`
	DHCPv6Enabled     bool     `json:"dhcpv6"`
	DHCPv6Start       string   `json:"dhcpv6_start"`
	DHCPv6End         string   `json:"dhcpv6_end"`
}

// ParentWAN describes a parent (upstream) interface whose RA MTU may be
// inherited by a downstream RA (iKuai __parent_dhcpv6_mtu_get).
type ParentWAN struct {
	Iface string
	RAMTU int
}

// InheritRAMTU returns the smallest positive RAMTU among parents; 0 if none
// (meaning "do not force").
func InheritRAMTU(parents []ParentWAN) int {
	min := 0
	for _, p := range parents {
		if p.RAMTU > 0 {
			if min == 0 || p.RAMTU < min {
				min = p.RAMTU
			}
		}
	}
	return min
}

// validIface enforces the router-re interface name whitelist:
// [A-Za-z0-9_.:@-], <= 15 bytes.
func validIface(s string) bool {
	if s == "" || len(s) > 15 {
		return false
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '.' ||
			r == ':' || r == '@' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// same64 reports whether two IPv6 addresses share their first 64 bits.
func same64(a, b net.IP) bool {
	aa := a.To16()
	bb := b.To16()
	if aa == nil || bb == nil {
		return false
	}
	for i := 0; i < 8; i++ {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

// ValidateRAAdvanced checks all RAAdvanced fields.
func ValidateRAAdvanced(c RAAdvanced) error {
	if !validIface(c.Iface) {
		return fmt.Errorf("iface must match [A-Za-z0-9_.:@-] and be <=15 bytes, got %q", c.Iface)
	}
	if c.RAFlags < 0 || c.RAFlags > 2 {
		return fmt.Errorf("ra_flags must be 0,1,2, got %d", c.RAFlags)
	}
	if len(c.DNS) > 3 {
		return fmt.Errorf("dns must have at most 3 entries, got %d", len(c.DNS))
	}
	for _, d := range c.DNS {
		ip := net.ParseIP(strings.TrimSpace(d))
		if ip == nil || ip.To4() != nil {
			return fmt.Errorf("dns entry must be IPv6, got %q", d)
		}
	}
	if c.RAMTU != 0 && (c.RAMTU < 1280 || c.RAMTU > 65535) {
		return fmt.Errorf("ra_mtu must be 0 or in [1280,65535], got %d", c.RAMTU)
	}
	if c.LeaseTime < 120 {
		return fmt.Errorf("leasetime must be >= 120, got %d", c.LeaseTime)
	}
	if c.PreferredLifetime <= 0 || c.ValidLifetime <= 0 {
		return fmt.Errorf("preferred_lifetime and valid_lifetime must be > 0")
	}
	if c.ValidLifetime < c.PreferredLifetime {
		return fmt.Errorf("valid_lifetime (%d) must be >= preferred_lifetime (%d)", c.ValidLifetime, c.PreferredLifetime)
	}
	if c.Prefix != "" {
		p := net.ParseIP(strings.TrimSpace(c.Prefix))
		if p == nil || p.To4() != nil {
			return fmt.Errorf("prefix must be an IPv6 network, got %q", c.Prefix)
		}
	}
	if c.DHCPv6Enabled {
		sip := net.ParseIP(strings.TrimSpace(c.DHCPv6Start))
		eip := net.ParseIP(strings.TrimSpace(c.DHCPv6End))
		if sip == nil || sip.To4() != nil || eip == nil || eip.To4() != nil {
			return fmt.Errorf("dhcpv6 start/end must be IPv6")
		}
		if !same64(sip, eip) {
			return fmt.Errorf("dhcpv6 start and end must be in the same /64")
		}
	}
	return nil
}

// RenderOdhcpd renders a UCI-style odhcpd fragment for the advanced RA config.
func RenderOdhcpd(c RAAdvanced, inheritedMTU int) string {
	if !validIface(c.Iface) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "config dhcp 'lan'\n")
	fmt.Fprintf(&b, "\toption interface '%s'\n", oneLine(c.Iface))
	ra := "server"
	if !c.Enabled {
		ra = "disabled"
	}
	fmt.Fprintf(&b, "\toption ra '%s'\n", ra)

	flagStr := "none"
	switch c.RAFlags {
	case 1:
		flagStr = "managed-config"
	case 2:
		flagStr = "managed-config other-config"
	}
	fmt.Fprintf(&b, "\toption ra_flags '%s'\n", flagStr)

	fmt.Fprintf(&b, "\toption dns '%s'\n", oneLine(strings.Join(c.DNS, " ")))

	mtu := c.RAMTU
	if mtu <= 0 && inheritedMTU > 0 {
		mtu = inheritedMTU
	}
	if mtu > 0 {
		fmt.Fprintf(&b, "\toption ra_mtu '%d'\n", mtu)
	}

	dv6 := "disabled"
	if c.DHCPv6Enabled {
		dv6 = "server"
	}
	fmt.Fprintf(&b, "\toption dhcpv6 '%s'\n", dv6)
	if c.DHCPv6Enabled && c.DHCPv6Start != "" {
		fmt.Fprintf(&b, "\toption start '%s'\n", oneLine(c.DHCPv6Start))
	}
	if c.LeaseTime > 0 {
		fmt.Fprintf(&b, "\toption leasetime '%d'\n", c.LeaseTime)
	}
	if c.Prefix != "" {
		fmt.Fprintf(&b, "\tlist ip '/%s/%d'\n", oneLine(c.Prefix), c.PrefixLen)
	}
	return b.String()
}
