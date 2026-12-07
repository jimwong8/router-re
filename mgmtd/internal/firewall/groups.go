package firewall

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// GroupRef 是防火墙规则对 netgroup 分组的引用列表。
type GroupRef struct {
	Names []string `json:"names"`
}

const maxGroupExpandDepth = 4
const maxAddrExpand = 256

var groupNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

// expandGroupRef 递归展开 @name 引用，stack 防环，depth 防爆炸。
func expandGroupRef(name string, groups map[string][]string, depth int, stack map[string]bool) ([]string, error) {
	if depth > maxGroupExpandDepth {
		return nil, fmt.Errorf("group %q 展开深度超过 %d（疑似循环引用）", name, maxGroupExpandDepth)
	}
	if stack[name] {
		return nil, fmt.Errorf("group %q 存在循环引用", name)
	}
	members, ok := groups[name]
	if !ok {
		return nil, fmt.Errorf("未知分组 %q", name)
	}
	stack[name] = true
	defer delete(stack, name)
	var out []string
	for _, m := range members {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if strings.HasPrefix(m, "@") {
			sub, err := expandGroupRef(strings.TrimSpace(m[1:]), groups, depth+1, stack)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		} else {
			out = append(out, m)
		}
	}
	return out, nil
}

func expandTokens(spec string, groups map[string][]string) ([]string, error) {
	var out []string
	for _, raw := range strings.Split(spec, ",") {
		seg := strings.TrimSpace(raw)
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "@") {
			sub, err := expandGroupRef(strings.TrimSpace(seg[1:]), groups, 0, map[string]bool{})
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		} else {
			out = append(out, seg)
		}
	}
	return out, nil
}

// ExpandPortGroups 把 dport 中的 @分组引用展开为纯端口列表（去重排序逗号串）。
func ExpandPortGroups(dport string, groups map[string][]string) (string, error) {
	tokens, err := expandTokens(dport, groups)
	if err != nil {
		return "", err
	}
	if len(tokens) == 0 {
		return "", fmt.Errorf("端口列表为空")
	}
	parts, err := ParsePortSet(strings.Join(tokens, ","))
	if err != nil {
		return "", err
	}
	return strings.Join(parts, ","), nil
}

// ExpandAddrGroups 把 addr 中的 @分组引用展开为 CIDR 列表，逐项校验并去重，上限 256 项。
func ExpandAddrGroups(addr string, groups map[string][]string) ([]string, error) {
	tokens, err := expandTokens(addr, groups)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, t := range tokens {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if _, err := netip.ParsePrefix(t); err != nil {
			return nil, fmt.Errorf("地址 %q 不是合法 CIDR", t)
		}
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) > maxAddrExpand {
			return nil, fmt.Errorf("展开后地址超过 %d 项上限", maxAddrExpand)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("地址列表为空")
	}
	sort.Strings(out)
	return out, nil
}

// ValidateGroupNames 校验分组名引用列表：白名单、≤64 个、无重复。
func ValidateGroupNames(names []string) error {
	if len(names) > 64 {
		return fmt.Errorf("分组引用最多 64 个")
	}
	seen := map[string]bool{}
	for _, n := range names {
		if !groupNameRe.MatchString(n) {
			return fmt.Errorf("分组名 %q 非法（只允许字母数字与 _.-，1-32 字符）", n)
		}
		if seen[n] {
			return fmt.Errorf("分组名 %q 重复", n)
		}
		seen[n] = true
	}
	return nil
}

// RenderGroupComment 生成单行 nft 注释，如 "# group web-group: 2 members"。
// 成员内容中的换行被过滤，确保输出永远只有一行。
func RenderGroupComment(name string, members []string) string {
	name = sanitizeCommentText(name)
	count := 0
	for _, m := range members {
		_ = sanitizeCommentText(m) // 过滤换行；计数只统计非空成员
		if strings.TrimSpace(m) != "" {
			count++
		}
	}
	return fmt.Sprintf("# group %s: %d members", name, count)
}

func sanitizeCommentText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
