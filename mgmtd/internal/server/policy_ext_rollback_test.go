package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/attackguard"
	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
)

// fakeRunner 记录执行过的命令，并可按命令名注入失败，用于给
// applyMultiLine / 域名分流 apply 提供可控的执行器（不依赖真实系统）。
type fakeRunner struct {
	mu     sync.Mutex
	runs   []string // "name arg1 arg2 ..."
	inputs []string
	failOn map[string]bool
}

func (r *fakeRunner) Run(name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	argv := name + " " + strings.Join(args, " ")
	r.runs = append(r.runs, argv)
	if r.failOn[name] {
		return "", errors.New(name + " failed")
	}
	return "", nil
}

func (r *fakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inputs = append(r.inputs, input)
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	if r.failOn[name] {
		return "", errors.New(name + " failed")
	}
	return "", nil
}

func (r *fakeRunner) ran(name, arg string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, argv := range r.runs {
		if strings.HasPrefix(argv, name+" ") && strings.Contains(argv, arg) {
			return true
		}
	}
	return false
}

// ---- applyMultiLine 回滚测试 ----

func TestApplyMultiLineRollbackOnTestFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rr-multiline.conf")
	oldContent := "server=11.11.11.11\n"
	if err := os.WriteFile(path, []byte(oldContent), 0o600); err != nil {
		t.Fatalf("write old: %v", err)
	}

	runner := &fakeRunner{failOn: map[string]bool{"dnsmasq": true}}
	s := &Server{}
	ok, detail := s.applyMultiLine("server=22.22.22.22\n", path, runner)
	if ok {
		t.Fatalf("expected ok=false, got detail=%s", detail)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file should exist after rollback: %v", err)
	}
	if string(got) != oldContent {
		t.Fatalf("rollback failed: old=%q got=%q", oldContent, string(got))
	}
	if !strings.Contains(detail, "已恢复上一版") {
		t.Fatalf("detail should report rollback: %s", detail)
	}
}

func TestApplyMultiLineRollbackOnRestartFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rr-multiline.conf")
	oldContent := "server=11.11.11.11\n"
	if err := os.WriteFile(path, []byte(oldContent), 0o600); err != nil {
		t.Fatalf("write old: %v", err)
	}

	runner := &fakeRunner{failOn: map[string]bool{"systemctl": true}}
	s := &Server{}
	ok, detail := s.applyMultiLine("server=22.22.22.22\n", path, runner)
	if ok {
		t.Fatalf("expected ok=false, got detail=%s", detail)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file should exist after rollback: %v", err)
	}
	if string(got) != oldContent {
		t.Fatalf("rollback failed: old=%q got=%q", oldContent, string(got))
	}
	if !strings.Contains(detail, "已恢复上一版") {
		t.Fatalf("detail should report rollback: %s", detail)
	}
}

func TestApplyMultiLineSuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rr-multiline.conf")
	oldContent := "server=11.11.11.11\n"
	if err := os.WriteFile(path, []byte(oldContent), 0o600); err != nil {
		t.Fatalf("write old: %v", err)
	}

	runner := &fakeRunner{}
	s := &Server{}
	ok, detail := s.applyMultiLine("server=22.22.22.22\n", path, runner)
	if !ok {
		t.Fatalf("expected ok=true, got detail=%s", detail)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file should be new content: %v", err)
	}
	if string(got) != "server=22.22.22.22\n" {
		t.Fatalf("file should be updated to new conf, got=%q", string(got))
	}
	if detail != "" {
		t.Fatalf("expected empty detail on success, got=%q", detail)
	}
}

// ---- DNS 持久化顺序测试 ----

func TestSetDNSConfigStoreFailureReturns500(t *testing.T) {
	mock := config.NewMockStore()
	store := &failingStore{Store: mock, failSection: "dns"}
	s := &Server{store: store}

	body := `{"enabled":true,"upstreams":[{"address":"119.29.29.29"}]}`
	req := httptest.NewRequest("POST", "/api/v1/dns/config", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.handleSetDNSConfig(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on store failure, got %d: %s", rr.Code, rr.Body.String())
	}
}

// ---- 域名分流 nft 错误上报测试 ----

func TestSetDomainRulesApplyErrorReported(t *testing.T) {
	mock := config.NewMockStore()
	s := &Server{store: mock, aclApplier: &fakeRunner{
		failOn: map[string]bool{"nft": true},
	}}

	rule := policyroute.DomainRule{
		ID:      "r1",
		Domain:  "example.com",
		Action:  "route",
		Table:   100,
		Fwmark:  0x100,
		Enabled: true,
	}
	reqBody := map[string]interface{}{"rules": []policyroute.DomainRule{rule}, "apply": true}
	b, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/api/v1/policy/domain-rules", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.handleSetDomainRules(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not json: %v", err)
	}
	if resp["applied"] != false {
		t.Fatalf("expected applied=false on nft failure, got %v", resp["applied"])
	}
	errMsg, _ := resp["error"].(string)
	if errMsg == "" {
		t.Fatalf("expected error message to be reported, got empty")
	}
	t.Logf("domain rules apply error: %s", errMsg)
}

// ---- attackguard 禁用测试 ----

func TestSetAttackGuardDisabledRemovesTable(t *testing.T) {
	mock := config.NewMockStore()
	runner := &fakeRunner{}
	s := &Server{store: mock, aclApplier: runner}

	cfg := attackguard.Config{
		SYNFloodPPS:    1000,
		ICMPFloodPPS:   100,
		ConnLimitPerIP: 50,
		Enabled:        false,
	}
	b, _ := json.Marshal(cfg)
	req := httptest.NewRequest("POST", "/api/v1/security/attackguard", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.handleSetAttackGuard(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if !runner.ran("nft", "delete") {
		t.Fatalf("expected nft delete table to be called, runs=%v", runner.runs)
	}
	var resp map[string]interface{}
	json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp["applied"] != true {
		t.Fatalf("expected applied=true when table removed, got %v", resp["applied"])
	}
}
