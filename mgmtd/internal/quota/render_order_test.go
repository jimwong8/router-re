package quota

import (
	"strings"
	"testing"
)

// ruleLines 返回 nft 文本里"生效行"（非注释、非结构行），用于断言顺序。
func ruleLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasSuffix(t, "}") || strings.HasPrefix(t, "type ") {
			continue
		}
		lines = append(lines, t)
	}
	return lines
}

func indexOf(lines []string, sub string) int {
	for i, l := range lines {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

// TestEstablishedAcceptComesLast -- 回归：`ct state established,related accept`
// 曾放在链顶，已建立的连接全部跳过 ct count，max_conns 完全不生效。
// 现在它必须是链里最后一条规则，且在所有策略规则之后。
func TestEstablishedAcceptComesLast(t *testing.T) {
	p := validPolicy() // rate=10, max_conns=100
	out := RenderNft([]Policy{p})
	lines := ruleLines(out)

	est := indexOf(lines, "ct state established,related accept")
	if est < 0 {
		t.Fatalf("必须保留 established,related accept 快通道（不能整条删掉）, got:\n%s", out)
	}
	if len(lines) == 0 || est != len(lines)-1 {
		t.Fatalf("established,related accept 必须是链里最后一条规则，实际位置 %d/%d:\n%s", est, len(lines)-1, out)
	}
	ct := indexOf(lines, "ct count over 100 drop")
	rate := indexOf(lines, "limit rate over")
	if ct < 0 || rate < 0 {
		t.Fatalf("ct count / limit 规则缺失, got:\n%s", out)
	}
	if !(ct < est && rate < est) {
		t.Fatalf("ct count(%d) 与 limit(%d) 必须在 accept(%d) 之前:\n%s", ct, rate, est, out)
	}
}

// TestCtCountBeforeLimit -- 同一条策略里 ct count 必须排在 rate/每秒新建之前：
// limit 规则命中后即 drop，若 rate 在前且先命中，ct count 得不到执行。
func TestCtCountBeforeLimit(t *testing.T) {
	p := validPolicy()
	p.MaxConnsPerSec = 20
	out := RenderNft([]Policy{p})
	lines := ruleLines(out)
	ct := indexOf(lines, "ct count over 100 drop")
	perSec := indexOf(lines, "limit rate 20/second")
	rate := indexOf(lines, "limit rate over")
	if ct < 0 || perSec < 0 || rate < 0 {
		t.Fatalf("缺少规则行:\n%s", out)
	}
	if !(ct < perSec && ct < rate) {
		t.Fatalf("顺序应为 ct count → 每秒新建 → 包速率, got ct=%d perSec=%d rate=%d:\n%s", ct, perSec, rate, out)
	}
}

// app 维度也必须遵守同样的顺序（两个分支不能各写各的）。
func TestAppChainOrder(t *testing.T) {
	p := validPolicy()
	p.TargetType = TargetApp
	p.Target = "-"
	p.App = "wechat"
	p.MaxConnsPerSec = 20
	out := RenderNft([]Policy{p})
	lines := ruleLines(out)
	ct := indexOf(lines, "ct count over 100 drop")
	perSec := indexOf(lines, "limit rate 20/second")
	rate := indexOf(lines, "limit rate over")
	est := indexOf(lines, "ct state established,related accept")
	if ct < 0 || perSec < 0 || rate < 0 || est < 0 {
		t.Fatalf("app 维度缺规则:\n%s", out)
	}
	if !(ct < perSec && ct < rate && rate < est) {
		t.Fatalf("app 顺序应为 ct count → 每新建 → 包速率 → accept, got ct=%d perSec=%d rate=%d est=%d:\n%s",
			ct, perSec, rate, est, out)
	}
}

// TestEmptyPoliciesStillAcceptEstablished -- 没有策略/全禁用时，已建立连接的
// 快通道仍在（空策略绝不能把已有连接断掉）。
func TestEmptyPoliciesStillAcceptEstablished(t *testing.T) {
	for _, ps := range [][]Policy{nil, {}, {{ID: "x", Name: "x", Target: "1.2.3.4", TargetType: TargetIP, Enabled: false}}} {
		out := RenderNft(ps)
		if !strings.Contains(out, "ct state established,related accept") {
			t.Fatalf("空/禁用策略也必须保留 accept，got:\n%s", out)
		}
	}
}

// TestRateUnitIsPacketsPerSecond -- 限速规则的数值单位是**包/s**：
// 10 Mbit → 833 pps（10e6/8/1500），不是 10 或 1500 之类"看起来像 Mbit"的值。
func TestRateUnitIsPacketsPerSecond(t *testing.T) {
	if got := rateMbitToPPS(10); got != 833 {
		t.Fatalf("10 Mbit 应按 1500 字节满包折算成 833 pps, got %d", got)
	}
	if got := rateMbitToPPS(1); got != 83 {
		t.Fatalf("1 Mbit = 83.3 包/s（取整 83）, got %d", got)
	}
	if got := rateMbitToPPS(100); got != 8333 {
		t.Fatalf("100 Mbit = 8333 包/s, got %d", got)
	}
	// 极小值兜底为 1，不会是 0（0 的 limit 在 nft 里语义不同）。
	if got := rateMbitToPPS(0.001); got != 1 {
		t.Fatalf("极小速率应兜底为 1 pps, got %d", got)
	}
	out := RenderNft([]Policy{validPolicy()})
	if !strings.Contains(out, "limit rate over 833/second") {
		t.Fatalf("rate=10 的策略应渲染 833/second（包/s），got:\n%s", out)
	}
	if strings.Contains(out, "limit rate over 10/") || strings.Contains(out, "limit rate over 1500/") {
		t.Fatalf("不能把 Mbit 数值当 limit 值、也不能把字节/秒当包/秒（单位错位）, got:\n%s", out)
	}
}
