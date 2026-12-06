package portmap

import (
	"strings"
	"testing"
)

// liveRule 造一条 `ip -j -s rule` 形态的记录。
// withCounter=false 模拟老规则（升级前下发的，内核没挂计数器）。
func liveRule(prio, lookup, src, dst string, withCounter bool) map[string]string {
	m := map[string]string{"priority": prio, "lookup": lookup}
	if src != "" {
		m["src"] = src
	}
	if dst != "" {
		m["dst"] = dst
	}
	if withCounter {
		m["packets"] = "900"
		m["bytes"] = "90000"
	}
	return m
}

// 老规则（无 packets 字段）必须被识别为"要重下发"，
// 否则界面命中数永远是「—」，而新加的规则有数字——同页两种状态。
func TestMissingCounterRulesFindsLegacyRule(t *testing.T) {
	live := []map[string]string{
		liveRule("100", "100", "192.168.10.0/24", "", false),
	}
	ps := []Policy{{ID: 1, Table: 100, Priority: 100, SrcCIDRs: []string{"192.168.10.0/24"}, Enabled: true}}
	got := MissingCounterRules(live, ps)
	if len(got) != 1 {
		t.Fatalf("老规则必须被识别，得到 %d 条：%v", len(got), got)
	}
	if got[0][0] != "100" || got[0][1] != "192.168.10.0/24" {
		t.Fatalf("坐标不对：%v", got[0])
	}
}

// 已经挂了计数器的规则不能动 —— 删掉会把它已有的计数清零。
func TestMissingCounterRulesLeavesCountedRule(t *testing.T) {
	live := []map[string]string{
		liveRule("100", "100", "192.168.10.0/24", "", true),
	}
	ps := []Policy{{ID: 1, Table: 100, Priority: 100, SrcCIDRs: []string{"192.168.10.0/24"}, Enabled: true}}
	if got := MissingCounterRules(live, ps); len(got) != 0 {
		t.Fatalf("已有计数器的规则不该动，得到 %v", got)
	}
}

// 别人的 priority（例如 tailscale 的 5210、系统的 32766）绝不能碰。
func TestMissingCounterRulesIgnoresForeignPriority(t *testing.T) {
	live := []map[string]string{
		liveRule("5210", "52", "", "", false),
		liveRule("32766", "main", "", "", false),
	}
	ps := []Policy{{ID: 1, Table: 100, Priority: 100, Enabled: true}}
	if got := MissingCounterRules(live, ps); len(got) != 0 {
		t.Fatalf("不该碰别人的 priority，得到 %v", got)
	}
}

// 同一 priority 但 lookup 指向别的表 —— 不是我们的，不动。
func TestMissingCounterRulesIgnoresOtherTableOnSamePriority(t *testing.T) {
	live := []map[string]string{
		liveRule("100", "999", "10.0.0.0/8", "", false),
	}
	ps := []Policy{{ID: 1, Table: 100, Priority: 100, Enabled: true}}
	if got := MissingCounterRules(live, ps); len(got) != 0 {
		t.Fatalf("同 priority 不同 table 不该动，得到 %v", got)
	}
}

// 渲染出的命令**绝不能**带 counter。
//
// 真机实测：`ip rule add from X lookup Y priority Z counter` 直接报
//
//	Error: argument "counter" is wrong: Failed to parse rule type
//
// iproute2 的 ip rule 没有 counter 关键字。加进去会让每条下发失败，
// 策略路由整个用不了。这条断言防止有人（包括我自己）再照着 nft 的
// 习惯加回来。
func TestRenderCommandsNeverCarriesCounter(t *testing.T) {
	ps := []Policy{
		{ID: 1, Table: 100, Priority: 100, Enabled: true},
		{ID: 2, Table: 200, Priority: 200, SrcCIDRs: []string{"10.1.0.0/16"}, DstCIDRs: []string{"8.8.8.8"}, Enabled: true},
	}
	for _, cmd := range RenderCommands(ps, nil) {
		if strings.Contains(cmd, "counter") {
			t.Fatalf("命令里不能出现 counter（iproute2 不支持）：%q", cmd)
		}
	}
}

// ListRules 必须带 -s，否则永远看不到 packets 字段。
// 用一个记录 argv 的假 runner 断言，而不是看输出。
func TestListRulesRequestsStats(t *testing.T) {
	fr := &argvRunner{out: "[]"}
	if _, err := ListRules(fr); err != nil {
		t.Fatalf("ListRules: %v", err)
	}
	joined := strings.Join(fr.lastArgs, " ")
	if !strings.Contains(joined, "-s") {
		t.Fatalf("ListRules 必须请求统计（-s），实际 argv: %v", fr.lastArgs)
	}
}

type argvRunner struct {
	out      string
	lastArgs []string
}

func (r *argvRunner) Run(name string, args ...string) (string, error) {
	r.lastArgs = append([]string{name}, args...)
	return r.out, nil
}

func (r *argvRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}
