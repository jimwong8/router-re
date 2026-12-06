package portmap

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// mustJSON 序列化（落盘格式）用于断言。
func mustJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// ipGroup 构造一个 ip 类型分组。
func ipGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindIP, name), Name: name, Kind: netgroup.KindIP, Items: items}
}

// TestResolveGroupsExpands 组引用展开成 CIDR 列表，单 IP 补成 /32。
func TestResolveGroupsExpands(t *testing.T) {
	groups := []netgroup.Group{
		ipGroup("办公网段", "192.168.10.0/24", "10.1.1.5"),
		ipGroup("机房", "172.16.0.0/12"),
	}
	ps := []Policy{{ID: 1, Name: "p", SrcGroups: []string{"办公网段", "机房"}, Table: 100, Priority: 100, Enabled: true}}
	out, err := ResolveGroups(ps, groups)
	if err != nil {
		t.Fatalf("ResolveGroups: %v", err)
	}
	got := strings.Join(out[0].SrcCIDRs, ",")
	want := "192.168.10.0/24,10.1.1.5/32,172.16.0.0/12"
	if got != want {
		t.Fatalf("SrcCIDRs = %q, want %q", got, want)
	}
	// 原规则不能被就地改写：落盘必须还是组名。
	if strings.Join(ps[0].SrcGroups, ",") != "办公网段,机房" || ps[0].SrcCIDR != "" {
		t.Fatalf("input policy mutated: %+v", ps[0])
	}
}

// TestResolveGroupsMergesManualCIDR 手填 CIDR 与组展开结果取并集、去重。
func TestResolveGroupsMergesManualCIDR(t *testing.T) {
	groups := []netgroup.Group{ipGroup("g", "192.168.1.0/24", "192.168.1.0/24")}
	ps := []Policy{{ID: 1, DstCIDR: "192.168.1.0/24", DstGroups: []string{"g"}, Table: 100, Priority: 10}}
	out, err := ResolveGroups(ps, groups)
	if err != nil {
		t.Fatalf("ResolveGroups: %v", err)
	}
	if len(out[0].DstCIDRs) != 1 || out[0].DstCIDRs[0] != "192.168.1.0/24" {
		t.Fatalf("DstCIDRs = %v, want single deduped entry", out[0].DstCIDRs)
	}
}

// TestResolveGroupsUnknownGroup 引用不存在的分组是错误，而不是静默空展开
// （空展开 = 这条规则变成不限制源，等于放宽成劫持默认路由）。
func TestResolveGroupsUnknownGroup(t *testing.T) {
	ps := []Policy{{ID: 1, SrcGroups: []string{"不存在"}, Table: 100, Priority: 10}}
	if _, err := ResolveGroups(ps, nil); err == nil {
		t.Fatal("expected error for unknown group")
	}
}

// TestResolveGroupsRejectsNonIPKind MAC / terminal 分组不能当分流源。
func TestResolveGroupsRejectsNonIPKind(t *testing.T) {
	groups := []netgroup.Group{{ID: "mac_1", Name: "打印机", Kind: netgroup.KindMAC, Items: []string{"aa:bb:cc:dd:ee:ff"}}}
	ps := []Policy{{ID: 1, SrcGroups: []string{"打印机"}, Table: 100, Priority: 10}}
	if _, err := ResolveGroups(ps, groups); err == nil {
		t.Fatal("expected error for mac group reference")
	}
}

