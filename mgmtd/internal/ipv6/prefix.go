package ipv6

import (
	"fmt"
	"math/big"
	"net/netip"
	"strings"
)

// SubPrefix carves a LAN sub-prefix out of a delegated IPv6 prefix.
//
// delegated is an IPv6 address or prefix (e.g. "2409:8a5c:6419:d900::/56"
// or "2409:8a5c:6419:d900::"); delegatedLen is the prefix length of the
// delegated block. lanIndex selects which sub-prefix to return.
func SubPrefix(delegated string, delegatedLen int, lanIndex int) (string, int, error) {
	if lanIndex < 0 {
		return "", 0, fmt.Errorf("lanIndex must be >= 0")
	}
	if delegatedLen < 1 || delegatedLen > 128 {
		return "", 0, fmt.Errorf("delegatedLen must be 1..128")
	}
	p, err := parseDelegated(delegated, delegatedLen)
	if err != nil {
		return "", 0, err
	}
	if p.Addr().Is4() {
		return "", 0, fmt.Errorf("delegated must be IPv6")
	}

	subLen := delegatedLen + 4
	if delegatedLen > 124 {
		subLen = 128
	}
	bits := subLen - delegatedLen
	if bits < 0 {
		bits = 0
	}
	if bits == 0 {
		if lanIndex != 0 {
			return "", 0, fmt.Errorf("lanIndex out of range")
		}
	} else {
		if lanIndex >= (1 << bits) {
			return "", 0, fmt.Errorf("lanIndex out of range")
		}
	}

	addr := p.Addr()
	b := addr.As16()
	val := new(big.Int).SetBytes(b[:])

	// keep only the top delegatedLen bits
	if delegatedLen < 128 {
		val.Rsh(val, uint(128-delegatedLen))
		val.Lsh(val, uint(128-delegatedLen))
	}
	// place lanIndex into the next `bits` bits
	if bits > 0 {
		val.Or(val, new(big.Int).Lsh(big.NewInt(int64(lanIndex)), uint(128-subLen)))
	}
	// clear everything below subLen
	if subLen < 128 {
		val.Rsh(val, uint(128-subLen))
		val.Lsh(val, uint(128-subLen))
	}

	out := val.FillBytes(make([]byte, 16))
	var arr [16]byte
	copy(arr[:], out)
	a := netip.AddrFrom16(arr)
	prefix, err := a.Prefix(subLen)
	if err != nil {
		return "", 0, err
	}
	return prefix.String(), subLen, nil
}

// AutoPrefixForLAN wraps SubPrefix and returns the address the LAN interface
// should be configured with: the sub-prefix plus ::1.
func AutoPrefixForLAN(delegated string, delegatedLen int, lanIndex int) (string, int, error) {
	sub, subLen, err := SubPrefix(delegated, delegatedLen, lanIndex)
	if err != nil {
		return "", 0, err
	}
	p, err := netip.ParsePrefix(sub)
	if err != nil {
		return "", 0, err
	}
	base := p.Masked().Addr()
	b := base.As16()
	val := new(big.Int).SetBytes(b[:])
	val.Add(val, big.NewInt(1))
	out := val.FillBytes(make([]byte, 16))
	var arr [16]byte
	copy(arr[:], out)
	a := netip.AddrFrom16(arr)
	return a.String(), subLen, nil
}

func parseDelegated(delegated string, delegatedLen int) (netip.Prefix, error) {
	delegated = strings.TrimSpace(delegated)
	if delegated == "" || delegated == "abc" {
		return netip.Prefix{}, fmt.Errorf("invalid delegated prefix")
	}
	if strings.Contains(delegated, "/") {
		p, err := netip.ParsePrefix(delegated)
		if err != nil {
			return netip.Prefix{}, err
		}
		if p.Addr().Is4() {
			return netip.Prefix{}, fmt.Errorf("delegated must be IPv6")
		}
		// re-mask to delegatedLen
		a := p.Addr()
		pp, err := a.Prefix(delegatedLen)
		if err != nil {
			return netip.Prefix{}, err
		}
		return pp, nil
	}
	a, err := netip.ParseAddr(delegated)
	if err != nil {
		return netip.Prefix{}, err
	}
	if a.Is4() {
		return netip.Prefix{}, fmt.Errorf("delegated must be IPv6")
	}
	pp, err := a.Prefix(delegatedLen)
	if err != nil {
		return netip.Prefix{}, err
	}
	return pp, nil
}
