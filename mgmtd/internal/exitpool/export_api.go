package exitpool

import (
	"fmt"
	"net"
	"strings"
)

var allowedKinds = map[Kind]bool{
	KindSocks5:    true,
	KindHTTP:      true,
	KindWireGuard: true,
	KindDirect:    true,
}

func ExportText(exits []Exit) (string, error) {
	if len(exits) == 0 {
		return "", nil
	}
	for i, e := range exits {
		if ip := net.ParseIP(strings.TrimSpace(e.ExitIP)); ip == nil {
			return "", fmt.Errorf("第 %d 条出口 %q 的 IP %q 非法", i+1, e.Name, e.ExitIP)
		}
	}
	return FormatExitsText(exits), nil
}

func ExportJSON(exits []Exit) ([]byte, error) {
	cfg := Config{Exits: exits}
	if cfg.Exits == nil {
		cfg.Exits = []Exit{}
	}
	s := MarshalConfig(cfg)
	return []byte(s), nil
}

func ValidateExits(exits []Exit) []string {
	var problems []string
	seen := map[string]bool{}
	for i, e := range exits {
		if strings.TrimSpace(e.Name) == "" {
			problems = append(problems, fmt.Sprintf("第 %d 条出口名称为空", i+1))
		} else if seen[e.Name] {
			problems = append(problems, fmt.Sprintf("第 %d 条出口名称 %q 重复", i+1, e.Name))
		} else {
			seen[e.Name] = true
		}
		if ip := net.ParseIP(strings.TrimSpace(e.ExitIP)); ip == nil {
			problems = append(problems, fmt.Sprintf("第 %d 条出口 IP %q 非法", i+1, e.ExitIP))
		}
		if e.Port < 1 || e.Port > 65535 {
			problems = append(problems, fmt.Sprintf("第 %d 条出口端口 %d 越界 (1-65535)", i+1, e.Port))
		}
		if e.Kind != "" && !allowedKinds[e.Kind] {
			problems = append(problems, fmt.Sprintf("第 %d 条出口协议 %q 不在允许集合", i+1, e.Kind))
		}
	}
	return problems
}