package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// TestDHCPPoolUsageEndpoint 用真实租约文件 + store 里的 dhcp/server 配置
// 走一遍 GET /api/v1/dhcp/pool-usage，验证：
//   - used 只数池内动态租约（池外租约、静态租约不混入）
//   - total 来自配置里的 start/end
//   - 静态租约落在池内时单独返回 static_in_pool
func TestDHCPPoolUsageEndpoint(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := getAdminToken(t, s)

	dir := t.TempDir()
	leasePath := filepath.Join(dir, "dnsmasq.leases")
	lines := "" +
		"1999999999 aa:bb:cc:00:00:01 192.168.1.101 host-a *\n" +
		"1999999999 aa:bb:cc:00:00:02 192.168.1.120 host-b *\n" +
		"1999999999 aa:bb:cc:00:00:03 192.168.1.150 host-c *\n" +
		"1999999999 aa:bb:cc:00:00:04 192.168.1.50  host-static *\n" + // 静态，池外
		"1999999999 aa:bb:cc:00:00:05 10.9.9.9    host-out *\n" // 池外动态
	if err := os.WriteFile(leasePath, []byte(lines), 0644); err != nil {
		t.Fatal(err)
	}
	s.dhcpApplier.LeasesPath = leasePath

	cfg := dhcp.ServerConfig{
		DHCPConfig: dhcp.DHCPConfig{
			Interface: "lan", RangeStart: "192.168.1.100", RangeEnd: "192.168.1.199",
			Netmask: "255.255.255.0", LeaseTime: "12h",
		},
		Enabled: true,
		StaticLeases: []dhcp.StaticLease{
			{MAC: "aa:bb:cc:00:00:04", IP: "192.168.1.50", Hostname: "host-static"},
		},
	}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	rep := doPoolUsageRequest(t, s, token)

	if len(rep.Pools) != 1 {
		t.Fatalf("pools = %d, want 1", len(rep.Pools))
	}
	p := rep.Pools[0]
	if !p.Valid || p.Total != 100 {
		t.Fatalf("pool valid=%v total=%d errs=%v", p.Valid, p.Total, p.Errors)
	}
	if p.Used != 3 {
		t.Errorf("used = %d, want 3（101/120/150；池外与静态不算）", p.Used)
	}
	if p.Free != 97 || p.UsedPct != 3 {
		t.Errorf("free=%d pct=%v, want 97/3", p.Free, p.UsedPct)
	}
	if p.StaticInPool != 0 || p.OutOfPool != 2 {
		t.Errorf("static_in_pool=%d out_of_pool=%d, want 0/2", p.StaticInPool, p.OutOfPool)
	}
	if rep.LeaseSource != leasePath {
		t.Errorf("lease_source = %q, want %q", rep.LeaseSource, leasePath)
	}
}

// TestDHCPPoolUsageInvalidRange 异常池（start>end）必须报错且数字全 0，不能算出负数。
func TestDHCPPoolUsageInvalidRange(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	token := getAdminToken(t, s)

	cfg := dhcp.ServerConfig{
		DHCPConfig: dhcp.DHCPConfig{
			Interface: "lan", RangeStart: "192.168.1.200", RangeEnd: "192.168.1.100",
			Netmask: "255.255.255.0",
		},
	}
	b, _ := json.Marshal(cfg)
	if err := s.store.Set("dhcp", dhcpServerStoreKey, string(b)); err != nil {
		t.Fatal(err)
	}

	rep := doPoolUsageRequest(t, s, token)
	p := rep.Pools[0]
	if p.Valid {
		t.Fatal("want invalid pool")
	}
	if p.Total != 0 || p.Free != 0 || p.UsedPct != 0 {
		t.Errorf("invalid pool numbers must be zero: %+v", p)
	}
	if len(p.Errors) == 0 {
		t.Error("want an error explaining start>end")
	}
}

func doPoolUsageRequest(t *testing.T, s *Server, token string) dhcp.PoolUsageReport {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/dhcp/pool-usage", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("pool-usage status %d: %s", rr.Code, rr.Body.String())
	}
	var rep dhcp.PoolUsageReport
	if err := json.NewDecoder(rr.Body).Decode(&rep); err != nil {
		t.Fatalf("decode: %v (%s)", err, rr.Body.String())
	}
	return rep
}
