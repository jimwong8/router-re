package netgroup

import (
	"strings"
	"testing"
)

// TestIsRef 只有 `@group:` 前缀才算引用；裸 CIDR / 单 IP 永远不是。
func TestIsRef(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"10.0.0.0/8", false},
		{"192.168.1.1", false},
		{" ::1 ", false},
		{"@group:办公网段", true},
		{"  @group:办公网段  ", true},
		{"@group:", true}, // 前缀对但名字空 → IsRef 为真，ParseRef 报错
		{"@iface", false},
		{"@groupx:办公", false},
	}
	for _, c := range cases {
		if got := IsRef(c.in); got != c.want {
			t.Errorf("IsRef(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestParseRef 取名字、空名、超长、非引用。
func TestParseRef(t *testing.T) {
	name, err := ParseRef("@group:办公网段")
	if err != nil || name != "办公网段" {
		t.Fatalf("ParseRef = %q, %v", name, err)
	}
	// 名字两侧空白被裁掉（前端粘贴带空格是常见输入）。
	name, err = ParseRef("@group:  机房  ")
	if err != nil || name != "机房" {
		t.Fatalf("ParseRef trim = %q, %v", name, err)
	}
	if _, err := ParseRef("@group:   "); err == nil || !strings.Contains(err.Error(), "没有分组名") {
		t.Fatalf("empty name should fail with clear message, got %v", err)
	}
	if _, err := ParseRef("10.0.0.0/8"); err == nil {
		t.Fatal("non-ref should fail")
	}
	if _, err := ParseRef("@group:" + strings.Repeat("长", MaxNameLen+1)); err == nil {
		t.Fatal("overlong name should fail")
	}
}

// TestParseField 三种形态：空 / 字面地址列表 / 分组引用；以及各种歧义写法。
func TestParseField(t *testing.T) {
	f, err := ParseField("")
	if err != nil || f.IsRef() || len(f.Literals) != 0 {
		t.Fatalf("empty field = %+v, %v", f, err)
	}

	f, err = ParseField("10.0.0.0/8, 192.168.1.1 ,10.0.0.0/8")
	if err != nil {
		t.Fatalf("literal list: %v", err)
	}
	if f.IsRef() || strings.Join(f.Literals, "|") != "10.0.0.0/8|192.168.1.1" {
		t.Fatalf("literal list = %+v", f)
	}

	f, err = ParseField("@group:办公网段")
	if err != nil || !f.IsRef() || f.Group != "办公网段" {
		t.Fatalf("ref field = %+v, %v", f, err)
	}

	// 群引用与字面地址混写：拒绝（字段整体取值才叫引用）。
	if _, err := ParseField("10.0.0.1,@group:办公"); err == nil {
		t.Fatal("mixed literal+ref should fail")
	}
	// 组名里带逗号：有歧义，拒绝。
	if _, err := ParseField("@group:a,b"); err == nil {
		t.Fatal("comma in group name should fail")
	}
	// @ 开头但不是正确前缀：拒绝，且不能被当成地址放过。
	if _, err := ParseField("@iface"); err == nil || !strings.Contains(err.Error(), RefPrefix) {
		t.Fatalf("bad prefix should fail with hint, got %v", err)
	}
	// 非法地址。
	if _, err := ParseField("192.168.1.999"); err == nil {
		t.Fatal("invalid literal should fail")
	}
}

// TestCheckFieldEmptyGroup 空组：展开后没有任何条件，必须报错并带 FieldUsage。
func TestCheckFieldEmptyGroup(t *testing.T) {
	groups := []Group{{ID: GroupID(KindIP, "空组"), Name: "空组", Kind: KindIP}}
	f, _ := ParseField("@group:空组")
	_, usage, err := CheckField(f, groups, IPOnly, LiteralPredicate{Family: "ipv4", Interval: true}, "from", nil)
	if err == nil {
		t.Fatal("empty group must be rejected")
	}
	if !strings.Contains(err.Error(), "空") {
		t.Fatalf("error should mention empty group: %v", err)
	}
	if usage == nil || usage.Status != StatusResolved {
		t.Fatalf("usage should be resolved-but-empty, got %+v", usage)
	}
}

// TestCheckFieldWrongKind / missing / member predicate 失败整体拒绝。
func TestCheckFieldErrors(t *testing.T) {
	groups := []Group{
		{ID: "mac_1", Name: "打印机", Kind: KindMAC, Items: []string{"aa:bb:cc:dd:ee:ff"}},
		{ID: "ip_v6", Name: "v6", Kind: KindIP, Items: []string{"2001:db8::/32"}},
	}
	pred := LiteralPredicate{Family: "ipv4", Interval: true}

	f, _ := ParseField("@group:打印机")
	if _, _, err := CheckField(f, groups, IPOnly, pred, "src", nil); err == nil {
		t.Fatal("MAC group must be rejected for IP-only field")
	}

	f, _ = ParseField("@group:没有")
	if _, _, err := CheckField(f, groups, IPOnly, pred, "src", nil); err == nil {
		t.Fatal("missing group must be rejected")
	}

	// IPv6 成员在 IPv4-only 字段里：整条拒绝，而不是丢掉这个成员。
	f, _ = ParseField("@group:v6")
	if _, _, err := CheckField(f, groups, IPOnly, pred, "src", nil); err == nil {
		t.Fatal("IPv6 member must be rejected for IPv4-only field")
	}

	// 同一分组在 any 族字段里可用。
	if _, _, err := CheckField(f, groups, IPOnly, LiteralPredicate{Family: "any", Interval: true}, "src", nil); err != nil {
		t.Fatalf("IPv6 group should be OK for any-family field: %v", err)
	}
}

// TestCheckFieldInterval ip rule 要前缀：组里混入不合法条目时整体拒绝。
func TestExpandField(t *testing.T) {
	groups := []Group{{ID: GroupID(KindIP, "g"), Name: "g", Kind: KindIP, Items: []string{"10.0.0.5", "10.1.0.0/16"}}}
	f, _ := ParseField("@group:g")
	out, err := ExpandField(f, groups)
	if err != nil || strings.Join(out, "|") != "10.0.0.5|10.1.0.0/16" {
		t.Fatalf("ExpandField = %v, %v", out, err)
	}
	lit, _ := ParseField("1.1.1.1,2.2.2.2")
	out, err = ExpandField(lit, nil)
	if err != nil || strings.Join(out, "|") != "1.1.1.1|2.2.2.2" {
		t.Fatalf("ExpandField literal = %v, %v", out, err)
	}
}

// TestGlobalRefIssues 空组被引用 / 被引用但已不存在。
func TestGlobalRefIssues(t *testing.T) {
	groups := []Group{
		{Name: "空组", Kind: KindIP},
		{Name: "有成员", Kind: KindIP, Items: []string{"10.0.0.0/8"}},
	}
	refs := map[string][]string{
		"空组":  {"防火墙规则"},
		"有成员": {"策略路由规则", "终端限速"},
		"已删掉": {"终端限速"},
	}
	issues := GlobalRefIssues(refs, groups)
	joined := strings.Join(issues, "\n")
	if !strings.Contains(joined, "空组") || !strings.Contains(joined, "防火墙规则") {
		t.Fatalf("empty referenced group not reported: %v", issues)
	}
	if !strings.Contains(joined, "已删掉") || !strings.Contains(joined, "不存在") {
		t.Fatalf("dangling ref not reported: %v", issues)
	}
	for _, s := range issues {
		if strings.Contains(s, "有成员") {
			t.Fatalf("healthy group must not be reported: %s", s)
		}
	}
}
