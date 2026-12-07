package alerting

import (
	"fmt"
	"strings"
	"time"
)

// ParseTimeRange 解析相对时间 "1h" / "30m" / "24h" / "7d"，相对 now 回推。
// 返回 (since, until) 毫秒时间戳。不支持的格式返回明确错误。
func ParseTimeRange(spec string, now int64) (int64, int64, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return 0, 0, fmt.Errorf("empty time range spec")
	}
	if len(spec) < 2 {
		return 0, 0, fmt.Errorf("invalid time range %q (want e.g. 1h/30m/24h/7d)", spec)
	}
	numStr := spec[:len(spec)-1]
	unit := spec[len(spec)-1]
	var n int64
	for _, c := range numStr {
		if c < '0' || c > '9' {
			return 0, 0, fmt.Errorf("invalid time range %q (want e.g. 1h/30m/24h/7d)", spec)
		}
		n = n*10 + int64(c-'0')
	}
	if n <= 0 {
		return 0, 0, fmt.Errorf("invalid time range %q: amount must be > 0", spec)
	}
	var d time.Duration
	switch unit {
	case 'h':
		d = time.Duration(n) * time.Hour
	case 'm':
		d = time.Duration(n) * time.Minute
	case 's':
		d = time.Duration(n) * time.Second
	case 'd':
		d = time.Duration(n) * 24 * time.Hour
	default:
		return 0, 0, fmt.Errorf("invalid time unit %q in %q (supported h/m/s/d)", unit, spec)
	}
	since := now - d.Milliseconds()
	return since, now, nil
}
