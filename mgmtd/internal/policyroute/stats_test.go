package policyroute

import (
	"errors"
	"strings"
	"testing"
)

// 真机 10.100.1.132 的输出（iproute2 6.1.0）：现存规则都没带 counter，
// -j -s 里完全没有 packets/bytes 字段。解析必须如实报 HasCounter=false。
const liveNoCounter = `[{"priority":0,"src":"all","table":"local"},
{"priority":5210,"src":"all","fwmark":"0x80000","fwmask":"0xff0000","table":"main"},
{"priority":5270,"src":"all","table":"52"},
{"priority":32766,"src":"all","table":"main"}]`

// 带 counter 的规则：ip rule add ... counter 之后才会出现 packets/bytes。
const liveWithCounter = `[{"priority":0,"src":"all","table":"local"},
{"priority":100,"src":"192.168.10.0/24","table":"100","packets":4123,"bytes":512340},
{"priority":200,"src":"10.1.0.0/16","dst":"8.8.8.8","table":200,"packets":17,"bytes":1360},
{"priority":32766,"src":"all","table":"main"}]`

func TestParseIPRuleStatsNoCounterIsNotZero(t *testing.T) {
	stats, err := ParseIPRuleStats(liveNoCounter)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// local / main 是表名，不是策略表，跳过；只剩 lookup 52 与 5210 的 main？
	// 5210 的 table 是 "main"（字符串），也应跳过。
	if len(stats) != 1 || stats[0].Lookup != 52 || stats[0].Priority != 5270 {
		t.Fatalf("want only lookup 52, got %+v", stats)
	}
	if stats[0].HasCounter {
		t.Fatalf("没带 counter 的规则被标成有计数：%+v", stats[0])
	}
	if stats[0].From != "" {
		t.Fatalf("src=all 应归一成空串，got %q", stats[0].From)
	}
}

func TestParseIPRuleStatsWithCounter(t *testing.T) {
	stats, err := ParseIPRuleStats(liveWithCounter)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("want 2 policy rules, got %d: %+v", len(stats), stats)
	}
	a, b := stats[0], stats[1]
	if !a.HasCounter || a.Packets != 4123 || a.Bytes != 512340 {
		t.Fatalf("bad rule 100: %+v", a)
	}
	if a.From != "192.168.10.0/24" || a.Lookup != 100 || a.Priority != 100 {
		t.Fatalf("bad fields: %+v", a)
	}
	if !b.HasCounter || b.To != "8.8.8.8" || b.Packets != 17 {
		t.Fatalf("bad rule 200: %+v", b)
	}
}

func TestParseIPRuleStatsBadJSON(t *testing.T) {
	if _, err := ParseIPRuleStats("not json"); err == nil {
		t.Fatal("want error")
	}
	if _, err := ParseIPRuleStats("  "); err == nil {
		t.Fatal("empty output must be an error, not an empty success")
	}
}

func TestCollectRuleHitsNoCounterReportsEvidence(t *testing.T) {
	// 现网形态：规则下发时没带 counter，-j -s 里没有 packets/bytes。
	rules := []Rule{{Priority: 5270, Table: 52}}
	stats, _ := ParseIPRuleStats(liveNoCounter)
	got := CollectRuleHits(rules, stats, nil)
	if got[0].Present {
		t.Fatalf("Present 必须为 false：%+v", got[0])
	}
	if got[0].Packets != 0 || got[0].Bytes != 0 {
		t.Fatalf("不应给出数字：%+v", got[0])
	}
	if !strings.Contains(got[0].Evidence, "counter") {
		t.Fatalf("evidence 应说明原因，got %q", got[0].Evidence)
	}
}

func TestCollectRuleHitsSumsMatchedEntries(t *testing.T) {
	rules := []Rule{{Priority: 100, From: "192.168.10.0/24", Table: 100}}
	stats, _ := ParseIPRuleStats(liveWithCounter)
	got := CollectRuleHits(rules, stats, nil)
	if !got[0].Present || got[0].Packets != 4123 || got[0].Bytes != 512340 {
		t.Fatalf("want 4123/512340, got %+v", got[0])
	}
	if len(got[0].Matched) != 1 {
		t.Fatalf("want 1 matched entry, got %+v", got[0].Matched)
	}
}

func TestCollectRuleHitsRuleNotInKernel(t *testing.T) {
	rules := []Rule{{Priority: 999, Table: 103}}
	stats, _ := ParseIPRuleStats(liveWithCounter)
	got := CollectRuleHits(rules, stats, nil)
	if got[0].Present || !strings.Contains(got[0].Evidence, "内核里没有") {
		t.Fatalf("未下发规则要如实说明：%+v", got[0])
	}
}

func TestCollectRuleHitsReadError(t *testing.T) {
	rules := []Rule{{Priority: 100, Table: 100}}
	got := CollectRuleHits(rules, nil, errors.New("permission denied"))
	if got[0].Present || !strings.Contains(got[0].Evidence, "permission denied") {
		t.Fatalf("读失败要透出错误：%+v", got[0])
	}
}

func TestCollectRuleHitsMultiPrefixSumPartialCounter(t *testing.T) {
	// 组展开成两条 from，其中一条没 counter：不能只加有的那条冒充总数。
	rules := []Rule{{Priority: 300, FromGroups: []string{"g"}, Table: 300}}
	out := `[{"priority":300,"src":"10.0.0.0/24","table":300,"packets":5,"bytes":50},
{"priority":300,"src":"10.0.1.0/24","table":300}]`
	stats, _ := ParseIPRuleStats(out)
	got := CollectRuleHits(rules, stats, nil)
	if got[0].Present {
		t.Fatalf("部分无 counter 时 Present 必须 false：%+v", got[0])
	}
	if len(got[0].Matched) != 2 {
		t.Fatalf("应列出两条内核条目：%+v", got[0].Matched)
	}
}

func TestRenderCountedCommand(t *testing.T) {
	in := "ip rule add from 10.0.0.0/8 to 8.8.8.8 lookup 100 priority 100"
	want := in + " counter"
	if got := RenderCountedCommand(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := RenderCountedCommand(want); got != want {
		t.Fatalf("幂等性破坏：%q", got)
	}
	if got := RenderCountedCommand("ip route replace default dev eth0 table 100"); got != "ip route replace default dev eth0 table 100" {
		t.Fatalf("非 rule add 命令不该被改：%q", got)
	}
}
