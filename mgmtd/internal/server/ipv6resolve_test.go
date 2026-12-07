package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeResolveRunner 按「命令 + 参数」返回预置输出，模拟 ip 命令采集面。
type fakeResolveRunner struct {
	outputs map[string]string
	err     error
}

func (f *fakeResolveRunner) Run(name string, args ...string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	key := name + " " + strings.Join(args, " ")
	out, ok := f.outputs[key]
	if !ok {
		return "", fmt.Errorf("fakeResolveRunner: 没有预置输出 %q", key)
	}
	return out, nil
}

func (f *fakeResolveRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

const fakeIPAddrShowJSON = `[
  {"ifname":"eth0","addr_info":[
    {"local":"fd00:200:1::1","prefixlen":64,"scope":"global"},
    {"local":"fe80::1","prefixlen":64,"scope":"link"}]},
  {"ifname":"wan","addr_info":[
    {"local":"2001:db8:1:2::10","prefixlen":64,"scope":"global"},
    {"local":"2001:db8:1:9::20","prefixlen":64,"scope":"global"}]}
]`

const fakeIPNeighShow = "fd00:200::5 dev eth0 lladdr AA:BB:CC:DD:EE:FF REACHABLE\n" +
	"fe80::9 dev eth0 lladdr 00:11:22:33:44:55 STALE\n"

// sampleResolveCand 是纯函数测试的固定候选表。
func sampleResolveCand() resolveCand {
	return resolveCand{
		Ifaces: map[string][]resolveIfaceAddr{
			"eth0": {
				{Addr: "fd00:200:1::1", PrefixLen: 64, Scope: "global"},
				{Addr: "fe80::1", PrefixLen: 64, Scope: "link"},
			},
			"wan": {
				{Addr: "2001:db8:1:2::10", PrefixLen: 64, Scope: "global"},
				{Addr: "2001:db8:1:9::20", PrefixLen: 64, Scope: "global"},
			},
		},
		Neighbors: []resolveNeighborEntry{
			{Addr: "fd00:200::5", MAC: "AA:BB:CC:DD:EE:FF", Iface: "eth0"},
		},
		Leases: []resolveLeaseEntry{
			{Addr: "fd00:200::6", MAC: "aa:bb:cc:dd:ee:ff", Hostname: "host1", DUID: "duid1"},
		},
	}
}

func TestResolveExprAgainstTable(t *testing.T) {
	cands := sampleResolveCand()
	cases := []struct {
		name         string
		expr         string
		wantResolved []string
		wantWarnSub  string // 非空表示期望 Warnings 中有子串命中；同时要求 Resolved 为空
	}{
		{
			name:         "通配模式命中接口邻居租约三路候选",
			expr:         "fd00:200:*",
			wantResolved: []string{"fd00:200::5/128", "fd00:200::6/128", "fd00:200:1::1/128"},
		},
		{
			name:         "带长度的模式收敛去重",
			expr:         "2001:db8:*:*/48",
			wantResolved: []string{"2001:db8:1::/48"},
		},
		{
			name:         "@device 大小写不敏感命中邻居与租约",
			expr:         "@device:Aa:Bb:Cc:Dd:Ee:Ff",
			wantResolved: []string{"fd00:200::5", "fd00:200::6"},
		},
		{
			name:         "@iface 返回全部地址的 /128 形式",
			expr:         "@iface:eth0",
			wantResolved: []string{"fd00:200:1::1/128", "fe80::1/128"},
		},
		{
			name:         "@iface-prefix 按实际 prefixlen 掩码去重",
			expr:         "@iface-prefix:wan",
			wantResolved: []string{"2001:db8:1:2::/64", "2001:db8:1:9::/64"},
		},
		{
			name:        "未知 @ 形式给支持形式说明",
			expr:        "@bogus:eth0",
			wantWarnSub: "支持的形式",
		},
		{
			name:        "接口不存在",
			expr:        "@iface:nope0",
			wantWarnSub: "未找到接口",
		},
		{
			name:        "非法模式（两次 ::）",
			expr:        "fd00::*::*",
			wantWarnSub: "模式解析失败",
		},
		{
			name:         "纯 CIDR 原样透传",
			expr:         "2001:db8::/32",
			wantResolved: []string{"2001:db8::/32"},
		},
		{
			name:         "纯地址原样透传",
			expr:         "fd00::1",
			wantResolved: []string{"fd00::1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := resolveExprAgainst(tc.expr, cands)
			if res.Expr != tc.expr {
				t.Fatalf("Expr=%q want %q", res.Expr, tc.expr)
			}
			if tc.wantWarnSub != "" {
				if len(res.Resolved) != 0 {
					t.Fatalf("Resolved 应为空, got %v", res.Resolved)
				}
				joined := strings.Join(res.Warnings, "；")
				if !strings.Contains(joined, tc.wantWarnSub) {
					t.Fatalf("Warnings 应含 %q, got %v", tc.wantWarnSub, res.Warnings)
				}
				return
			}
			if !reflect.DeepEqual(res.Resolved, tc.wantResolved) {
				t.Fatalf("Resolved=%v want %v (warnings=%v)", res.Resolved, tc.wantResolved, res.Warnings)
			}
			if len(res.Warnings) != 0 {
				t.Fatalf("命中时不应有 warnings, got %v", res.Warnings)
			}
		})
	}
}

func fakeResolveOutputs() map[string]string {
	return map[string]string{
		"ip -j -6 addr show":  fakeIPAddrShowJSON,
		"ip -6 neighbor show": fakeIPNeighShow,
	}
}

// 用假 runner 顶替 aclApplier，验证采集（接口/邻居/租约）与 resolveExpr 端到端、
// resolveCandidates 的 map 结构，以及命令失败时的降级（warning + 空候选，不 panic）。
func TestResolveExprAndCandidatesWithFakeRunner(t *testing.T) {
	// 租约文件指到临时文件，避免依赖本机真实租约。
	leaseFile := filepath.Join(t.TempDir(), "leases")
	leaseLine := "duid1 iaid1 fd00:200::6 host1 aa:bb:cc:dd:ee:ff 1899999999\n"
	if err := os.WriteFile(leaseFile, []byte(leaseLine), 0o644); err != nil {
		t.Fatal(err)
	}
	oldLeaseFile := dhcpV6LeaseFile
	dhcpV6LeaseFile = leaseFile
	defer func() { dhcpV6LeaseFile = oldLeaseFile }()

	s := New(Config{
		Addr:               ":18080",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	s.aclApplier = &fakeResolveRunner{outputs: fakeResolveOutputs()}

	// 模式解析走完整采集链。
	res := s.resolveExpr("fd00:200:*")
	wantHit := map[string]bool{
		"fd00:200:1::1/128": false,
		"fd00:200::5/128":   false,
		"fd00:200::6/128":   false,
	}
	for _, v := range res.Resolved {
		if _, ok := wantHit[v]; ok {
			wantHit[v] = true
		}
	}
	for v, hit := range wantHit {
		if !hit {
			t.Fatalf("模式解析未命中 %s, resolved=%v warnings=%v", v, res.Resolved, res.Warnings)
		}
	}

	// @device 经邻居+租约命中（邻居表里是全大写 MAC）。
	res = s.resolveExpr("@device:aa:bb:cc:dd:ee:ff")
	if !reflect.DeepEqual(res.Resolved, []string{"fd00:200::5", "fd00:200::6"}) {
		t.Fatalf("@device resolved=%v warnings=%v", res.Resolved, res.Warnings)
	}

	// 候选清单结构。
	m := s.resolveCandidates()
	ifaces, _ := m["ifaces"].(map[string][]string)
	if !resolveContainsStr(ifaces["eth0"], "fd00:200:1::1") || !resolveContainsStr(ifaces["eth0"], "fe80::1") {
		t.Fatalf("ifaces.eth0=%v", ifaces["eth0"])
	}
	prefixes, _ := m["prefixes"].(map[string][]string)
	if !resolveContainsStr(prefixes["eth0"], "fd00:200:1::/64") {
		t.Fatalf("prefixes.eth0=%v", prefixes["eth0"])
	}
	if !resolveContainsStr(prefixes["wan"], "2001:db8:1:2::/64") || !resolveContainsStr(prefixes["wan"], "2001:db8:1:9::/64") {
		t.Fatalf("prefixes.wan=%v", prefixes["wan"])
	}
	neighbors, _ := m["neighbors"].([]resolveNeighborEntry)
	if len(neighbors) != 2 || neighbors[0].Addr != "fd00:200::5" || neighbors[0].MAC != "AA:BB:CC:DD:EE:FF" || neighbors[0].Iface != "eth0" {
		t.Fatalf("neighbors=%+v", neighbors)
	}
	leases, _ := m["leases"].([]resolveLeaseEntry)
	if len(leases) != 1 || leases[0].Addr != "fd00:200::6" || leases[0].MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("leases=%+v", leases)
	}
	if _, ok := m["warnings"]; !ok {
		t.Fatalf("resolveCandidates 缺 warnings 键: %v", m)
	}

	// 命令全部失败时：候选为空 + warning，不 panic、不中断。
	s.aclApplier = &fakeResolveRunner{err: errors.New("ip: command not found")}
	res = s.resolveExpr("@iface:eth0")
	if len(res.Resolved) != 0 {
		t.Fatalf("采集全失败时 Resolved 应为空, got %v", res.Resolved)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("采集全失败时应有 warning")
	}
	joined := strings.Join(res.Warnings, "；")
	if !strings.Contains(joined, "接口地址采集失败") {
		t.Fatalf("warnings 应说明接口采集失败, got %v", res.Warnings)
	}
}

func resolveContainsStr(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// 看守器：手动 tick 两次同候选不计数；候选变化后计数 +1 且 last_change_at 落秒级时间戳。
// 必须跑在最后：进程级 sync.Once 绑定的后台 ticker 可能与其它用例共享全局状态。
func TestResolveWatchTickCountsChanges(t *testing.T) {
	resolveWatchMu.Lock()
	resolveWatchFingerprint = ""
	resolveWatchMu.Unlock()
	resolveWatchChanges.Store(0)
	resolveWatchLastChange.Store(0)
	resolveWatchCount.Store(0)

	oldLeaseFile := dhcpV6LeaseFile
	dhcpV6LeaseFile = filepath.Join(t.TempDir(), "no-such-leases")
	defer func() { dhcpV6LeaseFile = oldLeaseFile }()

	outputs := fakeResolveOutputs()
	s := New(Config{
		Addr:               ":18080",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	s.aclApplier = &fakeResolveRunner{outputs: outputs}

	resolveWatchTick(s) // 建基线
	if got := resolveWatchChanges.Load(); got != 0 {
		t.Fatalf("基线 tick 不应计数, changes=%d", got)
	}
	if got := resolveWatchCount.Load(); got == 0 {
		t.Fatal("基线 tick 后 candidates 应大于 0")
	}

	resolveWatchTick(s) // 候选无变化
	if got := resolveWatchChanges.Load(); got != 0 {
		t.Fatalf("无变化不应计数, changes=%d", got)
	}

	// 接口地址变化 → 指纹变化 → changes +1。
	outputs["ip -j -6 addr show"] = strings.Replace(fakeIPAddrShowJSON, "fd00:200:1::1", "fd00:200:2::1", 1)
	resolveWatchTick(s)
	if got := resolveWatchChanges.Load(); got != 1 {
		t.Fatalf("变化后 changes 应为 1, got %d", got)
	}
	if got := resolveWatchLastChange.Load(); got <= 0 {
		t.Fatalf("last_change_at 应为秒级时间戳, got %d", got)
	}

	// HTTP status 端点返回三个键。
	tok := loginTokenAs(t, s, "admin", "admin123")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ipv6/resolve/status", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("resolve/status: got %d body=%s", rr.Code, rr.Body.String())
	}
	var status map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"changes", "last_change_at", "candidates"} {
		if _, ok := status[k]; !ok {
			t.Fatalf("status 缺键 %s: %v", k, status)
		}
	}
	if status["candidates"].(float64) <= 0 {
		t.Fatalf("status candidates 应大于 0: %v", status)
	}
}