// TestRenderCommandsMultiplePrefixes 一条策略 → N 条 ip rule。
func TestRenderCommandsMultiplePrefixes(t *testing.T) {
	ps := []Policy{{ID: 1, SrcCIDRs: []string{"192.168.10.0/24", "10.1.1.5/32"}, Table: 100, Priority: 100, Enabled: true}}
	cmds := RenderCommands(ps, nil)
	if len(cmds) != 2 {
		t.Fatalf("want 2 commands, got %d: %v", len(cmds), cmds)
	}
	joined := strings.Join(cmds, "\n")
	for _, want := range []string{
		"ip rule add from 192.168.10.0/24 lookup 100 priority 100",
		"ip rule add from 10.1.1.5/32 lookup 100 priority 100",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

// TestRenderCommandsCrossRuleDedup 两条规则展开出同一 (priority,前缀) 时只渲染一次：
// 第二条命令在内核里必然报 File exists 并被吞掉，渲染出来只会制造"假成功"。
func TestRenderCommandsCrossRuleDedup(t *testing.T) {
	ps := []Policy{
		{ID: 1, SrcCIDR: "10.0.0.0/8", Table: 100, Priority: 100, Enabled: true},
		{ID: 2, SrcCIDRs: []string{"10.0.0.0/8"}, Table: 100, Priority: 100, Enabled: true},
	}
	cmds := RenderCommands(ps, nil)
	if len(cmds) != 1 {
		t.Fatalf("want 1 deduped command, got %d: %v", len(cmds), cmds)
	}
}

// TestRenderCommandsNoSrcNoDst 源/目的都为空的策略保持原有语义：
// 渲染成一条 match-all 的 `ip rule add lookup T priority P counter`（既有行为，
// iface_inject_test.go 与 empty_arrays_test.go 都依赖它）。
//
// 末尾的 counter 是调用方必须显式加的：`ip rule add` 默认不挂计数器，
// 不加就永远读不到命中数（`ip -j -s rule` 里没有 packets/bytes）。
func TestRenderCommandsNoSrcNoDst(t *testing.T) {
	ps := []Policy{{ID: 1, Table: 100, Priority: 100, Enabled: true}}
	cmds := RenderCommands(ps, nil)
	if len(cmds) != 1 || cmds[0] != "ip rule add lookup 100 priority 100 counter" {
		t.Fatalf("all-empty policy must render one match-all rule, got: %v", cmds)
	}
}

// TestStaleRules 删除组成员后，旧前缀必须被识别为待删规则。
func TestStaleRules(t *testing.T) {
	live := []map[string]string{
		// 本集合：priority 100 → table 100
		{"priority": "100", "src": "192.168.10.0/24", "lookup": "100"},
		// 已被移出组的前缀：应当删
		{"priority": "100", "src": "192.168.20.0/24", "lookup": "100"},
		// 别人的规则（不同 priority）：绝不能碰
		{"priority": "32766", "src": "10.0.0.0/8", "lookup": "100"},
		// 同 priority 但不同 table：不属于本集合
		{"priority": "100", "src": "10.9.0.0/16", "lookup": "200"},
		// 内核默认条目（无 lookup）
		{"priority": "0", "type": "local"},
	}
	wanted := []Policy{{Priority: 100, Table: 100, SrcCIDRs: []string{"192.168.10.0/24"}}}
	stale := StaleRules(live, wanted)
	if len(stale) != 1 {
		t.Fatalf("want exactly 1 stale rule, got %d: %v", len(stale), stale)
	}
	if stale[0][0] != "100" || stale[0][1] != "192.168.20.0/24" {
		t.Fatalf("wrong stale rule: %v", stale[0])
	}
}

// TestStaleRulesNoopWhenUnchanged 状态没变时不该删除任何东西（否则每次下发都会
// 把自己刚下的规则删掉再建，连接会瞬断）。
func TestStaleRulesNoopWhenUnchanged(t *testing.T) {
	live := []map[string]string{
		{"priority": "100", "src": "192.168.10.0/24", "lookup": "100"},
		{"priority": "100", "src": "10.1.1.5/32", "lookup": "100"},
	}
	wanted := []Policy{{Priority: 100, Table: 100,
		SrcCIDRs: []string{"192.168.10.0/24", "10.1.1.5/32"}}}
	if stale := StaleRules(live, wanted); len(stale) != 0 {
		t.Fatalf("unchanged state must not prune: %v", stale)
	}
}

// TestValidatePolicyGroupRefs 空组名 / 重复组名 / 超长组名 在 Validate 阶段就拒。
func TestValidatePolicyGroupRefs(t *testing.T) {
	cases := []struct {
		name string
		p    Policy
	}{
		{"empty", Policy{ID: 1, SrcGroups: []string{"  "}, Table: 100, Priority: 10}},
		{"duplicate", Policy{ID: 1, SrcGroups: []string{"a", "a"}, Table: 100, Priority: 10}},
		{"toolong", Policy{ID: 1, DstGroups: []string{strings.Repeat("长", netgroup.MaxNameLen+1)}, Table: 100, Priority: 10}},
	}
	for _, c := range cases {
		if err := ValidatePolicy([]Policy{c.p}); err == nil {
			t.Errorf("%s: expected validation error", c.name)
		}
	}
	// 正常引用应通过（分组是否存在在 ResolveGroups 里才查）。
	ok := Policy{ID: 1, SrcGroups: []string{"办公网段"}, Table: 100, Priority: 10}
	if err := ValidatePolicy([]Policy{ok}); err != nil {
		t.Fatalf("valid group ref rejected: %v", err)
	}
}

// TestPolicyGroupRefs 反向引用表来源：同时收集 src/dst 且去重。
func TestPolicyGroupRefs(t *testing.T) {
	ps := []Policy{
		{SrcGroups: []string{"办公网段", "机房"}, DstGroups: []string{"机房"}},
		{SrcGroups: []string{"办公网段"}},
	}
	got := strings.Join(PolicyGroupRefs(ps), ",")
	if got != "办公网段,机房" {
		t.Fatalf("PolicyGroupRefs = %q", got)
	}
}

// TestPolicyJSONKeepsGroupNames 落盘（JSON）只保留组名，展开结果不外泄。
func TestPolicyJSONKeepsGroupNames(t *testing.T) {
	p := Policy{ID: 1, SrcGroups: []string{"办公网段"}, Table: 100, Priority: 10, Enabled: true}
	res, _ := ResolveGroups([]Policy{p}, []netgroup.Group{ipGroup("办公网段", "10.0.0.0/8")})
	b := mustJSON(t, res[0])
	if strings.Contains(b, "10.0.0.0/8") {
		t.Fatalf("expanded CIDR leaked into persisted JSON: %s", b)
	}
	if !strings.Contains(b, "办公网段") {
		t.Fatalf("group name missing from persisted JSON: %s", b)
	}
}
