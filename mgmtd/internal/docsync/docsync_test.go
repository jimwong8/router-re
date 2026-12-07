package docsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureRepo 在临时目录里搭一个最小仓库：docs/remaining-work.md、
// docs/ikuai-vs-routerre-feature-comparison.md、docs/CHANGELOG-20261029.md。
func fixtureRepo(t *testing.T, remain, cmp, changelog string) string {
	t.Helper()
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"remaining-work.md":                       remain,
		"ikuai-vs-routerre-feature-comparison.md": cmp,
		"CHANGELOG-20261029.md":                   changelog,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(docs, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const goodRemain = `# 剩余工作

| 模块 | 缺口 |
|---|---|
| 无线 | AC 已取消 |

## 已清零

| 模块 | 证据 |
|---|---|
| p99-p124 批次 | 全部落地 |
`

const goodCmp = `# 对比

## 二、逐模块详细对比

### 6. 无线服务

| 功能 | iKuai | router-re | 说明 |
|---|---|---|---|
| AP 管理（AC） | ✅ | ❌ **已取消** | 设计取消 |
| Mesh | ✅ | ❌ **已取消** | 设计取消 |
| SSID | ✅ | ✅ | ok |

## 三、router-re 反超

| 能力 | router-re | iKuai |
|---|---|---|
| 开源 | ✅ | ❌ 闭源 |
`

const goodChangelog = "# CHANGELOG\n\n- p99-p124 全批次落地。\n"

// 正例：全部一致 → Consistent=true，无问题项。
func TestAuditConsistent(t *testing.T) {
	root := fixtureRepo(t, goodRemain, goodCmp, goodChangelog)
	rep, err := Audit(root)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if !rep.Consistent {
		t.Fatalf("期望一致，实际问题: %v (missing=%v stale=%v)", rep.Problems, rep.MissingBatches, rep.StaleMarks)
	}
	if len(rep.ClearedBatches) != 26 {
		t.Fatalf("p99-p124 应为 26 个批次，实得 %d: %v", len(rep.ClearedBatches), rep.ClearedBatches)
	}
}

// 阴性对照 1：已清零表只写 p99-p120 → 必须点名缺 p121..p124。
func TestAuditDetectsMissingBatches(t *testing.T) {
	remain := strings.Replace(goodRemain, "p99-p124", "p99-p120", 1)
	root := fixtureRepo(t, remain, goodCmp, goodChangelog)
	rep, err := Audit(root)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Consistent {
		t.Fatal("缺批次却判为一致")
	}
	want := []int{121, 122, 123, 124}
	if len(rep.MissingBatches) != len(want) {
		t.Fatalf("缺失批次 = %v, want %v", rep.MissingBatches, want)
	}
	for i, n := range want {
		if rep.MissingBatches[i] != n {
			t.Fatalf("缺失批次 = %v, want %v", rep.MissingBatches, want)
		}
	}
}

// 阴性对照 2：逐项表的 router-re 列里留了一个裸 ❌ → 必须报过期，且行号要指对。
func TestAuditDetectsStaleMark(t *testing.T) {
	cmp := strings.Replace(goodCmp, "| SSID | ✅ | ✅ | ok |", "| SSID | ✅ | ❌ | 无 |", 1)
	root := fixtureRepo(t, goodRemain, cmp, goodChangelog)
	rep, err := Audit(root)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Consistent {
		t.Fatal("有过期 ❌ 却判为一致")
	}
	if len(rep.StaleMarks) != 1 {
		t.Fatalf("过期 ❌ 应有 1 处，实得 %d: %+v", len(rep.StaleMarks), rep.StaleMarks)
	}
	if !strings.Contains(rep.StaleMarks[0].Section, "无线服务") {
		t.Fatalf("section 定位错: %q", rep.StaleMarks[0].Section)
	}
}

// 「反超」表里的 ❌ 标的是 iKuai 的短板，绝不能被当成过期。
func TestReverseTableNotCounted(t *testing.T) {
	if got := ParseStaleMarks(goodCmp); len(got) != 0 {
		t.Fatalf("反超表的 ❌ 被误判为过期: %+v", got)
	}
}

// 逐项表里写着「已取消」的 ❌ 是合法结论。
func TestCancelledMarksNotStale(t *testing.T) {
	md := `## 二、逐模块详细对比

### 6. 无线服务

| 功能 | iKuai | router-re | 说明 |
|---|---|---|---|
| Mesh | ✅ | ❌ **已取消** | 设计取消 |
| 信道扫描 | ✅ | ❌ **设计取消** | 不做 |
`
	if got := ParseStaleMarks(md); len(got) != 0 {
		t.Fatalf("已取消项被误判: %+v", got)
	}
}

// 缺小节要报错，不能静默判「一致」。
func TestAuditRequiresClearedSection(t *testing.T) {
	remain := "# 剩余工作\n\n没有已清零小节\n"
	root := fixtureRepo(t, remain, goodCmp, goodChangelog)
	if _, err := Audit(root); err == nil {
		t.Fatal("缺「## 已清零」小节应报错")
	}
}

// CHANGELOG 缺失要计入问题项。
func TestAuditRequiresChangelog(t *testing.T) {
	root := fixtureRepo(t, goodRemain, goodCmp, "")
	if err := os.Remove(filepath.Join(root, "docs", "CHANGELOG-20261029.md")); err != nil {
		t.Fatal(err)
	}
	rep, err := Audit(root)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Consistent || rep.Changelog.Exists {
		t.Fatalf("CHANGELOG 缺失应判不一致: %+v", rep)
	}
}

// 批次区间反向书写（p124-p99）也要能展开。
func TestParseBatchesReversedRange(t *testing.T) {
	md := "## 已清零\n\n| p124-p99 | x |\n"
	got, err := ParseClearedBatches(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 26 {
		t.Fatalf("反向区间应展开为 26 个批次，实得 %d", len(got))
	}
}

// 小标题写 11 项、总览表写 24 项 → 必须点名第 7 节，不能只看 ❌。
func TestHeadingMismatchDetected(t *testing.T) {
	md := `# 对比

## 一、9 大模块覆盖率总览

| # | iKuai 模块 | iKuai 功能项 | router-re 已覆盖 | 覆盖度 |
|---|---|---|---|---|
| 6 | 无线服务 | 21 | 0.5 | **2%** |
| 7 | 高级服务 | 32 | 24 | **75%** |

## 二、逐模块详细对比

### 6. 无线服务（iKuai 21 项 / router-re 0.5 项）

### 7. 高级服务（iKuai 32 项 / router-re 11 项）
`
	got := HeadingMismatches(md)
	if len(got) != 1 {
		t.Fatalf("应命中 1 处标题不一致，实得 %d: %+v", len(got), got)
	}
	if got[0].Section != 7 || got[0].Heading != 11 || got[0].Overview != 24 {
		t.Fatalf("命中项不对: %+v", got[0])
	}

	heads := ParseHeadingCoverage(md)
	if heads[6] != 0.5 || heads[7] != 11 {
		t.Fatalf("标题解析错: %+v", heads)
	}
	over := ParseOverviewCoverage(md)
	if over[6] != 0.5 || over[7] != 24 {
		t.Fatalf("总览解析错: %+v", over)
	}
}

// 真实对比文档：小标题项数必须与总览表逐节相等（防止只改总览不改标题）。
func TestRealComparisonDocHeadingsConsistent(t *testing.T) {
	p := filepath.Join("..", "..", "..", "docs", "ikuai-vs-routerre-feature-comparison.md")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("读不到真实文档（%v），跳过", err)
	}
	if got := HeadingMismatches(string(b)); len(got) != 0 {
		t.Fatalf("真实文档小标题与总览表不一致: %+v", got)
	}
}
