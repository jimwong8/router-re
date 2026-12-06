package firewall

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

func fwGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindIP, name), Name: name, Kind: netgroup.KindIP, Items: items}
}

// TestRenderAtGroupSrc 源字段引用分组 → 表内定义命名集合 + `ip saddr @set`。
func TestRenderAtGroupSrc(t *testing.T) {
	groups := []netgroup.Group{fwGroup("办公网段", "192.168.10.0/24", "10.1.1.5")}
	rules := []Rule{{Chain: "forward", Src: "@group:办公网段", Proto: "tcp", DPort: "445", Action: "drop"}}
	out, err := RenderNftablesGroups(rules, groups)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	setName := netgroup.GroupID(netgroup.KindIP, "办公网段")
	for _, want := range []string{
		"set " + setName + " { type ipv4_addr; flags interval; elements = { 192.168.10.0/24, 10.1.1.5 } }",
		"ip saddr @" + setName + " tcp dport 445 drop",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// 集合必须定义在 chain 之前（nft 要求使用前定义）。
	if strings.Index(out, "set "+setName) > strings.Index(out, "chain forward") {
		t.Fatalf("set must be declared before chains:\n%s", out)
	}
	// 绝不能出现 `ip saddr @group:...` 这种字面值泄漏。
	if strings.Contains(out, "@group:") {
		t.Fatalf("literal @group leaked into ruleset:\n%s", out)
	}
}

// TestRenderAtGroupDst 目的字段同样支持；同一分组被两条规则引用只定义一次。
func TestRenderAtGroupDst(t *testing.T) {
	groups := []netgroup.Group{fwGroup("服务器", "10.10.0.0/16")}
	rules := []Rule{
		{Chain: "forward", Dst: "@group:服务器", Proto: "tcp", DPort: "80", Action: "accept"},
		{Chain: "forward", Dst: "@group:服务器", Proto: "tcp", DPort: "443", Action: "accept"},
	}
	out, err := RenderNftablesGroups(rules, groups)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	setName := netgroup.GroupID(netgroup.KindIP, "服务器")
	if n := strings.Count(out, "set "+setName+" {"); n != 1 {
		t.Fatalf("set declared %d times (want 1):\n%s", n, out)
	}
	if n := strings.Count(out, "ip daddr @"+setName); n != 2 {
		t.Fatalf("daddr @set used %d times (want 2):\n%s", n, out)
	}
}

// TestRenderAtGroupEmptyIsRejected 空组：展开后没有任何条件，必须报错而不是渲染
// 出一条永远不命中的规则（静默失效）。
func TestRenderAtGroupEmptyIsRejected(t *testing.T) {
	groups := []netgroup.Group{fwGroup("空组")}
	rules := []Rule{{Chain: "forward", Src: "@group:空组", Action: "drop"}}
	out, err := RenderNftablesGroups(rules, groups)
	if err == nil {
		t.Fatalf("empty group must be rejected, got:\n%s", out)
	}
	if !strings.Contains(err.Error(), "空") {
		t.Fatalf("error should mention empty group: %v", err)
	}
	// 没有分组表时（RenderNftables）也必须报错，不能把引用当非法地址放过。
	if _, err := RenderNftables(rules); err == nil {
		t.Fatal("RenderNftables without groups must reject @group fields")
	}
}

// TestRenderAtGroupMissing 分组被删 → 报错（保存即失败，不留悬空引用）。
func TestRenderAtGroupMissing(t *testing.T) {
	rules := []Rule{{Chain: "forward", Dst: "@group:已删掉", Action: "accept"}}
	if _, err := RenderNftablesGroups(rules, nil); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing group should fail with 不存在, got %v", err)
	}
}

// TestRenderAtGroupWrongKind MAC 分组不能进 IP 字段。
func TestRenderAtGroupWrongKind(t *testing.T) {
	groups := []netgroup.Group{{ID: "mac_1", Name: "打印机", Kind: netgroup.KindMAC, Items: []string{"aa:bb:cc:dd:ee:ff"}}}
	rules := []Rule{{Chain: "forward", Src: "@group:打印机", Action: "drop"}}
	if _, err := RenderNftablesGroups(rules, groups); err == nil {
		t.Fatal("MAC group must be rejected for IP src")
	}
}

