package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

const (
	errClassStatsBody     = 13500
	errClassStatsDiff     = 13501
	errClassStatsElapsed  = 13502
	errPortGroupsBody     = 13503
	errPortGroupsValid    = 13504
	errFirewallExpandBody = 13505
	errFirewallExpand     = 13506
)

func loadPortGroups(s *Server) map[string][]string {
	out := map[string][]string{}
	if raw, _ := s.store.Get("firewall", "port_groups"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = map[string][]string{}
	}
	return out
}

func (s *Server) handleGetHTBClassStats(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "eth0"
	}
	runner := execx.DefaultRunner{}
	out, err := runner.Run("tc", "-s", "class", "show", "dev", iface, "parent", "1:")
	stats := []htb.ClassStat{}
	if err == nil && strings.TrimSpace(out) != "" {
		parsed, perr := htb.ParseTCClassStats(out)
		if perr == nil {
			stats = parsed
		}
	}
	if stats == nil {
		stats = []htb.ClassStat{}
	}
	if len(stats) == 0 {
		writeJSON(w, 200, map[string]interface{}{
			"iface":     iface,
			"classes":   []htb.ClassStat{},
			"formatted": map[string]string{},
			"note":      "no htb classes on " + iface,
		})
		return
	}
	formatted := map[string]string{}
	for _, st := range stats {
		formatted[st.ClassID] = htb.FormatRate(st.RateMbit * 1000000)
	}
	writeJSON(w, 200, map[string]interface{}{
		"iface":     iface,
		"classes":   stats,
		"formatted": formatted,
	})
}

func (s *Server) handleDiffHTBClassStats(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Iface      string          `json:"iface"`
		Prev       []htb.ClassStat `json:"prev"`
		Cur        []htb.ClassStat `json:"cur"`
		ElapsedSec float64         `json:"elapsed_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(errClassStatsBody, "invalid body", err.Error()))
		return
	}
	if req.ElapsedSec <= 0 {
		writeJSON(w, 422, errBody(errClassStatsElapsed, "elapsed_sec must be > 0", "got <=0"))
		return
	}
	classes := htb.DiffClassStats(req.Prev, req.Cur, req.ElapsedSec)
	if classes == nil {
		classes = []htb.ClassStat{}
	}
	writeJSON(w, 200, map[string]interface{}{
		"classes": classes,
	})
}

func (s *Server) handleGetPortGroups(w http.ResponseWriter, r *http.Request) {
	groups := loadPortGroups(s)
	writeJSON(w, 200, map[string]interface{}{
		"groups": groups,
	})
}

func (s *Server) handleSetPortGroups(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Groups map[string][]string `json:"groups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(errPortGroupsBody, "invalid body", err.Error()))
		return
	}
	if req.Groups == nil {
		req.Groups = map[string][]string{}
	}
	names := make([]string, 0, len(req.Groups))
	for n := range req.Groups {
		names = append(names, n)
	}
	if err := firewall.ValidateGroupNames(names); err != nil {
		writeJSON(w, 422, errBody(errPortGroupsValid, "invalid port group name", err.Error()))
		return
	}
	b, err := json.Marshal(req.Groups)
	if err != nil {
		writeJSON(w, 500, errBody(errPortGroupsBody, "save failed", err.Error()))
		return
	}
	if err := s.store.Set("firewall", "port_groups", string(b)); err != nil {
		writeJSON(w, 500, errBody(errPortGroupsBody, "save failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"saved": true,
		"count": len(req.Groups),
	})
}

func (s *Server) handleFirewallExpand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DPort string `json:"dport"`
		Addr  string `json:"addr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(errFirewallExpandBody, "invalid body", err.Error()))
		return
	}
	groups := loadPortGroups(s)
	// dport 与 addr 都必须可单独使用：只填一个时只展开那一个。
	// 之前两边都无条件展开，只传 dport 会被 ExpandAddrGroups("") 判成
	// 「地址列表为空」而 422 —— 实际只要端口组的场景完全合法。
	if strings.TrimSpace(req.DPort) == "" && strings.TrimSpace(req.Addr) == "" {
		writeJSON(w, 422, errBody(errFirewallExpandBody, "empty request", "dport 与 addr 至少需要填一个"))
		return
	}
	dport := ""
	if strings.TrimSpace(req.DPort) != "" {
		var err error
		dport, err = firewall.ExpandPortGroups(req.DPort, groups)
		if err != nil {
			writeJSON(w, 422, errBody(errFirewallExpand, "expand failed", err.Error()))
			return
		}
	}
	addr := []string{}
	if strings.TrimSpace(req.Addr) != "" {
		var err error
		addr, err = firewall.ExpandAddrGroups(req.Addr, groups)
		if err != nil {
			writeJSON(w, 422, errBody(errFirewallExpand, "expand failed", err.Error()))
			return
		}
	}
	if addr == nil {
		addr = []string{}
	}
	writeJSON(w, 200, map[string]interface{}{
		"dport": dport,
		"addr":  addr,
	})
}
