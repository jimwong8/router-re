package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/storage"
)

func newBackupTestServer(t *testing.T) *Server {
	t.Helper()
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	_ = s.store.Set("dhcp", "domain", "lan")
	_ = s.store.Set("dhcp", "server", `{"enabled":true}`)
	_ = s.store.Set("firewall", "rules", `[{"chain":"INPUT"}]`)
	_ = s.store.Set("system", "time", "UTC")
	return s
}

func backupMux(t *testing.T, s *Server) *http.ServeMux {
	t.Helper()
	attachBackupRoutesServer(s)
	mux := http.NewServeMux()
	registerBackupRoutes(mux)
	return mux
}

func backupDo(t *testing.T, s *Server, mux *http.ServeMux, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	token := loginTokenAs(t, s, "admin", "admin123")
	var payload strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = *strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, &payload)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

type exportResp struct {
	Bundle   storage.BackupBundle `json:"bundle"`
	Filename string               `json:"filename"`
	Warning  string               `json:"warning"`
}

func exportBackup(t *testing.T, s *Server, mux *http.ServeMux, passphrase string) (exportResp, *httptest.ResponseRecorder) {
	t.Helper()
	rec := backupDo(t, s, mux, http.MethodPost, "/api/v1/backup/export", map[string]interface{}{
		"passphrase": passphrase,
		"modules":    []string{"dhcp", "firewall"},
	})
	var out exportResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("export body not JSON (%d): %s: %v", rec.Code, rec.Body.String(), err)
	}
	return out, rec
}

func TestBackupAPIExportNoPassphraseHasWarning(t *testing.T) {
	s := newBackupTestServer(t)
	out, rec := exportBackup(t, s, backupMux(t, s), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if out.Warning == "" {
		t.Fatalf("missing warning for plaintext export: %s", rec.Body.String())
	}
	if out.Bundle.Manifest.Encrypted {
		t.Fatalf("plaintext export must not be encrypted: %s", rec.Body.String())
	}
	if !strings.HasPrefix(out.Filename, "router-re-backup-") || !strings.HasSuffix(out.Filename, ".json") {
		t.Fatalf("bad filename %q", out.Filename)
	}
	if _, err := time.Parse("20060102-150405", strings.TrimSuffix(strings.TrimPrefix(out.Filename, "router-re-backup-"), ".json")); err != nil {
		t.Fatalf("filename timestamp invalid %q: %v", out.Filename, err)
	}
	if err := storage.VerifyBackup(out.Bundle); err != nil {
		t.Fatalf("exported bundle failed integrity: %v", err)
	}
}

func TestBackupAPIExportWithPassphraseIsEncrypted(t *testing.T) {
	s := newBackupTestServer(t)
	out, rec := exportBackup(t, s, backupMux(t, s), "strong-passphrase-123")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !out.Bundle.Manifest.Encrypted {
		t.Fatalf("bundle must be encrypted: %s", rec.Body.String())
	}
	if out.Warning != "" {
		t.Fatalf("encrypted export must not carry plaintext warning: %s", rec.Body.String())
	}
	plain, err := storage.DecryptBackup(out.Bundle, "strong-passphrase-123")
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if !json.Valid(plain) {
		t.Fatalf("decrypted payload is not JSON: %s", plain)
	}
}

func TestBackupAPIImportRoundTripValidatesWithoutWriting(t *testing.T) {
	s := newBackupTestServer(t)
	mux := backupMux(t, s)
	out, rec := exportBackup(t, s, mux, "strong-passphrase-123")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d: %s", rec.Code, rec.Body.String())
	}

	_ = s.store.Set("dhcp", "domain", "SENTINEL-MUST-NOT-BE-OVERWRITTEN")

	imp := backupDo(t, s, mux, http.MethodPost, "/api/v1/backup/import/validate", map[string]interface{}{
		"bundle":     out.Bundle,
		"passphrase": "strong-passphrase-123",
	})
	if imp.Code != http.StatusOK {
		t.Fatalf("import status = %d, want 200: %s", imp.Code, imp.Body.String())
	}
	var body struct {
		Validated bool     `json:"validated"`
		Modules   []string `json:"modules"`
		Entries   int      `json:"entries"`
		Applied   bool     `json:"applied"`
		Detail    string   `json:"detail"`
	}
	if err := json.Unmarshal(imp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Validated || body.Applied {
		t.Fatalf("want validated=true applied=false: %s", imp.Body.String())
	}
	if body.Entries <= 0 || len(body.Modules) == 0 {
		t.Fatalf("empty modules/entries: %s", imp.Body.String())
	}
	if !strings.Contains(body.Detail, "仅校验，未写入 store") {
		t.Fatalf("detail 应说明仅校验并指向 apply 接口：%q", body.Detail)
	}
	if after, _ := s.store.Get("dhcp", "domain"); after != "SENTINEL-MUST-NOT-BE-OVERWRITTEN" {
		t.Fatalf("validate 写了 store: %q", after)
	}

	// 真正恢复：不带 confirm 必须 422（13305），带上后必须真的把值写回来。
	noConfirm := backupDo(t, s, mux, http.MethodPost, "/api/v1/backup/import/apply", map[string]interface{}{
		"bundle": out.Bundle, "passphrase": "strong-passphrase-123",
	})
	if noConfirm.Code != http.StatusUnprocessableEntity || !strings.Contains(noConfirm.Body.String(), "13305") {
		t.Fatalf("apply without confirm status=%d body=%s, want 422/13305", noConfirm.Code, noConfirm.Body.String())
	}
	if after, _ := s.store.Get("dhcp", "domain"); after != "SENTINEL-MUST-NOT-BE-OVERWRITTEN" {
		t.Fatalf("无 confirm 时 apply 写了 store: %q", after)
	}
	applied := backupDo(t, s, mux, http.MethodPost, "/api/v1/backup/import/apply", map[string]interface{}{
		"bundle": out.Bundle, "passphrase": "strong-passphrase-123", "confirm": true,
	})
	if applied.Code != http.StatusOK {
		t.Fatalf("apply status = %d, want 200: %s", applied.Code, applied.Body.String())
	}
	if after, _ := s.store.Get("dhcp", "domain"); after != "lan" {
		t.Fatalf("apply 后 dhcp/domain 应恢复为导出时的 lan，实际 %q", after)
	}
}

func TestBackupAPIImportTamperedPayloadReturns422(t *testing.T) {
	s := newBackupTestServer(t)
	mux := backupMux(t, s)
	out, rec := exportBackup(t, s, mux, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(out.Bundle.Payload) == 0 {
		t.Fatal("empty payload")
	}
	out.Bundle.Payload[0] ^= 0xff

	imp := backupDo(t, s, mux, http.MethodPost, "/api/v1/backup/import/validate", map[string]interface{}{
		"bundle": out.Bundle,
	})
	if imp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered import status = %d, want 422: %s", imp.Code, imp.Body.String())
	}
}

func TestBackupAPIGetExportIs405(t *testing.T) {
	s := newBackupTestServer(t)
	rec := backupDo(t, s, backupMux(t, s), http.MethodGet, "/api/v1/backup/export", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET export status = %d, want 405: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "POST") {
		t.Fatalf("405 must explain POST: %s", rec.Body.String())
	}
}

func TestBackupAPIRoutesRegistered(t *testing.T) {
	s := newBackupTestServer(t)
	mux := backupMux(t, s)
	for _, path := range []string{"/api/v1/backup/export", "/api/v1/backup/import/validate"} {
		h, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		if h == nil || pattern == "" {
			t.Fatalf("route %s not registered", path)
		}
	}
}
