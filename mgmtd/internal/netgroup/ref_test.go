package netgroup

import (
	"strings"
	"testing"
)

func refIPGroup(name string, items ...string) Group {
	return Group{ID: GroupID(KindIP, name), Name: name, Kind: KindIP, Items: items}
}

// TestResolveRefs 解析出成员数与成员列表；可按 ID 引用。
func TestResolveRefs(t *testing.T) {
	groups := []Group{refIPGroup("办公网段", "192.168.10.0/24", "10.1.1.5")}
	for _, ref := range []string{"办公网段", GroupID(KindIP, "办公网段")} {
		res := ResolveRefs(groups, []string{ref}, IPOnly)
		if len(res) != 1 || res[0].Status != StatusResolved {
			t.Fatalf("ref %q: %+v", ref, res)
		}
		if res[0].MemberCount != 2 {
			t.Fatalf("ref %q member count = %d", ref, res[0].MemberCount)
		}
	}
}

// TestResolveRefsWrongKind MAC 分组不能当 IP 引用。
func TestResolveRefsWrongKind(t *testing.T) {
	groups := []Group{{ID: "mac_1", Name: "打印机", Kind: KindMAC, Items: []string{"aa:bb:cc:dd:ee:ff"}}}
	res := ResolveRefs(groups, []string{"打印机"}, IPOnly)
	if res[0].Status != StatusWrongKind || res[0].Err() == nil {
		t.Fatalf("expected wrong_kind, got %+v", res[0])
	}
	// IPOrMAC 接受 MAC 分组
	res = ResolveRefs(groups, []string{"打印机"}, IPOrMAC)
	if res[0].Status != StatusResolved || res[0].MemberCount != 1 {
		t.Fatalf("IPOrMAC should accept mac group, got %+v", res[0])
	}
}

// TestResolveRefsMissing 未知分组是 missing，不是空展开。
func TestResolveRefsMissing(t *testing.T) {
	res := ResolveRefs(nil, []string{"没有"}, IPOnly)
	if res[0].Status != StatusGroupMissing || !strings.Contains(res[0].Err().Error(), "不存在") {
		t.Fatalf("expected missing, got %+v", res[0])
	}
}

// TestCheckRefsEmptyGroup 空分组展开后没有筛选条件，必须拒绝。
func TestCheckRefsEmptyGroup(t *testing.T) {
	if err := CheckRefs([]Group{refIPGroup("空组")}, []string{"空组"}, IPOnly); err == nil {
		t.Fatal("expected error for empty group")
	}
}

// TestValidateRefNames 空名 / 超长 / 重复。
func TestValidateRefNames(t *testing.T) {
	if err := ValidateRefNames([]string{"a", "b"}, "src_groups"); err != nil {
		t.Fatalf("valid refs rejected: %v", err)
	}
	if err := ValidateRefNames([]string{"", "a"}, "src_groups"); err == nil {
		t.Fatal("empty name should fail")
	}
	if err := ValidateRefNames([]string{"a", "a"}, "src_groups"); err == nil {
		t.Fatal("duplicate should fail")
	}
	long := strings.Repeat("长", MaxNameLen+1)
	if err := ValidateRefNames([]string{long}, "src_groups"); err == nil {
		t.Fatal("overlong name should fail")
	}
}

// TestCollectRefs 同一分组被多处引用时，引用方全部记录、去重。
func TestCollectRefs(t *testing.T) {
	got := CollectRefs(
		Ref{Owner: "ACL 规则", Names: []string{"办公网段", "机房"}},
		Ref{Owner: "终端限速", Names: []string{"办公网段"}},
		Ref{Owner: "ACL 规则", Names: []string{"办公网段"}},
	)
	if strings.Join(got["办公网段"], ",") != "ACL 规则,终端限速" {
		t.Fatalf("collect = %+v", got)
	}
	if strings.Join(got["机房"], ",") != "ACL 规则" {
		t.Fatalf("collect = %+v", got)
	}
}
