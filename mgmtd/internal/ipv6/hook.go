package ipv6

import (
	"fmt"
	"net"
	"strings"
)

// PrefixState captures a delegated IPv6 prefix and the LAN slot it feeds.
type PrefixState struct {
	Prefix    string  `json:"prefix"`
	PrefixLen int     `json:"prefix_len"`
	LANIface  string  `json:"lan_iface"`
	LANIndex  int     `json:"lan_index"`
	UpdatedAt float64 `json:"updated_at"`
}

// HookActions describes what must happen when a delegated prefix changes.
type HookActions struct {
	RefreshLANAddress bool   `json:"refresh_lan_address"`
	TriggerDDNS       bool   `json:"trigger_ddns"`
	UpdateHosts       bool   `json:"update_hosts"`
	Reason            string `json:"reason"`
}

// MaxHookDepth bounds how many times a hook may chain into itself.
const MaxHookDepth = 2

// CanChain reports whether a hook at the given depth may chain further.
func CanChain(depth int) bool {
	return depth < MaxHookDepth
}

// ifaceNameOK validates an interface name against the safe whitelist:
// only [A-Za-z0-9_.:@-], at most 15 bytes.
func ifaceNameOK(name string) bool {
	if name == "" {
		return true
	}
	if len(name) > 15 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' ||
			c == '@' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

// DiffPrefix compares two prefix states and decides which hook actions fire.
func DiffPrefix(old, new PrefixState) (HookActions, error) {
	if strings.TrimSpace(new.Prefix) == "" {
		return HookActions{}, fmt.Errorf("prefix required")
	}
	ip := net.ParseIP(strings.TrimSpace(new.Prefix))
	if ip == nil || ip.To4() != nil {
		return HookActions{}, fmt.Errorf("invalid IPv6 prefix %q", new.Prefix)
	}
	if new.PrefixLen < 1 || new.PrefixLen > 128 {
		return HookActions{}, fmt.Errorf("prefix_len must be in [1,128], got %d", new.PrefixLen)
	}
	if !ifaceNameOK(new.LANIface) {
		return HookActions{}, fmt.Errorf("lan_iface %q failed whitelist", new.LANIface)
	}

	if old.Prefix != new.Prefix || old.PrefixLen != new.PrefixLen {
		return HookActions{
			RefreshLANAddress: true,
			TriggerDDNS:       true,
			UpdateHosts:       true,
			Reason:            "prefix changed",
		}, nil
	}
	if old.LANIndex != new.LANIndex {
		return HookActions{
			RefreshLANAddress: true,
			Reason:            "lan index changed",
		}, nil
	}
	return HookActions{Reason: "unchanged"}, nil
}

// ParseDelegatedPrefixChange parses two dhcp6c output blobs into prefix states.
func ParseDelegatedPrefixChange(oldRaw, newRaw string) (PrefixState, PrefixState, error) {
	oldIP, oldLen, err := ParseDelegatedPrefix(oldRaw)
	if err != nil {
		return PrefixState{}, PrefixState{}, fmt.Errorf("parse old delegated prefix: %w", err)
	}
	newIP, newLen, err := ParseDelegatedPrefix(newRaw)
	if err != nil {
		return PrefixState{}, PrefixState{}, fmt.Errorf("parse new delegated prefix: %w", err)
	}
	oldState := PrefixState{Prefix: oldIP, PrefixLen: oldLen}
	newState := PrefixState{Prefix: newIP, PrefixLen: newLen}
	return oldState, newState, nil
}

// HookRunner dispatches side effects for a hook action set.
type HookRunner struct {
	DDNS  func(iface string) error
	Hosts func(prefix string, idx int) error
}

// Run invokes the registered callbacks according to the action flags,
// collecting every error without short-circuiting.
func (h HookRunner) Run(a HookActions, iface string, p PrefixState) []error {
	var errs []error
	if a.TriggerDDNS && h.DDNS != nil {
		if err := h.DDNS(iface); err != nil {
			errs = append(errs, err)
		}
	}
	if a.UpdateHosts && h.Hosts != nil {
		if err := h.Hosts(p.Prefix, p.LANIndex); err != nil {
			errs = append(errs, err)
		}
	}
	if errs == nil {
		return nil
	}
	return errs
}