// TestRenderAtGroupIPv6MemberRejected 组里混入 IPv6：`ip saddr @set` 只支持
// IPv4，整条拒绝而不是丢掉那个成员。
func TestRenderAtGroupIPv6MemberRejected(t *testing.T) {
	groups := []netgroup.Group{fwGroup("混合", "10.0.0.0/8", "2001:db8::/32")}
	rules := []Rule{{Chain: "forward", Src: "@group:混合", Action: "drop"}}
	if _, err := RenderNftablesGroups(rules, groups); err == nil {
		t.Fatal("IPv6 member must be rejected")
	}
}

// TestRenderSetsOrderStableAndMultiRule 两条规则引用两个不同分组：集合顺序按首次出现。
func TestRenderSetsOrderStableAndMultiRule(t *testing.T) {
	groups := []netgroup.Group{fwGroup("A", "10.0.0.0/8"), fwGroup("B", "10.1.0.0/16")}
	rules := []Rule{
		{Chain: "input", Src: "@group:A", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "forward", Src: "@group:B", Action: "accept"},
		{Chain: "forward", Src: "@group:A", Action: "drop"},
	}
	out, err := RenderNftablesGroups(rules, groups)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Index(out, "set "+netgroup.GroupID(netgroup.KindIP, "A")) > strings.Index(out, "set "+netgroup.GroupID(netgroup.KindIP, "B")) {
		t.Fatalf("set order should follow first appearance:\n%s", out)
	}
	// input 的规则保留，forward 的两条按原顺序。
	if strings.Index(out, "ip saddr @"+netgroup.GroupID(netgroup.KindIP, "B")) > strings.Index(out, "ip saddr @"+netgroup.GroupID(netgroup.KindIP, "A")+" drop") {
		t.Fatalf("forward rules out of order:\n%s", out)
	}
}

// TestRenderBareRulesUnchanged 不含 @group 的规则渲染结果与旧版一致（逐行比对关键片段）。
func TestRenderBareRulesUnchanged(t *testing.T) {
	rules := []Rule{{Chain: "forward", Src: "10.0.0.0/8", Dst: "192.168.1.0/24", Proto: "tcp", DPort: "22", Action: "accept"}}
	out, err := RenderNftables(rules)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(out, "ip saddr 10.0.0.0/8 ip daddr 192.168.1.0/24 tcp dport 22 accept") {
		t.Fatalf("bare rule changed:\n%s", out)
	}
	if strings.Contains(out, "set ") {
		t.Fatalf("no set expected for bare rules:\n%s", out)
	}
}

// TestValidateGroupsEmptyGroup nft -c 不会发现空组；ValidateGroups 必须在调用
// 真实 nft 之前就拒绝（用假 nftRunner 断言「根本没执行语法检查」）。
func TestValidateGroupsEmptyGroup(t *testing.T) {
	f := &fakeNft{}
	withFakeNft(t, f)
	groups := []netgroup.Group{fwGroup("空组")}
	err := ValidateGroups([]Rule{{Chain: "forward", Src: "@group:空组", Action: "drop"}}, groups)
	if err == nil {
		t.Fatal("empty group must fail validation")
	}
	if n := f.checkCalls(); n != 0 {
		t.Fatalf("nft -c must not run when group refs are invalid, ran %d times", n)
	}
}

// TestGroupRefsFirewall 反向引用收集：src/dst 两侧、去重、坏值跳过。
func TestGroupRefsFirewall(t *testing.T) {
	got := GroupRefs([]Rule{
		{Src: "@group:A", Dst: "@group:B"},
		{Src: "@group:A"},
		{Src: "10.0.0.0/8"},
		{Src: "@group:", Dst: "@iface"},
	})
	if strings.Join(got, ",") != "A,B" {
		t.Fatalf("GroupRefs = %v", got)
	}
}
