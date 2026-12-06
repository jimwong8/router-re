package policyroute

import (
	"strings"
	"testing"
)

func TestOverlapDifferentTableSameCIDR(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "192.168.10.0/24", Table: 100},
		{Priority: 200, From: "192.168.10.0/24", Table: 200},
	}
	w := DetectOverlaps(rs)
	if len(w) != 1 {
		t.Fatalf("want 1 warning, got %d: %+v", len(w), w)
	}
	if w[0].Field != "from" || w[0].Rule != 0 || w[0].Peer != 1 || w[0].Table != 100 || w[0].PeerTbl != 200 {
		t.Fatalf("bad warning: %+v", w[0])
	}
}

func TestOverlapSameTableNoWarning(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "192.168.10.0/24", Table: 100},
		{Priority: 200, From: "192.168.10.128/25", Table: 100},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("同表重叠不该提示：%+v", w)
	}
}

func TestOverlapNestedPrefix(t *testing.T) {
	// /16 包含 /24，交叠；但同表不提示 → 换个 table。
	rs := []Rule{
		{Priority: 100, From: "10.1.0.0/16", Table: 100},
		{Priority: 200, From: "10.1.5.0/24", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 1 {
		t.Fatalf("包含关系应判为重叠：%+v", w)
	}
}

func TestOverlapDisjointPrefixes(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "10.1.0.0/24", Table: 100},
		{Priority: 200, From: "10.2.0.0/24", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("不相交不该提示：%+v", w)
	}
}

func TestOverlapSingleIPInsideCIDR(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "192.168.1.50", Table: 100},
		{Priority: 200, From: "192.168.1.0/24", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 1 {
		t.Fatalf("单 IP 落在网段内应提示：%+v", w)
	}
}

func TestOverlapEmptyFromIsAny(t *testing.T) {
	// from 留空 = 任意源，必然覆盖另一条的 from。
	rs := []Rule{
		{Priority: 100, To: "8.8.8.8", Table: 100},
		{Priority: 200, From: "10.0.0.0/8", To: "8.8.8.8", Table: 200},
	}
	// 两条目的都是 8.8.8.8，from 维度也重叠：两个维度各一条，都成立。
	w := DetectOverlaps(rs)
	var from *OverlapWarning
	for i := range w {
		if w[i].Field == "from" {
			from = &w[i]
		}
	}
	if from == nil {
		t.Fatalf("want from overlap via any-source, got %+v", w)
	}
	if !strings.Contains(from.Message, "任意") {
		t.Fatalf("message 应说明任意：%q", w[0].Message)
	}
}

func TestOverlapBothDimsEmptySkipped(t *testing.T) {
	// 从/目的都空的两条规则（只靠 fwmark/iif 区分）：两个维度都是「任意」，
	// 不构成差异，不提示——否则每条规则都要报一遍，把真冲突淹没。
	rs := []Rule{
		{Priority: 100, FWMark: 0x10, Table: 100},
		{Priority: 200, FWMark: 0x20, Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("两维度都空时不该提示：%+v", w)
	}
}

func TestOverlapEmptyFromIsAnyAcrossDstOnlyRules(t *testing.T) {
	// 两条都只写了 to（from 留空 = 任意源）：from 维度恒交叠。这是真冲突——
	// priority 100 那条已经把全部源→8.8.8.8 的流量截走，后一条只在那一个
	// 目的上与之竞争。报出来，让用户自己判断优先级是否是想要的。
	rs := []Rule{
		{Priority: 100, To: "8.8.8.8", Table: 100},
		{Priority: 200, To: "8.8.8.8", Table: 200},
	}
	w := DetectOverlaps(rs)
	if len(w) != 1 || w[0].Field != "to" {
		t.Fatalf("want exactly one to warning, got %+v", w)
	}
}

func TestOverlapToDimension(t *testing.T) {
	rs := []Rule{
		{Priority: 100, To: "172.16.0.0/12", Table: 100},
		{Priority: 200, To: "172.20.1.0/24", Table: 200},
	}
	w := DetectOverlaps(rs)
	if len(w) != 1 || w[0].Field != "to" {
		t.Fatalf("want to-field overlap, got %+v", w)
	}
}

func TestOverlapMixedFamilyNoFalsePositive(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "10.0.0.0/8", Table: 100},
		{Priority: 200, From: "2001:db8::/32", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("v4 与 v6 不能判为重叠：%+v", w)
	}
}

func TestOverlapIPv6Nested(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "2001:db8::/32", Table: 100},
		{Priority: 200, From: "2001:db8:1::/48", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 1 {
		t.Fatalf("v6 包含关系应提示：%+v", w)
	}
}

func TestOverlapAdjacentPrefixesDoNotOverlap(t *testing.T) {
	rs := []Rule{
		{Priority: 100, From: "192.168.0.0/25", Table: 100},
		{Priority: 200, From: "192.168.0.128/25", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("相邻不重叠：%+v", w)
	}
}

func TestOverlapUnmaskedHostBits(t *testing.T) {
	// 10.0.0.5/24 实际是 10.0.0.0/24，必须按掩码后的前缀比较。
	rs := []Rule{
		{Priority: 100, From: "10.0.0.5/24", Table: 100},
		{Priority: 200, From: "10.0.0.200/25", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 1 {
		t.Fatalf("主机位非零的前缀也要正确判定：%+v", w)
	}
}

func TestOverlapOrderingMakesFirstRuleFirst(t *testing.T) {
	// 乱序输入：警告里的 Rule 必须是 priority 更小的那条（先匹配的）。
	rs := []Rule{
		{Priority: 500, From: "10.0.0.0/8", Table: 500},
		{Priority: 100, From: "10.1.0.0/16", Table: 100},
	}
	w := DetectOverlaps(rs)
	if len(w) != 1 {
		t.Fatalf("want 1, got %+v", w)
	}
	if w[0].Rule != 1 || w[0].Peer != 0 {
		t.Fatalf("较小 priority 应在前面（索引 1），got %+v", w[0])
	}
	if !strings.Contains(w[0].Message, "priority 100 先匹配") {
		t.Fatalf("message 应点名先匹配者：%q", w[0].Message)
	}
}

func TestOverlapInvalidCIDRIgnored(t *testing.T) {
	// 非法值由 ValidateRule 拒绝；这里只保证不 panic、不误报。
	rs := []Rule{
		{Priority: 100, From: "garbage", Table: 100},
		{Priority: 200, From: "10.0.0.0/8", Table: 200},
	}
	if w := DetectOverlaps(rs); len(w) != 0 {
		t.Fatalf("非法值不该产生提示：%+v", w)
	}
}
