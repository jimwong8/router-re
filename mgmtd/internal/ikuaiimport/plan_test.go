package ikuaiimport

import (
	"strings"
	"testing"
)

const planDump = `CREATE TABLE dhcp_server(
	id integer primary key,
	enabled integer,
	tagname varchar(32),
	interface varchar(16),
	addr_pool text,
	netmask varchar(16),
	gateway varchar(16),
	dns1 varchar(32),
	dns2 varchar(32),
	domain varchar(64),
	lease_time integer
);
CREATE TABLE dhcp_static(
	id integer primary key,
	enabled integer,
	comment varchar(64),
	cl_name varchar(64),
	interface varchar(16),
	ip_addr varchar(16),
	mac varchar(32),
	gateway varchar(16),
	dns1 varchar(32),
	dns2 varchar(32)
);
CREATE TABLE nat_rule(
	id integer primary key,
	enabled integer,
	comment varchar(64),
	protocol varchar(8),
	nat_port integer,
	src_port integer,
	dst_addr varchar(16)
);
INSERT INTO "dhcp_server" VALUES(1,1,'办公室','lan1','192.168.1.100-192.168.1.200','255.255.255.0','192.168.1.1','223.5.5.5','114.114.114.114','office.lan',86400);
INSERT INTO "dhcp_server" VALUES(2,1,'复杂池','lan2','10.0.0.10,10.0.0.20-10.0.0.50','255.255.255.0','10.0.0.1','','','',7200);
INSERT INTO "dhcp_static" VALUES(1,1,'打印机','printer','lan1','192.168.1.50','AA:BB:CC:DD:EE:01','','','');
INSERT INTO "dhcp_static" VALUES(2,1,'坏MAC','bad','lan1','192.168.1.51','not-a-mac','','','');
INSERT INTO "nat_rule" VALUES(1,1,'web','tcp',8080,80,'192.168.1.10');
INSERT INTO "nat_rule" VALUES(2,1,'坏协议','icmp',9000,9000,'192.168.1.11');
`

func buildSamplePlan(t *testing.T) *Plan {
	t.Helper()
	d, err := Parse(strings.NewReader(planDump))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	return BuildPlan(d)
}

func TestPlanDHCPServerMapping(t *testing.T) {
	p := buildSamplePlan(t)
	if len(p.DHCPServers) != 1 {
		t.Fatalf("应有 1 个可用 DHCP（复杂池那条应被跳过），实际 %d", len(p.DHCPServers))
	}
	d := p.DHCPServers[0]
	if d.RangeStart != "192.168.1.100" || d.RangeEnd != "192.168.1.200" {
		t.Errorf("地址池拆分错误: %s - %s", d.RangeStart, d.RangeEnd)
	}
	if d.Gateway != "192.168.1.1" {
		t.Errorf("网关错误: %s", d.Gateway)
	}
	if len(d.DNS) != 2 {
		t.Errorf("应有 2 个 DNS，实际 %v", d.DNS)
	}
	if d.Domain != "office.lan" {
		t.Errorf("域名错误: %s", d.Domain)
	}
	// 86400 秒应转成 1d
	if d.LeaseTime != "1d" {
		t.Errorf("租期格式 %q，期望 1d", d.LeaseTime)
	}
	if !d.Enabled {
		t.Error("应标记为启用")
	}

	// 复杂池要出现在 Skipped 里，且理由要说清楚
	var found bool
	for _, s := range p.Skipped {
		if s.Table == "dhcp_server" && s.ID == 2 {
			found = true
			if !strings.Contains(s.Reason, "无法解析") {
				t.Errorf("跳过理由不够明确: %q", s.Reason)
			}
		}
	}
	if !found {
		t.Error("复杂地址池应被跳过并说明原因")
	}
}

func TestPlanStaticLease(t *testing.T) {
	p := buildSamplePlan(t)
	if len(p.StaticLeases) != 1 {
		t.Fatalf("应有 1 条静态绑定（坏 MAC 那条应跳过），实际 %d", len(p.StaticLeases))
	}
	s := p.StaticLeases[0]
	if s.IP != "192.168.1.50" {
		t.Errorf("IP 错误: %s", s.IP)
	}
	// MAC 应统一成小写，否则和邻居表比对时大小写不一致会漏配
	if s.MAC != "aa:bb:cc:dd:ee:01" {
		t.Errorf("MAC 应小写: %s", s.MAC)
	}
	if s.Hostname != "printer" {
		t.Errorf("主机名错误: %s", s.Hostname)
	}

	var badMAC bool
	for _, s := range p.Skipped {
		if s.Table == "dhcp_static" && s.ID == 2 {
			badMAC = true
			if !strings.Contains(s.Reason, "mac") {
				t.Errorf("坏 MAC 的理由应提到 mac: %q", s.Reason)
			}
		}
	}
	if !badMAC {
		t.Error("非法 MAC 应被跳过")
	}
}

func TestPlanPortForward(t *testing.T) {
	p := buildSamplePlan(t)
	if len(p.PortForwards) != 1 {
		t.Fatalf("应有 1 条端口映射（icmp 那条应跳过），实际 %d", len(p.PortForwards))
	}
	f := p.PortForwards[0]
	if f.External != 8080 || f.InternalP != 80 {
		t.Errorf("端口映射错误: %d -> %s:%d", f.External, f.Internal, f.InternalP)
	}
	if f.Internal != "192.168.1.10" {
		t.Errorf("内网地址错误: %s", f.Internal)
	}

	var badProto bool
	for _, s := range p.Skipped {
		if s.Table == "nat_rule" && s.ID == 2 {
			badProto = true
		}
	}
	if !badProto {
		t.Error("非 tcp/udp 协议应被跳过")
	}
}

func TestPlanSourceSummary(t *testing.T) {
	p := buildSamplePlan(t)
	if p.Source.Tables["dhcp_server"] != 2 {
		t.Errorf("source 概况应记录 dhcp_server 2 行，实际 %d", p.Source.Tables["dhcp_server"])
	}
}

// 地址池解析：跨 /24 的池不能被当成有效（起止不在同一段说明写错了）
func TestSplitPoolRejectsCrossSubnet(t *testing.T) {
	cases := []struct {
		in                string
		wantStart, wantEnd string
	}{
		{"192.168.1.100-192.168.1.200", "192.168.1.100", "192.168.1.200"},
		{"192.168.1.100-192.168.2.200", "", ""},   // 跨段
		{"10.0.0.1,10.0.0.2-10.0.0.9", "", ""},    // 多段
		{"", "", ""},
		{"garbage", "", ""},
	}
	for _, c := range cases {
		s, e := splitPool(c.in)
		if s != c.wantStart || e != c.wantEnd {
			t.Errorf("splitPool(%q) = (%q,%q)，期望 (%q,%q)", c.in, s, e, c.wantStart, c.wantEnd)
		}
	}
}

func TestFormatLease(t *testing.T) {
	cases := map[int]string{
		86400: "1d",
		3600:  "1h",
		1800:  "30m",
		7200:  "2h",
		90:    "90",
	}
	for sec, want := range cases {
		if got := formatLease(sec); got != want {
			t.Errorf("formatLease(%d) = %q，期望 %q", sec, got, want)
		}
	}
}
