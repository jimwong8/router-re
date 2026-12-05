package dhcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestEnrichLeasesRemainingAndStatic 验证派生字段：
// 未过期 → remaining_sec>0；已过期 → 0；静态 MAC（大小写/分隔符不同）→ is_static。
func TestEnrichLeasesRemainingAndStatic(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	leases := []Lease{
		{Expiry: 1_700_003_600, MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.101"},
		{Expiry: 1_699_999_000, MAC: "11:22:33:44:55:66", IP: "192.168.1.102"},
		{Expiry: 0, MAC: "aa:bb:cc:dd:ee:03", IP: "192.168.1.103"},
	}
	statics := []StaticLease{
		{MAC: "AA-BB-CC-DD-EE-01", IP: "192.168.1.50"},
	}
	ifaces := map[string]string{"aabbccddee01": "br-lan"}

	got := enrichLeases(leases, statics, ifaces, now)

	if got[0].RemainingSec != 3600 {
		t.Errorf("lease[0] remaining = %d, want 3600", got[0].RemainingSec)
	}
	if !got[0].IsStatic {
		t.Errorf("lease[0] should be static (MAC case/dash-insensitive)")
	}
	if got[0].Interface != "br-lan" {
		t.Errorf("lease[0] iface = %q, want br-lan", got[0].Interface)
	}
	if got[1].RemainingSec != 0 {
		t.Errorf("lease[1] expired remaining = %d, want 0", got[1].RemainingSec)
	}
	if got[1].IsStatic {
		t.Errorf("lease[1] should be dynamic")
	}
	if got[1].Interface != "" {
		t.Errorf("lease[1] iface = %q, want empty (unknown must stay empty)", got[1].Interface)
	}
	if got[2].RemainingSec != 0 {
		t.Errorf("lease[2] expiry=0 remaining = %d, want 0", got[2].RemainingSec)
	}
}

// TestLeasesReadsTempFile 用临时租约文件走完整 Leases() 路径，验证
// LeasesPath/Now 注入生效，且 is_static 来自静态租约集合。
func TestLeasesReadsTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dnsmasq.leases")
	now := int64(1_700_000_000)
	content := strings.Join([]string{
		"1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv boxid",
		"1699999000 aa:bb:cc:dd:ee:02 192.168.1.102 * boxid2",
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	a := &Applier{LeasesPath: path, Now: func() time.Time { return time.Unix(now, 0) }}
	got, err := a.Leases(StaticLease{MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50"})
	if err != nil {
		t.Fatalf("Leases: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d leases", len(got))
	}
	if got[0].RemainingSec != 90 || !got[0].IsStatic || got[0].Hostname != "tv" {
		t.Errorf("lease[0] = %+v", got[0])
	}
	if got[1].RemainingSec != 0 || got[1].IsStatic || got[1].Hostname != "" {
		t.Errorf("lease[1] = %+v", got[1])
	}
}

func TestLeasesMissingFileEmpty(t *testing.T) {
	a := &Applier{LeasesPath: filepath.Join(t.TempDir(), "nope.leases")}
	got, err := a.Leases()
	if err != nil || len(got) != 0 {
		t.Fatalf("want empty+nil, got %v, %v", got, err)
	}
}

func TestParseNeigh(t *testing.T) {
	out := `10.0.0.5 dev br-lan lladdr aa:BB:cc:dd:ee:01 REACHABLE
10.0.0.6 dev br-lan  FAILED
10.0.0.7 dev eth0 lladdr 11:22:33:44:55:66 STALE`
	m := parseNeigh(out)
	if m["aabbccddee01"] != "br-lan" {
		t.Errorf("br-lan entry missing: %v", m)
	}
	if m["112233445566"] != "eth0" {
		t.Errorf("eth0 entry missing: %v", m)
	}
	if len(m) != 2 {
		t.Errorf("FAILED line should be skipped, got %v", m)
	}
}

func TestParseARP(t *testing.T) {
	out := `IP address       HW type     Flags       HW address            Mask     Device
192.168.1.10     0x1         0x2         AA:BB:CC:DD:EE:FF     *        br-lan
192.168.1.11     0x1         0x0         00:00:00:00:00:00     *        br-lan`
	m := parseARP(out)
	if m["aabbccddeeff"] != "br-lan" {
		t.Errorf("parseARP = %v", m)
	}
	if len(m) != 1 {
		t.Errorf("zero MAC should be skipped, got %v", m)
	}
}

func TestBackupLeasesAndNoRestoreWhenPresent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.leases")
	bak := filepath.Join(dir, "sub", "leases.bak")
	if err := os.WriteFile(src, []byte("1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv *\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ok, err := BackupLeases(src, bak)
	if err != nil || !ok {
		t.Fatalf("BackupLeases = %v, %v", ok, err)
	}
	b, err := os.ReadFile(bak)
	if err != nil || !strings.Contains(string(b), "192.168.1.101") {
		t.Fatalf("backup content: %q, err=%v", b, err)
	}
	// src 存在时回灌必须拒绝
	restored, reason, err := RestoreLeasesIfMissing(src, bak)
	if err != nil || restored || reason != "leases file exists" {
		t.Fatalf("restore should refuse: %v %q %v", restored, reason, err)
	}
	// 删掉 src 后回灌应生效
	os.Remove(src)
	restored, _, err = RestoreLeasesIfMissing(src, bak)
	if err != nil || !restored {
		t.Fatalf("restore should happen: %v %v", restored, err)
	}
}

func TestBackupLeasesMissingSource(t *testing.T) {
	dir := t.TempDir()
	ok, err := BackupLeases(filepath.Join(dir, "none"), filepath.Join(dir, "b.bak"))
	if err != nil || ok {
		t.Fatalf("missing source should be (false,nil), got %v %v", ok, err)
	}
}
