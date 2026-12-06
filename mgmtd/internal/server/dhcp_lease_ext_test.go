package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// leaseExtFakeRunner 让 dnsmasq 重启/ip neigh 调用都成功，并记录命令，
// 避免测试真的去 systemctl restart dnsmasq 或碰真实邻居表。
type leaseExtFakeRunner struct {
	calls [][]string
}

func (f *leaseExtFakeRunner) Run(name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return "ok", nil
}

func (f *leaseExtFakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

// newLeaseExtTestServer 构造一个带真实租约文件、已配置地址池、并挂上
// registerDHCPLeaseRoutes 的 Server + mux，返回可直接发请求的 handler。
//
// 这里单独建 mux 并调用 s.registerDHCPLeaseRoutes(mux)，是因为 server.go 的
// New() 由并行任务负责接入那一行；本测试验证注册函数本身把路由挂对了、
// 处理器行为正确，不依赖 server.go 的合并。
func newLeaseExtTestServer(t *testing.T, leases string) (*Server, http.Handler, string) {
	t.Helper()
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := getAdminToken(t, s)

	dir := t.TempDir()
	leasePath := filepath.Join(dir, "dnsmasq.leases")
	if err := os.WriteFile(leasePath, []byte(leases), 0644); err != nil {
		t.Fatal(err)
	}
	s.dhcpApplier.LeasesPath = leasePath
	s.dhcpApplier.R = &leaseExtFakeRunner{}
	// conf 写到临时目录，别碰 /etc，也别真的重启 dnsmasq（fake runner 已接管）。
	s.dhcpApplier.ConfPath = filepath.Join(dir, "router-re.conf")

	// 已配置一个地址池 192.168.1.100-199，静态保留要落在池外。
	cfg := dhcp.ServerConfig{
		DHCPConfig: dhcp.DHCPConfig{
			Interface: "lan", RangeStart: "192.168.1.100", RangeEnd: "192.168.1.199",
			Netmask: "255.255.255.0", LeaseTime: "12h",
		},
		Enabled: true,
	}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	s.registerDHCPLeaseRoutes(mux)
	return s, mux, token
}

func postJSON(t *testing.T, h http.Handler, token, path, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var out map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&out)
	return rr.Code, out
}

func TestReclaimLeaseHandler(t *testing.T) {
	leases := "1999999999 aa:bb:cc:00:00:01 192.168.1.101 host-a *\n" +
		"1999999999 aa:bb:cc:00:00:02 192.168.1.102 host-b *\n"
	_, mux, token := newLeaseExtTestServer(t, leases)

	code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/reclaim",
		`{"mac":"aa:bb:cc:00:00:01","ip":"192.168.1.101"}`)
	if code != http.StatusOK {
		t.Fatalf("reclaim status %d: %v", code, out)
	}
	res, _ := out["result"].(map[string]interface{})
	if res == nil || res["lease_removed"] != true {
		t.Fatalf("expected lease_removed=true, got %v", out)
	}
	// forced_renew 必须如实为 false。
	if res["forced_renew"] != false {
		t.Errorf("forced_renew must be false, got %v", res["forced_renew"])
	}
}

func TestReclaimLeaseHandlerMissingLocator(t *testing.T) {
	_, mux, token := newLeaseExtTestServer(t, "1999999999 aa:bb:cc:00:00:01 192.168.1.101 h *\n")
	code, _ := postJSON(t, mux, token, "/api/v1/dhcp/leases/reclaim", `{}`)
	if code != http.StatusUnprocessableEntity {
		t.Errorf("want 422 for missing mac/ip, got %d", code)
	}
}

func TestStaticFromLeaseHandlerAppends(t *testing.T) {
	s, mux, token := newLeaseExtTestServer(t,
		"1999999999 aa:bb:cc:00:00:01 192.168.1.50 tv-box *\n")

	code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/static",
		`{"mac":"aa:bb:cc:00:00:01","ip":"192.168.1.50","hostname":"tv-box"}`)
	if code != http.StatusOK {
		t.Fatalf("static status %d: %v", code, out)
	}
	if out["appended"] != true {
		t.Errorf("want appended=true, got %v", out)
	}
	// store 里应多了这条静态保留。
	cfg, _ := s.loadDHCPServerConfig()
	got := false
	for _, sl := range cfg.StaticLeases {
		if dhcp.NormalizeMACForCompare(sl.MAC) == dhcp.NormalizeMACForCompare("aa:bb:cc:00:00:01") {
			got = true
			if sl.Hostname != "tv-box" {
				t.Errorf("hostname = %q", sl.Hostname)
			}
		}
	}
	if !got {
		t.Errorf("static lease not persisted: %+v", cfg.StaticLeases)
	}
}

func TestStaticFromLeaseHandlerIdempotent(t *testing.T) {
	_, mux, token := newLeaseExtTestServer(t,
		"1999999999 aa:bb:cc:00:00:01 192.168.1.50 tv *\n")
	body := `{"mac":"aa:bb:cc:00:00:01","ip":"192.168.1.50","hostname":"tv"}`

	if code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/static", body); code != http.StatusOK {
		t.Fatalf("first status %d: %v", code, out)
	}
	code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/static", body)
	if code != http.StatusOK || out["appended"] != false {
		t.Errorf("second should be no-op idempotent, got %d %v", code, out)
	}
}

func TestStaticFromLeaseHandlerRejectsPoolIP(t *testing.T) {
	// 租约 IP 落在动态池 100-199 内：ValidateConfig 应拒绝，返回 422。
	_, mux, token := newLeaseExtTestServer(t,
		"1999999999 aa:bb:cc:00:00:01 192.168.1.150 host *\n")
	code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/static",
		`{"mac":"aa:bb:cc:00:00:01","ip":"192.168.1.150"}`)
	if code != http.StatusUnprocessableEntity {
		t.Errorf("want 422 for in-pool static ip, got %d: %v", code, out)
	}
}

func TestReclaimLeaseHandlerNoConfigReturnsNothing(t *testing.T) {
	// 不配置地址池也要能回收（回收只动租约文件，不依赖 server 配置）。
	_, mux, token := newLeaseExtTestServer(t,
		"1999999999 aa:bb:cc:00:00:01 192.168.1.101 h *\n")
	code, out := postJSON(t, mux, token, "/api/v1/dhcp/leases/reclaim", `{"ip":"192.168.1.101"}`)
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, out)
	}
}
