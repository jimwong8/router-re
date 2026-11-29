package technitium

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type systemDNSFakeRunner struct {
	calls            []string
	failRestart      bool
	inactiveResolved bool
}

func (f *systemDNSFakeRunner) Run(name string, args ...string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if name == "systemctl" && len(args) >= 2 && args[0] == "is-active" {
		if f.inactiveResolved {
			return "inactive", nil
		}
		return "active", nil
	}
	if f.failRestart && name == "systemctl" && len(args) >= 2 && args[0] == "restart" {
		return "", errors.New("simulated restart failure")
	}
	return "ok", nil
}

func (f *systemDNSFakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

func newTestSystemDNSManager(t *testing.T) (*SystemDNSManager, *systemDNSFakeRunner, string, string) {
	t.Helper()
	dir := t.TempDir()
	resolv := filepath.Join(dir, "resolv.conf")
	state := filepath.Join(dir, "state")
	dropIn := filepath.Join(dir, "resolved.conf.d", "technitium.conf")
	installerBak := filepath.Join(dir, "installer-resolv.conf.bak")
	r := &systemDNSFakeRunner{}
	return &SystemDNSManager{
		Runner:              r,
		ResolvConfPath:      resolv,
		StateDir:            state,
		ResolvedDropInPath:  dropIn,
		InstallerBackupPath: installerBak,
		ProbeSystem:         func(context.Context) error { return nil },
	}, r, resolv, installerBak
}

func TestDefaultSystemDNSDisabled(t *testing.T) {
	if Default().SystemDNSEnabled {
		t.Fatal("系统主 DNS 接管必须默认关闭")
	}
}

func TestIsLocalBaseURL(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:5380", "http://localhost:5380", "http://[::1]:5380"} {
		if !IsLocalBaseURL(raw) {
			t.Fatalf("应识别为本机地址: %s", raw)
		}
	}
	for _, raw := range []string{"http://10.100.1.132:5380", "http://111.230.148.230:16888", "file://localhost/etc/passwd", "ftp://127.0.0.1/dns", "not a url"} {
		if IsLocalBaseURL(raw) {
			t.Fatalf("不应识别为本机地址: %s", raw)
		}
	}
}

func TestValidateNoLocalForwarders(t *testing.T) {
	local := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.100.1.132"), net.ParseIP("::1")}
	for _, f := range []string{"127.0.0.1", "127.0.0.1:53", "::1", "[::1]:53", "10.100.1.132", "10.100.1.132:5353", "0.0.0.0", "dns.example.com", "1.2.3.4:abc", "1.2.3.4:0", "1.2.3.4:65536"} {
		if err := ValidateNoLocalForwarders([]string{f}, local); err == nil {
			t.Fatalf("应拒绝危险/非法转发器: %s", f)
		}
	}
	if err := ValidateNoLocalForwarders([]string{"223.5.5.5", "119.29.29.29:53", "2001:4860:4860::8888"}, local); err != nil {
		t.Fatalf("合法上游不应被拒绝: %v", err)
	}
}

func TestPreflightErrorNilSafe(t *testing.T) {
	var e *PreflightError
	if e.Error() == "" {
		t.Fatal("nil PreflightError 应返回非空错误文案")
	}
	if (&PreflightError{}).Error() == "" {
		t.Fatal("空 Err 的 PreflightError 应返回非空错误文案")
	}
}

func TestNewSystemDNSManagerReplacesTypedNilRunner(t *testing.T) {
	var r *systemDNSFakeRunner
	m := NewSystemDNSManager(r)
	if runnerIsNil(m.Runner) {
		t.Fatal("typed-nil runner 应被替换为 DefaultRunner")
	}
}

func TestRenderTakeoverReplacesAllNameservers(t *testing.T) {
	original := []byte("# original\nsearch example.test\nnameserver 180.184.2.2\nnameserver 8.8.8.8\noptions timeout:2 attempts:1\n")
	got := string(RenderTakeover(original))
	if strings.Count(got, "nameserver ") != 1 || !strings.Contains(got, "nameserver 127.0.0.1") {
		t.Fatalf("接管后必须只有一个 nameserver 127.0.0.1:\n%s", got)
	}
	if !strings.Contains(got, "search example.test") || !strings.Contains(got, "options timeout:2 attempts:1") {
		t.Fatalf("应保留 search/options:\n%s", got)
	}
	if strings.Contains(got, "180.184.2.2") || strings.Contains(got, "8.8.8.8") {
		t.Fatalf("旧 nameserver 未清除:\n%s", got)
	}
}

