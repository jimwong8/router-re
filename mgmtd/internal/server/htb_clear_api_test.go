package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
)

// htbClearRunner 是有状态的 tc/nft 替身：它知道接口根 qdisc 是什么，
// 记录每条命令，并在 del 后真的把根变回 noqueue —— 幂等/误删都要靠这个状态。
type htbClearRunner struct {
	mu      sync.Mutex
	root    map[string]string // iface → 根 qdisc 行（空 = noqueue）
	classes map[string]string // iface → tc class show 输出
	nftGone bool              // true: nft delete 报「表不存在」
	nftErr  error
	runs    []string
}

func newHTBClearRunner(root string) *htbClearRunner {
	return &htbClearRunner{root: map[string]string{"eth0": root}}
}

func (r *htbClearRunner) Run(name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	argv := name + " " + strings.Join(args, " ")
	r.runs = append(r.runs, argv)
	switch {
	case name == "nft" && len(args) >= 2 && args[0] == "delete":
		if r.nftErr != nil {
			return "", r.nftErr
		}
		if r.nftGone {
			return "", errors.New(`Error: No such file or directory; did you mean table 'x' in family inet?`)
		}
		return "", nil
	case name == "tc" && len(args) >= 4 && args[0] == "qdisc" && args[1] == "show":
		if v, ok := r.root[args[3]]; ok && v != "" {
			return v, nil
		}
		return "qdisc noqueue 0: root refcnt 2", nil
	case name == "tc" && len(args) >= 4 && args[0] == "qdisc" && args[1] == "del":
		r.root[args[3]] = ""
		return "", nil
	case name == "tc" && len(args) >= 2 && args[0] == "class" && args[1] == "show":
		return r.classes[args[3]], nil
	}
	return "", nil
}

func (r *htbClearRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

func (r *htbClearRunner) count(sub string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.runs {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}

func (r *htbClearRunner) reset() {
	r.mu.Lock()
	r.runs = nil
	r.mu.Unlock()
}

// newClearTestServer 不跑后台 reconcile（SkipAsyncReconcile），store 用内存实现。
func newClearTestServer(t *testing.T, r *htbClearRunner) *Server {
	t.Helper()
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	s.store = config.NewMockStore()
	s.aclApplier = r
	return s
}

func postClear(t *testing.T, s *Server, path, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w.Code, decodeBody(t, w)
}

// serveRaw 绕过路由直接调用 handler（路由层要求 auth）。
func serveRaw(t *testing.T, h http.HandlerFunc, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	h(w, req)
	return w.Code, decodeBody(t, w)
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	out := map[string]interface{}{}
	if b := w.Body.Bytes(); len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("response is not JSON: %v (%s)", err, b)
		}
	}
	return out
}

const ownHTBRoot = "qdisc htb 1: root refcnt 2 r2q 10 default 10 direct_packets_stat 0"

// --- /api/v1/dpi/rules 空数组 = 清空 ---

