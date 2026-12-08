package server

// 告警规则触发引擎路由：周期调度在 alertengine.go，这里只负责注册与汇报。
//
//   - GET  /api/v1/alerting/engine/status 立即返回当前状态（不跑 tick）
//   - POST /api/v1/alerting/engine/eval   立即跑一轮并返回同样结构（供测试手动触发）

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// alertEngineAuth 与 s.auth 同源（token/会话代数/角色校验），仅跳过空 body 守卫：
// eval 是动作型端点（不带参数立即跑一轮），空 body 就是它的契约；
// 它本该进 empty_body_guard.go 的 emptyBodyOK 白名单，但该文件不在本任务可改范围内。
func (s *Server) alertEngineAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			writeJSON(w, 401, errBody(10003, "unauthorized", "missing token"))
			return
		}
		sub, iat, ver, err := s.tm.VerifyWithVersion(tok)
		if err != nil {
			writeJSON(w, 401, errBody(10003, "unauthorized", "invalid token"))
			return
		}
		if !s.sessionValid(sub, iat, ver) {
			s.logAudit(r, "authz.stale_session", sub, "fail", r.Method+" "+r.URL.Path)
			writeJSON(w, 401, errBody(10003, "unauthorized", "密码已修改，请重新登录"))
			return
		}
		if !s.roleAllows(sub, r.Method, r.URL.Path) {
			s.logAudit(r, "authz.deny", sub, "fail", r.Method+" "+r.URL.Path)
			writeJSON(w, 403, errBody(10006, "forbidden", "当前角色无权执行该操作"))
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKeyActor, sub)))
	}
}

func (s *Server) registerAlertEngineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/alerting/engine/status", s.auth(s.handleAlertEngineStatus))
	mux.HandleFunc("POST /api/v1/alerting/engine/eval", s.alertEngineAuth(s.auditWrap("alerting.engine.eval", s.handleAlertEngineEval)))
	s.ensureAlertEngineStarted()
}

// handleAlertEngineStatus 返回引擎运行状态：running/rules_total/last_eval_at/fired 历史/skipped。
func (s *Server) handleAlertEngineStatus(w http.ResponseWriter, r *http.Request) {
	resp, err := s.engineSnapshot()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13932, "engine status failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleAlertEngineEval 立即跑一轮比对并返回当前状态。
func (s *Server) handleAlertEngineEval(w http.ResponseWriter, r *http.Request) {
	resp, err := s.engineTick(time.Now())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13932, "engine eval failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
