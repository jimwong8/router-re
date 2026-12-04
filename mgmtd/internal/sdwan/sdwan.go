// Package sdwan turns a site list into the tunnels that connect them.
//
// This is the part iKuai 4.0 actually sells. Its OSPF/GRE/IPsec features are
// individually ordinary; what makes "multi-site networking" usable is that the
// operator describes sites, not tunnels. GRE and IPsec are primitives with no
// opinion about who talks to whom.
//
// A Mesh is the whole topology. Every router in the mesh holds the same Mesh
// and applies only the part that touches itself (Plan(localName)), which is why
// the same document can be shipped to every site.
package sdwan

import (
	"fmt"
	"hash/fnv"
	"net"
	"sort"

	"github.com/jimwong/router-re/mgmtd/internal/gretun"
	"github.com/jimwong/router-re/mgmtd/internal/ipsec"
)

// Transport values.
const (
	TransportGRE   = "gre"
	TransportIPsec = "ipsec"
)

// Site is one location.
type Site struct {
	Name string `json:"name"`
	// PublicIP is the address the other sites reach this one at.
	PublicIP string `json:"public_ip"`
	// Subnets behind this site, in CIDR form. These become traffic selectors
	// (IPsec) or static routes over the tunnel (GRE).
	Subnets []string `json:"subnets"`
	// TunnelIP is this site's address inside the GRE underlay, e.g. 10.255.0.1.
	// Only used by the GRE transport.
	TunnelIP string `json:"tunnel_ip,omitempty"`
}

// Mesh is the full topology, shared by every site.
type Mesh struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	// PSK is shared by every IPsec conn in the mesh. Empty for GRE.
	PSK string `json:"psk,omitempty"`
	// MTU is applied to GRE tunnels; zero leaves the kernel default.
	MTU   int    `json:"mtu,omitempty"`
	Sites []Site `json:"sites"`
}

// Plan is what one router should apply.
type Plan struct {
	Local   string           `json:"local"`
	GRE     []gretun.Tunnel  `json:"gre,omitempty"`
	IPsec   []ipsec.Conn     `json:"ipsec,omitempty"`
	Routes  []Route          `json:"routes,omitempty"`
	// Skipped records peers that could not be planned and why, so a partially
	// usable mesh reports its gaps instead of silently connecting less.
	Skipped []string `json:"skipped,omitempty"`
}

// Route is a static route over a tunnel.
type Route struct {
	Destination string `json:"destination"`
	Device      string `json:"device"`
}

// Validate checks the mesh as a whole.
func (m Mesh) Validate() error {
	if m.Name == "" {
		return fmt.Errorf("mesh name required")
	}
	if m.Transport != TransportGRE && m.Transport != TransportIPsec {
		return fmt.Errorf("transport must be %q or %q", TransportGRE, TransportIPsec)
	}
	if len(m.Sites) < 2 {
		return fmt.Errorf("a mesh needs at least two sites")
	}
	seen := map[string]bool{}
	pub := map[string]string{}
	tun := map[string]string{}
	for i, s := range m.Sites {
		if s.Name == "" {
			return fmt.Errorf("sites[%d]: name required", i)
		}
		if seen[s.Name] {
			return fmt.Errorf("duplicate site %q", s.Name)
		}
		seen[s.Name] = true
		if net.ParseIP(s.PublicIP) == nil {
			return fmt.Errorf("site %s: public_ip %q is not an IP", s.Name, s.PublicIP)
		}
		if prev, ok := pub[s.PublicIP]; ok {
			return fmt.Errorf("sites %s and %s share public_ip %s", prev, s.Name, s.PublicIP)
		}
		pub[s.PublicIP] = s.Name
		if len(s.Subnets) == 0 {
			return fmt.Errorf("site %s: subnets required", s.Name)
		}
		for _, sn := range s.Subnets {
			if _, _, err := net.ParseCIDR(sn); err != nil {
				return fmt.Errorf("site %s: subnet %q is not CIDR", s.Name, sn)
			}
		}
		if m.Transport == TransportGRE && net.ParseIP(s.TunnelIP) == nil {
			return fmt.Errorf("site %s: tunnel_ip required for GRE", s.Name)
		}
		// Two sites sharing a tunnel address is what a copy-pasted row looks
		// like. Every tunnel gets the *local* site's tunnel_ip as a /32, so the
		// duplicate is invisible in the generated config and shows up later as
		// an address conflict on the wire. Catch it here, by name.
		if m.Transport == TransportGRE {
			if prev, ok := tun[s.TunnelIP]; ok {
				return fmt.Errorf("sites %s and %s share tunnel_ip %s", prev, s.Name, s.TunnelIP)
			}
			tun[s.TunnelIP] = s.Name
		}
	}
	if m.Transport == TransportIPsec {
		if len(m.PSK) < 8 {
			return fmt.Errorf("psk must be at least 8 characters for IPsec")
		}
	}
	return nil
}

