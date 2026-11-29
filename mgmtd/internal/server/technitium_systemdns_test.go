package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/technitium"
)

func newTechnitiumSystemDNSTestServer(t *testing.T) (*Server, *technitium.SystemDNSManager, string, string) {
	t.Helper()
	dir := t.TempDir()
	resolv := filepath.Join(dir, "resolv.conf")
	installerBak := filepath.Join(dir, "resolv.conf.bak")
	mgr := &technitium.SystemDNSManager{
		Runner:              nil,
		ResolvConfPath:      resolv,
		StateDir:            filepath.Join(dir, "state"),
		ResolvedDropInPath:  filepath.Join(dir, "resolved.conf.d", "technitium.conf"),
		InstallerBackupPath: installerBak,
		ProbeSystem:         func(context.Context) error { return nil },
	}
	return &Server{store: config.NewMockStore(), techSystemDNS: mgr}, mgr, resolv, installerBak
}

func TestTechnitiumSystemDNSDefaultOff(t *testing.T) {
	s, _, resolv, _ := newTechnitiumSystemDNSTestServer(t)
	if err := os.WriteFile(resolv, []byte("nameserver 180.184.2.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleGetTechnitiumSystemDNS(rec, httptest.NewRequest(http.MethodGet, "/api/v1/technitium/system-dns", nil))
	if rec.Code != 200 {
		t.Fatalf("GET 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Enabled bool                       `json:"enabled"`
		Status  technitium.SystemDNSStatus `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Enabled || body.Status.Active || body.Status.Drift {
		t.Fatalf("默认必须关闭且无漂移: %+v", body)
	}
}

func TestTechnitiumSystemDNSRequiresConfirm(t *testing.T) {
	s, _, resolv, _ := newTechnitiumSystemDNSTestServer(t)
	original := []byte("nameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/technitium/system-dns", strings.NewReader(`{"enabled":true,"confirm":false}`))
	s.handleSetTechnitiumSystemDNS(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "10254") {
		t.Fatalf("缺少确认应 422/10254，实际 %d: %s", rec.Code, rec.Body.String())
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("缺少确认不应修改系统 DNS:\n%s", got)
	}
}

func TestTechnitiumSystemDNSDisableRestoresOriginal(t *testing.T) {
	s, _, resolv, installerBak := newTechnitiumSystemDNSTestServer(t)
	original := []byte("# PVE\nsearch taila1fc66.ts.net\nnameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, []byte("nameserver 127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installerBak, original, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := technitium.Config{Enabled: true, SystemDNSEnabled: true, BaseURL: "http://127.0.0.1:5380", Username: "admin", TimeoutSec: 8}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set(technitiumStoreSection, technitiumStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/technitium/system-dns", strings.NewReader(`{"enabled":false,"confirm":true}`))
	s.handleSetTechnitiumSystemDNS(rec, req)
	if rec.Code != 200 {
		t.Fatalf("关闭接管应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("关闭后未恢复原 DNS:\n%s", got)
	}
	loaded := s.loadTechnitium()
	if loaded.SystemDNSEnabled {
		t.Fatal("关闭后持久化开关仍为 true")
	}
}

func TestTechnitiumConnectionSaveCannotBypassTakeover(t *testing.T) {
	s, _, resolv, _ := newTechnitiumSystemDNSTestServer(t)
	if err := os.WriteFile(resolv, []byte("nameserver 127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := technitium.Config{Enabled: true, SystemDNSEnabled: true, BaseURL: "http://127.0.0.1:5380", Username: "admin", TimeoutSec: 8}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set(technitiumStoreSection, technitiumStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/technitium/config", strings.NewReader(`{"enabled":false,"base_url":"http://127.0.0.1:5380","username":"admin","timeout_sec":8}`))
	s.handleSetTechnitium(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "10257") {
		t.Fatalf("接管期间停用模块应 409/10257，实际 %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/technitium/config", strings.NewReader(`{"enabled":true,"base_url":"http://10.100.1.132:5380","username":"admin","timeout_sec":8}`))
	s.handleSetTechnitium(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "10258") {
		t.Fatalf("接管期间改远程实例应 422/10258，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTechnitiumTakeoverBlocksLocalForwarder(t *testing.T) {
	s, _, resolv, _ := newTechnitiumSystemDNSTestServer(t)
	if err := os.WriteFile(resolv, []byte("nameserver 127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := technitium.Config{Enabled: true, SystemDNSEnabled: true, BaseURL: "http://127.0.0.1:5380", Username: "admin", TimeoutSec: 8}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set(technitiumStoreSection, technitiumStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/technitium/settings", strings.NewReader(`{"forwarders":["127.0.0.1"],"set_forwarders":true}`))
	s.handleSetTechnitiumSettings(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "10259") {
		t.Fatalf("接管期间本地转发器应 422/10259，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTechnitiumStartupCleansInstallerTakeoverWhenDefaultOff(t *testing.T) {
	s, _, resolv, installerBak := newTechnitiumSystemDNSTestServer(t)
	original := []byte("nameserver 180.184.2.2\n")
	if err := os.WriteFile(resolv, []byte("nameserver 127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installerBak, original, 0o644); err != nil {
		t.Fatal(err)
	}
	s.reconcileTechnitiumSystemDNS()
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, original) {
		t.Fatalf("默认关闭时启动应清理安装脚本遗留接管:\n%s", got)
	}
}

func TestTechnitiumForwarderIPSyntax(t *testing.T) {
	for _, raw := range []string{"223.5.5.5", "223.5.5.5:53", "2001:4860:4860::8888", "[2001:4860:4860::8888]", "[2001:4860:4860::8888]:53"} {
		if technitiumForwarderIP(raw) == nil {
			t.Fatalf("合法转发器应被识别: %s", raw)
		}
	}
	if technitiumForwarderIP("dns.example.com") != nil || technitiumForwarderIP("1.2.3.4:abc") != nil {
		t.Fatal("主机名/非法端口不应被当作 IP 转发器")
	}
}

func TestTechnitiumTimeoutValidation(t *testing.T) {
	s, _, _, _ := newTechnitiumSystemDNSTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/technitium/config", strings.NewReader(`{"enabled":true,"base_url":"http://127.0.0.1:5380","username":"admin","timeout_sec":-1}`))
	s.handleSetTechnitium(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "10261") {
		t.Fatalf("负超时应 422/10261，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTechnitiumCorruptConfigDoesNotTriggerStartupDNSChange(t *testing.T) {
	s, _, resolv, _ := newTechnitiumSystemDNSTestServer(t)
	takeover := []byte("nameserver 127.0.0.1\n")
	if err := os.WriteFile(resolv, takeover, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Set(technitiumStoreSection, technitiumStoreKey, "{broken-json"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.loadTechnitiumE(); err == nil {
		t.Fatal("损坏 JSON 必须返回错误")
	} else if cfg := s.loadTechnitium(); cfg.BaseURL != "http://127.0.0.1:5380" || cfg.Username != "admin" || cfg.TimeoutSec != 8 {
		t.Fatalf("损坏配置降级也必须应用默认值: %+v", cfg)
	}
	s.reconcileTechnitiumSystemDNS()
	got, _ := os.ReadFile(resolv)
	if !bytes.Equal(got, takeover) {
		t.Fatalf("配置不可信时启动不得擅自改系统 DNS:\n%s", got)
	}
}
