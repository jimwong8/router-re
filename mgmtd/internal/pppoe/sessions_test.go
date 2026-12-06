package pppoe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// fakeRunner 只响应 ip / getconf，其余命令返回错误。
type fakeRunner struct {
	ipOut     string
	ipErr     error
	clkTck    string
	clkTckErr error
}

func (f fakeRunner) Run(name string, args ...string) (string, error) {
	switch name {
	case "ip":
		return f.ipOut, f.ipErr
	case "getconf":
		return f.clkTck, f.clkTckErr
	}
	return "", os.ErrNotExist
}

func (f fakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

// withTempProc 建一个最小的假 /proc：一个 pid=100 的进程 + 可选 pid 文件，
// 并把全局 procRoot / runDir 指向它。返回清理函数。
func withTempProc(t *testing.T, cmdline string, pidFileName, pidContents string) {
	t.Helper()
	root := t.TempDir()
	pdir := filepath.Join(root, "proc")
	rdir := filepath.Join(root, "run")
	pd := filepath.Join(pdir, "100")
	if err := os.MkdirAll(pd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pd, "cmdline"), []byte(cmdline), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if pidFileName != "" {
		if err := os.WriteFile(filepath.Join(rdir, pidFileName), []byte(pidContents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldProc, oldRun := procRoot, runDir
	procRoot, runDir = pdir, rdir
	t.Cleanup(func() { procRoot, runDir = oldProc, oldRun })
}

// 无 ppp 接口 → 空切片，不报错。
func TestSessionsNoIfaces(t *testing.T) {
	old := pppDirGen
	pppDirGen = func() []string { return nil }
	t.Cleanup(func() { pppDirGen = old })

	s, err := Sessions(fakeRunner{})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(s) != 0 {
		t.Fatalf("want empty, got %d", len(s))
	}
}

// 有接口时，从 ip -d addr 解析 IP / peer / 时长。
func TestSessionsFromIPAddr(t *testing.T) {
	oldIfaces, oldNow := pppDirGen, nowFn
	pppDirGen = func() []string { return []string{"ppp0"} }
	nowFn = func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { pppDirGen, nowFn = oldIfaces, oldNow })
	// 空 run 目录：没有 pid 文件 → PID 为空。
	withTempProc(t, "/usr/sbin/pppd\x00", "", "")

	// 真实形态：inet 10.0.0.2 peer 10.0.0.1/32 ... \  valid_lft forever ...
	out := "5: ppp0    inet 10.0.0.2 peer 10.0.0.1/32 scope global ppp0 \\       valid_lft forever preferred_lft forever\n"
	s, err := Sessions(fakeRunner{ipOut: out})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(s) != 1 {
		t.Fatalf("want 1 session, got %d: %+v", len(s), s)
	}
	got := s[0]
	if got.Iface != "ppp0" {
		t.Errorf("iface = %q, want ppp0", got.Iface)
	}
	if got.IP != "10.0.0.2" {
		t.Errorf("ip = %q, want 10.0.0.2", got.IP)
	}
	if got.Peer != "10.0.0.1" {
		t.Errorf("peer = %q, want 10.0.0.1", got.Peer)
	}
	// valid_lft forever → 时长 0；无 PID 时 StartTime 为空
	if got.UptimeSec != 0 {
		t.Errorf("uptime = %d, want 0 (forever)", got.UptimeSec)
	}
	if got.StartTime != "" {
		t.Errorf("start_time = %q, want empty", got.StartTime)
	}
}

// pppoe-server 拉起的 pppd：/run/ppp0.pid 指向它，PID 被采纳且备注不提"客户端"。
func TestSessionsServerPID(t *testing.T) {
	oldIfaces := pppDirGen
	t.Cleanup(func() { pppDirGen = oldIfaces })
	pppDirGen = func() []string { return []string{"ppp0"} }

	withTempProc(t, "/usr/sbin/pppd\x00pppoe-server\x00", "ppp0.pid", "100")

	out := "5: ppp0    inet 10.0.0.2 peer 10.0.0.1/32 scope global ppp0\n"
	s, _ := Sessions(fakeRunner{ipOut: out})
	if len(s) != 1 {
		t.Fatalf("want 1, got %d", len(s))
	}
	if s[0].PID != "100" {
		t.Errorf("pid = %q, want 100", s[0].PID)
	}
	if strings.Contains(s[0].Note, "WAN 拨号客户端") {
		t.Errorf("note should not flag client ppbd: %q", s[0].Note)
	}
}

// 本机 pppd 是 WAN 客户端（cmdline 不带 pppoe-server）时，接口在线照报，
// 但备注要说明它不是 pppoe-server 拉起的。
func TestSessionsClientPPPdNote(t *testing.T) {
	oldIfaces := pppDirGen
	t.Cleanup(func() { pppDirGen = oldIfaces })
	pppDirGen = func() []string { return []string{"ppp0"} }

	withTempProc(t, "/usr/sbin/pppd\x00call\x00router-re-net1\x00", "ppp0.pid", "100")

	out := "33: ppp0    inet 10.248.173.26 peer 10.248.128.1/32\n"
	s, _ := Sessions(fakeRunner{ipOut: out})
	if len(s) != 1 {
		t.Fatalf("want 1, got %d", len(s))
	}
	if s[0].PID != "100" {
		t.Errorf("pid = %q, want 100", s[0].PID)
	}
	if !strings.Contains(s[0].Note, "WAN 拨号客户端") {
		t.Errorf("note should flag client ppbd, got %q", s[0].Note)
	}
	if s[0].IP != "10.248.173.26" || s[0].Peer != "10.248.128.1" {
		t.Errorf("addr = %q/%q, want 10.248.173.26/10.248.128.1", s[0].IP, s[0].Peer)
	}
}

// valid_lft 数字时解析时长并推 StartTime。
func TestParseValidLft(t *testing.T) {
	cases := map[string]int64{
		"valid_lft forever preferred_lft forever":  0,
		"valid_lft 85511sec preferred_lft 2711sec": 85511,
		"no lft here": 0,
	}
	for in, want := range cases {
		if got := parseValidLft(in); got != want {
			t.Errorf("parseValidLft(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestStripCIDR(t *testing.T) {
	if got := stripCIDR("10.0.0.1/32"); got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
	if got := stripCIDR("10.0.0.1"); got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
}

func TestProcUptimeSecMissing(t *testing.T) {
	_, ok := procUptimeSec(fakeRunner{}, "999999")
	if ok {
		t.Fatal("expected false for missing pid")
	}
}

// procUptimeSec 用 btime + starttime/HZ 推墙钟时长（挂起导致 uptime 偏小的场景）。
func TestProcUptimeSecFromBtime(t *testing.T) {
	old := nowFn
	nowFn = func() time.Time { return time.Unix(1_000_100, 0) }
	t.Cleanup(func() { nowFn = old })

	root := t.TempDir()
	pd := filepath.Join(root, "100")
	if err := os.MkdirAll(pd, 0o755); err != nil {
		t.Fatal(err)
	}
	// /proc/pid/stat：comm 之后第一个字段是 state，starttime 是第 22 个整字段，
	// 即 comm 之后 0 基索引 19。组一个 starttime=10000 的最小行。
	fields := make([]string, 52)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[19] = "10000" // starttime → 10000/100 = 100s
	statLine := "100 (pppd) " + strings.Join(fields, " ") + "\n"
	if err := os.WriteFile(filepath.Join(pd, "stat"), []byte(statLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "stat"), []byte("cpu 0 0 0 0\nbtime 1000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldProc := procRoot
	procRoot = root
	t.Cleanup(func() { procRoot = oldProc })

	nowFn = func() time.Time { return time.Unix(1_000_150, 0) }
	age, ok := procUptimeSec(fakeRunner{clkTck: "100"}, "100")
	if !ok {
		t.Fatal("expected ok")
	}
	if age != 50 {
		t.Errorf("age = %d, want 50", age)
	}
}

var _ execx.Runner = fakeRunner{}
