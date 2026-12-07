package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/storage"
)

const (
	errBackupBody    = 13300
	errBackupBuild   = 13301
	errBackupEncrypt = 13302
	errBackupImport  = 13303
	errBackupMethod  = 13304
)

// registerBackupRoutes has no *Server parameter yet (two-stage rollout: the
// follow-up task mounts these routes in server.go). The handlers need the live
// store, so server.go must call attachBackupRoutesServer(s) first.
var backupRoutesServer *Server

func attachBackupRoutesServer(s *Server) { backupRoutesServer = s }

// backupFallbackKeys is used only when the store does not expose Export().
// Every key below is read from real store usage in the codebase (not invented).
var backupFallbackKeys = map[string][]string{
	"dhcp":     {"server", "domain"},
	"firewall": {"config", "rules", "ruleset"},
	"network":  {"config"},
	"dns":      {"proxy", "multiline"},
	"system":   {"time", "kernel_params"},
	"ipv6":     {"wan", "acl", "ndp_relay", "ra", "ra_advanced"},
	"vpn":      {"openvpn", "l2tp", "pptp"},
	"wg":       {"interface", "address", "listen_port", "private_key"},
}

// collectBackupPayload returns a JSON object of module -> option -> value for
// the requested modules. Export() is preferred: guessing option names misses
// keys. The fixed map is only a fallback for stores without that capability.
func (s *Server) collectBackupPayload(modules []string) ([]byte, []string, error) {
	raw := map[string]string{}
	if ex, ok := s.store.(storeExporter); ok {
		for k, v := range ex.Export() {
			if v != "" {
				raw[k] = v
			}
		}
	} else {
		for mod, opts := range backupFallbackKeys {
			for _, opt := range opts {
				v, err := s.store.Get(mod, opt)
				if err != nil {
					return nil, nil, err
				}
				if v != "" {
					raw[mod+"."+opt] = v
				}
			}
		}
	}

	wanted := map[string]bool{}
	for _, m := range modules {
		m = strings.TrimSpace(m)
		if m != "" {
			wanted[m] = true
		}
	}
	out := map[string]map[string]string{}
	for k, v := range raw {
		mod, opt, ok := strings.Cut(k, ".")
		if !ok || mod == "" || opt == "" {
			continue
		}
		if len(wanted) > 0 && !wanted[mod] {
			continue
		}
		if out[mod] == nil {
			out[mod] = map[string]string{}
		}
		out[mod][opt] = v
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return nil, nil, err
	}
	mods := make([]string, 0, len(out))
	for m := range out {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	return payload, mods, nil
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string   `json:"passphrase"`
		Modules    []string `json:"modules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errBackupBody, "invalid body", err.Error()))
		return
	}
	now := time.Now()
	payload, mods, err := s.collectBackupPayload(req.Modules)
	if err != nil {
		writeJSON(w, 500, errBody(errBackupBuild, "backup build failed", err.Error()))
		return
	}
	bundle := storage.BuildBackup(payload, mods, now)
	resp := map[string]interface{}{
		"bundle":   bundle,
		"filename": "router-re-backup-" + now.Format("20060102-150405") + ".json",
	}
	if req.Passphrase == "" {
		resp["warning"] = "未提供 passphrase，备份为明文，请妥善保管"
	} else {
		bundle, err = storage.EncryptBackup(bundle, req.Passphrase)
		if err != nil {
			writeJSON(w, 422, errBody(errBackupEncrypt, "invalid passphrase", err.Error()))
			return
		}
		resp["bundle"] = bundle
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleImportBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bundle     storage.BackupBundle `json:"bundle"`
		Passphrase string               `json:"passphrase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(errBackupBody, "invalid body", err.Error()))
		return
	}
	if err := storage.VerifyBackup(req.Bundle); err != nil {
		writeJSON(w, 422, errBody(errBackupImport, "invalid backup bundle", err.Error()))
		return
	}
	plain := req.Bundle.Payload
	if req.Bundle.Manifest.Encrypted {
		if req.Passphrase == "" {
			writeJSON(w, 422, errBody(errBackupImport, "passphrase required", "encrypted bundle needs passphrase"))
			return
		}
		var err error
		plain, err = storage.DecryptBackup(req.Bundle, req.Passphrase)
		if err != nil {
			writeJSON(w, 422, errBody(errBackupImport, "invalid backup bundle", err.Error()))
			return
		}
	}
	var payload map[string]map[string]string
	if err := json.Unmarshal(plain, &payload); err != nil {
		writeJSON(w, 422, errBody(errBackupImport, "invalid backup payload", err.Error()))
		return
	}
	mods := make([]string, 0, len(payload))
	entries := 0
	for m, kv := range payload {
		mods = append(mods, m)
		entries += len(kv)
	}
	sort.Strings(mods)
	writeJSON(w, 200, map[string]interface{}{
		"validated": true,
		"modules":   mods,
		"entries":   entries,
		"applied":   false,
		"detail":    "仅校验，未写入 store",
	})
}

func registerBackupRoutes(mux *http.ServeMux) {
	// 注意：既要显式带方法，又要给 GET 一个带说明的 405。
	// 若只写 "POST /..."，GET 会被 mux 直接拒成裸 "Method Not Allowed"，
	// 用户看不到「请改用 POST」的说明（TestBackupAPIGetExportIs405 就是查这个）。
	// 必须**显式带方法**注册：无方法的 "/api/v1/backup/export" 会和 web 嵌入的
	// "GET /" 冲突（ServeMux: 前者匹配所有方法但路径更具体 → 注册期 panic，
	// 实测 panic: pattern ... conflicts with pattern "GET /"）。
	// 所以 GET 和 POST 各注册一条：GET 返回 405 并说明改用 POST。
	h := func(w http.ResponseWriter, r *http.Request) {
		if backupRoutesServer == nil {
			writeJSON(w, 500, errBody(errBackupBuild, "backup server unavailable", "attach server before registering routes"))
			return
		}
		switch r.Method {
		case http.MethodPost:
			backupRoutesServer.handleExportBackup(w, r)
		case http.MethodGet:
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "GET 导出会把 passphrase 放进 query，不安全；请改用 POST"))
		default:
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "only POST is allowed"))
		}
	}
	mux.HandleFunc("POST /api/v1/backup/export", h)
	mux.HandleFunc("GET /api/v1/backup/export", h)
	mux.HandleFunc("POST /api/v1/backup/import/validate", func(w http.ResponseWriter, r *http.Request) {
		if backupRoutesServer == nil {
			writeJSON(w, 500, errBody(errBackupBuild, "backup server unavailable", "attach server before registering routes"))
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "only POST is allowed"))
			return
		}
		backupRoutesServer.handleImportBackup(w, r)
	})
}
