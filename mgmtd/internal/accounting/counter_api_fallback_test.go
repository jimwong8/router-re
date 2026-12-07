package accounting

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

const conntrackLSample = `tcp      6 299 ESTABLISHED src=10.100.1.18 dst=10.100.1.13 sport=55566 dport=5432 packets=120 bytes=48213 src=10.100.1.13 dst=10.100.1.18 sport=5432 dport=55566 packets=90 bytes=32144 [ASSURED] mark=0 use=2
udp      17 29 src=10.0.0.5 dst=8.8.8.8 sport=1111 dport=53 packets=4 bytes=512 src=8.8.8.8 dst=10.0.0.5 sport=53 dport=1111 packets=2 bytes=256 [ASSURED]
icmp     1 28 src=10.0.0.9 dst=1.1.1.1 sport=0 dport=0 packets=10 bytes=2048 src=1.1.1.1 dst=10.0.0.9 sport=0 dport=0 packets=8 bytes=999`

func TestParseConntrackCommandOutput(t *testing.T) {
	got, err := SnapshotByIP(conntrackLSample, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len=%d (want 3): %+v", len(got), got)
	}
	want := IPUsage{
		SrcIP: "10.100.1.18", DstIP: "10.100.1.13", Sport: 55566, Dport: 5432,
		Proto: "tcp", Bytes: 48213, Packets: 120,
	}
	if got[0] != want {
		t.Fatalf("got[0]=%+v want %+v", got[0], want)
	}
	if got[1].Proto != "icmp" || got[1].Bytes != 2048 {
		t.Fatalf("icmp 条目错误: %+v", got[1])
	}
	if got[2].Proto != "udp" || got[2].Sport != 1111 || got[2].Dport != 53 || got[2].Bytes != 512 {
		t.Fatalf("udp 条目错误: %+v", got[2])
	}
}

func withFallbackEnv(t *testing.T, readErr error, lookErr error, stdout, stderr []byte, runErr error) {
	t.Helper()
	oldRead, oldLook, oldRun, oldPath := conntrackReadFile, conntrackLookPath, conntrackRun, conntrackPath
	conntrackPath = "/nonexistent/nf_conntrack"
	conntrackReadFile = func(string) ([]byte, error) { return nil, readErr }
	conntrackLookPath = func(string) (string, error) { return "", lookErr }
	conntrackRun = func(context.Context, string, []string) ([]byte, []byte, error) { return stdout, stderr, runErr }
	t.Cleanup(func() {
		conntrackReadFile, conntrackLookPath, conntrackRun, conntrackPath = oldRead, oldLook, oldRun, oldPath
	})
}

func TestReadConntrackRawCommandMissingMessage(t *testing.T) {
	withFallbackEnv(t, errors.New("permission denied"), exec.ErrNotFound, nil, nil, nil)
	_, err := ReadConntrackRaw(context.Background())
	if err == nil {
		t.Fatal("应返回错误，不能返回空数据")
	}
	msg := err.Error()
	for _, want := range []string{"需要 root 权限", "apt install conntrack", "permission denied"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误文案缺少 %q: %s", want, msg)
		}
	}
}

func TestReadConntrackRawCommandExitNonZeroIncludesStderr(t *testing.T) {
	withFallbackEnv(t, errors.New("permission denied"), nil, nil,
		[]byte("conntrack v1.4.8: Permission denied (maybe need root)\nsecond line\n"),
		errors.New("exit status 1"))
	_, err := ReadConntrackRaw(context.Background())
	if err == nil {
		t.Fatal("应返回错误")
	}
	msg := err.Error()
	if !strings.Contains(msg, "Permission denied (maybe need root)") {
		t.Fatalf("stderr 首行未带入错误: %s", msg)
	}
	if strings.Contains(msg, "second line") {
		t.Fatalf("只应带 stderr 首行: %s", msg)
	}
}

func TestReadConntrackRawFallbackSuccessAndEmpty(t *testing.T) {
	withFallbackEnv(t, errors.New("permission denied"), nil, []byte(conntrackLSample), nil, nil)
	raw, err := ReadConntrackRaw(context.Background())
	if err != nil || raw != conntrackLSample {
		t.Fatalf("fallback 失败: err=%v len=%d", err, len(raw))
	}
	conntrackRun = func(context.Context, string, []string) ([]byte, []byte, error) { return []byte("  \n"), nil, nil }
	if _, err := ReadConntrackRaw(context.Background()); err == nil {
		t.Fatal("conntrack -L 输出为空时必须报错，不能伪装成功")
	}
}

func TestReadConntrackRawEmptyProcFallsBack(t *testing.T) {
	withFallbackEnv(t, nil, nil, []byte(conntrackLSample), nil, nil)
	old := conntrackPath
	conntrackPath = ""
	conntrackReadFile = func(string) ([]byte, error) { return []byte("  \n"), nil }
	t.Cleanup(func() { conntrackPath = old })
	raw, err := ReadConntrackRaw(context.Background())
	if err != nil || raw != conntrackLSample {
		t.Fatalf("/proc 为空应降级 conntrack -L: err=%v raw=%q", err, raw)
	}
}

func TestHandleConntrackFallback(t *testing.T) {
	withFallbackEnv(t, errors.New("permission denied"), nil, []byte(conntrackLSample), nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounting/conntrack?top=1", nil)
	rec := httptest.NewRecorder()
	HandleConntrack(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"entries":`) || !strings.Contains(body, `"bytes":48213`) || !strings.Contains(body, `"proto":"tcp"`) {
		t.Fatalf("code=%d body=%s", rec.Code, body)
	}
}

func TestHandleConntrackFallbackFailureNotFakeSuccess(t *testing.T) {
	withFallbackEnv(t, errors.New("permission denied"), exec.ErrNotFound, nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounting/conntrack", nil)
	rec := httptest.NewRecorder()
	HandleConntrack(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "apt install conntrack") || strings.Contains(rec.Body.String(), `"entries"`) {
		t.Fatalf("失败时应给出操作指引且不得返回空 entries: %s", rec.Body.String())
	}
}
