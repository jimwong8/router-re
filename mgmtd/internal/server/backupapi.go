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
	// 13305：apply 接口没带 confirm=true。恢复会覆盖现行配置，
	// 必须显式确认，缺失直接拒（与 /config/restore 的 10225 同一取舍）。
	errBackupConfirmRequired = 13305
	// 13306：apply 写入失败（已回滚到快照）。
	errBackupApply = 13306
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
	req := decodeBackupImportReq(w, r)
	if req == nil {
		return
	}
	payload, mods, entries := s.verifiedBackupPayload(w, req.Bundle, req.Passphrase)
	if payload == nil {
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"validated": true,
		"modules":   mods,
		"entries":   entries,
		"applied":   false,
		"detail":    "仅校验，未写入 store；确认要恢复请调 POST /api/v1/backup/import/apply 并带 confirm=true",
	})
}

// verifiedBackupPayload 走完校验+解密+解码，成功时返回 (payload, 模块清单, 条目数)。
// 校验/解密失败已在此写好响应，调用方拿到 nil 直接返回即可——validate 与 apply
// 必须共用同一条路径，否则会出现「validate 说通过、apply 却拒」的分歧。
func (s *Server) verifiedBackupPayload(w http.ResponseWriter, bundle storage.BackupBundle, passphrase string) (map[string]map[string]string, []string, int) {
	if err := storage.VerifyBackup(bundle); err != nil {
		writeJSON(w, 422, errBody(errBackupImport, "invalid backup bundle", err.Error()))
		return nil, nil, 0
	}
	plain := bundle.Payload
	if bundle.Manifest.Encrypted {
		if passphrase == "" {
			writeJSON(w, 422, errBody(errBackupImport, "passphrase required", "encrypted bundle needs passphrase"))
			return nil, nil, 0
		}
		var err error
		plain, err = storage.DecryptBackup(bundle, passphrase)
		if err != nil {
			writeJSON(w, 422, errBody(errBackupImport, "invalid backup bundle", err.Error()))
			return nil, nil, 0
		}
	}
	var payload map[string]map[string]string
	if err := json.Unmarshal(plain, &payload); err != nil {
		writeJSON(w, 422, errBody(errBackupImport, "invalid backup payload", err.Error()))
		return nil, nil, 0
	}
	mods := make([]string, 0, len(payload))
	entries := 0
	for m, kv := range payload {
		mods = append(mods, m)
		entries += len(kv)
	}
	sort.Strings(mods)
	return payload, mods, entries
}

func decodeBackupImportReq(w http.ResponseWriter, r *http.Request) *struct {
	Bundle     storage.BackupBundle `json:"bundle"`
	Passphrase string               `json:"passphrase"`
	Confirm    bool                 `json:"confirm"`
} {
	req := &struct {
		Bundle     storage.BackupBundle `json:"bundle"`
		Passphrase string               `json:"passphrase"`
		Confirm    bool                 `json:"confirm"`
	}{}
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeJSON(w, 400, errBody(errBackupBody, "invalid body", err.Error()))
		return nil
	}
	return req
}

// handleImportBackupApply 真正把备份写进 store。
//
// 此前这个页面点「恢复」只会调 validate（applied:false），用户以为恢复了其实什么都没写。
// 安全与 /config/restore 对齐：必须 confirm=true；先打快照，任一段写入失败立即回滚整批，
// 绝不留半套配置。
func (s *Server) handleImportBackupApply(w http.ResponseWriter, r *http.Request) {
	req := decodeBackupImportReq(w, r)
	if req == nil {
		return
	}
	if !req.Confirm {
		writeJSON(w, 422, errBody(errBackupConfirmRequired, "restore requires confirm=true",
			"恢复会覆盖当前配置。先调 /backup/import/validate 看模块与条目数，确认无误后再带 confirm=true 调本接口。"))
		return
	}
	payload, mods, entries := s.verifiedBackupPayload(w, req.Bundle, req.Passphrase)
	if payload == nil {
		return
	}
	snap, snapErr := s.store.Snapshot()
	if snapErr != nil {
		writeJSON(w, 500, errBody(errBackupApply, "snapshot failed", snapErr.Error()))
		return
	}
	for mod, kv := range payload {
		for opt, v := range kv {
			if err := s.store.Set(mod, opt, v); err != nil {
				_ = s.store.Rollback(snap)
				writeJSON(w, 500, errBody(errBackupApply, "restore failed 已回滚",
					"module "+mod+" option "+opt+" write failed: "+err.Error()))
				return
			}
		}
	}
	writeJSON(w, 200, map[string]interface{}{
		"applied": true,
		"modules": mods,
		"entries": entries,
		"detail":  "已写入 store（恢复前快照已保存，失败自动回滚）",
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
			backupRoutesServer.auditWrap("backup.export", backupRoutesServer.handleExportBackup)(w, r)
		case http.MethodGet:
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "GET 导出会把 passphrase 放进 query，不安全；请改用 POST"))
		default:
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "only POST is allowed"))
		}
	}
	// 鉴权（2026-12-07 补）：此前这三条路由裸注册、无 s.auth()——
	// 实测无 token 调 POST /backup/export 直接 200 把全量配置导出。
	// 导出含全部 store 值、恢复会覆盖现行配置，两者都必须是管理员操作。
	// apply 额外走 auditWrap 留痕，与 /config/restore 对齐。
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if backupRoutesServer == nil {
				writeJSON(w, 500, errBody(errBackupBuild, "backup server unavailable", "attach server before registering routes"))
				return
			}
			backupRoutesServer.auth(h)(w, r)
		}
	}
	mux.HandleFunc("POST /api/v1/backup/export", auth(h))
	mux.HandleFunc("GET /api/v1/backup/export", auth(h))
	mux.HandleFunc("POST /api/v1/backup/import/validate", auth(func(w http.ResponseWriter, r *http.Request) {
		if backupRoutesServer == nil {
			writeJSON(w, 500, errBody(errBackupBuild, "backup server unavailable", "attach server before registering routes"))
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "only POST is allowed"))
			return
		}
		backupRoutesServer.handleImportBackup(w, r)
	}))
	mux.HandleFunc("POST /api/v1/backup/import/apply", auth(func(w http.ResponseWriter, r *http.Request) {
		if backupRoutesServer == nil {
			writeJSON(w, 500, errBody(errBackupBuild, "backup server unavailable", "attach server before registering routes"))
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, errBody(errBackupMethod, "method not allowed", "only POST is allowed"))
			return
		}
		backupRoutesServer.auditWrap("backup.restore", backupRoutesServer.handleImportBackupApply)(w, r)
	}))
}