func TestSystemDNSEnableDisableRoundTrip(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	original := []byte("# PVE\nsearch taila1fc66.ts.net\nnameserver 180.184.2.2\noptions timeout:2\n")
	if err := os.WriteFile(resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := m.SetEnabled(context.Background(), true, nil)
	if err != nil {
		t.Fatalf("接管失败: %v", err)
	}
	if !st.Active || st.Mode != resolverModeFile || !st.OriginalAvailable {
		t.Fatalf("接管状态不正确: %+v", st)
	}
	got, _ := os.ReadFile(resolv)
	if !isFullTakeover(got) {
		t.Fatalf("接管后 resolv.conf 不正确:\n%s", got)
	}
	backup, err := os.ReadFile(m.originalPath())
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatalf("原配置备份不正确: err=%v\n%s", err, backup)
	}

	st, err = m.SetEnabled(context.Background(), false, nil)
	if err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if st.Active {
		t.Fatalf("回滚后仍处于接管: %+v", st)
	}
	got, _ = os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("回滚后 resolv.conf 不等于原文件:\n%s", got)
	}
}

func TestSystemDNSEnableProbeFailureRollsBack(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	original := []byte("nameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	m.ProbeSystem = func(context.Context) error { return errors.New("simulated DNS failure") }

	if _, err := m.SetEnabled(context.Background(), true, nil); err == nil {
		t.Fatal("探针失败必须返回错误")
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("探针失败后必须恢复原配置:\n%s", got)
	}
	st, _ := m.Status()
	if st.Active {
		t.Fatalf("探针失败后不能留下接管状态: %+v", st)
	}
}

func TestSystemDNSPreflightFailureDoesNotWrite(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	original := []byte("nameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	want := errors.New("forwarder points to self")
	_, err := m.SetEnabled(context.Background(), true, func(context.Context) error { return want })
	var pe *PreflightError
	if !errors.As(err, &pe) {
		t.Fatalf("应返回 PreflightError，实际 %v", err)
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("预检失败不应修改 resolv.conf:\n%s", got)
	}
	if _, err := os.Stat(m.originalPath()); !os.IsNotExist(err) {
		t.Fatalf("预检失败不应创建备份")
	}
}

func TestSystemDNSInstallerHijackCanBeRolledBack(t *testing.T) {
	m, _, resolv, installerBak := newTestSystemDNSManager(t)
	original := []byte("# --- BEGIN PVE ---\nsearch taila1fc66.ts.net\nnameserver 180.184.2.2\n# --- END PVE ---\n")
	if err := os.WriteFile(resolv, []byte("# Generated by Technitium DNS Server Installer\n\nnameserver 127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installerBak, original, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := m.SetEnabled(context.Background(), false, nil); err != nil {
		t.Fatalf("应从安装脚本备份恢复: %v", err)
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("未恢复到安装前配置:\n%s", got)
	}
}

func TestSystemDNSRejectsUnsupportedSymlink(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	target := filepath.Join(t.TempDir(), "nm-resolv.conf")
	if err := os.WriteFile(target, []byte("nameserver 180.184.2.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, resolv); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), true, nil); err == nil {
		t.Fatal("不支持的软链必须拒绝接管")
	}
	gotTarget, _ := os.Readlink(resolv)
	if gotTarget != target {
		t.Fatalf("软链被替换: %s", gotTarget)
	}
}

func TestSystemDNSResolvedModeRoundTrip(t *testing.T) {
	m, runner, resolv, _ := newTestSystemDNSManager(t)
	base := t.TempDir()
	stub := filepath.Join(base, "systemd", "resolve", "stub-resolv.conf")
	if err := os.MkdirAll(filepath.Dir(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stub, []byte("nameserver 127.0.0.53\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stub, resolv); err != nil {
		t.Fatal(err)
	}

	st, err := m.SetEnabled(context.Background(), true, nil)
	if err != nil {
		t.Fatalf("resolved 接管失败: %v", err)
	}
	if !st.Active || st.Mode != resolverModeSystemdResolved {
		t.Fatalf("resolved 状态不正确: %+v", st)
	}
	drop, err := os.ReadFile(m.ResolvedDropInPath)
	if err != nil || !bytes.Contains(drop, []byte("Domains=~.")) || !bytes.Contains(drop, []byte("DNS=127.0.0.1")) {
		t.Fatalf("resolved drop-in 不正确: err=%v\n%s", err, drop)
	}
	if !strings.Contains(strings.Join(runner.calls, "\n"), "systemctl restart systemd-resolved") {
		t.Fatalf("未重启 systemd-resolved: %v", runner.calls)
	}

	st, err = m.SetEnabled(context.Background(), false, nil)
	if err != nil {
		t.Fatalf("resolved 回滚失败: %v", err)
	}
	if st.Active {
		t.Fatalf("resolved 回滚后仍 active: %+v", st)
	}
	if _, err := os.Stat(m.ResolvedDropInPath); !os.IsNotExist(err) {
		t.Fatalf("回滚后 drop-in 未删除")
	}
}

func TestSystemDNSResolvedRollbackFailureIsReported(t *testing.T) {
	m, runner, resolv, _ := newTestSystemDNSManager(t)
	runner.failRestart = true
	base := t.TempDir()
	stub := filepath.Join(base, "systemd", "resolve", "stub-resolv.conf")
	if err := os.MkdirAll(filepath.Dir(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stub, []byte("nameserver 127.0.0.53\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stub, resolv); err != nil {
		t.Fatal(err)
	}
	_, err := m.SetEnabled(context.Background(), true, nil)
	if err == nil || !strings.Contains(err.Error(), "回滚也失败") {
		t.Fatalf("重启与回滚都失败必须明确报告，实际 %v", err)
	}
	if _, statErr := os.Stat(m.ResolvedDropInPath); !os.IsNotExist(statErr) {
		t.Fatalf("即使重启失败，drop-in 也应已被删除")
	}
}

func TestSystemDNSResolvedInactiveAllowsCleanupButNotEnable(t *testing.T) {
	m, runner, resolv, _ := newTestSystemDNSManager(t)
	runner.inactiveResolved = true
	base := t.TempDir()
	stub := filepath.Join(base, "systemd", "resolve", "stub-resolv.conf")
	if err := os.MkdirAll(filepath.Dir(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stub, []byte("nameserver 127.0.0.53\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stub, resolv); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(m.ResolvedDropInPath, RenderResolvedDropIn(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), true, nil); err == nil {
		t.Fatal("resolved 未运行时不应允许接管")
	}
	st, err := m.SetEnabled(context.Background(), false, nil)
	if err != nil {
		t.Fatalf("resolved 未运行时也应允许清理 drop-in: %v", err)
	}
	if st.Active {
		t.Fatalf("清理后不应 active: %+v", st)
	}
	if strings.Contains(strings.Join(runner.calls, "\n"), "systemctl restart systemd-resolved") {
		t.Fatalf("resolved 未运行时不应对其 restart: %v", runner.calls)
	}
}

func TestSystemDNSAtomicWriteLeavesNoTemp(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	if err := os.WriteFile(resolv, []byte("nameserver 180.184.2.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(resolv), ".resolv.conf.tmp-*"))
	if len(matches) != 0 {
		t.Fatalf("原子写入遗留临时文件: %v", matches)
	}
}

func TestSystemDNSReenableRefreshesOriginalBackup(t *testing.T) {
	m, _, resolv, _ := newTestSystemDNSManager(t)
	first := []byte("nameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, first, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), false, nil); err != nil {
		t.Fatal(err)
	}
	latest := []byte("search changed.example\nnameserver 223.5.5.5\n")
	if err := os.WriteFile(resolv, latest, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(m.originalPath())
	if err != nil || !bytes.Equal(backup, latest) {
		t.Fatalf("再次接管应备份最新原配置: err=%v\n%s", err, backup)
	}
	if _, err := m.SetEnabled(context.Background(), false, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, latest) {
		t.Fatalf("再次回滚应恢复最新原配置:\n%s", got)
	}
}
