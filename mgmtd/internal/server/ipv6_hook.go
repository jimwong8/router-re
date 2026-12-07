package server

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

func (s *Server) handleIPv6AutoPrefix(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Delegated    string `json:"delegated"`
		DelegatedLen int    `json:"delegated_len"`
		LANIndex     int    `json:"lan_index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(10535, "invalid body", err.Error()))
		return
	}
	sub, subLen, err := ipv6.SubPrefix(req.Delegated, req.DelegatedLen, req.LANIndex)
	if err != nil {
		writeJSON(w, 422, errBody(10536, "subprefix failed", err.Error()))
		return
	}
	addr, _, err := ipv6.AutoPrefixForLAN(req.Delegated, req.DelegatedLen, req.LANIndex)
	if err != nil {
		writeJSON(w, 422, errBody(10537, "autoprefix failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"sub_prefix": sub,
		"sub_len":    subLen,
		"address":    addr,
	})
}

func (s *Server) handleIPv6PrefixHook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Old    ipv6.PrefixState `json:"old"`
		New    ipv6.PrefixState `json:"new"`
		OldRaw string           `json:"old_raw"`
		NewRaw string           `json:"new_raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11000, "invalid body", err.Error()))
		return
	}
	old := req.Old
	newSt := req.New
	if req.OldRaw != "" || req.NewRaw != "" {
		o, n, err := ipv6.ParseDelegatedPrefixChange(req.OldRaw, req.NewRaw)
		if err != nil {
			writeJSON(w, 422, errBody(11001, "parse failed", err.Error()))
			return
		}
		old = o
		newSt = n
		if req.Old.LANIface != "" {
			old.LANIface = req.Old.LANIface
		}
		if req.New.LANIface != "" {
			newSt.LANIface = req.New.LANIface
		}
		if req.Old.LANIndex != 0 {
			old.LANIndex = req.Old.LANIndex
		}
		if req.New.LANIndex != 0 {
			newSt.LANIndex = req.New.LANIndex
		}
	}
	actions, err := ipv6.DiffPrefix(old, newSt)
	if err != nil {
		writeJSON(w, 422, errBody(11002, "diff failed", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"actions": actions})
}
