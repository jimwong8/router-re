package htb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ClassStat 是一条 HTB class 的速率与累计计数。
type ClassStat struct {
	ClassID     string  `json:"class_id"`
	RateMbit    float64 `json:"rate_mbit"`
	SentBytes   uint64  `json:"sent_bytes"`
	SentPackets uint64  `json:"sent_packets"`
	BytesPerSec float64 `json:"bytes_per_sec"`
}

// parseClassIDToken 认 "1:10" 这种 major:minor，拒绝带尾随字符的 token。
func parseClassIDToken(token string) (string, bool) {
	parts := strings.Split(token, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	for _, p := range parts {
		for _, c := range p {
			if c < '0' || c > '9' {
				return "", false
			}
		}
	}
	return token, true
}

// parseRateMbit 把 tc 的速率后缀换算成 Mbit：Kbit/1000、Mbit、Gbit*1000。
func parseRateMbit(token string) (float64, bool) {
	s := strings.ToLower(token)
	var factor float64
	switch {
	case strings.HasSuffix(s, "kbit"):
		factor, s = 1.0/1000, strings.TrimSuffix(s, "kbit")
	case strings.HasSuffix(s, "mbit"):
		factor, s = 1, strings.TrimSuffix(s, "mbit")
	case strings.HasSuffix(s, "gbit"):
		factor, s = 1000, strings.TrimSuffix(s, "gbit")
	default:
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v * factor, true
}

// parseSentFields 从含 Sent 的 token 序列里取累计字节与包数。
// 不假设 Sent 是行首：class 与 Sent 可能同一行，Sent 也可能出现在 class 之前。
func parseSentFields(fields []string, st *ClassStat) bool {
	idx := -1
	for i, f := range fields {
		if f == "Sent" {
			idx = i
			break
		}
	}
	if idx < 0 || st == nil {
		return false
	}
	found := false
	for i := idx + 1; i < len(fields); i++ {
		val := strings.TrimRight(fields[i-1], ",")
		label := strings.TrimRight(fields[i], ",") // tc 变体里会出现 "bytes,"
		switch label {
		case "bytes", "byte":
			if v, err := strconv.ParseUint(val, 10, 64); err == nil {
				st.SentBytes = v
				found = true
			}
		case "pkt", "pkts", "packet", "packets":
			if v, err := strconv.ParseUint(val, 10, 64); err == nil {
				st.SentPackets = v
				found = true
			}
		}
	}
	return found
}

// ParseTCClassStats 解析 `tc -s class show dev <if> parent 1:` 输出。
// 文本为空返回 error；无 class 块返回空切片+nil（不是 error）。
func ParseTCClassStats(text string) ([]ClassStat, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("empty tc class stats")
	}
	// 有些调用方传进来的是字面 "\n"（转义没解开），先归一成真换行。
	text = strings.ReplaceAll(text, `\n`, "\n")
	stats := []ClassStat{}
	var current *ClassStat
	var pending *ClassStat // 出现在第一条 class 之前的 Sent 行
	for _, raw := range strings.Split(text, "\n") {
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			continue
		}
		if len(fields) >= 3 && fields[0] == "class" && fields[1] == "htb" {
			id, ok := parseClassIDToken(fields[2])
			if !ok {
				continue
			}
			st := ClassStat{ClassID: id}
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] != "rate" {
					continue
				}
				if mbit, ok := parseRateMbit(fields[i+1]); ok {
					st.RateMbit = mbit
				}
				break
			}
			if pending != nil {
				if st.SentBytes == 0 {
					st.SentBytes = pending.SentBytes
				}
				if st.SentPackets == 0 {
					st.SentPackets = pending.SentPackets
				}
				pending = nil
			}
			stats = append(stats, st)
			current = &stats[len(stats)-1]
			// class 与 Sent 同在一行时，本行也要取计数。
			parseSentFields(fields, current)
			continue
		}
		target := current
		if target == nil {
			if pending == nil {
				pending = &ClassStat{}
			}
			target = pending
		}
		parseSentFields(fields, target)
	}
	return stats, nil
}

// DiffClassStats 按 ClassID 配对算 BytesPerSec；计数器回绕记 0；
// cur 里的新规则保留但速率为 0；elapsed<=0 返回空切片。不修改入参。
func DiffClassStats(prev, cur []ClassStat, elapsedSec float64) []ClassStat {
	if elapsedSec <= 0 {
		return []ClassStat{}
	}
	byID := make(map[string]ClassStat, len(prev))
	for _, p := range prev {
		byID[p.ClassID] = p
	}
	out := make([]ClassStat, 0, len(cur))
	for _, c := range cur {
		out = append(out, c)
		p, ok := byID[c.ClassID]
		if !ok || c.SentBytes < p.SentBytes {
			// 新规则/回绕没有可算的差值，必须清零而不是带出入参旧值。
			out[len(out)-1].BytesPerSec = 0
			continue
		}
		out[len(out)-1].BytesPerSec = float64(c.SentBytes-p.SentBytes) / elapsedSec
	}
	return out
}

// FormatRate 把 bps 格式化为 Mbit/s、Kbit/s 或 B/s。
func FormatRate(bps float64) string {
	switch {
	case bps >= 1_000_000:
		return fmt.Sprintf("%.2f Mbit/s", bps/1_000_000)
	case bps >= 1_000:
		return fmt.Sprintf("%.2f Kbit/s", bps/1_000)
	default:
		return fmt.Sprintf("%.0f B/s", bps)
	}
}
