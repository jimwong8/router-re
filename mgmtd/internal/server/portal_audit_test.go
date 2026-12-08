package server

// w16-portal-fix F4：portal 认证事件必须进审计。
//
// 之前 handleAuth 只在成功时 log.Printf，失败走 ps.fail 不落审计；卡密核销
// 是计费动作，事后追查「这张卡被谁用掉」只能靠 journal 文本，且没有来源
// MAC/IP 的结构化字段。本文件锁住：成功/失败都写 action=portal.auth，
// detail 里带 mac/ip/method/result，失败原因只写稳定短码。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/audit"
	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/voucher"
)

func readAuditEvents(t *testing.T, path string) []audit.Event {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读审计文件失败: %v", err)
	}
	var out []audit.Event
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var e audit.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("审计行不是合法 JSON: %v (%q)", err, line)
		}
		out = append(out, e)
	}
	return out
}

func portalAuthRequest(t *testing.T, credential string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/portal/auth",
		strings.NewReader("credential="+credential))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.10:1234"
	return req
}

// 认证失败必须落审计：action=portal.auth、result=fail、detail 带
// mac/ip/method 与稳定短码（不是整段中文错误）。
func TestPortalAuthAuditOnFailure(t *testing.T) {
	s := &Server{store: config.NewMockStore()}
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s.audit = audit.New(path)
	if err := s.saveVouchers([]voucher.Voucher{
		{Code: "ABCD1234", Password: "PW123456", Minutes: 30},
	}); err != nil {
		t.Fatalf("写入卡密库失败: %v", err)
	}
	// 认证页按模板 kind 分支，这里显式选 voucher。
	if err := s.store.Set("portal", "template",
		`{"id":"t","name":"v","kind":"voucher","title":"认证","bg_color":"#112233","text_color":"#ffffff"}`); err != nil {
		t.Fatalf("写模板失败: %v", err)
	}

	ps := &portalService{
		limiter:  newLoginLimiter(10, time.Minute),
		password: "x",
		mgmt:     s,
		macLookup: func(string) string {
			return "02:00:00:00:00:01"
		},
	}
	rec := httptest.NewRecorder()
	ps.handleAuth(s)(rec, portalAuthRequest(t, "ABCD1234:WRONGPW1"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错密码应 401，实际 %d", rec.Code)
	}

	events := readAuditEvents(t, path)
	var found *audit.Event
	for i := range events {
		if events[i].Action == "portal.auth" {
			found = &events[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("没有 portal.auth 审计记录，实际事件: %+v", events)
	}
	if found.Result != "fail" {
		t.Fatalf("失败认证的 result 应为 fail，实际 %q", found.Result)
	}
	if found.Target != "02:00:00:00:00:01" {
		t.Fatalf("target 应为来源 MAC，实际 %q", found.Target)
	}
	if found.RemoteIP != "192.0.2.10" {
		t.Fatalf("remote_ip 应为来源 IP，实际 %q", found.RemoteIP)
	}
	for _, want := range []string{
		"mac=02:00:00:00:00:01",
		"ip=192.0.2.10",
		"method=POST",
		"result=fail",
		"reason=" + reasonVoucherPassword,
	} {
		if !strings.Contains(found.Detail, want) {
			t.Fatalf("detail 缺少 %q: %q", want, found.Detail)
		}
	}
	// 失败原因必须是短码，不能把整段中文文案写进审计。
	if strings.Contains(found.Detail, "卡号或卡密错误") {
		t.Fatalf("detail 不该包含完整错误文本: %q", found.Detail)
	}
}

// 成功路径同样落审计：这里直接验证记录函数（成功分支在 handleAuth 里需要
// 真实 nft 下发才会走到，非 root 环境下无法在单测里完成）。
func TestPortalAuthAuditOnSuccess(t *testing.T) {
	s := &Server{store: config.NewMockStore()}
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s.audit = audit.New(path)
	ps := &portalService{}

	req := portalAuthRequest(t, "ABCD1234:PW123456")
	ps.auditAuth(s, req, "02:00:00:00:00:01", "192.0.2.10", "ok", reasonAccepted)

	events := readAuditEvents(t, path)
	if len(events) != 1 {
		t.Fatalf("应写 1 条审计，实际 %d", len(events))
	}
	e := events[0]
	if e.Action != "portal.auth" || e.Result != "ok" {
		t.Fatalf("审计字段不符: %+v", e)
	}
	if !strings.Contains(e.Detail, "result=ok") || !strings.Contains(e.Detail, "reason="+reasonAccepted) {
		t.Fatalf("成功 detail 不符: %q", e.Detail)
	}
}

// 拿不到 MAC 时 target 回落成 IP，且 reason=device_unknown。
func TestPortalAuthAuditUnknownDevice(t *testing.T) {
	s := &Server{store: config.NewMockStore()}
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s.audit = audit.New(path)
	ps := &portalService{
		limiter:   newLoginLimiter(10, time.Minute),
		password:  "x",
		macLookup: func(string) string { return "" },
	}
	rec := httptest.NewRecorder()
	ps.handleAuth(s)(rec, portalAuthRequest(t, "whatever"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("无 MAC 应 503，实际 %d", rec.Code)
	}
	events := readAuditEvents(t, path)
	if len(events) != 1 {
		t.Fatalf("应写 1 条审计，实际 %d", len(events))
	}
	if events[0].Target != "192.0.2.10" {
		t.Fatalf("无 MAC 时 target 应为 IP，实际 %q", events[0].Target)
	}
	if !strings.Contains(events[0].Detail, "reason="+reasonDeviceUnknown) {
		t.Fatalf("reason 应为 device_unknown: %q", events[0].Detail)
	}
}
