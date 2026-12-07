// Package docsync 核查 router-re 两份文档（remaining-work.md 与
// ikuai-vs-routerre-feature-comparison.md）是否已经收口一致。
//
// 它只做「读文本 + 判定」，不修改文档：判定结果由调用方决定怎么处置。
// 之所以要有这个包，是因为「已清零表覆盖到 p99-p124」「对比文档逐项表不再
// 残留过期的 ❌」这两件事靠人眼看，漏一次就没人发现——把它们变成可执行的
// 检查，才能每次改完文档当场验一遍。
package docsync

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// 批次区间：终审要求 remaining-work 的「已清零」表覆盖 p99 到 p124 全部批次。
const (
	FirstBatch = 99
	LastBatch  = 124
)

// StaleMark 是逐项表里一条过期的 ❌：既不是「已取消」也不是真缺失。
type StaleMark struct {
	Line    int    `json:"line"`
	Section string `json:"section"`
	Text    string `json:"text"`
}

// Changelog 描述 CHANGELOG-20261029.md 的存在性与关键内容。
type Changelog struct {
	Path         string `json:"path"`
	Exists       bool   `json:"exists"`
	MentionsP99  bool   `json:"mentions_p99"`
	MentionsP124 bool   `json:"mentions_p124"`
}

// HeadingMismatch 表示某一节标题里写的「router-re 已覆盖项数」与总览表不一致。
// 两份文档长期演化时最容易漏改的就是这行标题：总览改了、标题没改。
type HeadingMismatch struct {
	Section  int     `json:"section"`
	Heading  float64 `json:"heading"`
	Overview float64 `json:"overview"`
}

// Report 是一次文档一致性核查的完整结论。
type Report struct {
	RepoRoot          string            `json:"repo_root"`
	Consistent        bool              `json:"consistent"`
	ClearedBatches    []int             `json:"cleared_batches"`
	MissingBatches    []int             `json:"missing_batches"`
	StaleMarks        []StaleMark       `json:"stale_marks"`
	HeadingMismatches []HeadingMismatch `json:"heading_mismatches"`
	Changelog         Changelog         `json:"changelog"`
	Problems          []string          `json:"problems"`
}

// FindRepoRoot 从 start 起逐级向上找同时含 docs/remaining-work.md 的目录。
// start 为空时用当前工作目录。
func FindRepoRoot(start string) (string, error) {
	dir := start
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = wd
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "docs", "remaining-work.md")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("从 %s 向上未找到含 docs/remaining-work.md 的仓库根", start)
		}
		dir = parent
	}
}

// 匹配 p99、p99-p124、p99 - p124 这类批次引用。
var batchRe = regexp.MustCompile(`p(\d{2,3})(?:\s*-\s*p?(\d{2,3}))?`)

// clearedSectionBounds 返回 remaining-work.md 中「已清零」一节的 [start, end) 行号。
// 找不到该节返回 -1, -1。
func clearedSectionBounds(lines []string) (int, int) {
	start := -1
	for i, ln := range lines {
		if start < 0 {
			if strings.HasPrefix(strings.TrimSpace(ln), "## 已清零") {
				start = i + 1
			}
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(ln), "## ") {
			return start, i
		}
	}
	if start < 0 {
		return -1, -1
	}
	return start, len(lines)
}

// ParseClearedBatches 从「已清零」表里收集批次编号（区间会展开）。
func ParseClearedBatches(md string) ([]int, error) {
	lines := strings.Split(md, "\n")
	start, end := clearedSectionBounds(lines)
	if start < 0 {
		return nil, fmt.Errorf("remaining-work.md 缺少「## 已清零」小节")
	}
	seen := map[int]bool{}
	for _, ln := range lines[start:end] {
		if !strings.HasPrefix(strings.TrimSpace(ln), "|") {
			continue
		}
		for _, m := range batchRe.FindAllStringSubmatch(ln, -1) {
			lo, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			hi := lo
			if m[2] != "" {
				if v, err := strconv.Atoi(m[2]); err == nil {
					hi = v
				}
			}
			if hi < lo {
				lo, hi = hi, lo
			}
			// 只认 99..124 这个量级的批次号，避免把 2026 年之类的数字吃进来。
			for n := lo; n <= hi && n <= 999; n++ {
				if n >= FirstBatch && n <= LastBatch {
					seen[n] = true
				}
			}
		}
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out, nil
}

// MissingBatches 返回 FirstBatch..LastBatch 中未出现在已清零表的批次号。
func MissingBatches(cleared []int) []int {
	have := map[int]bool{}
	for _, n := range cleared {
		have[n] = true
	}
	var miss []int
	for n := FirstBatch; n <= LastBatch; n++ {
		if !have[n] {
			miss = append(miss, n)
		}
	}
	return miss
}

// 逐项表里的「已取消/设计取消」是合法结论，不算过期。
func isCancelledCell(cell string) bool {
	return strings.Contains(cell, "已取消") || strings.Contains(cell, "设计取消")
}

// SplitRow 把一行 markdown 表格拆成单元格（去掉首尾空片段）。
func SplitRow(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	parts := strings.Split(t, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// FindRouterReColumn 在表头行里定位 router-re 列的下标，找不到返回 -1。
func FindRouterReColumn(header []string) int {
	for i, c := range header {
		if strings.EqualFold(c, "router-re") {
			return i
		}
	}
	return -1
}

// ParseStaleMarks 在对比文档的逐项表里找出过期的 ❌。
//
// 规则：只看「二、逐模块详细对比」下的表格；只在 router-re 列里找；含 ❌
// 且没有「已取消/设计取消」字样即判为过期。第九节之后的「router-re 反超
// iKuai」表里，❌ 标的是 iKuai 的短板，属于正常内容，不参与判定。
func ParseStaleMarks(md string) []StaleMark {
	lines := strings.Split(md, "\n")
	inDetail := false
	section := ""
	col := -1
	var out []StaleMark

	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "## ") {
			inDetail = strings.Contains(trimmed, "逐模块详细对比")
			section = trimmed
			col = -1
			continue
		}
		if !inDetail {
			continue
		}
		if strings.HasPrefix(trimmed, "### ") {
			section = strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
			col = -1
			continue
		}
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := SplitRow(trimmed)
		if c := FindRouterReColumn(cells); c >= 0 {
			col = c
			continue
		}
		if col < 0 || col >= len(cells) {
			continue
		}
		cell := cells[col]
		if !strings.Contains(cell, "❌") {
			continue
		}
		if isCancelledCell(cell) {
			continue
		}
		out = append(out, StaleMark{Line: i + 1, Section: section, Text: cell})
	}
	return out
}

var (
	headingCoverageRe = regexp.MustCompile(`router-re\s*([0-9]+(?:\.[0-9]+)?)\s*项`)
	sectionNumRe      = regexp.MustCompile(`^###\s*([0-9]+)\.`)
)

// ParseHeadingCoverage 返回 {节号: 逐模块小标题里声明的 router-re 已覆盖项数}。
func ParseHeadingCoverage(md string) map[int]float64 {
	out := map[int]float64{}
	for _, ln := range strings.Split(md, "\n") {
		t := strings.TrimSpace(ln)
		m := sectionNumRe.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		cm := headingCoverageRe.FindStringSubmatch(t)
		if cm == nil {
			continue
		}
		v, err := strconv.ParseFloat(cm[1], 64)
		if err != nil {
			continue
		}
		out[n] = v
	}
	return out
}

// ParseOverviewCoverage 返回总览表里 {节号: router-re 已覆盖项数}。
// 总览表列序：# | 模块 | iKuai 项 | router-re 已覆盖 | ...
func ParseOverviewCoverage(md string) map[int]float64 {
	out := map[int]float64{}
	inOverview := false
	for _, ln := range strings.Split(md, "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "## ") {
			inOverview = strings.Contains(t, "覆盖率总览")
			continue
		}
		if !inOverview || !strings.HasPrefix(t, "|") {
			continue
		}
		cells := SplitRow(t)
		if len(cells) < 4 {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(cells[0]))
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(cells[3]), 64)
		if err != nil {
			continue
		}
		out[n] = v
	}
	return out
}

