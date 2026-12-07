package ipsec

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// Role is one side of a tunnel: the hub accepts connections on a public
// address, the spoke initiates from anywhere, including behind NAT.
type Role string

const (
	RoleHub   Role = "hub"
	RoleSpoke Role = "spoke"
)

// RolePreset is a ready-made tunnel skeleton for one role. The operator only
// supplies the two addresses; traffic selectors, start action and DPD come
// from the role convention shared with iKuai/swanctl road-warrior sites.
type RolePreset struct {
	Role        Role     `json:"role"`
	LocalAddr   string   `json:"local_addr"`
	RemoteAddr  string   `json:"remote_addr"`
	LocalTS     []string `json:"local_ts"`
	RemoteTS    []string `json:"remote_ts"`
	StartAction string   `json:"start_action"`
	Unique      string   `json:"unique"`
	DPDDelay    string   `json:"dpd_delay"`
}

// roleFQDNRe matches a DNS name long enough to cover any real hostname and
// short enough to be sane; a value with spaces, semicolons or newlines is an
// injection attempt into the config file, not a hostname.
var roleFQDNRe = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)

// validateRoleAddr accepts "%any", an IP (v4 or v6) or a FQDN.
func validateRoleAddr(name, addr string) error {
	if strings.ContainsAny(addr, " \t\r\n;\"'{}") {
		return fmt.Errorf("invalid %s address %q", name, addr)
	}
	if addr == "%any" {
		return nil
	}
	if net.ParseIP(addr) != nil {
		return nil
	}
	if roleFQDNRe.MatchString(addr) {
		return nil
	}
	return fmt.Errorf("invalid %s address %q (want %%any, IP or FQDN)", name, addr)
}

// BuildRolePreset builds the default tunnel for r. The hub waits on its own
// public address (or any address when localAddr is empty) for one fixed
// remote; the spoke starts towards the hub and may sit behind NAT, in which
// case a concrete local address is meaningless and rejected.
func BuildRolePreset(r Role, localAddr, remoteAddr string, behindNAT bool) (RolePreset, error) {
	if r != RoleHub && r != RoleSpoke {
		return RolePreset{}, fmt.Errorf("invalid role %q (want hub or spoke)", string(r))
	}
	if strings.TrimSpace(remoteAddr) == "" {
		return RolePreset{}, fmt.Errorf("remote address is required")
	}
	if remoteAddr == "%any" {
		return RolePreset{}, fmt.Errorf("remote address must not be %%any for a hub/spoke tunnel")
	}
	if behindNAT && localAddr != "" && localAddr != "%any" {
		return RolePreset{}, fmt.Errorf("local address %q cannot be used when behind NAT (want empty or %%any)", localAddr)
	}
	local := localAddr
	if local == "" {
		local = "%any"
	}
	if err := validateRoleAddr("local", local); err != nil {
		return RolePreset{}, err
	}
	if err := validateRoleAddr("remote", remoteAddr); err != nil {
		return RolePreset{}, err
	}
	startAction := "trap"
	if r == RoleSpoke {
		startAction = "start"
	}
	return RolePreset{
		Role:        r,
		LocalAddr:   local,
		RemoteAddr:  remoteAddr,
		LocalTS:     []string{"0.0.0.0/0"},
		RemoteTS:    []string{"0.0.0.0/0"},
		StartAction: startAction,
		Unique:      "replace",
		DPDDelay:    "30s",
	}, nil
}

// RenderRolePreset renders p as a swanctl connections snippet. It validates
// the preset first: BuildRolePreset output always passes, while a hand-edited
// preset with a newline in an address is rejected rather than written.
func RenderRolePreset(p RolePreset) (string, error) {
	if p.Role != RoleHub && p.Role != RoleSpoke {
		return "", fmt.Errorf("invalid role %q (want hub or spoke)", string(p.Role))
	}
	localAddr := p.LocalAddr
	if localAddr == "" {
		localAddr = "%any"
	}
	if err := validateRoleAddr("local", localAddr); err != nil {
		return "", err
	}
	if p.RemoteAddr == "" || p.RemoteAddr == "%any" {
		return "", fmt.Errorf("remote address is required and must not be %%any")
	}
	if err := validateRoleAddr("remote", p.RemoteAddr); err != nil {
		return "", err
	}
	localTS := p.LocalTS
	if len(localTS) == 0 {
		localTS = []string{"0.0.0.0/0"}
	}
	remoteTS := p.RemoteTS
	if len(remoteTS) == 0 {
		remoteTS = []string{"0.0.0.0/0"}
	}
	for _, ts := range append(append([]string{}, localTS...), remoteTS...) {
		if err := validateTS(ts); err != nil {
			return "", err
		}
	}
	startAction := p.StartAction
	if startAction == "" {
		startAction = "trap"
		if p.Role == RoleSpoke {
			startAction = "start"
		}
	}
	if strings.ContainsAny(startAction, " \t\r\n;\"'{}") {
		return "", fmt.Errorf("invalid start_action %q", startAction)
	}
	unique := p.Unique
	if unique == "" {
		unique = "replace"
	}
	dpdDelay := p.DPDDelay
	if dpdDelay == "" {
		dpdDelay = "30s"
	}
	if strings.ContainsAny(unique, " \t\r\n;\"'{}") || strings.ContainsAny(dpdDelay, " \t\r\n;\"'{}") {
		return "", fmt.Errorf("invalid unique/dpd_delay")
	}

	role := string(p.Role)
	var b strings.Builder
	b.WriteString("connections {\n")
	fmt.Fprintf(&b, "  %s-tunnel {\n", role)
	b.WriteString("    version = 2\n")
	fmt.Fprintf(&b, "    local_addrs = %s\n", localAddr)
	fmt.Fprintf(&b, "    remote_addrs = %s\n", p.RemoteAddr)
	fmt.Fprintf(&b, "    unique = %s\n", unique)
	fmt.Fprintf(&b, "    dpd_delay = %s\n", dpdDelay)
	b.WriteString("    children {\n")
	fmt.Fprintf(&b, "      %s-child {\n", role)
	fmt.Fprintf(&b, "        local_ts = %s\n", strings.Join(localTS, ","))
	fmt.Fprintf(&b, "        remote_ts = %s\n", strings.Join(remoteTS, ","))
	fmt.Fprintf(&b, "        start_action = %s\n", startAction)
	b.WriteString("        dpd_action = trap\n")
	b.WriteString("      }\n")
	b.WriteString("    }\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String(), nil
}

// ExplainRole describes what each side must be configured as.
func ExplainRole(r Role) string {
	switch r {
	case RoleHub:
		return "中心节点：固定公网地址，接受所有分支连接"
	case RoleSpoke:
		return "分支节点：主动连接中心，可位于 NAT 后"
	default:
		return ""
	}
}
