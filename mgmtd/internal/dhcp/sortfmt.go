package dhcp

import (
	"net"
	"sort"
	"strings"
)

func isIPv4(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && p.To4() != nil
}

func isIPv6(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && p.To4() == nil
}

func ipRank(ip string) (int, []byte) {
	p := net.ParseIP(ip)
	if p == nil {
		return 2, nil
	}
	if v4 := p.To4(); v4 != nil {
		return 0, v4
	}
	return 1, p.To16()
}

func IPLess(a, b string) bool {
	ra, ba := ipRank(a)
	rb, bb := ipRank(b)
	if ra != rb {
		if ra == 2 {
			return false
		}
		if rb == 2 {
			return true
		}
		return ra < rb
	}
	if ra == 2 {
		return a < b
	}
	for i := 0; i < len(ba) && i < len(bb); i++ {
		if ba[i] != bb[i] {
			return ba[i] < bb[i]
		}
	}
	if len(ba) != len(bb) {
		return len(ba) < len(bb)
	}
	return false
}

func SortLeases(ls []Lease) []Lease {
	out := append([]Lease(nil), ls...)
	sort.SliceStable(out, func(i, j int) bool {
		if IPLess(out[i].IP, out[j].IP) {
			return true
		}
		if IPLess(out[j].IP, out[i].IP) {
			return false
		}
		return out[i].MAC < out[j].MAC
	})
	return out
}

func SortStaticLeases[T any](items []T, ipOf func(T) string) []T {
	out := append([]T(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		return IPLess(ipOf(out[i]), ipOf(out[j]))
	})
	return out
}

func cleanCtl(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func FormatIP(ip, mac string) string {
	ip = cleanCtl(ip)
	mac = cleanCtl(mac)
	if ip == "" && mac == "" {
		return "-"
	}
	if mac == "" {
		return ip
	}
	if ip == "" {
		return mac
	}
	return ip + " (" + mac + ")"
}

func LeaseRows(ls []Lease, now int64) [][]string {
	rows := make([][]string, 0, len(ls))
	for _, l := range ls {
		status := "active"
		if l.IsStatic {
			status = "static"
		} else if l.State == "expired" {
			status = "expired"
		}
		remain := ""
		if l.State == "infinite" {
			remain = "无限期"
		} else if l.RemainingSec > 0 {
			r := int64(l.RemainingSec)
			if r >= 3600 {
				remain = formatDur(r/3600, "小时") + formatDur((r%3600)/60, "分")
			} else if r >= 60 {
				remain = formatDur(r/60, "分") + formatDur(r%60, "秒")
			} else {
				remain = formatDur(r, "秒")
			}
		} else {
			if status != "static" {
				remain = "已过期"
			} else {
				remain = "-"
			}
		}
		_ = now
		rows = append(rows, []string{l.IP, l.MAC, l.Hostname, status, remain})
	}
	return rows
}

func formatDur(n int64, unit string) string {
	if n <= 0 {
		return ""
	}
	return itoa(n) + unit
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}