// Plan builds the tunnels this router should have, given which site it is.
//
// Every pair is emitted from the local site's point of view: local fields are
// this site's addresses, remote fields are the peer's. The same mesh document
// therefore produces a different (correct) plan on each router.
func (m Mesh) Plan(localName string) (Plan, error) {
	if err := m.Validate(); err != nil {
		return Plan{}, err
	}
	var local *Site
	for i := range m.Sites {
		if m.Sites[i].Name == localName {
			local = &m.Sites[i]
			break
		}
	}
	if local == nil {
		return Plan{}, fmt.Errorf("site %q is not in mesh %q", localName, m.Name)
	}

	plan := Plan{Local: local.Name}
	peers := make([]Site, 0, len(m.Sites)-1)
	for _, s := range m.Sites {
		if s.Name != local.Name {
			peers = append(peers, s)
		}
	}
	// Stable order: the same mesh must always produce the same plan, otherwise
	// a diff between two applies shows phantom changes.
	sort.Slice(peers, func(i, j int) bool { return peers[i].Name < peers[j].Name })

	for _, peer := range peers {
		switch m.Transport {
		case TransportGRE:
			t := gretun.Tunnel{
				Name:    greName(local.Name, peer.Name),
				Local:   local.PublicIP,
				Remote:  peer.PublicIP,
				MTU:     m.MTU,
				Address: local.TunnelIP + "/32",
				Enabled: true,
			}
			plan.GRE = append(plan.GRE, t)
			// A GRE tunnel carries no routing information, so every peer
			// subnet needs an explicit route over the link or the far side is
			// reachable only by address.
			for _, sn := range peer.Subnets {
				plan.Routes = append(plan.Routes, Route{Destination: sn, Device: t.Name})
			}
		case TransportIPsec:
			plan.IPsec = append(plan.IPsec, ipsec.Conn{
				Name:     ipsecName(local.Name, peer.Name),
				Local:    local.PublicIP,
				Remote:   peer.PublicIP,
				LocalTS:  append([]string{}, local.Subnets...),
				RemoteTS: append([]string{}, peer.Subnets...),
				PSK:      m.PSK,
				Enabled:  true,
			})
		}
	}
	return plan, nil
}

// greName builds a unique interface name within Linux's 15 character limit.
//
// Truncating the site names is not enough to make it unique: "branch-a" and
// "branch-b" both truncate to "branch", and the second tunnel then silently
// replaces the first. The hash suffix is what actually guarantees uniqueness,
// and it is computed from the full pair so the name is stable across sites.
func greName(a, b string) string {
	return fmt.Sprintf("gre-%s%s-%04x", head(a, 2), head(b, 3), pairHash(a, b))
}

func ipsecName(a, b string) string {
	return fmt.Sprintf("%s-%s-%04x", head(a, 5), head(b, 5), pairHash(a, b))
}

// head keeps the readable prefix without exceeding the length budget.
func head(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// pairHash is order-sensitive: A->B and B->A get different names because they
// are different tunnels, one on each router.
func pairHash(a, b string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(a))
	_, _ = h.Write([]byte{'|'})
	_, _ = h.Write([]byte(b))
	return h.Sum32() & 0xffff
}
