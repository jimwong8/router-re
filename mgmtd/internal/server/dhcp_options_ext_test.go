package server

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

// dhcpOptFakeRunner 替代真实 systemctl：测试环境里没有 dnsmasq 服务，
// 真跑会让每次保存都 500（而这正是 handler 的正确行为）。它记录调用，
// 供测试断言"确实下发了"与"被拒绝时没有下发"。
type dhcpOptFakeRunner struct {
	mu    sync.Mutex
	calls [][]string
}

func (f *dhcpOptFakeRunner) Run(name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{name}, args...))
	return "ok", nil
}

func (f *dhcpOptFakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

func (f *dhcpOptFakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// newDHCPOptionsTestServer 构造一个 Server，地址池已配置，dhcpApplier
// 指向临时配置文件。registerDHCPOptionsRoutes 单独建 mux 挂载（server.go
// 由并行任务接入那一行）。
func newDHCPOptionsTestServer(t *testing.T) (*Server, http.Handler, string, string) {
	t.Helper()
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := getAdminToken(t, s)

	dir := t.TempDir()
	confPath := filepath.Join(dir, "router-re.conf")
	if err := os.WriteFile(confPath, []byte("interface=lan\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s.dhcpApplier.ConfPath = confPath
	s.dhcpApplier.R = &dhcpOptFakeRunner{}

	cfg := dhcp.ServerConfig{
		DHCPConfig: dhcp.DHCPConfig{
			Interface: "lan", RangeStart: "192.168.1.100", RangeEnd: "192.168.1.199",
			Netmask: "255.255.255.0", Gateway: "192.168.1.1",
			DNS: []string{"223.5.5.5"}, LeaseTime: "12h",
		},
		Domain:  "router.local",
		Enabled: true,
	}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	s.registerDHCPOptionsRoutes(mux)
	return s, mux, token, confPath
}

func doDHCPOptionsReq(t *testing.T, h http.Handler, method, token, path, body string) (int, map[string]interface{}, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var out map[string]interface{}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out, rr.Body.String()
}

const optionsBodyIPTV = `{"options":[
 {"code":60,"type":"string","value":"IPTV_STB"},
 {"code":43,"type":"hex","value":"01:02:0b:69:70:74:76"},
 {"code":66,"type":"string","value":"10.0.0.5"},
 {"code":67,"type":"string","value":"pxelinux.0"},
 {"code":121,"type":"cidr_gw_list","value":"10.0.0.0/8,10.0.0.1"},
 {"code":60,"type":"string","value":"IPTV_STB","tag":"iptv"}
]}`

func TestDHCPOptionsRequiresAuth(t *testing.T) {
	_, h, _, confPath := newDHCPOptionsTestServer(t)
	before, _ := os.ReadFile(confPath)
	for _, tc := range []struct{ method, body string }{
		{"GET", ""},
		{"POST", optionsBodyIPTV},
	} {
		req := httptest.NewRequest(tc.method, "/api/v1/dhcp/options", strings.NewReader(tc.body))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != 401 {
			t.Errorf("%s 未授权返回 %d，期望 401", tc.method, rr.Code)
		}
	}
	after, _ := os.ReadFile(confPath)
	if string(before) != string(after) {
		t.Fatal("未授权请求改动了 dnsmasq 配置")
	}
}

func TestDHCPOptionsSetAndGetRoundTrip(t *testing.T) {
	s, h, token, confPath := newDHCPOptionsTestServer(t)

	code, out, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", optionsBodyIPTV)
	if code != 200 {
		t.Fatalf("合法选项被拒: %d %s", code, raw)
	}
	if out["applied"] != true {
		t.Fatalf("applied != true: %s", raw)
	}

	file, _ := os.ReadFile(confPath)
	for _, want := range []string{
		"dhcp-option=60,IPTV_STB",
		"dhcp-option=43,01:02:0b:69:70:74:76",
		"dhcp-option=66,10.0.0.5",
		"dhcp-option=67,pxelinux.0",
		"dhcp-option=121,10.0.0.0/8,10.0.0.1",
		"dhcp-option=tag:iptv,60,IPTV_STB",
		// 既有字段没被清掉
		"dhcp-range=192.168.1.100,192.168.1.199",
		"dhcp-option=3,192.168.1.1",
		"domain=router.local",
	} {
		if !strings.Contains(string(file), want) {
			t.Errorf("配置文件缺少 %q:\n%s", want, file)
		}
	}
	// 确实走了一次 systemctl restart
	if fr, ok := s.dhcpApplier.R.(*dhcpOptFakeRunner); ok && fr.count() == 0 {
		t.Error("保存成功但没有触发 dnsmasq 重启")
	}

	// store 回读
	code, got, raw := doDHCPOptionsReq(t, h, "GET", token, "/api/v1/dhcp/options", "")
	if code != 200 {
		t.Fatalf("GET 失败: %d %s", code, raw)
	}
	if n, _ := got["count"].(float64); n != 6 {
		t.Fatalf("GET count=%v，期望 6: %s", got["count"], raw)
	}
	opts, _ := got["options"].([]interface{})
	if len(opts) != 6 {
		t.Fatalf("GET options 长度 %d: %s", len(opts), raw)
	}
	// 地址池仍然在（只改 Options）
	stored, _ := s.loadDHCPServerConfig()
	if stored.RangeStart != "192.168.1.100" || stored.Domain != "router.local" {
		t.Fatalf("保存选项时清掉了其他字段: %+v", stored)
	}
}

// 空数组 = 清空（整体替换语义），配置文件里不能残留旧的选项行。
func TestDHCPOptionsEmptyArrayClears(t *testing.T) {
	_, h, token, confPath := newDHCPOptionsTestServer(t)
	if code, _, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", optionsBodyIPTV); code != 200 {
		t.Fatalf("第一次保存失败: %d %s", code, raw)
	}
	code, out, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", `{"options":[]}`)
	if code != 200 {
		t.Fatalf("空数组应清空而不是拒绝: %d %s", code, raw)
	}
	if n, _ := out["count"].(float64); n != 0 {
		t.Fatalf("清空后 count=%v", out["count"])
	}
	file, _ := os.ReadFile(confPath)
	if strings.Contains(string(file), "dhcp-option=60,") || strings.Contains(string(file), "dhcp-option=121,") {
		t.Fatalf("清空后仍残留自定义选项:\n%s", file)
	}
	if !strings.Contains(string(file), "dhcp-option=3,192.168.1.1") {
		t.Fatalf("清空选项不应影响内置网关行:\n%s", file)
	}
}

// 缺 options 字段必须 422：整体替换语义下静默清空最坏（IPTV 立刻断）。
func TestDHCPOptionsMissingFieldRejected(t *testing.T) {
	_, h, token, confPath := newDHCPOptionsTestServer(t)
	if code, _, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", optionsBodyIPTV); code != 200 {
		t.Fatalf("预置失败: %d %s", code, raw)
	}
	snapshot, _ := os.ReadFile(confPath)

	for _, body := range []string{`{}`, `{"options":null}`, `{"opt":[]}`} {
		code, out, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", body)
		if code != 422 {
			t.Errorf("body %q 返回 %d，期望 422: %s", body, code, raw)
		}
		// 共享的空请求体/缺字段守卫可能先于本 handler 返回 10528；两者都是
		// 422 + "缺 options 字段"语义，只拒绝一个数字会把守卫的合法行为
		// 报成失败。
		if c, _ := out["code"].(string); c != "50413" && c != "10528" {
			t.Errorf("body %q 错误码 %v，期望 50413（或守卫的 10528）", body, out["code"])
		}
	}
	after, _ := os.ReadFile(confPath)
	if string(snapshot) != string(after) {
		t.Fatal("被拒绝的请求改动了 dnsmasq 配置")
	}
}

// 注入防护的 HTTP 级验证：换行必须被 422 挡住，配置文件逐字节不变，
// 且没有任何重启/写盘动作。
func TestDHCPOptionsInjectionRejectedOverHTTP(t *testing.T) {
	s, h, token, confPath := newDHCPOptionsTestServer(t)
	if code, _, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", optionsBodyIPTV); code != 200 {
		t.Fatalf("预置失败: %d %s", code, raw)
	}
	before, _ := os.ReadFile(confPath)
	fr, _ := s.dhcpApplier.R.(*dhcpOptFakeRunner)
	callsBefore := fr.count()

	payloads := []string{
		`{"options":[{"code":60,"type":"string","value":"IPTV_STB\nlog-queries"}]}`,
		`{"options":[{"code":60,"type":"string","value":"IPTV_STB\r\nlog-queries"}]}`,
		`{"options":[{"code":60,"type":"string","value":"IPTV_STB\nscript=/tmp/x.sh"}]}`,
		`{"options":[{"code":60,"type":"string","value":"IPTV_STB\nserver=/evil.corp/1.2.3.4"}]}`,
		`{"options":[{"code":60,"type":"string","value":"IPTV_STB\ndhcp-option=3,6.6.6.6"}]}`,
		`{"options":[{"code":43,"type":"hex","value":"01:02\nlog-queries"}]}`,
		`{"options":[{"code":121,"type":"cidr_gw_list","value":"10.0.0.0/8,10.0.0.1\nlog-queries"}]}`,
		`{"options":[{"code":60,"type":"string","value":"IPTV","tag":"iptv\nlog-queries"}]}`,
		`{"options":[{"code":60,"type":"string","value":"a\u0000b"}]}`,
		`{"options":[{"code":60,"type":"string","value":"a\u000bb"}]}`,
		`{"options":[{"code":60,"type":"string","value":"a\u000cb"}]}`,
		`{"options":[{"code":60,"type":"string","value":"a\tb"}]}`,
		`{"options":[{"code":60,"type":"string","value":"a\u0085b"}]}`,
	}
	for _, body := range payloads {
		code, out, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", body)
		if code != 422 {
			t.Errorf("注入请求返回 %d，期望 422: %s", code, raw)
		}
		if out["code"] != "12042" {
			t.Errorf("注入请求错误码 %v，期望 12042: %s", out["code"], raw)
		}
	}
	after, _ := os.ReadFile(confPath)
	if string(before) != string(after) {
		t.Fatalf("注入请求改动了 dnsmasq 配置:\n之前:\n%s\n之后:\n%s", before, after)
	}
	// 持久化也要逐字节不变
	if cfg, _ := os.ReadFile(confPath); strings.Contains(string(cfg), "log-queries") {
		t.Fatalf("配置里出现了注入行:\n%s", cfg)
	}
	// 被拒绝的请求不能触发重启（上一版配置仍在生效）
	if fr.count() != callsBefore {
		t.Fatalf("注入请求触发了 %d 次额外重启", fr.count()-callsBefore)
	}
}

// 语义非法（code 越界 / 121 格式错 / 类型不匹配）必须 422。
func TestDHCPOptionsSemanticInvalid(t *testing.T) {
	_, h, token, _ := newDHCPOptionsTestServer(t)
	bad := []string{
		`{"options":[{"code":0,"value":"x"}]}`,
		`{"options":[{"code":255,"value":"x"}]}`,
		`{"options":[{"code":121,"type":"cidr_gw_list","value":"10.0.0.0/8"}]}`,
		`{"options":[{"code":121,"type":"cidr_gw_list","value":"10.0.0.0/33,10.0.0.1"}]}`,
		`{"options":[{"code":121,"type":"cidr_gw_list","value":"10.0.0.0/8,notanip"}]}`,
		`{"options":[{"code":121,"value":"10.0.0.1"}]}`,
		`{"options":[{"code":60,"type":"bool","value":"x"}]}`,
		`{"options":[{"code":60,"type":"string","value":""}]}`,
		`{"options":[{"code":43,"type":"hex","value":"zz"}]}`,
		`{"options":[{"code":60,"value":"A"},{"code":60,"value":"B"}]}`,
		`{"options":[{"code":"abc","value":"x"}]}`, // 类型错误 -> JSON 解码失败
	}
	for _, body := range bad {
		code, _, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", body)
		if code != 422 {
			t.Errorf("body %s 返回 %d，期望 422: %s", body, code, raw)
		}
	}
}

// 内置 code 3/6 被覆盖时要在响应里点出来，不静默。
func TestDHCPOptionsOverridesBuiltinReported(t *testing.T) {
	_, h, token, confPath := newDHCPOptionsTestServer(t)
	body := `{"options":[{"code":6,"type":"ipv4list","value":"1.1.1.1,8.8.8.8"}]}`
	code, out, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", body)
	if code != 200 {
		t.Fatalf("覆盖 DNS 失败: %d %s", code, raw)
	}
	ov, _ := out["overrides"].([]interface{})
	if len(ov) != 1 || ov[0].(float64) != 6 {
		t.Fatalf("overrides=%v，期望 [6]: %s", out["overrides"], raw)
	}
	file, _ := os.ReadFile(confPath)
	// 自定义 6 在内置 6 之后，dnsmasq 以后者为准
	dnsIdx := strings.LastIndex(string(file), "dhcp-option=6,")
	if dnsIdx < 0 || !strings.HasPrefix(string(file)[dnsIdx:], "dhcp-option=6,1.1.1.1,8.8.8.8") {
		t.Fatalf("覆盖后最后一条 dhcp-option=6 不是用户配置:\n%s", file)
	}
}

// 请求体上限。
func TestDHCPOptionsBodyTooLarge(t *testing.T) {
	_, h, token, _ := newDHCPOptionsTestServer(t)
	huge := `{"options":[{"code":60,"type":"string","value":"` + strings.Repeat("a", maxDHCPOptionsBody+10) + `"}]}`
	code, _, raw := doDHCPOptionsReq(t, h, "POST", token, "/api/v1/dhcp/options", huge)
	if code != 413 {
		t.Fatalf("超大请求体返回 %d，期望 413: %s", code, raw)
	}
}
