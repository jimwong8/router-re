package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/acl"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

// 错误码 13600 起（13500-13506 已被 qosroutes.go 占用）。
const (
	errACLStrictBody      = 13600
	errACLStrictValidate  = 13601
	errHTBUsableRateParam = 13602
	errHTBRootBody        = 13603
	errHTBRootApply       = 13604
)

func (s *Server) handleGetACLStrict(w http.ResponseWriter, r *http.Request) {
	raw, _ := s.store.Get("acl", "strict")
	cfg := acl.StrictMode{Bindings: []acl.StrictBinding{}}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Bindings == nil {
		cfg.Bindings = []acl.StrictBinding{}
	}
	writeJSON(w, 200, cfg)
}

func (s *Server) handleSetACLStrict(w http.ResponseWriter, r *http.Request) {
	var cfg acl.StrictMode
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 422, errBody(errACLStrictBody, "invalid body", err.Error()))
		return
	}
	if err := cfg.Validate(); err != nil {
		writeJSON(w, 422, errBody(errACLStrictValidate, "invalid strict mode", err.Error()))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(errACLStrictBody, "save failed", err.Error()))
		return
	}
	if err := s.store.Set("acl", "strict", string(b)); err != nil {
		writeJSON(w, 500, errBody(errACLStrictBody, "save failed", err.Error()))
		return
	}
	plan, err := cfg.RenderNft()
	if err != nil {
		writeJSON(w, 422, errBody(errACLStrictValidate, "render failed", err.Error()))
		return
	}
	if plan == nil {
		plan = []acl.NftRule{}
	}
	warnings := cfg.Warnings()
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied":  false,
		"config":   cfg,
		"plan":     plan,
		"warnings": warnings,
		"detail":   "仅保存并生成 nft 规则，未下发",
	})
}

func (s *Server) handleGetHTBUsableRate(w http.ResponseWriter, r *http.Request) {
	rated := 100.0
	if v := r.URL.Query().Get("rated_mbit"); v != "" {
		var f float64
		if _, err := json.Number(v).Float64(); err == nil {
			f, _ = json.Number(v).Float64()
		}
		rated = f
	}
	media := r.URL.Query().Get("media")
	if media == "" {
		media = "pppoe"
	}
	usable, err := htb.UsableRate(rated, media)
	if err != nil {
		writeJSON(w, 422, errBody(errHTBUsableRateParam, "invalid params", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"rated_mbit":  rated,
		"media":       media,
		"usable_mbit": usable,
		"explain":     htb.ExplainDerate(rated, media),
	})
}

func (s *Server) handleSetHTBRoot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Iface     string  `json:"iface"`
		RatedMbit float64 `json:"rated_mbit"`
		Media     string  `json:"media"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(errHTBRootBody, "invalid body", err.Error()))
		return
	}
	if strings.TrimSpace(req.Iface) == "" {
		writeJSON(w, 422, errBody(errHTBRootBody, "iface required", "iface 不能为空"))
		return
	}
	if req.Media == "" {
		req.Media = "pppoe"
	}
	usable, err := htb.UsableRate(req.RatedMbit, req.Media)
	if err != nil {
		writeJSON(w, 422, errBody(errHTBRootBody, "invalid params", err.Error()))
		return
	}
	runner := execx.DefaultRunner{}
	if _, _, err := htb.EnsureRootQdisc(runner, req.Iface, usable); err != nil {
		writeJSON(w, 500, errBody(errHTBRootApply, "apply failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"iface":        req.Iface,
		"rated_mbit":   req.RatedMbit,
		"applied_mbit": usable,
		"applied":      true,
	})
}
