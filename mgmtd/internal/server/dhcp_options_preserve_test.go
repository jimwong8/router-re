package server

// 回归测试：POST /api/v1/dhcp/server 的 options 字段保留语义。
//
// 背景：DHCP 服务端表单只提交 basic 字段（interface/range/gateway/dns…），
// 不带 options。若 handler 直接用解码后的 ServerConfig 覆盖 store，
// 已配置的 60/43/66/67/121 等自定义选项会被静默清空——界面上看不出异常，
// 但 IPTV 机顶盒/PXE 客户端立刻失效。
//
// 语义约定（handleSetDHCPServer 实现）：
//   - 请求体没有 "options" 键   → 沿用 store 里上一份配置的 Options
//   - 请求体 "options": []      → 显式清空（必须生效）
//   - 请求体 "options": [...]   → 整体替换为新值
//
// 测试不依赖真实 systemctl/dnsmasq：runner 用测试替身注入。
// 注意：handleSetDHCPServer 把配置路径写死成 dhcp.DefaultConfPath
// （/etc/dnsmasq.d/router-re.conf），没有注入点，所以断言读的是该常量；
// 在普通用户下运行时该路径不可写，测试会显式 Skip 并在日志里说明，
// 真正的执行需要在私有 mount namespace 里跑（见 report_worker_a.md）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// dhcpPreserveRunner 替代真实 systemctl / init.d，记录调用次数。
// 测试机没有 dnsmasq 服务，真实 runner 会让每次保存都 500。
type dhcpPreserveRunner struct {
	mu    sync.Mutex
	calls [][]string
}

func (f *dhcpPreserveRunner) Run(name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{name}, args...))
	return "ok", nil
}

func (f *dhcpPreserveRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

func (f *dhcpPreserveRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// dhcpPreserveBasicBody 是「DHCP 服务端」表单会提交的基本字段，故意不带 options。
const dhcpPreserveBasicBody = `{
  "interface":"lan",
  "range_start":"192.168.1.100",
  "range_end":"192.168.1.199",
  "netmask":"255.255.255.0",
  "gateway":"192.168.1.1",
  "dns":["223.5.5.5"],
  "lease_time":"12h",
  "domain":"router.local",
  "enabled":true
}`

// dhcpPreserveOptionsBody 是带两条 PXE 选项的完整请求体。
const dhcpPreserveOptionsBody = `{
  "interface":"lan",
  "range_start":"192.168.1.100",
  "range_end":"192.168.1.199",
  "netmask":"255.255.255.0",
  "gateway":"192.168.1.1",
  "dns":["223.5.5.5"],
  "lease_time":"12h",
  "domain":"router.local",
  "enabled":true,
  "options":[
    {"code":66,"value":"pxelinux.0"},
    {"code":67,"value":"tftp://x/pxelinux.0"}
  ]
}`

// newDHCPPreserveTestServer 构造完整 Server（含路由与鉴权），
// dhcpApplier 指向临时文件，runner 用替身。
func newDHCPPreserveTestServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	// 强制使用内存 store，避免污染开发机上的真实配置文件。
	t.Setenv("MGM_CONFIG_FILE", "")

	// SkipAsyncReconcile 必须为 true（Config 注释明确要求）：关掉启动时的
	// Technitium/NFQUEUE 异步恢复 goroutine，避免它们在测试机上跑真实命令，
	// 也避免与测试逻辑抢 Engine 造成 ~5% 概率的假失败。
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	token := getAdminToken(t, s)

	// handler 内部用的是 dhcp.DefaultConfPath（常量，无注入点），
	// 所以这里只能准备那个路径。不可写时明确跳过，而不是伪造通过。
	confPath := dhcp.DefaultConfPath
	if err := os.WriteFile(confPath, []byte("interface=lan\n"), 0644); err != nil {
		t.Skipf("需要可写的 %s（在 unshare -r -m 私有 mount namespace 中运行）: %v", confPath, err)
	}

	dir := t.TempDir()
	leasesPath := filepath.Join(dir, "dnsmasq.leases")
	if err := os.WriteFile(leasesPath, nil, 0644); err != nil {
		t.Fatalf("写临时租约文件失败: %v", err)
	}

	s.dhcpApplier.ConfPath = confPath
	s.dhcpApplier.LeasesPath = leasesPath
	s.dhcpApplier.R = &dhcpPreserveRunner{}
	return s, token, confPath
}

func postDHCPServer(t *testing.T, s *Server, token, body string) (int, map[string]interface{}, string) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/dhcp/server", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	var out map[string]interface{}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out, rr.Body.String()
}

