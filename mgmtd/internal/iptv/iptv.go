// Package iptv turns IPTV multicast groups into plain HTTP streams.
//
// The problem it solves: an IPTV provider delivers channels as RTP over UDP to
// a multicast group, which a normal player (phone, TV box, VLC on a desktop)
// cannot open. This package subscribes to the group, strips the RTP framing and
// re-serves the MPEG-TS payload over HTTP so any player can consume it.
//
// One relay is shared by every HTTP client watching the same channel, so five
// viewers cost one multicast subscription, not five.
package iptv

import (
	"fmt"
	"net"
	"strings"
)

// Channel is one multicast source exposed as an HTTP stream.
type Channel struct {
	// Name is the URL path segment: /api/v1/iptv/stream/<name>.
	Name string `json:"name"`
	// Group is the multicast address and port, e.g. 239.1.1.1:5000.
	Group string `json:"group"`
	// Iface optionally pins the multicast subscription to one interface.
	// Empty means "whatever the routing table picks", which is wrong on a
	// router with several WANs, so it is worth setting explicitly.
	Iface string `json:"iface,omitempty"`
	// Enabled lets a channel be kept in the config but not relayed.
	Enabled bool `json:"enabled"`
}

// Config is the whole IPTV configuration.
type Config struct {
	// Listen is the HTTP bind address for streams. Empty disables serving.
	Listen string `json:"listen"`
	// IdleTimeoutSec stops a relay this long after its last viewer leaves.
	// Keeping it running forever would leak a multicast subscription per
	// channel that was ever watched once.
	IdleTimeoutSec int       `json:"idle_timeout_sec"`
	// StreamToken 非空时，流端点要求 ?token= 与之一致（常量时间比较）；
	// 未设置则播放器直连（TV 播放器无法携带登录令牌的既有取舍）。GET 不回显明文。
	StreamToken string `json:"stream_token,omitempty"`
	Channels    []Channel `json:"channels"`
}

// DefaultIdleTimeoutSec is used when the config leaves it at zero.
const DefaultIdleTimeoutSec = 60

// Validate rejects configurations that would fail at runtime in confusing ways.
func (c Config) Validate() error {
	if c.Listen != "" {
		if _, _, err := net.SplitHostPort(c.Listen); err != nil {
			return fmt.Errorf("listen must be host:port: %w", err)
		}
	}
	if c.IdleTimeoutSec < 0 {
		return fmt.Errorf("idle_timeout_sec must not be negative")
	}
	seen := make(map[string]bool, len(c.Channels))
	for i, ch := range c.Channels {
		if err := ch.Validate(); err != nil {
			return fmt.Errorf("channels[%d]: %w", i, err)
		}
		if seen[ch.Name] {
			return fmt.Errorf("channels[%d]: duplicate name %q", i, ch.Name)
		}
		seen[ch.Name] = true
	}
	return nil
}

// Validate checks one channel.
func (ch Channel) Validate() error {
	if !validName(ch.Name) {
		return fmt.Errorf("invalid name %q (want letters, digits, dash, underscore)", ch.Name)
	}
	host, port, err := net.SplitHostPort(ch.Group)
	if err != nil {
		return fmt.Errorf("group %q must be ip:port: %w", ch.Group, err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("group %q is not an IP address", ch.Group)
	}
	if !ip.IsMulticast() {
		return fmt.Errorf("group %q is not a multicast address", ch.Group)
	}
	if port == "" {
		return fmt.Errorf("group %q has no port", ch.Group)
	}
	if ch.Iface != "" && !validIfaceName(ch.Iface) {
		return fmt.Errorf("invalid iface %q", ch.Iface)
	}
	return nil
}

// validName keeps the name usable as a URL path segment: no slashes, no dots
// that would look like a file extension, nothing that needs escaping.
func validName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// validIfaceName rejects anything that is not a plausible interface name, so a
// config value cannot smuggle flags or paths into net.ListenMulticastUDP.
func validIfaceName(s string) bool {
	if len(s) > 15 || strings.ContainsAny(s, "/ \t\r\n") {
		return false
	}
	return true
}

// stripRTP removes the RTP header and returns the payload.
//
// Some providers emit bare MPEG-TS over UDP without RTP framing. The version
// field is the discriminator: a valid RTP packet starts with 0b10 in the top
// two bits, and an MPEG-TS packet always starts with 0x47. Guessing wrong
// drops 12 bytes from the middle of every packet and the stream never plays,
// so the check is explicit rather than assumed.
func stripRTP(pkt []byte) []byte {
	if len(pkt) == 0 {
		return nil
	}
	if pkt[0] == 0x47 {
		return pkt // already bare MPEG-TS
	}
	if pkt[0]>>6 != 2 || len(pkt) < 12 {
		return nil // neither RTP nor TS
	}
	hdr := 12
	cc := int(pkt[0] & 0x0f)
	hdr += 4 * cc
	if pkt[0]&0x10 != 0 { // extension header present
		if len(pkt) < hdr+4 {
			return nil
		}
		extLen := int(pkt[hdr+2])<<8 | int(pkt[hdr+3])
		hdr += 4 + 4*extLen
	}
	if hdr >= len(pkt) {
		return nil
	}
	return pkt[hdr:]
}
