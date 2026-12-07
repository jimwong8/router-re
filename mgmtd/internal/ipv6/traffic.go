package ipv6

import (
	"fmt"
	"strconv"
	"strings"
)

// IFTraffic is a cumulative counter snapshot for one interface.
// RX/TX are bytes and packets as read from /proc/net/dev (or an equivalent
// ip6tables -v -x counter dump); callers decide which interfaces matter.
type IFTraffic struct {
	Iface     string `json:"iface"`
	RXBytes   uint64 `json:"rx_bytes"`
	TXBytes   uint64 `json:"tx_bytes"`
	RXPackets uint64 `json:"rx_packets"`
	TXPackets uint64 `json:"tx_packets"`
}

// Rate is a per-interface delta over a known elapsed interval, in bytes/sec.
type Rate struct {
	Iface string  `json:"iface"`
	RXBps float64 `json:"rx_bps"`
	TXBps float64 `json:"tx_bps"`
}

// ParseProcNetDevV6 parses the /proc/net/dev format:
//
//	iface: rx_bytes rx_packets rx_errs rx_drop ... tx_bytes tx_packets ...
//
// After the colon there are 16 numbers: field 1 = rx_bytes, field 2 =
// rx_packets, field 9 = tx_bytes, field 10 = tx_packets. Header lines (those
// containing '|' or starting with "Inter-" / "face") are skipped. Malformed
// lines are skipped rather than failing the whole parse; an error is returned
// only when no valid interface line was found at all.
func ParseProcNetDevV6(text string) (map[string]IFTraffic, error) {
	out := make(map[string]IFTraffic)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "|") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		// Header lines have no colon; real interface names may contain '-'
		// or start with "face", so never skip lines by name prefix.
		if colon < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 16 {
			continue
		}
		vals := make([]uint64, 16)
		bad := false
		for i := 0; i < 16; i++ {
			n, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				bad = true
				break
			}
			vals[i] = n
		}
		if bad {
			continue
		}
		out[iface] = IFTraffic{
			Iface:     iface,
			RXBytes:   vals[0],
			RXPackets: vals[1],
			TXBytes:   vals[8],
			TXPackets: vals[9],
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid interface lines in /proc/net/dev data")
	}
	return out, nil
}

// ParseIp6tablesCounters parses `ip6tables -L FORWARD -v -n -x` output and
// extracts per-interface counters. Each rule line looks like:
//
//	1234  98765 ACCEPT  all  eth0  *  0.0.0.0/0  ...
//
// Columns 1 and 2 are PKTS and BYTES; the in/out interface columns follow the
// target, protocol and opt columns. A rule contributes to the inbound iface
// when present, otherwise to the outbound iface; '*' means no interface.
// With no matching rule an empty (non-nil) map and nil error are returned.
func ParseIp6tablesCounters(text string) (map[string]IFTraffic, error) {
	out := make(map[string]IFTraffic)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Chain ") {
			continue
		}
		fields := strings.Fields(line)
		// pkts bytes target prot opt in out source destination
		if len(fields) < 7 {
			continue
		}
		if fields[0] == "pkts" || fields[2] == "target" {
			continue
		}
		pkts, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		bytes, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		in, outIface := fields[4], fields[5]
		iface := in
		if iface == "*" || iface == "" {
			iface = outIface
		}
		if iface == "*" || iface == "" {
			continue
		}
		cur := out[iface]
		cur.Iface = iface
		cur.RXPackets += pkts
		cur.RXBytes += bytes
		out[iface] = cur
	}
	return out, nil
}

// DiffTraffic computes per-interface byte rates from two counter snapshots.
// Counter decreases (wrap-around or interface restart) are clamped to zero,
// never reported as negative rates. Non-positive elapsed returns an empty map.
func DiffTraffic(prev, cur map[string]IFTraffic, elapsedSec float64) map[string]Rate {
	out := make(map[string]Rate)
	// !(> 0) rejects NaN as well as zero and negatives; a NaN elapsed would
	// otherwise propagate NaN rates into every interface.
	if !(elapsedSec > 0) {
		return out
	}
	for iface, now := range cur {
		before, ok := prev[iface]
		if !ok {
			continue
		}
		r := Rate{Iface: iface}
		if now.RXBytes >= before.RXBytes {
			r.RXBps = float64(now.RXBytes-before.RXBytes) / elapsedSec
		}
		if now.TXBytes >= before.TXBytes {
			r.TXBps = float64(now.TXBytes-before.TXBytes) / elapsedSec
		}
		out[iface] = r
	}
	return out
}
