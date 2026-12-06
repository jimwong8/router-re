package qos

import (
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// TestGroupKindsIsIPOrMAC 终端限速允许 IP 与 MAC 分组（`ip saddr` / `ether saddr`）。
func TestGroupKindsIsIPOrMAC(t *testing.T) {
	if !GroupKinds.Allows(netgroup.KindIP) || !GroupKinds.Allows(netgroup.KindMAC) {
		t.Fatalf("GroupKinds must allow IP and MAC, got %+v", GroupKinds)
	}
	// 终端分组是 MAC/IP/主机名混合条目，不能保证落成单一选择器。
	if GroupKinds.Allows(netgroup.KindTerminal) {
		t.Fatal("terminal group must not be allowed for client limits")
	}
}

// TestEmptyGroupClientLimitRejected 空组：展开后没有任何选择器，必须报错。
//
// 这是最危险的失败模式：一条「限速 2M」的规则看起来在，实际一个成员都没匹配到，
// 终端照常跑满带宽而界面上显示已限速。
func TestEmptyGroupClientLimitRejected(t *testing.T) {
	groups := []netgroup.Group{testIPGroup("空组")}
	limits := []ClientLimit{{Groups: []string{"空组"}, DownloadKbps: 2000}}
	if _, err := ExpandLimits(limits, groups); err == nil {
		t.Fatal("empty group must be rejected")
	}
}

// TestMissingGroupClientLimitRejected 组被删：保存时报错，不下发半份配置。
func TestMissingGroupClientLimitRejected(t *testing.T) {
	limits := []ClientLimit{{Groups: []string{"已删掉"}, DownloadKbps: 2000}}
	if _, err := ExpandLimits(limits, nil); err == nil {
		t.Fatal("missing group must be rejected")
	}
}

// TestMACGroupKindCheckGroupSharing 同一 MAC 分组里的终端，展开后每个 MAC 一条。
func TestMACGroupKindCheckGroupSharing(t *testing.T) {
	groups := []netgroup.Group{testMACGroup("打印机", "AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:01")}
	out, err := ExpandLimits([]ClientLimit{{Groups: []string{"打印机"}, DownloadKbps: 500}}, groups)
	if err != nil {
		t.Fatalf("ExpandLimits: %v", err)
	}
	if len(out) != 2 || out[0].Selector != "mac:aa:bb:cc:dd:ee:ff" {
		t.Fatalf("unexpected expansion: %+v", out)
	}
}
