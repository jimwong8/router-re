package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// arpBindStubRunner 是 aclApplier 的替身：`ip -j neigh show` 返回固定表，
// 其余命令记录后成功。
type arpBindStubRunner struct {
	calls [][]string
}

func (r *arpBindStubRunner) Run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	if name == "ip" && len(args) >= 3 && args[0] == "-j" && args[1] == "neigh" {
		return `[{"dev":"br-lan","dst":"192.168.1.10","lladdr":"aa:bb:cc:dd:ee:10","state":["REACHABLE"]}]`, nil
	}
	return "", nil
}

func (r *arpBindStubRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

func (r *arpBindStubRunner) mutateCalls() int {
	n := 0
	for _, c := range r.calls {
		if len(c) >= 3 && c[0] == "ip" && c[1] == "neigh" && (c[2] == "replace" || c[2] == "del") {
			n++
		}
	}
	return n
}

func newArpBindTestServer(t *testing.T) (*Server, string, *arpBindStubRunner) {
	t.Helper()
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	s.aclApplier = &arpBindStubRunner{}
	token := loginToken(t, s)
	return s, token, s.aclApplier.(*arpBindStubRunner)
}

func doArpBind(t *testing.T, s *Server, token, method, body string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "/api/v1/arp/bindings", rd)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	var m map[string]interface{}
	_ = json.Unmarshal(rr.Body.Bytes(), &m)
	return rr, m
}

func TestArpBindingsListMarksBound(t *testing.T) {
	s, token, _ := newArpBindTestServer(t)
	rr, m := doArpBind(t, s, token, "GET", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET bindings: %d %s", rr.Code, rr.Body.String())
	}
	rows, _ := m["bindings"].([]interface{})
	if len(rows) != 1 {
		t.Fatalf("应返回 1 条，实际 %d: %s", len(rows), rr.Body.String())
	}
	row := rows[0].(map[string]interface{})
	if row["bound"] != false || row["state"] != "REACHABLE" {
		t.Fatalf("行内容不对: %v", row)
	}
}

func TestArpBindingsPostRejectsInjectionBeforeExec(t *testing.T) {
	s, token, runner := newArpBindTestServer(t)
	body := `{"bindings":[{"iface":"br-lan; touch /tmp/x","ip":"192.168.1.10","mac":"aa:bb:cc:dd:ee:10"}]}`
	rr, m := doArpBind(t, s, token, "POST", body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("全部失败应返回 422，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if n := runner.mutateCalls(); n != 0 {
		t.Fatalf("非法输入不应执行任何 ip neigh replace/del，实际 %d 次", n)
	}
	results, _ := m["results"].([]interface{})
	if len(results) != 1 || results[0].(map[string]interface{})["ok"] != false {
		t.Fatalf("每条的失败结果缺失: %s", rr.Body.String())
	}
	if e := results[0].(map[string]interface{})["error"]; e == nil || e == "" {
		t.Fatal("失败条目应带 error 说明")
	}
}

func TestArpBindingsPostPartialSuccess(t *testing.T) {
	s, token, runner := newArpBindTestServer(t)
	body := `{"bindings":[
		{"iface":"br-lan","ip":"192.168.1.10","mac":"AA:BB:CC:DD:EE:10"},
		{"iface":"br-lan","ip":"192.168.1.11","mac":"not-a-mac"}]}`
	rr, m := doArpBind(t, s, token, "POST", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("部分成功应返回 200，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if m["ok"] != float64(1) || m["failed"] != float64(1) {
		t.Fatalf("ok/failed 计数不对: %s", rr.Body.String())
	}
	if n := runner.mutateCalls(); n != 1 {
		t.Fatalf("应只执行 1 次 replace，实际 %d", n)
	}
}

func TestArpBindingsRejectsBadBody(t *testing.T) {
	s, token, runner := newArpBindTestServer(t)
	cases := []struct {
		body string
		code int
	}{
		{`{"bindings":[]}`, http.StatusUnprocessableEntity},
		{`not json`, http.StatusBadRequest},
		{`{"bindings":[{"iface":"eth0","ip":"1.2.3.4","mac":"aa:bb:cc:dd:ee:01"}],"extra":1}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		rr, _ := doArpBind(t, s, token, "POST", c.body)
		if rr.Code != c.code {
			t.Errorf("body %q 期望 %d 实际 %d: %s", c.body, c.code, rr.Code, rr.Body.String())
		}
	}
	if n := runner.mutateCalls(); n != 0 {
		t.Fatalf("坏请求不应执行任何变更命令，实际 %d", n)
	}
}

func TestArpBindingsDelete(t *testing.T) {
	s, token, runner := newArpBindTestServer(t)
	rr, m := doArpBind(t, s, token, "DELETE", `{"bindings":[{"iface":"br-lan","ip":"192.168.1.10"}]}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE 应 200，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if m["ok"] != float64(1) {
		t.Fatalf("解绑应成功: %s", rr.Body.String())
	}
	if n := runner.mutateCalls(); n != 1 {
		t.Fatalf("应执行 1 次 ip neigh del，实际 %d", n)
	}
}

func TestArpBindingsRequiresAuth(t *testing.T) {
	s, _, _ := newArpBindTestServer(t)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		req := httptest.NewRequest(method, "/api/v1/arp/bindings", strings.NewReader(`{"bindings":[{"iface":"eth0","ip":"1.2.3.4","mac":"aa:bb:cc:dd:ee:01"}]}`))
		rr := httptest.NewRecorder()
		s.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s 未带 token 应 401，实际 %d", method, rr.Code)
		}
	}
}
