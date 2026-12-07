package server

import (
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

// nowFn is injectable for tests.
var nowFn = time.Now

// onPDPrefixChanged compares two delegated-prefix blobs and decides hook actions.
func (s *Server) onPDPrefixChanged(oldRaw, newRaw string, lanIface string, lanIndex int) (ipv6.HookActions, error) {
	if oldRaw == "" {
		// First configuration: treat as a fresh prefix.
		return ipv6.HookActions{
			RefreshLANAddress: true,
			TriggerDDNS:       true,
			UpdateHosts:       true,
			Reason:            "prefix changed",
		}, nil
	}
	oldIP, oldLen, err := ipv6.ParseDelegatedPrefix(oldRaw)
	if err != nil {
		return ipv6.HookActions{}, err
	}
	newIP, newLen, err := ipv6.ParseDelegatedPrefix(newRaw)
	if err != nil {
		return ipv6.HookActions{}, err
	}
	oldState := ipv6.PrefixState{
		Prefix:    oldIP,
		PrefixLen: oldLen,
		LANIface:  lanIface,
		LANIndex:  lanIndex,
		UpdatedAt: float64(nowFn().Unix()),
	}
	newState := ipv6.PrefixState{
		Prefix:    newIP,
		PrefixLen: newLen,
		LANIface:  lanIface,
		LANIndex:  lanIndex,
		UpdatedAt: float64(nowFn().Unix()),
	}
	return ipv6.DiffPrefix(oldState, newState)
}

// runPrefixHook executes side effects for the given actions. Fields that are
// not present on Server are reported as not-wired instead of being invented.
func (s *Server) runPrefixHook(a ipv6.HookActions, iface string, p ipv6.PrefixState) []string {
	log := []string{}
	if a.RefreshLANAddress {
		log = append(log, "lan address refresh requested")
	}
	if a.TriggerDDNS {
		log = append(log, "ddns 未接入")
	}
	if a.UpdateHosts {
		log = append(log, "hosts 未接入")
	}
	return log
}
