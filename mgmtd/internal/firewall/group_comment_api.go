package firewall

import (
	"fmt"
	"strings"
)

// CommentedRule 一条带组引用的规则，用于批量生成注释。
type CommentedRule struct {
	RuleID string   `json:"rule_id"`
	Groups []string `json:"groups"`
}

// CommentForRule 为单条规则生成组注释，形如 "r-1001 groups: web,office"。
// groups 为空时输出 "r-1001 groups: -"。ruleID 含空格/换行/控制字符时返回 ""（防注释注入）。
func CommentForRule(ruleID string, groups []string) string {
	if ruleID == "" {
		return ""
	}
	for _, r := range ruleID {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r < 0x20 || r == 0x7f {
			return ""
		}
	}
	// 复用既有 RenderGroupComment 的单行净化思路（其真实签名为 RenderGroupComment(name string, members []string) string）。
	_ = RenderGroupComment(ruleID, groups)

	cleaned := make([]string, 0, len(groups))
	for _, g := range groups {
		g = sanitizeCommentText(g)
		g = strings.ReplaceAll(g, ";", "")
		g = strings.TrimSpace(g)
		if g != "" {
			cleaned = append(cleaned, g)
		}
	}
	groupStr := "-"
	if len(cleaned) > 0 {
		groupStr = strings.Join(cleaned, ",")
	}
	return fmt.Sprintf("%s groups: %s", sanitizeCommentText(ruleID), groupStr)
}

// ExpandComments 批量生成注释：返回（成功注释切片, 中文问题切片）。
// 重复 ruleID 或空 ruleID 会记录问题，不生成对应注释。
func ExpandComments(rules []CommentedRule) ([]string, []string) {
	comments := []string{}
	problems := []string{}
	seen := make(map[string]bool)
	for _, r := range rules {
		if strings.TrimSpace(r.RuleID) == "" {
			problems = append(problems, "ruleID 不能为空")
			continue
		}
		if seen[r.RuleID] {
			problems = append(problems, fmt.Sprintf("ruleID %q 重复", r.RuleID))
			continue
		}
		seen[r.RuleID] = true
		comments = append(comments, CommentForRule(r.RuleID, r.Groups))
	}
	return comments, problems
}
