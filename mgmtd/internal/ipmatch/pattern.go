// Package ipmatch 提供仅针对 IPv6 的地址模式匹配引擎。
//
// 模式语法（仅 IPv6）：
//   - hextet 可为 1-4 位十六进制，或单个 '*'（匹配任意一个 hextet 值，含 0）；
//   - '::' 按标准 IPv6 语义零填充，至多出现一次；
//   - 无 '::' 且 hextet 段数小于 8 时，尾部未写部分视为 '*'；
//   - 可选后缀 /len（0..128）：Resolve 时收敛到该前缀长度。
package ipmatch

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

// hextet 表示一个 16 位分组：要么固定值，要么通配。
type hextet struct {
	wild bool
	val  uint16
}

// Pattern 是解析后的 IPv6 地址模式。
type Pattern struct {
	groups    [8]hextet
	prefixLen int // -1 表示模式未带 /len
}

// Parse 解析 IPv6 模式字符串。错误信息为中文说明原因。
func Parse(s string) (*Pattern, error) {
	if s == "" {
		return nil, errors.New("模式为空：必须提供至少一个 hextet 或 '*'")
	}

	body := s
	prefixLen := -1
	if strings.Contains(s, "/") {
		parts := strings.Split(s, "/")
		if len(parts) != 2 {
			return nil, fmt.Errorf("非法的 /len 后缀：%q", s)
		}
		body = parts[0]
		lenStr := parts[1]
		if lenStr == "" {
			return nil, errors.New("缺少 /len 数值")
		}
		n, err := strconv.Atoi(lenStr)
		if err != nil {
			return nil, fmt.Errorf("/len 不是合法整数：%q", lenStr)
		}
		if n < 0 || n > 128 {
			return nil, fmt.Errorf("/len 越界：%d（必须在 0..128 之间）", n)
		}
		prefixLen = n
	}

	if strings.Contains(body, ".") {
		return nil, fmt.Errorf("不支持 IPv4 形式（含 '.'）：%q", body)
	}
	if body == "" {
		return nil, errors.New("地址部分为空")
	}

	var groups [8]hextet
	// 默认全部填为通配，后续按书写覆盖。
	for i := range groups {
		groups[i] = hextet{wild: true}
	}

	if strings.Contains(body, "::") {
		if n := len(strings.Split(body, "::")); n > 2 {
			return nil, fmt.Errorf("'::' 只能出现一次：%q", body)
		}
		parts := strings.Split(body, "::")
		leftStr, rightStr := parts[0], parts[1]
		left, err := parseSegments(leftStr)
		if err != nil {
			return nil, err
		}
		right, err := parseSegments(rightStr)
		if err != nil {
			return nil, err
		}
		total := len(left) + len(right)
		if total > 8 {
			return nil, fmt.Errorf("hextet 段数超过 8：%q", body)
		}
		zeros := 8 - total
		if zeros < 1 {
			return nil, fmt.Errorf("'::' 未压缩任何段（应至少省略一个 0 段）：%q", body)
		}
		idx := 0
		for _, h := range left {
			groups[idx] = h
			idx++
		}
		for z := 0; z < zeros; z++ {
			groups[idx] = hextet{wild: false, val: 0}
			idx++
		}
		for _, h := range right {
			groups[idx] = h
			idx++
		}
	} else {
		segs := strings.Split(body, ":")
		if len(segs) > 8 {
			return nil, fmt.Errorf("hextet 段数超过 8：%q", body)
		}
		for i, seg := range segs {
			h, err := parseHextet(seg)
			if err != nil {
				return nil, err
			}
			groups[i] = h
		}
		// 未写满的尾部保持通配。
	}

	return &Pattern{groups: groups, prefixLen: prefixLen}, nil
}

// parseSegments 解析由 ':' 分隔的段串；空串代表 0 段。
func parseSegments(s string) ([]hextet, error) {
	if s == "" {
		return nil, nil
	}
	segs := strings.Split(s, ":")
	out := make([]hextet, 0, len(segs))
	for _, seg := range segs {
		h, err := parseHextet(seg)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// parseHextet 解析单个 hextet（'*' 或 1-4 位十六进制）。
func parseHextet(seg string) (hextet, error) {
	if seg == "" {
		return hextet{}, fmt.Errorf("存在空的 hextet 段（可能多写了 ':'）")
	}
	if seg == "*" {
		return hextet{wild: true}, nil
	}
	if strings.Contains(seg, "*") {
		return hextet{}, fmt.Errorf("'*' 只能整段使用，不能与其它字符混写：%q", seg)
	}
	if len(seg) > 4 {
		return hextet{}, fmt.Errorf("hextet 超过 4 位十六进制：%q", seg)
	}
	v, err := strconv.ParseUint(seg, 16, 16)
	if err != nil {
		return hextet{}, fmt.Errorf("非法的十六进制 hextet：%q", seg)
	}
	return hextet{val: uint16(v)}, nil
}

// Match 判断地址是否符合模式的 hextet 结构（忽略 /len，仅按段的固定/通配判定）。
func (p *Pattern) Match(a netip.Addr) bool {
	if p == nil || !a.IsValid() || !a.Is6() || a.Is4In6() {
		return false
	}
	b := a.As16()
	for i := 0; i < 8; i++ {
		if p.groups[i].wild {
			continue
		}
		g := uint16(b[i*2])<<8 | uint16(b[i*2+1])
		if g != p.groups[i].val {
			return false
		}
	}
	return true
}

// PrefixLen 返回模式携带的 /len；未带后缀时返回 -1。
func (p *Pattern) PrefixLen() int {
	if p == nil {
		return -1
	}
	return p.prefixLen
}

// Resolve 将命中的候选地址收敛为前缀并去重、排序：
//   - 模式带 /len 时，掩码到该长度；
//   - 未带 /len 时，使用 /128 主机前缀。
func Resolve(p *Pattern, cands []netip.Addr) []netip.Prefix {
	if p == nil {
		return []netip.Prefix{}
	}
	bits := 128
	if p.prefixLen >= 0 {
		bits = p.prefixLen
	}
	seen := make(map[netip.Prefix]struct{})
	out := make([]netip.Prefix, 0, len(cands))
	for _, a := range cands {
		if !p.Match(a) {
			continue
		}
		pfx := netip.PrefixFrom(a, bits).Masked()
		if _, ok := seen[pfx]; ok {
			continue
		}
		seen[pfx] = struct{}{}
		out = append(out, pfx)
	}
	sort.Slice(out, func(i, j int) bool {
		if c := out[i].Addr().Compare(out[j].Addr()); c != 0 {
			return c < 0
		}
		return out[i].Bits() < out[j].Bits()
	})
	return out
}

// IsPattern 仅判断字符串是否包含 '*'（是否为模式而非固定地址）。
func IsPattern(s string) bool {
	return strings.Contains(s, "*")
}
