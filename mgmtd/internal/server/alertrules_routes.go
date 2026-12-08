package server

// 告警规则模板：把「什么条件触发、通知谁」做成可增删改查的规则，
// 而不是把阈值写死在代码里。
//
// 与既有 /alerts/export（导出已发生的事件）互补：那是事后取证，这是事前定义。

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
)

func (s *Server) registerAlertRulesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/alerting/rules", s.auth(s.handleAlertRulesList))
	mux.HandleFunc("POST /api/v1/alerting/rules", s.auth(s.auditWrap("alerting.rules.upsert", s.handleAlertRulesUpsert)))
	mux.HandleFunc("DELETE /api/v1/alerting/rules", s.auth(s.auditWrap("alerting.rules.delete", s.handleAlertRulesDelete)))
}

type alertRule struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Metric      string   `json:"metric"`
	Op          string   `json:"op"`
	Threshold   float64  `json:"threshold"`
	DurationSec int      `json:"duration_sec"`
	Severity    string   `json:"severity"`
	Enabled     bool     `json:"enabled"`
	Channels    []string `json:"channels"`
}

var alertRulesMu sync.Mutex

const (
	alertRulesSection = "alerting"
	alertRulesKeyName = "alerting_rules"
)

var validMetrics = map[string]bool{
	"cpu": true, "mem": true, "disk": true, "if_down": true, "cert_expiry": true, "wan_loss": true,
}

var validOps = map[string]bool{">": true, ">=": true, "<": true, "<=": true}
var validSeverities2 = map[string]bool{"info": true, "warn": true, "crit": true}

func (s *Server) loadAlertRules() ([]alertRule, error) {
	raw, err := s.store.Get(alertRulesSection, alertRulesKeyName)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return []alertRule{}, nil
	}
	var rules []alertRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []alertRule{}
	}
	return rules, nil
}

func (s *Server) saveAlertRules(rules []alertRule) error {
	b, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	if err := s.store.Set(alertRulesSection, alertRulesKeyName, string(b)); err != nil {
		return err
	}
	got, err := s.loadAlertRules()
	if err != nil {
		return fmt.Errorf("readback failed: %w", err)
	}
	if len(got) != len(rules) {
		return fmt.Errorf("readback mismatch: want %d got %d", len(rules), len(got))
	}
	return nil
}

func genAlertRuleID() string {
	var b [6]byte
	rand.Read(b[:])
	return "ar_" + hex.EncodeToString(b[:])
}

func validateAlertRule(r *alertRule) string {
	if strings.TrimSpace(r.Name) == "" {
		return "name 不能为空"
	}
	if !validMetrics[r.Metric] {
		return "metric 不在白名单 {cpu,mem,disk,if_down,cert_expiry,wan_loss}，当前: " + r.Metric
	}
	if !validOps[r.Op] {
		return "op 必须为 >,>=,<,<=，当前: " + r.Op
	}
	if math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0) {
		return "threshold 必须为有限数值"
	}
	if !validSeverities2[r.Severity] {
		return "severity 必须为 info/warn/crit，当前: " + r.Severity
	}
	if r.DurationSec < 0 {
		return "duration_sec 不能为负数"
	}
	return ""
}

// handleAlertRulesList 列出已配置规则。
func (s *Server) handleAlertRulesList(w http.ResponseWriter, r *http.Request) {
	alertRulesMu.Lock()
	rules, err := s.loadAlertRules()
	alertRulesMu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13912, "load failed", sanitizeErrDetail(err)))
		return
	}
	if rules == nil {
		rules = []alertRule{}
	}
	writeJSON(w, 200, map[string]interface{}{"rules": rules})
}

// handleAlertRulesUpsert 新建或更新一条规则。
func (s *Server) handleAlertRulesUpsert(w http.ResponseWriter, r *http.Request) {
	var body alertRule
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 422, errBody(13911, "invalid body", err.Error()))
		return
	}
	if msg := validateAlertRule(&body); msg != "" {
		writeJSON(w, 422, errBody(13911, "invalid rule", msg))
		return
	}
	if body.Channels == nil {
		body.Channels = []string{}
	}
	alertRulesMu.Lock()
	defer alertRulesMu.Unlock()
	rules, err := s.loadAlertRules()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13912, "load failed", sanitizeErrDetail(err)))
		return
	}
	if body.ID == "" {
		body.ID = genAlertRuleID()
	}
	found := false
	for i := range rules {
		if rules[i].ID == body.ID {
			rules[i] = body
			found = true
			break
		}
	}
	if !found {
		rules = append(rules, body)
	}
	if err := s.saveAlertRules(rules); err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13912, "save failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"rule": body, "rules": rules})
}

// handleAlertRulesDelete 删除一条规则。
func (s *Server) handleAlertRulesDelete(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if strings.TrimSpace(id) == "" {
		writeJSON(w, 422, errBody(13911, "missing id", "id 不能为空"))
		return
	}
	alertRulesMu.Lock()
	defer alertRulesMu.Unlock()
	rules, err := s.loadAlertRules()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13912, "load failed", sanitizeErrDetail(err)))
		return
	}
	idx := -1
	for i := range rules {
		if rules[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeJSON(w, 404, errBody(13912, "not found", "规则不存在: "+id))
		return
	}
	rules = append(rules[:idx], rules[idx+1:]...)
	if err := s.saveAlertRules(rules); err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13912, "save failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"deleted": id, "rules": rules})
}
