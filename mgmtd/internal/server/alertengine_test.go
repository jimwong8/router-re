package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func resetAlertEngineState(t *testing.T) {
	t.Helper()
	alertEvalEngine.mu.Lock()
	alertEvalEngine.pending = map[string]int64{}
	alertEvalEngine.lastFired = map[string]int64{}
	alertEvalEngine.lastEvalAt = 0
	alertEvalEngine.lastSkipped = nil
	alertEvalEngine.mu.Unlock()
}

func newAlertEngineTestServer(t *testing.T) *Server {
	t.Helper()
	return New(Config{Addr: ":18080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
}

func TestAlertEngineFiresAndPersists(t *testing.T) {
	resetAlertEngineState(t)
	s := newAlertEngineTestServer(t)
	rules := []alertRule{{ID: "r1", Name: "cpu", Metric: "cpu", Op: ">", Threshold: 90, DurationSec: 0, Severity: "crit", Enabled: true}}
	metrics := map[string]metricReading{"cpu": {Value: 95, OK: true}}
	fired, _, err := s.evalAlertRules(rules, metrics, 1000)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if len(fired) != 1 || fired[0].RuleID != "r1" || fired[0].Value != 95 {
		t.Fatalf("fired=%+v", fired)
	}
	hist, err := s.loadFiredEvents()
	if err != nil || len(hist) != 1 {
		t.Fatalf("hist=%+v err=%v", hist, err)
	}
	// 冷却内再次命中不重复 firing
	fired2, _, _ := s.evalAlertRules(rules, metrics, 1010)
	if len(fired2) != 0 {
		t.Fatalf("cooldown 内重复 firing: %+v", fired2)
	}
}

func TestAlertEngineDurationGate(t *testing.T) {
	resetAlertEngineState(t)
	s := newAlertEngineTestServer(t)
	rules := []alertRule{{ID: "r2", Name: "mem", Metric: "mem", Op: ">=", Threshold: 80, DurationSec: 60, Severity: "warn", Enabled: true}}
	metrics := map[string]metricReading{"mem": {Value: 85, OK: true}}
	for _, tc := range []struct {
		at   int64
		want int
	}{{1000, 0}, {1030, 0}, {1061, 1}} {
		fired, _, err := s.evalAlertRules(rules, metrics, tc.at)
		if err != nil {
			t.Fatalf("eval@%d: %v", tc.at, err)
		}
		if len(fired) != tc.want {
			t.Fatalf("eval@%d fired=%d want %d", tc.at, len(fired), tc.want)
		}
	}
}

func TestAlertEngineSkippedWhenNoSource(t *testing.T) {
	resetAlertEngineState(t)
	s := newAlertEngineTestServer(t)
	rules := []alertRule{
		{ID: "r3", Name: "cert", Metric: "cert_expiry", Op: "<", Threshold: 7, DurationSec: 0, Severity: "warn", Enabled: true},
		{ID: "r4", Name: "off", Metric: "cpu", Op: ">", Threshold: 1, DurationSec: 0, Severity: "info", Enabled: false},
	}
	metrics := map[string]metricReading{"cert_expiry": {OK: false, Reason: "cert_expiry 暂无采集源"}}
	fired, skipped, err := s.evalAlertRules(rules, metrics, 2000)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if len(fired) != 0 {
		t.Fatalf("无数据源不应 firing: %+v", fired)
	}
	if len(skipped) != 1 || skipped[0].RuleID != "r3" || skipped[0].Reason == "" {
		t.Fatalf("skipped=%+v", skipped)
	}
}

func TestAlertEngineHTTPStatusAndEval(t *testing.T) {
	resetAlertEngineState(t)
	s := newAlertEngineTestServer(t)
	if err := s.saveAlertRules([]alertRule{{ID: "r9", Name: "cert", Metric: "cert_expiry", Op: "<", Threshold: 7, DurationSec: 0, Severity: "warn", Enabled: true}}); err != nil {
		t.Fatalf("save rules: %v", err)
	}
	token := loginTokenAs(t, s, "admin", "admin123")

	do := func(method, path string) (int, engineStatusResp) {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.mux.ServeHTTP(rec, req)
		var resp engineStatusResp
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return rec.Code, resp
	}
	code, resp := do(http.MethodPost, "/api/v1/alerting/engine/eval")
	if code != 200 {
		t.Fatalf("eval code=%d resp=%+v", code, resp)
	}
	if resp.LastEvalAt == 0 {
		t.Fatal("LastEvalAt 未更新")
	}
	if len(resp.Skipped) != 1 || resp.Skipped[0].RuleID != "r9" {
		t.Fatalf("skipped=%+v", resp.Skipped)
	}
	code, resp = do(http.MethodGet, "/api/v1/alerting/engine/status")
	if code != 200 || resp.RulesTotal != 1 {
		t.Fatalf("status code=%d rules_total=%d", code, resp.RulesTotal)
	}
}
