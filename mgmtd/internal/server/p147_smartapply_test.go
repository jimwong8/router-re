package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// htbRecRunner 记录一切被执行的下发命令，用来断言「有没有真的动内核」。
// 它同时模拟 tc 的回读：htb.Apply 建完类会 `tc class show dev X` 核对数量，
// 假 runner 若一律回空串，apply 必然判 readback mismatch——那是替身失真，
// 不是被测代码的问题。所以它把「建过的类」记下来，回读时原样吐回去。
type htbRecRunner struct {
	mu    sync.Mutex
	calls [][]string
	// readback 由消费方直接指定 tc class show 的返回文本；为空时按 created 生成。
	readback string
	created  map[int]bool
}

func (r *htbRecRunner) Run(name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string{name}, args...))
	if name == "tc" && len(args) >= 3 && args[0] == "class" && args[1] == "add" {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "classid" && strings.HasPrefix(args[i+1], "1:") {
				if id, err := strconv.Atoi(strings.TrimPrefix(args[i+1], "1:")); err == nil {
					if r.created == nil {
						r.created = map[int]bool{}
					}
					r.created[id] = true
				}
			}
		}
	}
	if name == "tc" && len(args) == 4 && args[0] == "class" && args[1] == "show" && args[2] == "dev" {
		if r.readback != "" {
			return r.readback, nil
		}
		var b strings.Builder
		for id := range r.created {
			fmt.Fprintf(&b, "class htb 1:%d root prio 0 rate 10Mbit\n", id)
		}
		return b.String(), nil
	}
	return "", nil
}

func (r *htbRecRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

func (r *htbRecRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// smartPlan 是一个能通过 htb.Validate 的最小规划存档。
const smartPlan = `{"iface":"eth0","root_rate_mbit":100,"default_class":"","classes":[{"name":"a001","rate_mbit":10,"ceil_mbit":100,"priority":4,"match_dst_ips":["10.0.0.1"]}],"enabled":true}`

func newHTBTestServer(t *testing.T) *Server {
	t.Helper()
	// 不覆盖账号：loginToken 用的是 New() 的默认 admin/admin123。
	s := New(Config{
		Addr:      ":0",
		SecretKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	s.aclApplier = &htbRecRunner{}
	return s
}

func postSmartApply(t *testing.T, s *Server, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/htb/smart-apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec
}

// 1) 没有 smart-plan 存档 → 422 且错误码必须是 11018，一条命令都不许执行。
func TestHTBSmartApplyNoPlan(t *testing.T) {
	s := newHTBTestServer(t)
	token := loginToken(t, s)

	rec := postSmartApply(t, s, token, `{"confirm":true}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("非 JSON: %v (%s)", err, rec.Body.String())
	}
	if body["code"] != "11018" {
		t.Fatalf("code = %q, want 11018", body["code"])
	}
	if n := s.aclApplier.(*htbRecRunner).count(); n != 0 {
		t.Fatalf("无存档时不应下发，实际执行了 %d 条命令", n)
	}
}

// 2) confirm=false → 只回 dry-run，applied=false，且 runner 收到 0 条命令。
// 这条是破坏性路径的核心断言：光看 HTTP 200 不够，必须看「有没有真下发」。
func TestHTBSmartApplyConfirmFalseDoesNotDispatch(t *testing.T) {
	s := newHTBTestServer(t)
	token := loginToken(t, s)
	if err := s.store.Set("htb", "smart-plan", smartPlan); err != nil {
		t.Fatalf("写入存档失败: %v", err)
	}

	rec := postSmartApply(t, s, token, `{"confirm":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("非 JSON: %v (%s)", err, rec.Body.String())
	}
	if body["applied"] != false {
		t.Fatalf("applied = %v, want false", body["applied"])
	}
	if body["dry_run"] != true {
		t.Fatalf("dry_run = %v, want true", body["dry_run"])
	}
	if script, _ := body["script"].(string); !strings.Contains(script, "tc qdisc") {
		t.Fatalf("dry-run 应回显待执行脚本，实际 script = %q", script)
	}
	if n := s.aclApplier.(*htbRecRunner).count(); n != 0 {
		t.Fatalf("confirm=false 却下发了 %d 条命令（破坏性操作必须在确认前完全不动内核）", n)
	}
}

// 3) 不带 confirm 字段（缺省 false）同样不许下发。
func TestHTBSmartApplyMissingConfirmDoesNotDispatch(t *testing.T) {
	s := newHTBTestServer(t)
	token := loginToken(t, s)
	if err := s.store.Set("htb", "smart-plan", smartPlan); err != nil {
		t.Fatal(err)
	}
	rec := postSmartApply(t, s, token, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["applied"] != false {
		t.Fatalf("applied = %v, want false", body["applied"])
	}
	if n := s.aclApplier.(*htbRecRunner).count(); n != 0 {
		t.Fatalf("缺省 confirm 却下发了 %d 条命令", n)
	}
}

// 4) confirm=true → 真的走 htb.Apply（runner 收到命令），成功下发后存档成为当前配置。
func TestHTBSmartApplyConfirmTrueDispatches(t *testing.T) {
	s := newHTBTestServer(t)
	token := loginToken(t, s)
	if err := s.store.Set("htb", "smart-plan", smartPlan); err != nil {
		t.Fatal(err)
	}

	rec := postSmartApply(t, s, token, `{"confirm":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["applied"] != true {
		t.Fatalf("applied = %v, want true (detail=%v)", body["applied"], body["detail"])
	}
	if n := s.aclApplier.(*htbRecRunner).count(); n == 0 {
		t.Fatal("confirm=true 应执行下发的 tc 命令，实际一条都没执行")
	}
	if raw, _ := s.store.Get("htb", htbStoreKey); raw == "" {
		t.Fatal("下发成功后应把该配置写为当前配置（GET /htb/config 才不会回显旧值）")
	}
}

// 5) 存档里的规划非法（负带宽）→ 422，且不下发。
func TestHTBSmartApplyRejectsInvalidPlan(t *testing.T) {
	s := newHTBTestServer(t)
	token := loginToken(t, s)
	if err := s.store.Set("htb", "smart-plan", `{"iface":"eth0","root_rate_mbit":-1,"classes":[]}`); err != nil {
		t.Fatal(err)
	}
	rec := postSmartApply(t, s, token, `{"confirm":true}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if n := s.aclApplier.(*htbRecRunner).count(); n != 0 {
		t.Fatalf("非法规划不应下发，实际执行了 %d 条命令", n)
	}
}

// 6) 端点确实注册在 server.go 的路由表里：未带 token 时是 401 而不是 404。
func TestHTBSmartApplyRouteRegistered(t *testing.T) {
	s := newHTBTestServer(t)
	rec := postSmartApply(t, s, "", `{"confirm":false}`)
	if rec.Code == http.StatusNotFound {
		t.Fatal("POST /api/v1/htb/smart-apply 未注册（404）")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未认证请求应 401，实得 %d", rec.Code)
	}
}
