package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/alerting"
	"github.com/jimwong/router-re/mgmtd/internal/ddns"
	"github.com/jimwong/router-re/mgmtd/internal/dpi"
	"github.com/jimwong/router-re/mgmtd/internal/exitpool"
	"github.com/jimwong/router-re/mgmtd/internal/firewall"
)

func (s *Server) registerExportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/alerts/export", s.auth(s.handleExportAlerts))
	mux.HandleFunc("POST /api/v1/ddns/ali-preview", s.auth(s.auditWrap("ddns.ali.preview", s.handleAliDNSPreview)))
	// GET /api/v1/accounting/conntrack 已在 server.go 注册到 accounting.HandleConntrack：
	// 原 handleConntrack 只读 /proc，非 root 下 500；新处理器先读 /proc 再降级 conntrack -L。
	mux.HandleFunc("GET /api/v1/exitpool/export", s.auth(s.handleExportExitPool))
	mux.HandleFunc("GET /api/v1/firewall/rule-comments", s.auth(s.handleFirewallRuleComments))
	mux.HandleFunc("GET /api/v1/dpi/plan", s.auth(s.handleDPIPlan))
}

// ---------- alerts export ----------

func (s *Server) handleExportAlerts(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format != "csv" && format != "jsonl" {
		writeJSON(w, 422, errBody(13701, "invalid format", "format 必须为 csv 或 jsonl"))
		return
	}
	level := r.URL.Query().Get("level")
	sinceStr := r.URL.Query().Get("since")
	var since time.Time
	if sinceStr != "" {
		tt, err := time.Parse(time.RFC3339, sinceStr)
		if err != nil {
			writeJSON(w, 422, errBody(13701, "invalid since", "since 必须为 RFC3339 时间"))
			return
		}
		since = tt
	}
	alerts := s.loadAlerts()
	filtered := alerting.FilterAlerts(alerts, level, since)
	if format == "csv" {
		b, err := alerting.RenderCSV(filtered)
		if err != nil {
			writeJSON(w, 500, errBody(13701, "render failed", err.Error()))
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=alerts.csv")
		w.Write(b)
		return
	}
	b, err := alerting.RenderJSONL(filtered)
	if err != nil {
		writeJSON(w, 500, errBody(13701, "render failed", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", "attachment; filename=alerts.jsonl")
	w.Write(b)
}

func (s *Server) loadAlerts() []alerting.Alert {
	return []alerting.Alert{}
}

// ---------- ddns ali preview ----------

func (s *Server) handleAliDNSPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccessKeyID     string `json:"access_key_id"`
		AccessKeySecret string `json:"access_key_secret"`
		Domain          string `json:"domain"`
		RR              string `json:"rr"`
		RecordType      string `json:"record_type"`
		Value           string          `json:"value"`
		// TTL 用 json.RawMessage 接：阿里云要求字符串，但客户端传数字 600 是最自然的写法，
		// 用 string 收会直接 422 "cannot unmarshal number into ... string"。
		// 两种都收下再归一成字符串，缺省 600。
		TTL json.RawMessage `json:"ttl"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // 静默忽略拼错的字段会让人以为配置生效了
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, 422, errBody(13702, "invalid body", "请求体不是合法 JSON，或含未知字段："+err.Error()))
		return
	}
	ttl := "600"
	if len(body.TTL) > 0 {
		raw := strings.TrimSpace(string(body.TTL))
		if raw != "null" && raw != `""` {
			raw = strings.Trim(raw, `"`)
			if _, err := strconv.Atoi(raw); err != nil {
				writeJSON(w, 422, errBody(13702, "invalid ttl", "ttl 必须是整数秒（如 600），收到 "+raw))
				return
			}
			ttl = raw
		}
	}

	if strings.TrimSpace(body.AccessKeyID) == "" || strings.TrimSpace(body.AccessKeySecret) == "" ||
		strings.TrimSpace(body.Domain) == "" || strings.TrimSpace(body.RR) == "" ||
		strings.TrimSpace(body.RecordType) == "" || strings.TrimSpace(body.Value) == "" {
		writeJSON(w, 422, errBody(13702, "missing field", "access_key_id/domain/rr/record_type/value/access_key_secret 为必填"))
		return
	}
	params, err := ddns.AliDNSRPCParams(body.AccessKeyID, body.AccessKeySecret, "UpdateDomainRecord", body.Domain, body.RR, body.RecordType, body.Value, ttl, time.Now())
	if err != nil {
		writeJSON(w, 422, errBody(13702, "invalid params", err.Error()))
		return
	}
	url := ddns.BuildAliDNSUpdateURL(params)
	writeJSON(w, 200, map[string]interface{}{"params": params, "url": url})
}
// ---------- exitpool export ----------

func (s *Server) handleExportExitPool(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "text"
	}
	if format != "text" && format != "json" {
		writeJSON(w, 422, errBody(13703, "invalid format", "format 必须为 text 或 json"))
		return
	}
	exits := s.loadExitPoolExits()
	if format == "text" {
		txt, err := exitpool.ExportText(exits)
		if err != nil {
			writeJSON(w, 500, errBody(13703, "export failed", err.Error()))
			return
		}
		writeJSON(w, 200, map[string]interface{}{"format": "text", "content": txt})
		return
	}
	b, err := exitpool.ExportJSON(exits)
	if err != nil {
		writeJSON(w, 500, errBody(13703, "export failed", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

// ---------- firewall rule comments ----------

func (s *Server) handleFirewallRuleComments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ids := q["id"]
	groups := q["group"]
	if len(ids) == 0 {
		for _, v := range q["ids"] {
			ids = append(ids, v)
		}
	}
	// flatten comma
	var flat []string
	for _, id := range ids {
		for _, part := range strings.Split(id, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				flat = append(flat, part)
			}
		}
	}
	if len(flat) == 0 {
		writeJSON(w, 422, errBody(13704, "missing id", "id 不能为空"))
		return
	}
	type item struct {
		RuleID  string `json:"rule_id"`
		Comment string `json:"comment"`
	}
	out := make([]item, 0, len(flat))
	for _, id := range flat {
		out = append(out, item{RuleID: id, Comment: firewall.CommentForRule(id, groups)})
	}
	resp := map[string]interface{}{"comments": out}
	if len(out) == 1 {
		resp["rule_id"] = out[0].RuleID
		resp["comment"] = out[0].Comment
	}
	writeJSON(w, 200, resp)
}

// ---------- dpi plan ----------

func (s *Server) handleDPIPlan(w http.ResponseWriter, r *http.Request) {
	rules := s.dpiRulesFromStore()
	plan, err := dpi.RenderPlan(rules)
	if err != nil {
		writeJSON(w, 500, errBody(13706, "render failed", err.Error()))
		return
	}
	plan["applied"] = false
	plan["note"] = "仅生成 nft 文本，不下发"
	writeJSON(w, 200, plan)
}