func TestDPIRulesEmptyArrayClearsEverything(t *testing.T) {
	r := newHTBClearRunner(ownHTBRoot)
	s := newClearTestServer(t, r)
	// 先放一份存档，模拟「已经配过应用限速」
	_ = s.store.Set("dpi", "marks", `[{"app":"youtube","action":"limit","rate_mbit":5,"mark":10}]`)

	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[]}`)
	if code != http.StatusOK {
		t.Fatalf("empty rules must clear, got %d %v", code, out)
	}
	if out["applied"] != true || out["cleared"] != true {
		t.Fatalf("want applied=true cleared=true, got %v", out)
	}
	if r.count("nft delete table inet router_dpi") != 1 {
		t.Fatalf("must delete the nft table exactly once; runs=%v", r.runs)
	}
	if r.count("tc qdisc del dev eth0 root") != 1 {
		t.Fatalf("must delete our htb root qdisc; runs=%v", r.runs)
	}
	if out["qdisc_removed"] != true {
		t.Fatalf("qdisc_removed should be true, got %v", out["qdisc_removed"])
	}
	// 存档必须清掉：否则重启后 reconcile 会把规则装回来
	if raw, _ := s.store.Get("dpi", "marks"); raw != "" {
		t.Fatalf("store dpi/marks must be unset after clear, got %q", raw)
	}
	// GET 回读也应为空
	_, get := serveRaw(t, s.handleGetDPIRules, http.MethodGet, "/api/v1/dpi/rules", "")
	rules, _ := get["rules"].([]interface{})
	if len(rules) != 0 {
		t.Fatalf("GET after clear must return [] rules, got %v", get["rules"])
	}
}

func TestDPIRulesEmptyArrayIsIdempotent(t *testing.T) {
	r := newHTBClearRunner(ownHTBRoot)
	s := newClearTestServer(t, r)
	for i := 0; i < 3; i++ {
		code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[]}`)
		if code != http.StatusOK {
			t.Fatalf("iteration %d: repeated clear must be 200, got %d %v", i, code, out)
		}
		if out["applied"] != true || out["cleared"] != true {
			t.Fatalf("iteration %d: want applied/cleared true, got %v", i, out)
		}
	}
	// 第一次删根；后两次根是 noqueue → 不应再 del
	if r.count("tc qdisc del dev eth0 root") != 1 {
		t.Fatalf("del root should run only on the first clear; runs=%v", r.runs)
	}
	// nft delete 每次都发（幂等），第二次起报「不存在」，也不能变成错误
	if r.nftGone {
		t.Fatal("test setup bug")
	}
	if got := r.count("nft delete table inet router_dpi"); got != 3 {
		t.Fatalf("nft delete should be sent each time, got %d; runs=%v", got, r.runs)
	}
}

func TestDPIRulesEmptyArrayToleratesMissingNftTable(t *testing.T) {
	r := newHTBClearRunner("")
	r.nftGone = true // 表本来就不存在（从未下发过）
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[]}`)
	if code != http.StatusOK {
		t.Fatalf("missing nft table is not an error, got %d %v", code, out)
	}
	if out["nft"] != "table inet router_dpi absent" {
		t.Fatalf("want 'absent' report, got %v", out["nft"])
	}
	if r.count("tc qdisc del") != 0 {
		t.Fatalf("no qdisc to delete (noqueue) → no del; runs=%v", r.runs)
	}
}

func TestDPIRulesEmptyArrayKeepsForeignQdisc(t *testing.T) {
	r := newHTBClearRunner("qdisc fq_codel 0: root refcnt 2 limit 10240p")
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[]}`)
	if code != http.StatusOK {
		t.Fatalf("foreign qdisc must not fail the clear, got %d %v", code, out)
	}
	if r.count("tc qdisc del") != 0 {
		t.Fatalf("MUST NOT delete someone else's fq_codel root; runs=%v", r.runs)
	}
	if out["qdisc_removed"] != false {
		t.Fatalf("qdisc_removed must be false when root is foreign, got %v", out["qdisc_removed"])
	}
	if !strings.Contains(out["tc_detail"].(string), "not ours") {
		t.Fatalf("detail must say the qdisc was left alone, got %v", out["tc_detail"])
	}
}

func TestDPIRulesEmptyArraySkipsQdiscWhenClientLimitsLive(t *testing.T) {
	r := newHTBClearRunner(ownHTBRoot)
	// 终端限速的类 1:2 还挂在同一个根上
	r.classes = map[string]string{"eth0": "class htb 1:1 root prio 0\nclass htb 1:2 parent 1:1 prio 5\nclass htb 1:200 parent 1:1 prio 5\n"}
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[]}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	if r.count("tc qdisc del") != 0 {
		t.Fatalf("must not delete a root qdisc that still carries terminal-limit classes; runs=%v", r.runs)
	}
	if out["tc"] != "kept" {
		t.Fatalf("tc action should be 'kept', got %v", out["tc"])
	}
	// 关键：根保住了，但**应用限速自己的类必须真的被删**。
	//
	// 曾经这里只发 `tc:"kept"` 就 return，1:200 留在内核里 —— 用户在界面上
	// 点了「清空应用限速」，nft 表删了，tc 类还在限速。真机验证抓到的。
	deleted := false
	for _, run := range r.runs {
		if strings.Contains(run, "class del") && strings.Contains(run, "1:200") {
			deleted = true
		}
	}
	if !deleted {
		t.Fatalf("根被保留时仍必须删掉应用限速自己的类 1:200; runs=%v", r.runs)
	}
	// 且绝不能碰终端限速的 1:2。
	for _, run := range r.runs {
		if strings.Contains(run, "class del") && strings.Contains(run, "1:2 ") {
			t.Fatalf("删到了终端限速的类 1:2: %s", run)
		}
	}
}