// storedDHCPServerConfig 直接从 store 读回落盘的 ServerConfig。
func storedDHCPServerConfig(t *testing.T, s *Server) dhcp.ServerConfig {
	t.Helper()
	raw, err := s.store.Get("dhcp", dhcpServerStoreKey)
	if err != nil {
		t.Fatalf("store.Get(dhcp,%s) 失败: %v", dhcpServerStoreKey, err)
	}
	if raw == "" {
		t.Fatal("store 里没有 dhcp server 配置")
	}
	var cfg dhcp.ServerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("store 里的配置不是合法 JSON: %v (%s)", err, raw)
	}
	return cfg
}

// TestDHCPOptionsPreservedOnServerPost：请求不带 options 字段时，
// 必须沿用上一份配置的 options，而不是清空。
func TestDHCPOptionsPreservedOnServerPost(t *testing.T) {
	s, token, confPath := newDHCPPreserveTestServer(t)

	// 第一步：带 options 保存一次。
	code, out, raw := postDHCPServer(t, s, token, dhcpPreserveOptionsBody)
	if code != http.StatusOK {
		t.Fatalf("带 options 的保存失败: %d %s", code, raw)
	}
	if out["applied"] != true {
		t.Fatalf("applied != true: %s", raw)
	}
	stored := storedDHCPServerConfig(t, s)
	if len(stored.Options) != 2 {
		t.Fatalf("预置后 store options 长度 %d，期望 2: %+v", len(stored.Options), stored.Options)
	}
	if stored.Options[0].Code != 66 || stored.Options[0].Value != "pxelinux.0" {
		t.Errorf("第一条 option 不符: %+v", stored.Options[0])
	}
	if stored.Options[1].Code != 67 || stored.Options[1].Value != "tftp://x/pxelinux.0" {
		t.Errorf("第二条 option 不符: %+v", stored.Options[1])
	}

	// 第二步：模拟「DHCP 服务端」表单保存——只提交基本字段，不带 options。
	code, out, raw = postDHCPServer(t, s, token, dhcpPreserveBasicBody)
	if code != http.StatusOK {
		t.Fatalf("不带 options 的保存失败: %d %s", code, raw)
	}
	if out["applied"] != true {
		t.Fatalf("applied != true: %s", raw)
	}

	// 断言 1：store 里的 options 仍是原来的两条。
	after := storedDHCPServerConfig(t, s)
	if len(after.Options) != 2 {
		t.Fatalf("不带 options 保存后 store options 长度变成 %d（被清空/改写）: %+v",
			len(after.Options), after.Options)
	}
	if after.Options[0].Code != 66 || after.Options[0].Value != "pxelinux.0" ||
		after.Options[1].Code != 67 || after.Options[1].Value != "tftp://x/pxelinux.0" {
		t.Fatalf("options 内容被改写: %+v", after.Options)
	}

	// 断言 2：响应体里回显的 config 也必须带着 options（前端据此刷新表单）。
	cfgObj, _ := out["config"].(map[string]interface{})
	optsRaw, _ := cfgObj["options"].([]interface{})
	if len(optsRaw) != 2 {
		t.Fatalf("响应 config.options 长度 %d，期望 2: %s", len(optsRaw), raw)
	}

	// 断言 3：基本字段被更新，且 dnsmasq 配置仍渲染出保留的选项。
	if after.RangeStart != "192.168.1.100" || after.Gateway != "192.168.1.1" {
		t.Fatalf("基本字段被破坏: %+v", after)
	}
	conf, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("读 dnsmasq 配置失败: %v", err)
	}
	for _, want := range []string{
		"dhcp-option=66,pxelinux.0",
		"dhcp-option=67,tftp://x/pxelinux.0",
		"dhcp-range=192.168.1.100,192.168.1.199",
	} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("dnsmasq 配置缺少 %q:\n%s", want, conf)
		}
	}

	// 断言 4：确实触发过 dnsmasq 重启（走的是替身 runner，不是真实 systemctl）。
	if fr, ok := s.dhcpApplier.R.(*dhcpPreserveRunner); ok && fr.count() == 0 {
		t.Error("保存成功但没有任何 runner 调用（配置未下发）")
	}
}

