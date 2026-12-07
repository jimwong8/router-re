package dpi

import (
	"fmt"
	"strconv"
	"strings"
)

// Rule 是 AppRule 的别名，便于 API 层使用更短的名称。
type Rule = AppRule

// RenderPlan 调用已有 RenderNftRules，包装成结构化计划。
// 本函数只生成文本，不下发到内核。
func RenderPlan(rules []Rule) (map[string]any, error) {
	nft := RenderNftRules(rules)
	if len(rules) > 0 && strings.TrimSpace(nft) == "" {
		return nil, fmt.Errorf("no renderable rules")
	}
	apply := "manual"
	if nft != "" {
		apply = "ready"
	}
	return map[string]any{
		"rules_total": len(rules),
		"nft":         nft,
		"apply":       apply,
	}, nil
}

// ValidateRules 返回人类可读的中文问题列表；无问题返回空切片。
func ValidateRules(rules []Rule) []string {
	issues := []string{}
	for i, r := range rules {
		prefix := fmt.Sprintf("规则 %d", i+1)
		if r.Name != "" {
			prefix += "（" + r.Name + "）"
		}
		if strings.TrimSpace(r.MatchType) == "" {
			issues = append(issues, prefix+": 缺少匹配条件（match_type 为空）")
		}
		switch r.MatchType {
		case "host":
			if strings.TrimSpace(r.MatchValue) == "" {
				issues = append(issues, prefix+": 缺少匹配条件（host 为空）")
			}
		case "proto":
			if r.MatchValue != "tcp" && r.MatchValue != "udp" {
				issues = append(issues, prefix+": 协议不支持（仅支持 tcp/udp）")
			}
		case "dport":
			val := r.MatchValue
			if strings.TrimSpace(val) == "" {
				issues = append(issues, prefix+": 缺少匹配条件（dport 为空）")
				break
			}
			proto := ""
			port := val
			if idx := strings.IndexByte(val, '/'); idx >= 0 {
				proto = val[:idx]
				port = val[idx+1:]
			}
			if proto != "" && proto != "tcp" && proto != "udp" {
				issues = append(issues, prefix+": 协议不支持（仅支持 tcp/udp）")
			}
			p, err := strconv.Atoi(port)
			if err != nil || p < 1 || p > 65535 {
				issues = append(issues, prefix+": 端口越界或非法（1-65535）")
			}
		case "":
			// already reported
		default:
			issues = append(issues, prefix+": 匹配类型不支持（host/dport/proto）")
		}
		switch r.Action {
		case "accept", "drop":
		case "limit":
			if r.RateMbps <= 0 {
				issues = append(issues, prefix+": 限速值必须大于 0")
			}
		default:
			issues = append(issues, prefix+": 动作不支持（accept/drop/limit）")
		}
	}
	return issues
}

func ruleProto(r Rule) string {
	switch r.MatchType {
	case "proto":
		if r.MatchValue == "tcp" || r.MatchValue == "udp" {
			return r.MatchValue
		}
	case "dport":
		if idx := strings.IndexByte(r.MatchValue, '/'); idx >= 0 {
			p := r.MatchValue[:idx]
			if p == "tcp" || p == "udp" {
				return p
			}
		}
		return "tcp+udp"
	case "host":
		return "ip"
	}
	return "unknown"
}

// Summarize 按协议/动作统计计数。
func Summarize(rules []Rule) map[string]int {
	m := map[string]int{}
	for _, r := range rules {
		key := ruleProto(r) + "/" + r.Action
		m[key]++
	}
	return m
}