func TestDPIRulesEmptyArrayRejectsLoopback(t *testing.T) {
	r := newHTBClearRunner("")
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules", `{"rules":[],"iface":"lo"}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("iface=lo must be 422, got %d %v", code, out)
	}
	if r.count("tc ") != 0 {
		t.Fatalf("must not run tc on lo; runs=%v", r.runs)
	}
}

func TestDPIRulesNonEmptyStillApplies(t *testing.T) {
	// 回归：非空数组不能被清空逻辑吞掉（fail=true 让 nft 报错 → applied=false）
	r := newHTBClearRunner(ownHTBRoot)
	r.nftErr = errors.New("nft: boom")
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleSetDPIRules, http.MethodPost, "/api/v1/dpi/rules",
		`{"rules":[{"app":"dns","protocol":"udp","dports":[53],"mark":11,"action":"mark"}]}`)
	if code != http.StatusOK {
		t.Fatalf("non-empty rules should still return 200, got %d %v", code, out)
	}
	if out["applied"] != false {
		t.Fatalf("nft failure must surface as applied=false, got %v", out)
	}
	if _, ok := out["cleared"]; ok {
		t.Fatalf("non-empty apply must not report cleared: %v", out)
	}
}

// --- /api/v1/htb 简写端点 ---

func TestHTBShortcutRouteExists(t *testing.T) {
	// 真机报过 405：用完整路由表确认 POST /api/v1/htb 不再落到 405，
	// 且不带 token 时是 401（说明路由存在、只是被 auth 拦）。
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	s.store = config.NewMockStore()
	resp, _ := loginForTest(t, s)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/htb", bytes.NewBufferString(`{"iface":"eth0","classes":[]}`))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req) // 无 token
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/v1/htb without token should be 401 (route exists), got %d %s", w.Code, w.Body)
	}
	// 带 token、dry-run：必须 200 且 dry_run=true，绝不 405
	r := newHTBClearRunner(ownHTBRoot)
	s.aclApplier = r
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/htb", bytes.NewBufferString(`{"iface":"eth0","classes":[]}`))
	req2.Header.Set("Authorization", "Bearer "+resp)
	w2 := httptest.NewRecorder()
	s.ServeHTTP(w2, req2)
	if w2.Code == http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/htb returned 405 again: %s", w2.Body)
	}
	if w2.Code != http.StatusOK {
		t.Fatalf("dry-run clear should be 200, got %d %s", w2.Code, w2.Body)
	}
	out := decodeBody(t, w2)
	if out["dry_run"] != true || out["cleared"] != false {
		t.Fatalf("dry-run must report dry_run=true cleared=false, got %v", out)
	}
	// GET 是 405 且带 Allow 头
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/htb", nil)
	req3.Header.Set("Authorization", "Bearer "+resp)
	w3 := httptest.NewRecorder()
	s.ServeHTTP(w3, req3)
	if w3.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/v1/htb should be 405, got %d", w3.Code)
	}
	if w3.Header().Get("Allow") != "POST" {
		t.Fatalf("405 must carry Allow: POST, got %q", w3.Header().Get("Allow"))
	}
}

func loginForTest(t *testing.T, s *Server) (string, *Server) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var resp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Token == "" {
		t.Fatalf("login failed: %d %s", w.Code, w.Body)
	}
	return resp.Token, s
}

func TestHTBShortcutEmptyClassesClearsQdiscAndStore(t *testing.T) {
	r := newHTBClearRunner(ownHTBRoot)
	s := newClearTestServer(t, r)
	_ = s.store.Set("htb", htbStoreKey, `{"iface":"eth0","root_rate_mbit":100,"classes":[{"name":"pc","rate_mbit":10,"ceil_mbit":10,"priority":5}],"enabled":true}`)

	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"eth0","classes":[],"confirm":true}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	if out["applied"] != true || out["cleared"] != true || out["qdisc_removed"] != true {
		t.Fatalf("want applied/cleared/qdisc_removed true, got %v", out)
	}
	if r.count("tc qdisc del dev eth0 root") != 1 {
		t.Fatalf("must delete the root qdisc; runs=%v", r.runs)
	}
	// 只删不建：不许出现 add
	if r.count("tc qdisc add dev eth0 root") != 0 {
		t.Fatalf("classes=[] must not build a new tree; runs=%v", r.runs)
	}
	if raw, _ := s.store.Get("htb", htbStoreKey); raw != "" {
		t.Fatalf("htb/config must be unset, got %q", raw)
	}
}

