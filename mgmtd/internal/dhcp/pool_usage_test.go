package dhcp

import (
	"strings"
	"testing"
)

// mkCfg 造一个合法的 /24 池配置。
func mkCfg(start, end string) ServerConfig {
	return ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "lan",
			RangeStart: start,
			RangeEnd:   end,
			Netmask:    "255.255.255.0",
		},
		Enabled: true,
	}
}

// TestAnalyzePoolBasic 正常池：101 个地址，3 条动态 + 1 条静态（池外）+ 1 条 v6。
func TestAnalyzePoolBasic(t *testing.T) {
	cfg := mkCfg("192.168.1.100", "192.168.1.200")
	leases := []Lease{
		{IP: "192.168.1.100"},                // in, dynamic
		{IP: "192.168.1.150"},                // in, dynamic
		{IP: "192.168.1.200"},                // in, dynamic（边界）
		{IP: "192.168.1.50", IsStatic: true}, // 池外静态
		{IP: "2001:db8::10"},                 // v6，不参与
	}
	got := AnalyzePool(cfg, leases)
	if !got.Valid {
		t.Fatalf("want valid, errors=%v", got.Errors)
	}
	if got.Total != 101 {
		t.Errorf("total = %d, want 101", got.Total)
	}
	if got.Used != 3 {
		t.Errorf("used = %d, want 3（静态租约不能混进 used）", got.Used)
	}
	if got.Free != 98 {
		t.Errorf("free = %d, want 98", got.Free)
	}
	if got.UsedPct != 2.97 {
		t.Errorf("used_pct = %v, want 2.97", got.UsedPct)
	}
	if got.StaticInPool != 0 {
		t.Errorf("static_in_pool = %d, want 0", got.StaticInPool)
	}
	if got.OutOfPool != 1 {
		t.Errorf("out_of_pool = %d, want 1", got.OutOfPool)
	}
}

// TestAnalyzePoolStaticInsidePool 静态租约落在池内：单独计数 + 警告，不进 used。
func TestAnalyzePoolStaticInsidePool(t *testing.T) {
	got := AnalyzePool(mkCfg("10.0.0.10", "10.0.0.19"), []Lease{
		{IP: "10.0.0.12", IsStatic: true},
		{IP: "10.0.0.13"},
	})
	if got.Used != 1 {
		t.Errorf("used = %d, want 1", got.Used)
	}
	if got.StaticInPool != 1 {
		t.Errorf("static_in_pool = %d, want 1", got.StaticInPool)
	}
	if len(got.Errors) == 0 || !strings.Contains(got.Errors[0], "静态租约落在动态池内") {
		t.Errorf("want static-collision warning, got %v", got.Errors)
	}
}

// TestAnalyzePoolInvalid: start>end / 跨子网 / 非 IP / 单端 —— Valid=false 且 Total=0。
func TestAnalyzePoolInvalid(t *testing.T) {
	cases := []struct {
		name    string
		cfg     ServerConfig
		wantSub string
	}{
		{"start>end", mkCfg("192.168.1.200", "192.168.1.100"), "大于"},
		{"跨子网", ServerConfig{DHCPConfig: DHCPConfig{Interface: "lan", RangeStart: "192.168.1.100", RangeEnd: "192.168.2.50", Netmask: "255.255.255.0"}}, "不在同一子网"},
		{"start 非法", mkCfg("192.168.1.x", "192.168.1.200"), "不是合法 IPv4"},
		{"只填一端", ServerConfig{DHCPConfig: DHCPConfig{Interface: "lan", RangeStart: "192.168.1.100", Netmask: "255.255.255.0"}}, "只填了一端"},
		{"全空", ServerConfig{DHCPConfig: DHCPConfig{Interface: "lan"}}, "未配置 v4 地址池"},
	}
	for _, c := range cases {
		got := AnalyzePool(c.cfg, []Lease{{IP: "192.168.1.150"}})
		if got.Valid {
			t.Errorf("%s: want invalid", c.name)
		}
		if got.Total != 0 || got.Used != 0 || got.Free != 0 || got.UsedPct != 0 {
			t.Errorf("%s: invalid pool must have zeroed numbers, got %+v", c.name, got)
		}
		found := false
		for _, e := range got.Errors {
			if strings.Contains(e, c.wantSub) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: errors %v missing %q", c.name, got.Errors, c.wantSub)
		}
	}
}

// TestAnalyzePoolNoNegativeFree 池内租约数等于容量时 Free=0；超过容量时不出现负数。
func TestAnalyzePoolNoNegativeFree(t *testing.T) {
	// 容量 3（10.0.0.1-10.0.0.3），池内动态 3 条 → 满；池外 1 条不影响。
	got := AnalyzePool(mkCfg("10.0.0.1", "10.0.0.3"), []Lease{
		{IP: "10.0.0.1"}, {IP: "10.0.0.2"}, {IP: "10.0.0.3"}, {IP: "10.0.0.4"},
	})
	if got.Used != 3 || got.Total != 3 {
		t.Fatalf("used=%d total=%d", got.Used, got.Total)
	}
	if got.Free != 0 || got.UsedPct != 100 {
		t.Errorf("free=%d pct=%v, want 0/100", got.Free, got.UsedPct)
	}
	if got.OutOfPool != 1 {
		t.Errorf("out_of_pool = %d, want 1", got.OutOfPool)
	}
}

// TestAnalyzePoolOverCapacity 靠伪造租约让 Used 超过 Total：Free 必须归零而不是负数。
// AnalyzePool 按 IP 区间过滤，正常租约不可能超过容量，所以这条走的是
// 「区间内多条租约指向同一 IP / 残留租约」的防御路径——用重复 IP 构造。
func TestAnalyzePoolOverCapacity(t *testing.T) {
	got := AnalyzePool(mkCfg("10.0.0.1", "10.0.0.2"), []Lease{
		{IP: "10.0.0.1"}, {IP: "10.0.0.1"}, {IP: "10.0.0.2"},
	})
	if got.Used != 3 || got.Total != 2 {
		t.Fatalf("used=%d total=%d", got.Used, got.Total)
	}
	if got.Free != 0 {
		t.Errorf("free = %d, want 0（不能是负数）", got.Free)
	}
	if got.UsedPct != 150 {
		t.Errorf("used_pct = %v, want 150", got.UsedPct)
	}
	if len(got.Errors) == 0 {
		t.Error("want over-capacity warning")
	}
}

// TestAnalyzePoolUsageReport note 与 lease 错误传递。
func TestAnalyzePoolUsageReport(t *testing.T) {
	rep := AnalyzePoolUsage(mkCfg("192.168.1.100", "192.168.1.199"), nil, "/tmp/x.leases", nil)
	if len(rep.Pools) != 1 || rep.Pools[0].Total != 100 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.LeaseSource != "/tmp/x.leases" || rep.Note != "" {
		t.Errorf("leaseSource=%q note=%q", rep.LeaseSource, rep.Note)
	}
	if len(rep.Pools[0].Errors) != 0 {
		t.Errorf("unexpected errors: %v", rep.Pools[0].Errors)
	}
}