// TestDHCPOptionsExplicitEmptyArrayClearsOnServerPost：显式提交 "options":[] 必须清空，
// 而不是被「保留上一份」的逻辑覆盖掉。
func TestDHCPOptionsExplicitEmptyArrayClearsOnServerPost(t *testing.T) {
	s, token, confPath := newDHCPPreserveTestServer(t)

	code, _, raw := postDHCPServer(t, s, token, dhcpPreserveOptionsBody)
	if code != http.StatusOK {
		t.Fatalf("预置 options 失败: %d %s", code, raw)
	}
	if got := storedDHCPServerConfig(t, s); len(got.Options) != 2 {
		t.Fatalf("预置后 options 长度 %d，期望 2", len(got.Options))
	}

	body := `{
  "interface":"lan",
  "range_start":"192.168.1.100",
  "range_end":"192.168.1.199",
  "netmask":"255.255.255.0",
  "gateway":"192.168.1.1",
  "dns":["223.5.5.5"],
  "lease_time":"12h",
  "domain":"router.local",
  "enabled":true,
  "options":[]
}`
	code, out, raw := postDHCPServer(t, s, token, body)
	if code != http.StatusOK {
		t.Fatalf("显式清空被拒绝: %d %s", code, raw)
	}
	if out["applied"] != true {
		t.Fatalf("applied != true: %s", raw)
	}

	after := storedDHCPServerConfig(t, s)
	if len(after.Options) != 0 {
		t.Fatalf("显式清空后 store options 长度 %d，期望 0: %+v", len(after.Options), after.Options)
	}

	conf, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("读 dnsmasq 配置失败: %v", err)
	}
	if strings.Contains(string(conf), "dhcp-option=66,") || strings.Contains(string(conf), "dhcp-option=67,") {
		t.Fatalf("清空后 dnsmasq 配置仍残留自定义选项:\n%s", conf)
	}
	// 清空 options 不应影响地址池等基本字段。
	if !strings.Contains(string(conf), "dhcp-range=192.168.1.100,192.168.1.199") {
		t.Errorf("清空 options 破坏了地址池配置:\n%s", conf)
	}
}

// TestDHCPOptionsReplacedOnServerPost：请求带非空 options 时必须整体替换，
// 不能与上一份合并，也不能保留旧值。
func TestDHCPOptionsReplacedOnServerPost(t *testing.T) {
	s, token, confPath := newDHCPPreserveTestServer(t)

	code, _, raw := postDHCPServer(t, s, token, dhcpPreserveOptionsBody)
	if code != http.StatusOK {
		t.Fatalf("预置 options 失败: %d %s", code, raw)
	}

	body := `{
  "interface":"lan",
  "range_start":"192.168.1.100",
  "range_end":"192.168.1.199",
  "netmask":"255.255.255.0",
  "gateway":"192.168.1.1",
  "dns":["223.5.5.5"],
  "lease_time":"12h",
  "domain":"router.local",
  "enabled":true,
  "options":[{"code":60,"value":"IPTV_STB_NEW"}]
}`
	code, out, raw := postDHCPServer(t, s, token, body)
	if code != http.StatusOK {
		t.Fatalf("替换 options 失败: %d %s", code, raw)
	}
	if out["applied"] != true {
		t.Fatalf("applied != true: %s", raw)
	}

	after := storedDHCPServerConfig(t, s)
	if len(after.Options) != 1 {
		t.Fatalf("替换后 store options 长度 %d，期望 1（旧的两条应被替换）: %+v",
			len(after.Options), after.Options)
	}
	if after.Options[0].Code != 60 || after.Options[0].Value != "IPTV_STB_NEW" {
		t.Fatalf("替换后的 option 不符: %+v", after.Options[0])
	}

	conf, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("读 dnsmasq 配置失败: %v", err)
	}
	if !strings.Contains(string(conf), "dhcp-option=60,IPTV_STB_NEW") {
		t.Errorf("新 option 未渲染进 dnsmasq 配置:\n%s", conf)
	}
	if strings.Contains(string(conf), "dhcp-option=66,") || strings.Contains(string(conf), "dhcp-option=67,") {
		t.Errorf("旧 options 未被替换，仍留在 dnsmasq 配置里:\n%s", conf)
	}
}

// TestDHCPOptionsNullRejectedOnServerPost："options": null 既不是「保留」也不是「清空」，
// 多半是调用方序列化 bug；必须 422 拒绝，且不能动 store 里已有的选项。
func TestDHCPOptionsNullRejectedOnServerPost(t *testing.T) {
	s, token, _ := newDHCPPreserveTestServer(t)

	// 预置两条 options。
	code, _, raw := postDHCPServer(t, s, token, dhcpPreserveOptionsBody)
	if code != http.StatusOK {
		t.Fatalf("预置 options 失败: %d %s", code, raw)
	}

	// 提交 "options": null。
	nullBody := strings.Replace(dhcpPreserveBasicBody, `"enabled":true`, `"enabled":true,"options":null`, 1)
	code, out, raw := postDHCPServer(t, s, token, nullBody)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("options:null 应 422，实际 %d: %s", code, raw)
	}
	if code == http.StatusUnprocessableEntity && out["applied"] == true {
		t.Fatalf("被拒绝的请求不应 applied=true: %s", raw)
	}

	// store 里的 options 必须原封不动。
	after := storedDHCPServerConfig(t, s)
	if len(after.Options) != 2 {
		t.Fatalf("options:null 被拒后 store options 应仍为 2 条，实际 %d: %+v", len(after.Options), after.Options)
	}
}