func TestHTBShortcutEmptyClassesIdempotent(t *testing.T) {
	r := newHTBClearRunner(ownHTBRoot)
	s := newClearTestServer(t, r)
	for i := 0; i < 3; i++ {
		code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"eth0","classes":[],"confirm":true}`)
		if code != http.StatusOK {
			t.Fatalf("iteration %d: got %d %v", i, code, out)
		}
		if out["cleared"] != true {
			t.Fatalf("iteration %d: cleared must be true, got %v", i, out)
		}
	}
	if r.count("tc qdisc del dev eth0 root") != 1 {
		t.Fatalf("del root only once (then noqueue); runs=%v", r.runs)
	}
	// 第二、三次 qdisc_removed=false，但仍是 200
	r.reset()
	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"eth0","classes":[],"confirm":true}`)
	if code != http.StatusOK || out["qdisc_removed"] != false {
		t.Fatalf("repeat clear: 200 with qdisc_removed=false, got %d %v", code, out)
	}
	if r.count("tc qdisc del") != 0 {
		t.Fatalf("nothing of ours left → no del; runs=%v", r.runs)
	}
}

func TestHTBShortcutEmptyClassesKeepsForeignQdisc(t *testing.T) {
	r := newHTBClearRunner("qdisc cake 8001: root refcnt 2 bandwidth 100Mbit")
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"eth0","classes":[],"confirm":true}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	if r.count("tc qdisc del") != 0 || r.count("tc qdisc add") != 0 {
		t.Fatalf("MUST NOT touch a foreign cake qdisc; runs=%v", r.runs)
	}
	if out["qdisc_removed"] != false {
		t.Fatalf("qdisc_removed must be false, got %v", out)
	}
}

func TestHTBShortcutRejectsLoopback(t *testing.T) {
	r := newHTBClearRunner("")
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"lo","classes":[],"confirm":true}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("iface=lo must be 422, got %d %v", code, out)
	}
	code2, _ := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"lo","root_mbit":100,"classes":[{"name":"pc","rate_mbit":10,"ceil_mbit":10,"priority":5}],"confirm":true}`)
	if code2 != http.StatusUnprocessableEntity {
		t.Fatalf("iface=lo with classes must also be 422, got %d", code2)
	}
	if r.count("tc ") != 0 {
		t.Fatalf("must not run tc on lo; runs=%v", r.runs)
	}
}

func TestHTBShortcutMissingClassesIsRejected(t *testing.T) {
	// classes 缺省 ≠ 清空：空 body 不应触发删根
	r := newHTBClearRunner(ownHTBRoot)
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb", `{"iface":"eth0","root_mbit":100,"confirm":true}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("missing classes must be 422, got %d %v", code, out)
	}
	if r.count("tc qdisc del") != 0 {
		t.Fatalf("missing classes must not delete anything; runs=%v", r.runs)
	}
}

func TestHTBShortcutNonEmptyClassesShapes(t *testing.T) {
	r := newHTBClearRunner("")
	r.classes = map[string]string{"eth0": "class htb 1:1 root\nclass htb 1:200 parent 1:1\n"}
	s := newClearTestServer(t, r)
	code, out := serveRaw(t, s.handleHTBAlias, http.MethodPost, "/api/v1/htb",
		`{"iface":"eth0","root_mbit":50,"classes":[{"name":"pc","rate_mbit":10,"ceil_mbit":20,"priority":5}],"confirm":true}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	if out["cleared"] != false {
		t.Fatalf("shaping must not report cleared: %v", out)
	}
	// 应用限速类落在 1:200-1:255（与终端限速 1:1-1:127 分开）
	if r.count("tc class add dev eth0 parent 1:1 classid 1:200") != 1 {
		t.Fatalf("class 1:200 should be created; runs=%v", r.runs)
	}
}