// HeadingMismatches 比较小标题与总览表，返回已覆盖项数不一致的节。
func HeadingMismatches(md string) []HeadingMismatch {
	heads := ParseHeadingCoverage(md)
	over := ParseOverviewCoverage(md)
	var out []HeadingMismatch
	for n, h := range heads {
		o, ok := over[n]
		if !ok {
			continue
		}
		if h > o+0.001 || o > h+0.001 {
			out = append(out, HeadingMismatch{Section: n, Heading: h, Overview: o})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Section < out[j].Section })
	return out
}

// checkChangelog 核查 CHANGELOG-20261029.md 是否记录了 p99 与 p124 两个端点。
func checkChangelog(root string) Changelog {
	p := filepath.Join(root, "docs", "CHANGELOG-20261029.md")
	cl := Changelog{Path: p}
	b, err := os.ReadFile(p)
	if err != nil {
		return cl
	}
	cl.Exists = true
	text := string(b)
	cl.MentionsP99 = strings.Contains(text, "p99")
	cl.MentionsP124 = strings.Contains(text, "p124")
	return cl
}

// Audit 执行完整核查。root 为空时自动向上定位仓库根。
func Audit(root string) (Report, error) {
	if root == "" {
		r, err := FindRepoRoot("")
		if err != nil {
			return Report{}, err
		}
		root = r
	}
	rep := Report{RepoRoot: root}

	remainPath := filepath.Join(root, "docs", "remaining-work.md")
	remain, err := os.ReadFile(remainPath)
	if err != nil {
		return rep, fmt.Errorf("读取 remaining-work.md 失败: %w", err)
	}
	cmpPath := filepath.Join(root, "docs", "ikuai-vs-routerre-feature-comparison.md")
	cmp, err := os.ReadFile(cmpPath)
	if err != nil {
		return rep, fmt.Errorf("读取对比文档失败: %w", err)
	}

	cleared, err := ParseClearedBatches(string(remain))
	if err != nil {
		return rep, err
	}
	rep.ClearedBatches = cleared
	rep.MissingBatches = MissingBatches(cleared)
	rep.StaleMarks = ParseStaleMarks(string(cmp))
	rep.HeadingMismatches = HeadingMismatches(string(cmp))
	rep.Changelog = checkChangelog(root)

	if len(rep.MissingBatches) > 0 {
		rep.Problems = append(rep.Problems,
			fmt.Sprintf("已清零表缺少批次 %v", rep.MissingBatches))
	}
	if n := len(rep.StaleMarks); n > 0 {
		rep.Problems = append(rep.Problems,
			fmt.Sprintf("对比文档逐项表仍有 %d 处过期 ❌", n))
	}
	if n := len(rep.HeadingMismatches); n > 0 {
		rep.Problems = append(rep.Problems,
			fmt.Sprintf("对比文档有 %d 处小标题项数与总览表不一致", n))
	}
	if !rep.Changelog.Exists {
		rep.Problems = append(rep.Problems, "docs/CHANGELOG-20261029.md 不存在")
	} else if !rep.Changelog.MentionsP99 || !rep.Changelog.MentionsP124 {
		rep.Problems = append(rep.Problems, "CHANGELOG 未同时记录 p99 与 p124")
	}
	rep.Consistent = len(rep.Problems) == 0
	return rep, nil
}
