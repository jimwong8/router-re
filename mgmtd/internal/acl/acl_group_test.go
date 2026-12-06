package acl

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// ipGroup 构造一个 ip 类型分组。
func ipGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindIP, name), Name: name, Kind: netgroup.KindIP, Items: items}
}

// TestRenderNftGroupsDefinesSet 引用分组时渲染成命名集合 + `ip saddr @set`，
// 而不是把手填源地址静默丢掉。
func TestRenderNftGroupsDefinesSet(t *testing.T) {
	groups := []netgroup.Group{ipGroup("办公网段", "192.168.10.0/24", "10.1.1.5")}
	rs := []Rule{{ID: 1, Name: "拦办公网", SrcGroups: []string{"办公网段"}, Proto: "tcp", DstPort: 445, Action: "drop", Enabled: true}}
	out, err := RenderNftGroups(rs, groups)
	if err != nil {
		t.Fatalf("RenderNftGroups: %v", err)
	}
	setName := netgroup.GroupID(netgroup.KindIP, "办公网段")
	if !strings.Contains(out, "set "+setName+" { type ipv4_addr; flags interval;") {
		t.Fatalf("missing set definition %s:\n%s", setName, out)
	}
	if !strings.Contains(out, "192.168.10.0/24") || !strings.Contains(out, "10.1.1.5") {
		t.Fatalf("set elements missing:\n%s", out)
	}
	if !strings.Contains(out, "ip saddr @"+setName+" tcp dport 445 drop") {
		t.Fatalf("rule should match the set:\n%s", out)
	}
	// 安全网仍在
	if !strings.Contains(out, "        accept\n") {
		t.Fatalf("safety accept missing:\n%s", out)
	}
}

// TestRenderNftGroupsSharedSetDefinedOnce 两条规则引用同一分组时集合只定义一次
// （nft 对重复 set 定义直接报 duplicate）。
func TestRenderNftGroupsSharedSetDefinedOnce(t *testing.T) {
	groups := []netgroup.Group{ipGroup("办公网段", "192.168.10.0/24")}
	rs := []Rule{
		{ID: 1, SrcGroups: []string{"办公网段"}, Proto: "tcp", DstPort: 80, Action: "drop", Enabled: true},
		{ID: 2, SrcGroups: []string{"办公网段"}, Proto: "tcp", DstPort: 443, Action: "drop", Enabled: true},
	}
	out, err := RenderNftGroups(rs, groups)
	if err != nil {
		t.Fatalf("RenderNftGroups: %v", err)
	}
	if n := strings.Count(out, "{ type ipv4_addr"); n != 1 {
		t.Fatalf("set should be defined once, got %d:\n%s", n, out)
	}
}

// TestRenderNftGroupsUnknownGroup 引用不存在的分组必须报错，不能渲染成
// 「没有源条件」（等于把定向拦截放大成全量拦截）。
func TestRenderNftGroupsUnknownGroup(t *testing.T) {
	rs := []Rule{{ID: 1, SrcGroups: []string{"已删除的组"}, Proto: "tcp", Action: "drop", Enabled: true}}
	if _, err := RenderNftGroups(rs, nil); err == nil {
		t.Fatal("expected error for unknown group")
	} else if !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("error should mention missing group: %v", err)
	}
}

// TestRenderNftGroupsRejectsMACGroup ACL 源匹配是 `ip saddr`，MAC 分组不适用。
func TestRenderNftGroupsRejectsMACGroup(t *testing.T) {
	groups := []netgroup.Group{{ID: "mac_1", Name: "打印机", Kind: netgroup.KindMAC, Items: []string{"aa:bb:cc:dd:ee:ff"}}}
	rs := []Rule{{ID: 1, SrcGroups: []string{"打印机"}, Proto: "tcp", Action: "drop", Enabled: true}}
	if _, err := RenderNftGroups(rs, groups); err == nil {
		t.Fatal("expected error for mac group")
	}
}

// TestRenderNftGroupsEmptyGroup 空分组展开后没有源条件，必须报错。
func TestRenderNftGroupsEmptyGroup(t *testing.T) {
	groups := []netgroup.Group{ipGroup("空组")}
	rs := []Rule{{ID: 1, SrcGroups: []string{"空组"}, Proto: "tcp", Action: "drop", Enabled: true}}
	if _, err := RenderNftGroups(rs, groups); err == nil {
		t.Fatal("expected error for empty group")
	}
}

