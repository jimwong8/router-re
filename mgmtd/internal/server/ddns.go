package server

import (
	"encoding/json"
	"net"
	"net/http"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/ddns"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

const ddnsConfigKey = "ddns/config"
const ntpConfigKey = "ntp/config"

func (s *Server) handleGetDDNSConfig(w http.ResponseWriter, r *http.Request) {
	cfg := ddns.Config{}
	raw, _ := s.store.Get("ddns", "config")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	// mask token: never echo the full token back
	out := cfg
	if out.Token != "" {
		out.Token = maskToken(out.Token)
	}
	writeJSON(w, 200, map[string]interface{}{"config": out})
}

func (s *Server) handleSetDDNSConfig(w http.ResponseWriter, r *http.Request) {
	var cfg ddns.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(10110, "json decode fail", sanitizeErrDetail(err)))
		return
	}
	// GET returns a masked token; the UI omits it when the user did not edit it,
	// and older clients may post the mask back. Preserve the stored secret.
	if raw, _ := s.store.Get("ddns", "config"); raw != "" {
		var old ddns.Config
		if json.Unmarshal([]byte(raw), &old) == nil && (cfg.Token == "" || cfg.Token == "***") {
			cfg.Token = old.Token
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(10530, "marshal failed", sanitizeErrDetail(err)))
		return
	}
	if err := s.store.Set("ddns", "config", string(b)); err != nil {
		writeJSON(w, 500, errBody(10534, "persist failed", sanitizeErrDetail(err)))
		return
	}
	out := cfg
	if out.Token != "" {
		out.Token = maskToken(out.Token)
	}
	writeJSON(w, 200, map[string]interface{}{"config": out, "saved": true})
}

func (s *Server) handleDDNSUpdate(w http.ResponseWriter, r *http.Request) {
	cfg := ddns.Config{}
	raw, _ := s.store.Get("ddns", "config")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Provider == "" {
		writeJSON(w, 400, errBody(10111, "ddns not configured", "configure a provider first"))
		return
	}
	ip, err := ddns.DetectPublicIP(nil)
	if err != nil {
		writeJSON(w, 500, errBody(10112, "public ip detect failed", sanitizeErrDetail(err)))
		return
	}
	var p ddns.Provider
	switch cfg.Provider {
	case "cloudflare", "Cloudflare":
		p = ddns.CloudflareProvider{}
	case "alidns", "AliDNS", "aliyun", "Alibaba":
		p = ddns.AliDNSProvider{}
	default:
		writeJSON(w, 400, errBody(10113, "unsupported provider", cfg.Provider))
		return
	}
	res := map[string]interface{}{"ip": ip, "provider": cfg.Provider}
	if err := p.Update(cfg, ip); err != nil {
		res["ok"] = false
		res["detail"] = sanitizeErrDetail(err)
		writeJSON(w, 200, res)
		return
	}
	res["ok"] = true
	res["detail"] = "DNS record updated"
	writeJSON(w, 200, res)
}

func (s *Server) handleGETDDNSIP(w http.ResponseWriter, r *http.Request) {
	ip, err := ddns.DetectPublicIP(nil)
	if err != nil {
		writeJSON(w, 500, errBody(10114, "public ip detect failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"ip": ip})
}

func (s *Server) handleGetNTPConfig(w http.ResponseWriter, r *http.Request) {
	cfg := ddns.NTPConfig{}
	raw, _ := s.store.Get("ntp", "config")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg})
}

func (s *Server) handleSetNTPConfig(w http.ResponseWriter, r *http.Request) {
	var cfg ddns.NTPConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(10115, "json decode fail", sanitizeErrDetail(err)))
		return
	}
	// 服务器名会被拼进 timesyncd.conf 的 NTP= 行；换行等于插入新指令。
	if err := ddns.ValidateNTPConfig(cfg); err != nil {
		writeJSON(w, 422, errBody(10115, "validation failed", sanitizeErrDetail(err)))
		return
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, 500, errBody(10530, "marshal failed", sanitizeErrDetail(err)))
		return
	}
	// 持久化必须先成功：store 写不进去还继续下发，会让运行态和重启后的状态不一致
	// （用户在界面上看到"已应用"，重启后配置回退到旧值）。
	if err := s.store.Set("ntp", "config", string(b)); err != nil {
		writeJSON(w, 500, errBody(10534, "persist failed", sanitizeErrDetail(err)))
		return
	}
	res := map[string]interface{}{
		"config":  cfg,
		"text":    ddns.RenderTimesyncd(cfg),
		"applied": false,
	}
	// 启用和停用都要真正下发。原来只有启用时才调 Apply，禁用时只是把
	// 配置写进 store 就返回 applied:false——关掉的 NTP 其实还在同步。
	err = ddns.ApplyTimesyncd(execx.DefaultRunner{}, cfg)
	res["applied"] = err == nil
	if err != nil {
		res["reason"] = err.Error()
	} else if cfg.Enabled {
		res["reason"] = "timesyncd 已按新配置重启"
	} else {
		res["reason"] = "timesyncd 已停止"
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleNTPStatus(w http.ResponseWriter, r *http.Request) {
	st, err := ddns.Status(execx.DefaultRunner{})
	if err != nil {
		writeJSON(w, 500, errBody(10116, "ntp status failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, st)
}

func maskToken(t string) string {
	if len(t) <= 4 {
		return "****"
	}
	return t[:2] + "****" + t[len(t)-2:]
}

var _ = net.ParseIP
var _ = time.Now
