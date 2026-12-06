package firewall

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// portSetMax 是 TCP/UDP 端口的合法上界。
const portSetMax = 65535

// ParsePortSet 解析防火墙规则的端口字段，返回归一化后的元素列表。
//
// 支持四种形态（nft 原生就支持端口集合，iKuai 的 stream_ipport.sh 也是
// 同样的逗号 + 区间混写语义）：
//
//	"80"                 → ["80"]
//	"80,443"             → ["80", "443"]
//	"8000-8100"          → ["8000-8100"]
//	"80,443,8000-8100"   → ["80", "443", "8000-8100"]
//
// 每个元素必须是：纯数字 1-65535，或 `a-b`（a<=b，两端都在 1-65535）。
// 空白允许存在（"80 , 443"），会被去掉。
//
// 归一化规则：
//   - 去空白；
//   - 相邻且首尾相接或重叠的区间合并（"80-90,85-100" → ["80-100"]）；
//   - 单端口若恰好落在合并后的区间内则被吸收（"85,80-90" → ["80-90"]）；
//   - 整体按起始端口升序排序；
//   - 完全相同的元素去重（合并逻辑天然处理）。
//
// 返回的每个元素都是可安全拼接进 nft 脚本的纯字符串：只有数字、'-'、','。
// 任何不是这两类形态的输入（含空段、非数字、越界、区间反向、注入串）都
// 返回 error，绝不"尽量解析"后继续——端口列表解析错了会把"只开 80/443"
// 变成"开一大片甚至全部"，是安全洞而不是显示问题。
func ParsePortSet(s string) (parts []string, err error) {
	segs := strings.Split(s, ",")
	// 每个区间的 [lo, hi]；单端口也表示为 lo==hi。
	type span struct{ lo, hi int }
	spans := make([]span, 0, len(segs))

	for idx, raw := range segs {
		seg := strings.TrimSpace(raw)
		pos := idx + 1 // 报错用 1-based 位置，和用户看到的顺序一致

		if seg == "" {
			return nil, fmt.Errorf("第 %d 段为空（逗号列表里不能有空元素）", pos)
		}

		if strings.Contains(seg, "-") {
			// 区间：按第一个 '-' 切两半，正好两个非空纯数字才算合法。
			lo, hi, ok := strings.Cut(seg, "-")
			lo = strings.TrimSpace(lo)
			hi = strings.TrimSpace(hi)
			if !ok || lo == "" || hi == "" {
				return nil, fmt.Errorf("第 %d 段 %q 格式不对（区间应为 a-b，两端都不能为空）", pos, seg)
			}
			if strings.Contains(hi, "-") {
				// "1-2-3" 这种：Cut 只切第一个 '-'，剩下的 hi 还带 '-'
				return nil, fmt.Errorf("第 %d 段 %q 格式不对（只允许一个 '-'）", pos, seg)
			}
			l, err := parsePortNum(lo)
			if err != nil {
				return nil, fmt.Errorf("第 %d 段 %q: %w", pos, seg, err)
			}
			h, err := parsePortNum(hi)
			if err != nil {
				return nil, fmt.Errorf("第 %d 段 %q: %w", pos, seg, err)
			}
			if l > h {
				return nil, fmt.Errorf("第 %d 段 %q 区间反了（起点 %d 大于终点 %d）", pos, seg, l, h)
			}
			spans = append(spans, span{l, h})
			continue
		}

		n, err := parsePortNum(seg)
		if err != nil {
			return nil, fmt.Errorf("第 %d 段 %q: %w", pos, seg, err)
		}
		spans = append(spans, span{n, n})
	}

	// 合并 + 排序：按 lo 升序；若当前区间起点 <= 上一区间终点+1 则合并。
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].lo != spans[j].lo {
			return spans[i].lo < spans[j].lo
		}
		return spans[i].hi < spans[j].hi
	})
	merged := make([]span, 0, len(spans))
	for _, sp := range spans {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if sp.lo <= last.hi+1 {
				if sp.hi > last.hi {
					last.hi = sp.hi
				}
				continue
			}
		}
		merged = append(merged, sp)
	}

	parts = make([]string, 0, len(merged))
	for _, sp := range merged {
		if sp.lo == sp.hi {
			parts = append(parts, strconv.Itoa(sp.lo))
		} else {
			parts = append(parts, strconv.Itoa(sp.lo)+"-"+strconv.Itoa(sp.hi))
		}
	}
	return parts, nil
}

// parsePortNum 把一个纯数字串解析成 1-65535 的端口号。
// 只接受 ASCII 数字，拒绝空串、符号、十六进制、前导 '+' 等。
func parsePortNum(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("为空")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("不是纯数字（含非法字符 %q）", string(c))
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		// 例如超长数字串导致 Atoi 溢出
		return 0, fmt.Errorf("不是合法数字")
	}
	if n < 1 || n > portSetMax {
		return 0, fmt.Errorf("超出范围（应为 1-%d）", portSetMax)
	}
	return n, nil
}

// renderPortSet 把已解析的端口集合渲染成 nft 的 dport 表达式。
// 单个元素直接写值；多个元素用 nft 的匿名集合 `{ a, b, c }`。
// 调用方负责先把字段经 ParsePortSet 校验，这里只做拼接。
func renderPortSet(parts []string) string {
	if len(parts) == 1 {
		return parts[0]
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}
