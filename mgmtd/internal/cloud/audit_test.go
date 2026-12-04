package cloud

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 审计过滤的可验证性就是它的价值：出事后要能一句话掏出"谁在哪台机器上做了什么"。
func seedAudit(s *Service) {
	s.store.AddAudit(AuditEntry{Actor: "admin", Device: "r1", Action: "device.labels", Result: "ok", Detail: "3 个标签"})
	s.store.AddAudit(AuditEntry{Actor: "admin", Device: "r1", Action: "device.exec", Result: "ok", Detail: "GET /api/v1/wan/status"})
	s.store.AddAudit(AuditEntry{Actor: "admin", Device: "r2", Action: "device.exec", Result: "ok", Detail: "GET /api/v1/health"})
	s.store.AddAudit(AuditEntry{Actor: "enroll:1.2.3.4", Device: "", Action: "device.enroll", Result: "fail", Detail: "令牌无效"})
	s.store.AddAudit(AuditEntry{Actor: "admin", Device: "", Action: "console.login", Result: "fail", Detail: "admin"})
}

func auditQuery(t *testing.T, s *Service, qs string) (int, int, int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/cloud/v1/audit?"+qs, nil)
	w := httptest.NewRecorder()
	s.handleAudit(w, req)
	var resp struct {
		Entries []AuditEntry `json:"entries"`
		Total   int          `json:"total"`
		Matched int          `json:"matched"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析失败: %v (%s)", err, w.Body.String())
	}
	return len(resp.Entries), resp.Matched, resp.Total
}

func TestAuditFilters(t *testing.T) {
	s := newTestService(t)
	seedAudit(s)

	if n, m, total := auditQuery(t, s, ""); n != 5 || m != 5 || total != 5 {
		t.Errorf("无过滤应全返回，得 n=%d m=%d total=%d", n, m, total)
	}
	if n, m, _ := auditQuery(t, s, "device=r1"); n != 2 || m != 2 {
		t.Errorf("按设备过滤应 2 条，得 n=%d m=%d", n, m)
	}
	// 前缀匹配：device. 应当把 labels/exec/enroll 全捞出来
	if n, m, _ := auditQuery(t, s, "action=device."); n != 4 || m != 4 {
		t.Errorf("action 前缀应 4 条，得 n=%d m=%d", n, m)
	}
	if n, m, _ := auditQuery(t, s, "result=fail"); n != 2 || m != 2 {
		t.Errorf("失败应 2 条，得 n=%d m=%d", n, m)
	}
	if n, m, _ := auditQuery(t, s, "q=labels"); n != 1 || m != 1 {
		t.Errorf("关键词 labels 应 1 条，得 n=%d m=%d", n, m)
	}
	if n, m, _ := auditQuery(t, s, "q=%E4%BB%A4%E7%89%8C%E6%97%A0%E6%95%88"); n != 1 || m != 1 {
		t.Errorf("中文关键词应命中 1 条，得 n=%d m=%d", n, m)
	}
}

// matched 必须是过滤后的总数，不能是截断后的返回条数，
// 否则界面显示"匹配 2 / 共 5"会让人以为只有 2 条符合。
func TestAuditMatchedNotTruncated(t *testing.T) {
	s := newTestService(t)
	seedAudit(s)
	n, matched, total := auditQuery(t, s, "limit=2")
	if n != 2 {
		t.Errorf("limit 应限制返回条数，得 %d", n)
	}
	if matched != 5 {
		t.Errorf("matched 应为过滤后总数 5，得 %d", matched)
	}
	if total != 5 {
		t.Errorf("total 应为 5，得 %d", total)
	}
}
