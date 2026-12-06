package dhcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// reclaimRunner 记录被调用的命令并可选返回失败，用于验证 ip neigh del 的调用。
// 与 apply_test.go 的 fakeRunner 区分命名，避免同包重复声明。
type reclaimRunner struct {
	calls [][]string
	fail  bool
}

func (f *reclaimRunner) Run(name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if f.fail {
		return "", os.ErrPermission
	}
	return "", nil
}

func (f *reclaimRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

func TestLeaseState(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		expiry int64
		want   string
	}{
		{0, LeaseStateInfinite},
		{-5, LeaseStateInfinite},
		{1_700_000_001, LeaseStateActive},
		{1_700_000_000, LeaseStateExpired},
		{1_699_000_000, LeaseStateExpired},
	}
	for _, c := range cases {
		if got := LeaseState(c.expiry, now); got != c.want {
			t.Errorf("LeaseState(%d) = %q, want %q", c.expiry, got, c.want)
		}
	}
}

func TestEnrichLeasesSetsState(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	leases := []Lease{
		{Expiry: 1_700_003_600},
		{Expiry: 1_699_999_000},
		{Expiry: 0},
	}
	got := enrichLeases(leases, nil, nil, now)
	if got[0].State != LeaseStateActive {
		t.Errorf("lease0 state = %q", got[0].State)
	}
	if got[1].State != LeaseStateExpired {
		t.Errorf("lease1 state = %q", got[1].State)
	}
	if got[2].State != LeaseStateInfinite {
		t.Errorf("lease2 state = %q", got[2].State)
	}
	// remaining 仍按旧语义：过期/无限都 0，进行中给秒数。
	if got[0].RemainingSec != 3600 || got[1].RemainingSec != 0 || got[2].RemainingSec != 0 {
		t.Errorf("remaining changed unexpectedly: %+v", got)
	}
}

func TestReclaimLeaseRemovesLineAndNeigh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dnsmasq.leases")
	content := strings.Join([]string{
		"1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv *",
		"1700000100 aa:bb:cc:dd:ee:02 192.168.1.102 pc *",
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	r := &reclaimRunner{}
	res, err := ReclaimLease(path, "AA-BB-CC-DD-EE-01", "192.168.1.101", r)
	if err != nil {
		t.Fatalf("ReclaimLease: %v", err)
	}
	if !res.LeaseRemoved || !res.NeighRemoved {
		t.Fatalf("result = %+v", res)
	}
	if res.ForcedRenew {
		t.Errorf("ForcedRenew must stay false (dnsmasq has no DHCPFORCERENEW)")
	}
	if !strings.Contains(res.Note, "DHCPFORCERENEW") {
		t.Errorf("note should disclose no force-renew: %q", res.Note)
	}
	// 文件里应只剩第二条。
	b, _ := os.ReadFile(path)
	got := string(b)
	if strings.Contains(got, "192.168.1.101") {
		t.Errorf("removed line still present:\n%s", got)
	}
	if !strings.Contains(got, "192.168.1.102") {
		t.Errorf("kept line lost:\n%s", got)
	}
	// ip neigh del 192.168.1.101 应被调用。
	if len(r.calls) == 0 || r.calls[0][0] != "ip" || r.calls[0][1] != "neigh" || r.calls[0][2] != "del" {
		t.Errorf("expected ip neigh del, got %v", r.calls)
	}
}

func TestReclaimLeaseIPPrimaryThenMAC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "l.txt")
	os.WriteFile(path, []byte("1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv *\n"), 0644)
	// IP 给了错的，但 MAC 对：IP 优先命中失败 → 不应误删别的行；这里同 IP 不匹配，
	// 而 MAC 只在 IP 为空时兜底。传空 IP 时才按 MAC。
	res, err := ReclaimLease(path, "aa:bb:cc:dd:ee:01", "", &reclaimRunner{})
	if err != nil || !res.LeaseRemoved {
		t.Fatalf("MAC fallback reclaim failed: %+v %v", res, err)
	}
	if res.IP != "192.168.1.101" {
		t.Errorf("IP should be backfilled from line, got %q", res.IP)
	}
}

func TestReclaimLeaseNotFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "l.txt")
	os.WriteFile(path, []byte("1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv *\n"), 0644)
	res, err := ReclaimLease(path, "aa:bb:cc:dd:ee:09", "192.168.1.99", &reclaimRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if res.LeaseRemoved {
		t.Errorf("should not claim removal: %+v", res)
	}
	if !strings.Contains(res.Note, "未找到") {
		t.Errorf("note = %q", res.Note)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "192.168.1.101") {
		t.Errorf("file must be untouched on miss")
	}
}

func TestReclaimLeaseMissingFile(t *testing.T) {
	res, err := ReclaimLease(filepath.Join(t.TempDir(), "nope"), "aa:bb:cc:dd:ee:01", "1.2.3.4", &reclaimRunner{})
	if err != nil {
		t.Fatalf("missing file should be nil err, got %v", err)
	}
	if res.LeaseRemoved {
		t.Errorf("nothing to remove")
	}
}

func TestReclaimLeaseNeighFailsStillRemovesLease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "l.txt")
	os.WriteFile(path, []byte("1700000090 aa:bb:cc:dd:ee:01 192.168.1.101 tv *\n"), 0644)
	res, err := ReclaimLease(path, "aa:bb:cc:dd:ee:01", "192.168.1.101", &reclaimRunner{fail: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.LeaseRemoved {
		t.Errorf("lease must be removed even if neigh fails")
	}
	if res.NeighRemoved {
		t.Errorf("neigh should report failure")
	}
}

func TestBuildStaticFromLease(t *testing.T) {
	sl, err := BuildStaticFromLease("AA:BB:CC:DD:EE:01", "192.168.1.101", "tv box #1")
	if err != nil {
		t.Fatal(err)
	}
	if sl.MAC != "aa:bb:cc:dd:ee:01" {
		t.Errorf("mac normalize = %q", sl.MAC)
	}
	if sl.IP != "192.168.1.101" {
		t.Errorf("ip = %q", sl.IP)
	}
	// 空格/井号被清掉：tvbox1
	if sl.Hostname != "tvbox1" {
		t.Errorf("hostname sanitize = %q", sl.Hostname)
	}
}

func TestBuildStaticFromLeaseRejectsBadInput(t *testing.T) {
	if _, err := BuildStaticFromLease("not-a-mac", "192.168.1.1", ""); err == nil {
		t.Errorf("bad mac should error")
	}
	if _, err := BuildStaticFromLease("aa:bb:cc:dd:ee:01", "bad-ip", ""); err == nil {
		t.Errorf("bad ip should error")
	}
}

func TestSanitizeDHCPHostname(t *testing.T) {
	if got := sanitizeDHCPHostname("-中文abc-"); got != "abc" {
		t.Errorf("got %q", got)
	}
}

var _ execx.Runner = (*reclaimRunner)(nil)
