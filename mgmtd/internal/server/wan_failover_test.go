package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/multiwan"
)

// muRunner 记录 ip 命令并给出 `ip -j route show table N dev IF` 的假输出。
// 策略路由下发可能在并发探测结果里被调用，所以带锁。
type muRunner struct {
	mu     sync.Mutex
	cmds   []string
	routes map[string]string // key: table 号；value: ip -j route show 的 JSON
}

func (m *muRunner) Run(name string, args ...string) (string, error) {
	argv := append([]string{name}, args...)
	line := strings.Join(argv, " ")
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cmds = append(m.cmds, line)
	if name == "ip" && strings.HasPrefix(line, "ip -j route show table ") {
		tbl := strings.Fields(line)[5]
		return m.routes[tbl], nil
	}
	return "", nil
}

func (m *muRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return m.Run(name, args...)
}

func (m *muRunner) snapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.cmds...)
}

func (m *muRunner) reset() {
	m.mu.Lock()
	m.cmds = nil
	m.mu.Unlock()
}

// nonQuery 只留真正下发变更的 ip 命令（去掉 ip -j route show 这类查询）。
func (m *muRunner) nonQuery() []string {
	var out []string
	for _, c := range m.snapshot() {
		if strings.HasPrefix(c, "ip -j ") {
			continue
		}
		out = append(out, c)
	}
	return out
}

// newWANTestServer：两条 WAN（wan1/eth1 主线，wan2/eth2 备用）+ 两条策略规则
// 分别绑定 table 100 / 200；store 里记录 table→接口 的实际绑定。runner 注入 fake。
func newWANTestServer(t *testing.T) (*Server, *muRunner) {
	t.Helper()
	fs, err := config.NewFileStore(t.TempDir() + "/cfg.json")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	s := New(Config{
		Addr:          ":0",
		SecretKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUser:     "admin",
		AdminPassword: "pw",
	})
	s.store = fs
	fr := &muRunner{routes: map[string]string{
		// 两条表都有指向各自接口的默认路由，且设备有效（rtablelink≠0）。
		"100": `[{"dst":"default","gateway":"192.168.1.1","dev":"eth1","rtable":100,"rtablelink":1}]`,
		"200": `[{"dst":"default","gateway":"10.0.0.1","dev":"eth2","rtable":200,"rtablelink":1}]`,
	}}
	s.aclApplier = execx.Runner(fr)

	members := []multiwan.Member{
		{Name: "wan1", Iface: "eth1", Gateway: "192.168.1.1", Weight: 1, Enabled: true},
		{Name: "wan2", Iface: "eth2", Gateway: "10.0.0.1", Weight: 1, Enabled: true},
	}
	probe := multiwan.Probe{Type: "icmp", Target: "223.5.5.5", IntervalSec: 5, TimeoutSec: 2,
		FailThreshold: 1, RecoverThreshold: 1}
	s.storeJSON("multiwan", wanMembersKey, members)
	s.storeJSON("multiwan", wanProbeKey, probe)
	// 用原始 JSON 写策略规则，不绑定 portmap.Policy 的字段细节。
	if err := s.store.Set("policyroute", prRulesKey, `[
		{"id":1,"name":"wan1-src","src_cidr":"192.168.50.0/24","table":100,"priority":1000,"enabled":true},
		{"id":2,"name":"wan2-src","src_cidr":"192.168.60.0/24","table":200,"priority":1100,"enabled":true}
	]`); err != nil {
		t.Fatalf("seed rules: %v", err)
	}
	s.storeJSON("policyroute", prPolicyTableIfacesKey, map[string]string{"100": "eth1", "200": "eth2"})
	return s, fr
}

// 开关默认必须是 false（断线要切换），并且能写入/读回。
func TestPolicyRouteIfaceBandDefaultOff(t *testing.T) {
	s, _ := newWANTestServer(t)
	if s.policyRouteIfaceBand() {
		t.Fatal("iface_band 默认必须是 false（断线要切换）")
	}
	s.storeJSON("policyroute", prIfaceBandKey, true)
	if !s.policyRouteIfaceBand() {
		t.Fatal("写入后应读回 true")
	}
}