// TestRenderNftGroupsRejectsIPv6Item ACL 源匹配写的是 ip saddr（IPv4），
// 混入 IPv6 会让匹配静默失效。
func TestRenderNftGroupsRejectsIPv6Item(t *testing.T) {
	groups := []netgroup.Group{ipGroup("v6", "2001:db8::/32")}
	rs := []Rule{{ID: 1, SrcGroups: []string{"v6"}, Proto: "tcp", Action: "drop", Enabled: true}}
	if _, err := RenderNftGroups(rs, groups); err == nil {
		t.Fatal("expected error for ipv6 item")
	}
}

// TestRenderNftGroupsDisabledRuleHasNoSet 未启用的规则不渲染，也不该留下集合。
func TestRenderNftGroupsDisabledRuleHasNoSet(t *testing.T) {
	groups := []netgroup.Group{ipGroup("办公网段", "192.168.10.0/24")}
	rs := []Rule{
		{ID: 1, SrcGroups: []string{"办公网段"}, Proto: "tcp", Action: "drop", Enabled: false},
		{ID: 2, Proto: "tcp", DstPort: 22, Action: "accept", Enabled: true},
	}
	out, err := RenderNftGroups(rs, groups)
	if err != nil {
		t.Fatalf("RenderNftGroups: %v", err)
	}
	if strings.Contains(out, "type ipv4_addr") {
		t.Fatalf("disabled rule should not define a set:\n%s", out)
	}
}

// TestValidateGroupRefs 多分组 / 与 src_ip 同填 在 Validate 阶段就拒。
func TestValidateGroupRefs(t *testing.T) {
	cases := []struct {
		name    string
		rule    Rule
		wantErr bool
	}{
		{"ok one group", Rule{SrcGroups: []string{"办公网段"}, Proto: "tcp", Action: "drop"}, false},
		{"two groups", Rule{SrcGroups: []string{"a", "b"}, Proto: "tcp", Action: "drop"}, true},
		{"group plus src_ip", Rule{SrcGroups: []string{"a"}, SrcIP: "10.0.0.0/8", Proto: "tcp", Action: "drop"}, true},
		{"dup group", Rule{SrcGroups: []string{"a", "a"}, Proto: "tcp", Action: "drop"}, true},
		{"empty group name", Rule{SrcGroups: []string{" "}, Proto: "tcp", Action: "drop"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Validate([]Rule{c.rule})
			if c.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestApplyGroupsValidatesBeforeRunning 引用坏分组时一条 nft 命令都不该执行
// （半份规则集比不下发更难排查）。
func TestApplyGroupsValidatesBeforeRunning(t *testing.T) {
	r := &fakeRunner{}
	rs := []Rule{{ID: 1, SrcGroups: []string{"已删除的组"}, Proto: "tcp", Action: "drop", Enabled: true}}
	if err := ApplyGroups(r, rs, nil); err == nil {
		t.Fatal("expected group validation error")
	}
	if len(r.inputs) != 0 {
		t.Fatalf("expected no nft runs, got %d", len(r.inputs))
	}
}

// TestApplyGroupsRunsWithSet 正常路径：delete + apply 两次 stdin，脚本里有集合。
func TestApplyGroupsRunsWithSet(t *testing.T) {
	groups := []netgroup.Group{ipGroup("办公网段", "192.168.10.0/24")}
	r := &fakeRunner{out: "ok"}
	rs := []Rule{{ID: 1, SrcGroups: []string{"办公网段"}, Proto: "tcp", DstPort: 80, Action: "drop", Enabled: true}}
	if err := ApplyGroups(r, rs, groups); err != nil {
		t.Fatalf("ApplyGroups: %v", err)
	}
	if len(r.inputs) != 2 {
		t.Fatalf("expected 2 nft stdin runs, got %d", len(r.inputs))
	}
	if !strings.Contains(r.inputs[1], "type ipv4_addr") {
		t.Fatalf("apply stdin should contain the group set:\n%s", r.inputs[1])
	}
}

// TestGroupRefs 反向引用收集：去重、只取 SrcGroups。
func TestGroupRefs(t *testing.T) {
	rs := []Rule{
		{SrcGroups: []string{"办公网段", "机房"}},
		{SrcGroups: []string{"办公网段"}},
		{SrcGroups: nil},
	}
	got := strings.Join(GroupRefs(rs), ",")
	if got != "办公网段,机房" {
		t.Fatalf("GroupRefs = %q", got)
	}
}
