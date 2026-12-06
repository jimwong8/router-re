package qos

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

func testIPGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindIP, name), Name: name, Kind: netgroup.KindIP, Items: items}
}

func testMACGroup(name string, items ...string) netgroup.Group {
	return netgroup.Group{ID: netgroup.GroupID(netgroup.KindMAC, name), Name: name, Kind: netgroup.KindMAC, Items: items}
}

// TestExpandLimitsPerMember 一条引用分组的限速展开成「每个成员一条」。
func TestExpandLimitsPerMember(t *testing.T) {
	groups := []netgroup.Group{testIPGroup("办公终端", "192.168.1.10", "192.168.1.11")}
	limits := []ClientLimit{{Groups: []string{"办公终端"}, DownloadKbps: 2000, Comment: "办公"}}
	out, err := ExpandLimits(limits, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 expanded limits, got %d: %+v", len(out), out)
	}
	if out[0].Selector != "ip:192.168.1.10" || out[1].Selector != "ip:192.168.1.11" {
		t.Fatalf("unexpected selectors: %+v", out)
	}
	for _, l := range out {
		if l.DownloadKbps != 2000 {
			t.Fatalf("rate not propagated: %+v", l)
		}
	}
	// 原规则不被就地改写：落盘的必须是组名。
	if len(limits[0].Groups) != 1 || limits[0].Selector != "" {
		t.Fatalf("input limit mutated: %+v", limits[0])
	}
}

// TestExpandLimitsKeepsSelector 手填 selector 与分组并存时两条都下发。
func TestExpandLimitsKeepsSelector(t *testing.T) {
	groups := []netgroup.Group{testIPGroup("组A", "10.0.0.5")}
	limits := []ClientLimit{{Selector: "ip:10.0.0.9", Groups: []string{"组A"}, DownloadKbps: 1000}}
	out, err := ExpandLimits(limits, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	if len(out) != 2 || out[0].Selector != "ip:10.0.0.9" || out[1].Selector != "ip:10.0.0.5" {
		t.Fatalf("unexpected expansion: %+v", out)
	}
}

// TestExpandLimitsMACGroup MAC 分组的成员变成 mac: 选择器。
func TestExpandLimitsMACGroup(t *testing.T) {
	groups := []netgroup.Group{testMACGroup("打印机", "AA:BB:CC:DD:EE:FF")}
	out, err := ExpandLimits([]ClientLimit{{Groups: []string{"打印机"}, DownloadKbps: 500}}, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	if out[0].Selector != "mac:aa:bb:cc:dd:ee:ff" {
		t.Fatalf("selector = %q", out[0].Selector)
	}
}

// TestExpandLimitsDedupes 两个分组共有的地址只下发一次（否则多占一个 mark 且后一条永不命中）。
func TestExpandLimitsDedupes(t *testing.T) {
	groups := []netgroup.Group{
		testIPGroup("A", "10.0.0.5"),
		testIPGroup("B", "10.0.0.5"),
	}
	out, err := ExpandLimits([]ClientLimit{{Groups: []string{"A", "B"}, DownloadKbps: 100}}, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected dedupe to 1, got %d: %+v", len(out), out)
	}
}

// TestExpandLimitsErrors 未知分组 / 空分组 / CIDR 条目 / 超上限 都要报错，而不是静默跳过。
func TestExpandLimitsErrors(t *testing.T) {
	bigItems := make([]string, 0, 255)
	for i := 0; i < 255; i++ {
		bigItems = append(bigItems, "10.0."+itoaTest(i/250)+"."+itoaTest(i%250))
	}
	cases := []struct {
		name   string
		groups []netgroup.Group
		limits []ClientLimit
		want   string
	}{
		{"unknown group", nil, []ClientLimit{{Groups: []string{"没有"}, DownloadKbps: 1}}, "不存在"},
		{"empty group", []netgroup.Group{testIPGroup("空")}, []ClientLimit{{Groups: []string{"空"}, DownloadKbps: 1}}, "空的"},
		{"cidr item", []netgroup.Group{testIPGroup("网段", "10.0.0.0/24")}, []ClientLimit{{Groups: []string{"网段"}, DownloadKbps: 1}}, "CIDR"},
		// mark 编号只有 8 位，254 条是硬上限：255 个成员的分组必须在入口拒绝。
		{"too many members", []netgroup.Group{testIPGroup("大组", bigItems...)}, []ClientLimit{{Groups: []string{"大组"}, DownloadKbps: 1}}, "超过上限"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ExpandLimits(c.limits, c.groups)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q should contain %q", err.Error(), c.want)
			}
		})
	}
}

// itoaTest 是测试里的小工具（避免为一行数字引入 strconv 依赖噪音）。
func itoaTest(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoaTest(n/10) + string(rune('0'+n%10))
}

// TestGroupRefsQoS 反向引用收集。
func TestGroupRefsQoS(t *testing.T) {
	limits := []ClientLimit{
		{Groups: []string{"办公终端", "打印机"}},
		{Groups: []string{"办公终端"}},
		{Selector: "ip:1.2.3.4"},
	}
	if got := strings.Join(GroupRefs(limits), ","); got != "办公终端,打印机" {
		t.Fatalf("GroupRefs = %q", got)
	}
}

// TestExpandedLimitsRender 展开后的规则能直接被现有 nft/tc 渲染承接
// （分组引用不会把渲染层弄崩）。
func TestExpandedLimitsRender(t *testing.T) {
	groups := []netgroup.Group{testIPGroup("办公终端", "192.168.1.10", "192.168.1.11")}
	expanded, err := ExpandLimits([]ClientLimit{{Groups: []string{"办公终端"}, DownloadKbps: 2000}}, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	nft, err := RenderClientMarkNft(expanded)
	if err != nil {
		t.Fatalf("RenderClientMarkNft: %v", err)
	}
	if !strings.Contains(nft, "ip saddr 192.168.1.10") || !strings.Contains(nft, "ip saddr 192.168.1.11") {
		t.Fatalf("nft missing expanded members:\n%s", nft)
	}
	cmds, err := RenderClientTcCommands(expanded, "eth0")
	if err != nil {
		t.Fatalf("RenderClientTcCommands: %v", err)
	}
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "classid 1:1 htb rate 2000kbit") || !strings.Contains(joined, "classid 1:2 htb rate 2000kbit") {
		t.Fatalf("tc missing per-member classes:\n%s", joined)
	}
}
