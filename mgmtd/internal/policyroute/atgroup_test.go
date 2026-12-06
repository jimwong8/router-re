package policyroute

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

func prGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindIP, name), Name: name, Kind: netgroup.KindIP, Items: items}
}

// TestNormalizeRulesAtGroup 字段里的 `@group:` 归一化成 from_groups，展开成前缀。
func TestNormalizeRulesAtGroup(t *testing.T) {
	groups := []netgroup.Group{prGroup("办公网段", "192.168.10.0/24", "10.1.1.5")}
	rules := []Rule{{Priority: 10, From: "@group:办公网段", Table: 100}}
	norm, warnings, err := NormalizeRules(rules, groups)
	if err != nil {
		t.Fatalf("NormalizeRules: %v", err)
	}
	// 落盘形态只含组名，From 必须被清空（否则下次读回来会把组名当地址）。
	if norm[0].From != "" || len(norm[0].FromGroups) != 1 || norm[0].FromGroups[0] != "办公网段" {
		t.Fatalf("normalized = %+v", norm[0])
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "2 个网段") {
		t.Fatalf("warnings = %v", warnings)
	}
	// 展开：单 IP 补 /32。
	ps, err := ExpandGroups(norm, groups)
	if err != nil {
		t.Fatalf("ExpandGroups: %v", err)
	}
	if strings.Join(ps[0].SrcCIDRs, "|") != "192.168.10.0/24|10.1.1.5/32" {
		t.Fatalf("SrcCIDRs = %v", ps[0].SrcCIDRs)
	}
}

// TestExpandGroupsAtGroupDirectly ExpandGroups 自己也认 `@group:`（保存路径直接调它）。
func TestExpandGroupsAtGroupDirectly(t *testing.T) {
	groups := []netgroup.Group{prGroup("办公", "10.0.0.0/8")}
	ps, err := ExpandGroups([]Rule{{Priority: 10, To: "@group:办公", Table: 100}}, groups)
	if err != nil {
		t.Fatalf("ExpandGroups: %v", err)
	}
	if strings.Join(ps[0].DstCIDRs, "|") != "10.0.0.0/8" {
		t.Fatalf("DstCIDRs = %v", ps[0].DstCIDRs)
	}
}

// TestExpandGroupsWithWarnings 带 warning 的展开（GET 预览路径用）。
func TestExpandGroupsWithWarnings(t *testing.T) {
	groups := []netgroup.Group{prGroup("办公", "10.0.0.0/8", "10.2.0.0/16")}
	ps, warnings, err := ExpandGroupsWithWarnings([]Rule{{Priority: 10, From: "@group:办公", Table: 100}}, groups)
	if err != nil {
		t.Fatalf("ExpandGroupsWithWarnings: %v", err)
	}
	var _ []portmap.Policy = ps
	if len(warnings) != 1 || !strings.Contains(warnings[0], "2 个网段") {
		t.Fatalf("warnings = %v", warnings)
	}
}

// TestEmptyGroupPolicyRoute 空组展开后没有源条件 → 拒绝（不会静默变成「全部源」）。
func TestEmptyGroupPolicyRoute(t *testing.T) {
	groups := []netgroup.Group{prGroup("空组")}
	rules := []Rule{{Priority: 10, From: "@group:空组", Table: 100}}
	if _, _, err := NormalizeRules(rules, groups); err == nil {
		t.Fatal("empty group must be rejected")
	} else if !strings.Contains(err.Error(), "空") {
		t.Fatalf("error should mention empty group: %v", err)
	}
	// 老字段写法同样要拦。
	rules = []Rule{{Priority: 10, FromGroups: []string{"空组"}, Table: 100}}
	if _, _, err := NormalizeRules(rules, groups); err == nil {
		t.Fatal("empty group via from_groups must be rejected")
	}
}

// TestMissingGroupPolicyRoute 组被删了 → 保存时报错。
func TestMissingGroupPolicyRoute(t *testing.T) {
	rules := []Rule{{Priority: 10, From: "@group:已删掉", Table: 100}}
	if _, _, err := NormalizeRules(rules, nil); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing group should fail with 不存在, got %v", err)
	}
}

// TestPolicyRouteMixedSides from 引用分组、to 是字面地址 → 拒绝（方向语义歧义）。
func TestPolicyRouteMixedSides(t *testing.T) {
	groups := []netgroup.Group{prGroup("办公", "10.0.0.0/8")}
	rules := []Rule{{Priority: 10, From: "@group:办公", To: "8.8.8.8", Table: 100}}
	if _, _, err := NormalizeRules(rules, groups); err == nil {
		t.Fatal("mixed ref+literal sides must be rejected")
	}
	// 两侧都引用分组是允许的。
	rules = []Rule{{Priority: 10, From: "@group:办公", To: "@group:办公", Table: 100}}
	if _, _, err := NormalizeRules(rules, groups); err != nil {
		t.Fatalf("both sides ref should be OK: %v", err)
	}
}

// TestPolicyRouteAtGroupAndLegacyField 同一侧同时写 `@group:` 与老字段 → 拒绝。
func TestPolicyRouteAtGroupAndLegacyField(t *testing.T) {
	groups := []netgroup.Group{prGroup("办公", "10.0.0.0/8")}
	rules := []Rule{{Priority: 10, From: "@group:办公", FromGroups: []string{"办公"}, Table: 100}}
	if _, _, err := NormalizeRules(rules, groups); err == nil {
		t.Fatal("at-group + from_groups on same side must be rejected")
	}
}

// TestPolicyRouteBareCIDRUnchanged 旧配置（裸 CIDR）行为不变：不产生 warning、不报错。
func TestPolicyRouteBareCIDRUnchanged(t *testing.T) {
	rules := []Rule{{Priority: 10, From: "10.0.0.0/8", Table: 100}}
	norm, warnings, err := NormalizeRules(rules, nil)
	if err != nil {
		t.Fatalf("bare CIDR should be untouched: %v", err)
	}
	if len(warnings) != 0 || norm[0].From != "10.0.0.0/8" {
		t.Fatalf("norm=%+v warnings=%v", norm[0], warnings)
	}
}

// TestValidateRuleBadAtPrefix `@iface` 不是引用也不是地址：明确拒绝并给正确写法。
func TestValidateRuleBadAtPrefix(t *testing.T) {
	r := Rule{Priority: 10, From: "@iface", Table: 100}
	err := ValidateRule(r)
	if err == nil || !strings.Contains(err.Error(), RefPrefix) {
		t.Fatalf("bad @ prefix should fail with hint, got %v", err)
	}
}