// wan1 第一次探测失败 = 状态翻转：钉住 table 100 并把 main 切到 eth2。
// 随后再失败一次（未翻转）不得再下发任何变更。
//
// 注：applyWANProbeResult 里多 WAN 从来没人写过初始状态，所以「首次探测成功」
// 本身就算一次 离线→在线 翻转（首探成功会触发恢复路径）。这里先把基线建立起来，
// 再测真正的掉线。
func TestProbeFlipTriggersFailover(t *testing.T) {
	s, fr := newWANTestServer(t)
	s.applyWANProbeResult("wan1", true, "", 90) // 建立基线（首次上报）
	fr.reset()
	s.applyWANProbeResult("wan1", false, "timeout", 100)
	got := strings.Join(fr.nonQuery(), "\n")
	want := []string{
		"ip route change default via 192.168.1.1 dev eth1 table 100 type backup",
		"ip route replace default via 10.0.0.1 dev eth2 table main",
	}
	if got != strings.Join(want, "\n") {
		t.Fatalf("翻转下发序列不符\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), got)
	}

	fr.reset()
	s.applyWANProbeResult("wan1", false, "timeout", 110)
	if n := len(fr.snapshot()); n != 0 {
		t.Fatalf("未翻转的探测不应下发任何命令，实际 %d 条:\n%s", n, strings.Join(fr.snapshot(), "\n"))
	}
}

// wan1 恢复 = 翻转：table 100 用 replace 精确还原；main 回 eth1。
func TestProbeRecoveryRestores(t *testing.T) {
	s, fr := newWANTestServer(t)
	s.applyWANProbeResult("wan1", true, "", 90)
	s.applyWANProbeResult("wan1", false, "timeout", 100)
	fr.reset()
	s.applyWANProbeResult("wan1", true, "", 120)
	got := strings.Join(fr.nonQuery(), "\n")
	for _, w := range []string{
		"ip route replace default dev eth1 table 100",
		"ip route replace default via 192.168.1.1 dev eth1 table main",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("缺少 %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, "type backup") {
		t.Fatalf("恢复时不应再打 backup:\n%s", got)
	}
}

// iface_band=true（断线不切）：只钉住，绝不改 main。
func TestIfaceBandNoSwitchKeepsMain(t *testing.T) {
	s, fr := newWANTestServer(t)
	s.storeJSON("policyroute", prIfaceBandKey, true)
	s.applyWANProbeResult("wan1", true, "", 90)
	fr.reset()
	s.applyWANProbeResult("wan1", false, "timeout", 100)
	got := strings.Join(fr.nonQuery(), "\n")
	if strings.Contains(got, "table main") {
		t.Fatalf("断线不切时不许改 main:\n%s", got)
	}
	if !strings.Contains(got, "table 100 type backup") {
		t.Fatalf("断线不切时仍应钉住表内默认路由:\n%s", got)
	}
}

// runner 为 nil 时探测照常记录状态，不得 panic。
func TestNoRunnerNoPanic(t *testing.T) {
	s, _ := newWANTestServer(t)
	s.aclApplier = nil
	st, _, err := s.applyWANProbeResult("wan1", false, "", 100)
	if err != nil || st.Up {
		t.Fatalf("state=%+v err=%v", st, err)
	}
}

// 对账：eth2 上已经没有活着的默认路由（链路消失后被内核清掉），
// 它哪怕还在配置里，也不能被当作备用线路；绑定要被写回清理。
func TestPruneStaleTablesUsesLiveRoutes(t *testing.T) {
	s, fr := newWANTestServer(t)
	fr.routes["200"] = `[]`
	live := s.livePolicyTableIfaces(s.resolveTableIfaces())
	if _, ok := live[200]; ok {
		t.Fatalf("eth2 上没有活的默认路由，不应视为可用线路: %+v", live)
	}
	if _, ok := live[100]; !ok {
		t.Fatalf("eth1 的绑定应保留: %+v", live)
	}
	raw, _ := s.store.Get("policyroute", prPolicyTableIfacesKey)
	var m map[string]string
	_ = json.Unmarshal([]byte(raw), &m)
	if _, ok := m["200"]; ok {
		t.Fatalf("对账后 200 的绑定应被清掉，实际 %v", m)
	}
}

// 对账只对「仍有策略规则引用」的表下发：策略删掉后遗留的绑定不应再被碰。
func TestResolveTableIfacesIntersectsRules(t *testing.T) {
	s, _ := newWANTestServer(t)
	s.store.Set("policyroute", prPolicyTableIfacesKey, `{"100":"eth1","200":"eth2","300":"eth3"}`)
	got := s.resolveTableIfaces()
	if len(got) != 2 || got[100] != "eth1" || got[200] != "eth2" {
		t.Fatalf("应只保留规则引用的 100/200，实际 %+v", got)
	}
}

// 开关通过 POST /api/v1/policyroute/iface-band 设置，下一轮翻转立即生效。
func TestIfaceBandHandler(t *testing.T) {
	s, fr := newWANTestServer(t)
	rw := httptest.NewRecorder()
	s.handleSetPolicyRouteIfaceBand(rw, httptest.NewRequest("POST", "/api/v1/policyroute/iface-band",
		strings.NewReader(`{"iface_band":true}`)))
	if rw.Code != 200 {
		t.Fatalf("status=%d body=%s", rw.Code, rw.Body.String())
	}
	fr.reset()
	s.applyWANProbeResult("wan1", false, "", 100)
	if strings.Contains(strings.Join(fr.nonQuery(), "\n"), "table main") {
		t.Fatal("设置 iface_band 后，下一轮翻转必须遵守断线不切")
	}

	// 缺字段必须 422，不能静默当成 false 把用户的开关冲掉。
	rw = httptest.NewRecorder()
	s.handleSetPolicyRouteIfaceBand(rw, httptest.NewRequest("POST", "/api/v1/policyroute/iface-band",
		strings.NewReader(`{}`)))
	if rw.Code != 422 {
		t.Fatalf("空 body 应 422，实际 %d %s", rw.Code, rw.Body.String())
	}
	if !s.policyRouteIfaceBand() {
		t.Fatal("非法请求不应改动已存的值")
	}

	rw = httptest.NewRecorder()
	s.handleGetPolicyRouteIfaceBand(rw, httptest.NewRequest("GET", "/api/v1/policyroute/iface-band", nil))
	var resp map[string]interface{}
	_ = json.Unmarshal(rw.Body.Bytes(), &resp)
	if v, _ := resp["iface_band"].(bool); !v {
		t.Fatalf("GET 应返回 iface_band=true，body=%s", rw.Body.String())
	}
}
