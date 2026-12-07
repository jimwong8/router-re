package ipv6

import (
	"fmt"
	"regexp"
	"strings"
)

// MACACL selects which DHCPv6 clients may receive an address/prefix.
// Mode is one of "disable", "whitelist", "blacklist".
type MACACL struct {
	Mode string   `json:"mode"`
	MACs []string `json:"macs"`
}

const (
	macACLDisable    = "disable"
	macACLWhitelist  = "whitelist"
	macACLBlacklist  = "blacklist"
	macACLMaxEntries = 512
)

var (
	normalizeMACColonPattern = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)
	normalizeMACDashPattern  = regexp.MustCompile(`^([0-9a-fA-F]{2}-){5}[0-9a-fA-F]{2}$`)
	normalizeMACDotPattern   = regexp.MustCompile(`^([0-9a-fA-F]{4})\.([0-9a-fA-F]{4})\.([0-9a-fA-F]{4})$`)
)

// NormalizeMAC accepts aa:bb:cc:dd:ee:ff / AA-BB-CC-DD-EE-FF /
// aabb.ccdd.eeff and returns lower-case colon-separated form.
func NormalizeMAC(s string) (string, error) {
	mac := strings.TrimSpace(s)
	if normalizeMACColonPattern.MatchString(mac) {
		return strings.ToLower(mac), nil
	}
	if normalizeMACDashPattern.MatchString(mac) {
		return strings.ToLower(strings.ReplaceAll(mac, "-", ":")), nil
	}
	if m := normalizeMACDotPattern.FindStringSubmatch(mac); m != nil {
		groups := strings.Join(m[1:], "")
		out := make([]string, 6)
		for i := 0; i < 6; i++ {
			out[i] = groups[i*2 : i*2+2]
		}
		return strings.ToLower(strings.Join(out, ":")), nil
	}
	return "", fmt.Errorf("invalid MAC address %q", s)
}

// uniqueMACs normalizes, validates and de-duplicates the list while keeping
// first-seen order. Duplicates are not an error and count only once.
func uniqueMACs(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		mac, err := NormalizeMAC(raw)
		if err != nil {
			return nil, err
		}
		// ValidateMACACL requires colon-separated input; reject shorthand here
		// so validation and rendering agree on the accepted wire format.
		if !normalizeMACColonPattern.MatchString(strings.TrimSpace(raw)) {
			return nil, fmt.Errorf("invalid MAC address %q: use colon-separated form", raw)
		}
		if seen[mac] {
			continue
		}
		seen[mac] = true
		out = append(out, mac)
	}
	return out, nil
}

// ValidateMACACL checks the mode and the (de-duplicated) MAC list.
func ValidateMACACL(a MACACL) error {
	switch a.Mode {
	case macACLDisable:
		return nil
	case macACLWhitelist, macACLBlacklist:
	default:
		return fmt.Errorf("invalid MACACL mode %q: want disable/whitelist/blacklist", a.Mode)
	}
	if len(a.MACs) == 0 {
		return fmt.Errorf("MACs must not be empty when mode=%s", a.Mode)
	}
	unique, err := uniqueMACs(a.MACs)
	if err != nil {
		return err
	}
	if len(unique) > macACLMaxEntries {
		return fmt.Errorf("too many unique MACs: %d (max %d)", len(unique), macACLMaxEntries)
	}
	return nil
}

// RenderDHCP6ACL returns the commands that build the ip6tables DHCP6_ACL
// chain and the ipset backing it. Each slice element is one command with its
// arguments; no shell operators are used, so the caller can pass each element
// directly to exec.Command(argv[0], argv[1:]...).
//
// The caller must tolerate "chain already exists" / "set already exists"
// errors from the -N/-create steps and "no such chain" from the cleanup path.
func RenderDHCP6ACL(a MACACL, iface string) ([]string, error) {
	if !ValidIface(iface) {
		return nil, fmt.Errorf("invalid iface %q", iface)
	}
	if err := ValidateMACACL(a); err != nil {
		return nil, err
	}

	if a.Mode == macACLDisable {
		return []string{
			"ip6tables -F DHCP6_ACL",
			"ip6tables -X DHCP6_ACL",
		}, nil
	}

	unique, err := uniqueMACs(a.MACs)
	if err != nil {
		return nil, err
	}
	cmds := []string{
		"ip6tables -N DHCP6_ACL",
		"ip6tables -F DHCP6_ACL",
		"ipset create dhcp6_acl hash:mac -exist",
		"ipset flush dhcp6_acl",
	}
	for _, mac := range unique {
		cmds = append(cmds, "ipset add dhcp6_acl "+mac+" -exist")
	}
	if a.Mode == macACLWhitelist {
		cmds = append(cmds,
			"ip6tables -A DHCP6_ACL -m set --match-set dhcp6_acl src -j ACCEPT",
			"ip6tables -A DHCP6_ACL -j DROP",
		)
	} else {
		cmds = append(cmds,
			"ip6tables -A DHCP6_ACL -m set --match-set dhcp6_acl src -j DROP",
			"ip6tables -A DHCP6_ACL -j ACCEPT",
		)
	}
	// Check first, then insert: two separate argv arrays, never a shell `||`.
	cmds = append(cmds,
		"ip6tables -C INPUT -p udp --dport 547 -j DHCP6_ACL",
		"ip6tables -I INPUT 1 -p udp --dport 547 -j DHCP6_ACL",
	)
	return cmds, nil
}
