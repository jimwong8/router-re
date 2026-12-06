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

// 清空规则时 wanted 为空，只能靠 previous 划定"哪些 priority 归我们管"。
// 不传 previous 的话，所有 live 规则都被判成"别人的、绝不能动"，
// 内核里一条都不删 —— 界面显示已清空、实际还在分流（真机抓到过）。
func TestStaleRulesWithPreviousDeletesOnClear(t *testing.T) {
	live := []map[string]string{
		{"priority": "3000", "src": "203.0.113.0", "srclen": "24", "table": "100"},
		{"priority": "5270", "table": "52"}, // 别人的（sing-box），绝不能碰
	}
	previous := []Policy{{ID: 1, Table: 100, Priority: 3000, SrcCIDRs: []string{"203.0.113.0/24"}}}

	// 清空：wanted 为空
	stale := StaleRulesWithPrevious(live, nil, previous)
	if len(stale) != 1 {
		t.Fatalf("清空时必须且只能删自己那条，得到 %d 条: %v", len(stale), stale)
	}
	if stale[0][0] != "3000" {
		t.Fatalf("应删 priority 3000，实际 %v", stale[0])
	}

	// 不传 previous 的旧行为：一条都不删（这正是 bug 现场）
	if got := StaleRulesWithPrevious(live, nil, nil); len(got) != 0 {
		t.Fatalf("没有 previous 时无法判断归属，不该删任何东西，得到 %v", got)
	}
}

// previous 与 wanted 同时存在时，两边的 priority 都算"我们的"。
func TestStaleRulesWithPreviousUnion(t *testing.T) {
	live := []map[string]string{
		{"priority": "3000", "src": "203.0.113.0", "lookup": "100"}, // 只在 previous 里
		{"priority": "3100", "lookup": "200"},
	}
	wanted := []Policy{{ID: 2, Table: 200, Priority: 3100}}
	previous := []Policy{{ID: 1, Table: 100, Priority: 3000, SrcCIDRs: []string{"203.0.113.0/24"}}}

	stale := StaleRulesWithPrevious(live, wanted, previous)
	if len(stale) != 1 || stale[0][0] != "3000" {
		t.Fatalf("只该删 previous 里那条（3100 仍在 wanted 中），得到 %v", stale)
	}
}

// 真机 `ip -j -s rule` 把前缀拆成 addr + len 两个字段，
// 对账的键必须还原成 CIDR 才能和规则里的 "10.0.0.0/24" 比对上。
// 还原不了就会：每次保存全删全加，且删除命令缺 /len（内核回 No such file，
// 被当作幂等忽略）——清空后内核里规则还在跑。
func TestStaleRulesMatchesRealIPRuleJSON(t *testing.T) {
	live := []map[string]string{
		// 真机形态（iproute2 6.1 实测）：地址拆成 src+srclen、表号字段叫 table
		// 而不是 lookup。三个坑叠在一起——少了任何一个都会算出 stale=0，
		// 于是「清空」只清 store、内核不动。
		{"priority": "3000", "src": "203.0.113.0", "srclen": "24", "table": "100"},
		{"priority": "3100", "src": "all", "dst": "198.51.100.0", "dstlen": "24", "table": "200"},
	}
	wanted := []Policy{
		{ID: 1, Table: 100, Priority: 3000, SrcCIDRs: []string{"203.0.113.0/24"}},
		{ID: 2, Table: 200, Priority: 3100, DstCIDRs: []string{"198.51.100.0/24"}},
	}
	// 规则没变，不该有任何 stale
	if got := StaleRulesWithPrevious(live, wanted, wanted); len(got) != 0 {
		t.Fatalf("规则未变时不该产生 stale（否则每次保存都全删全加），得到 %v", got)
	}
	// 清空时必须两条都删，且带 /len
	stale := StaleRulesWithPrevious(live, nil, wanted)
	if len(stale) != 2 {
		t.Fatalf("清空时两条都该删，得到 %d: %v", len(stale), stale)
	}
	for _, s := range stale {
		if s[1] != "" && !strings.Contains(s[1], "/") {
			t.Fatalf("删除坐标必须是 CIDR（缺 /len 删不掉）：%v", s)
		}
		if s[2] != "" && !strings.Contains(s[2], "/") {
			t.Fatalf("删除坐标必须是 CIDR（缺 /len 删不掉）：%v", s)
		}
	}
}
