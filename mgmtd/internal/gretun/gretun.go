// Package gretun manages GRE tunnels.
//
// iKuai 4.0 ships GRE as one of the three ways to connect sites (OSPF, GRE,
// IPsec). router-re had no GRE at all: the only hits in the tree were the
// protocol number in conntrack and a firewall rule that let GRE through, which
// is "traffic may pass" and not "a tunnel exists".
//
// The apply path is deliberately rebuild-from-scratch: reconciling an existing
// link field by field is more code and more ways to be subtly wrong, and a
// config change that drops a tunnel for a second is what an operator expects.
package gretun

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Tunnel is one GRE link.
type Tunnel struct {
	// Name is the interface name (gre1, gre-office...). Max 15 chars on Linux.
	Name string `json:"name"`
	// Local is the source address. Empty lets the kernel pick.
	Local string `json:"local,omitempty"`
	// Remote is the peer address.
	Remote string `json:"remote"`
	// Key is the optional GRE key that demultiplexes several tunnels between
	// the same two endpoints.
	Key int `json:"key,omitempty"`
	// TTL overrides the encapsulated packet TTL.
	TTL int `json:"ttl,omitempty"`
	// MTU sets the link MTU. Zero leaves the kernel default (1476 for GRE).
	MTU int `json:"mtu,omitempty"`
	// Address is the tunnel-internal address in CIDR form (10.10.0.1/30).
	Address string `json:"address,omitempty"`
	// Enabled=false keeps the definition but tears the link down.
	Enabled bool `json:"enabled"`
}

// Validate rejects values that would either fail at runtime or, worse, be
// interpreted as extra arguments by ip(8).
func (t Tunnel) Validate() error {
	if !validIfaceName(t.Name) {
		return fmt.Errorf("invalid name %q", t.Name)
	}
	if t.Remote == "" {
		return fmt.Errorf("remote required")
	}
	if net.ParseIP(t.Remote) == nil {
		return fmt.Errorf("remote %q is not an IP", t.Remote)
	}
	if t.Local != "" && net.ParseIP(t.Local) == nil {
		return fmt.Errorf("local %q is not an IP", t.Local)
	}
	if t.Key < 0 || t.Key > 4294967295 {
		return fmt.Errorf("key out of range")
	}
	if t.TTL < 0 || t.TTL > 255 {
		return fmt.Errorf("ttl must be 0..255")
	}
	if t.MTU < 0 || t.MTU > 65535 {
		return fmt.Errorf("mtu out of range")
	}
	if t.Address != "" {
		if _, _, err := net.ParseCIDR(t.Address); err != nil {
			return fmt.Errorf("address %q must be CIDR: %w", t.Address, err)
		}
	}
	return nil
}

// validIfaceName keeps the name from being read as a flag or a path.
func validIfaceName(s string) bool {
	if s == "" || len(s) > 15 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	if strings.HasPrefix(s, "-") {
		return false
	}
	return true
}

// Commands is the ordered list of ip(8) invocations for one tunnel. It is a
// separate function so tests can assert on exactly what would run.
func Commands(t Tunnel) [][]string {
	if !t.Enabled {
		return [][]string{{"link", "del", t.Name}}
	}
	add := []string{"link", "add", t.Name, "type", "gre"}
	if t.Local != "" {
		add = append(add, "local", t.Local)
	}
	add = append(add, "remote", t.Remote)
	if t.Key != 0 {
		add = append(add, "key", fmt.Sprint(t.Key))
	}
	if t.TTL != 0 {
		add = append(add, "ttl", fmt.Sprint(t.TTL))
	}
	if t.MTU != 0 {
		add = append(add, "mtu", fmt.Sprint(t.MTU))
	}

	out := [][]string{
		// Delete first: a stale link with different parameters cannot be
		// updated in place, and its presence would make `add` fail.
		{"link", "del", t.Name},
		add,
	}
	if t.Address != "" {
		out = append(out, []string{"addr", "add", t.Address, "dev", t.Name})
	}
	out = append(out, []string{"link", "set", t.Name, "up"})
	return out
}

// Apply reconciles one tunnel. "link del" failing because the link does not
// exist is the normal first-run case and is not an error.
func Apply(r execx.Runner, t Tunnel) error {
	if err := t.Validate(); err != nil {
		return err
	}
	for _, args := range Commands(t) {
		_, err := r.Run("ip", args...)
		if err != nil && isMissingLink(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("ip %s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

// isMissingLink reports the "Cannot find device" failure that a first-time
// `link del` always produces.
func isMissingLink(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "cannot find device") ||
		strings.Contains(msg, "no such device") ||
		strings.Contains(msg, "does not exist")
}

// ApplyAll applies every tunnel, returning the first error. Tunnels are applied
// in the given order; cross-tunnel ordering (routes over tunnels) belongs to a
// later layer.
func ApplyAll(r execx.Runner, tunnels []Tunnel) error {
	for _, t := range tunnels {
		if err := Apply(r, t); err != nil {
			return fmt.Errorf("%s: %w", t.Name, err)
		}
	}
	return nil
}

// Status returns the live state of a link as reported by ip(8).
type Status struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
	Up     bool   `json:"up"`
	Detail string `json:"detail,omitempty"`
}

// Query asks the kernel whether the link exists. A missing link is not an
// error: it is a valid state ("not applied yet").
func Query(r execx.Runner, name string) Status {
	if !validIfaceName(name) {
		return Status{Name: name, Detail: "invalid name"}
	}
	out, err := r.Run("ip", "-o", "link", "show", "dev", name)
	if err != nil {
		return Status{Name: name, Exists: false}
	}
	st := Status{Name: name, Exists: true, Detail: strings.TrimSpace(out)}
	// `ip -o link show` prints "... <POINTOPOINT,NOARP,UP,LOWER_UP> ..." only
	// when the interface is up; a down gre link omits UP from the flag list.
	if i := strings.Index(out, "<"); i >= 0 {
		if j := strings.Index(out[i:], ">"); j > 0 {
			flags := out[i+1 : i+j]
			for _, f := range strings.Split(flags, ",") {
				if f == "UP" {
					st.Up = true
				}
			}
		}
	}
	return st
}
