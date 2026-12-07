package ipv6

import "testing"

// 实测样例：dnsmasq 的 DHCPv6 租约文件原文。第一条没有 MAC 列（客户端未上报），
// 第二条带 MAC；两条都必须解析出来，字段逐一相等。
const rawLeases = `# dnsmasq dhcpv6 leases
000100011234567890abcdef12345678 12345678 fd42::1a2b laptop- 1730000000
00010001aabbccddeeff0011223344 87654321 fd42::c3d4 phone 00:11:22:33:44:55 1730003600

`

func TestParseDnsmasqDhcpv6LeasesSamples(t *testing.T) {
	leases, err := ParseDnsmasqDhcpv6Leases(rawLeases)
	if err != nil {
		t.Fatalf("ParseDnsmasqDhcpv6Leases: %v", err)
	}
	if len(leases) != 2 {
		t.Fatalf("租约数 = %d, want 2: %+v", len(leases), leases)
	}

	want := []Lease{
		{
			DUID:      "000100011234567890abcdef12345678",
			IAID:      "12345678",
			Address:   "fd42::1a2b",
			PrefixLen: 128,
			Hostname:  "laptop-",
			MAC:       "",
			ExpiresAt: "1730000000",
		},
		{
			DUID:      "00010001aabbccddeeff0011223344",
			IAID:      "87654321",
			Address:   "fd42::c3d4",
			PrefixLen: 128,
			Hostname:  "phone",
			MAC:       "00:11:22:33:44:55",
			ExpiresAt: "1730003600",
		},
	}
	for i := range want {
		if leases[i] != want[i] {
			t.Fatalf("第 %d 条租约 = %+v, want %+v", i+1, leases[i], want[i])
		}
	}
}

// MAC 列为 "-" 时置空串（dnsmasq 用它表示这条租约没有客户端 MAC）。
func TestParseLeaseDashMacBecomesEmpty(t *testing.T) {
	leases, err := ParseDnsmasqDhcpv6Leases("00010001aa 10 fd42::9 host - 1730000001")
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 {
		t.Fatalf("租约数 = %d, want 1: %+v", len(leases), leases)
	}
	if leases[0].MAC != "" {
		t.Fatalf("MAC = %q, want 空串", leases[0].MAC)
	}
}

// 注释行、空行、字段不足的行都不能 panic，也不能计入结果。
func TestParseLeaseSkipsJunk(t *testing.T) {
	text := `# 注释
   
00010001aa
00010001aa 10
00010001aa 10 fd42::1
`
	leases, err := ParseDnsmasqDhcpv6Leases(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 0 {
		t.Fatalf("垃圾行被计入: %+v", leases)
	}
}

// IPv4 地址行必须被丢弃：同一个租约文件里也写着 IPv4 租约。
func TestParseLeaseDropsIPv4(t *testing.T) {
	text := `00010001bb 20 192.168.1.50 host 00:11:22:33:44:66 1730000002
00010001cc 30 fd42::7 host2 - 1730000003
`
	leases, err := ParseDnsmasqDhcpv6Leases(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 || leases[0].Address != "fd42::7" {
		t.Fatalf("IPv4 行应被丢弃，实得 %+v", leases)
	}
}

// 地址带 /前缀长度时拆出 prefix_len，地址本体仍按 IPv6 校验。
func TestParseLeasePrefixLenSuffix(t *testing.T) {
	leases, err := ParseDnsmasqDhcpv6Leases("00010001dd 40 fd42::8/64 host3 - 1730000004")
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 {
		t.Fatalf("租约数 = %d, want 1", len(leases))
	}
	if leases[0].Address != "fd42::8" || leases[0].PrefixLen != 64 {
		t.Fatalf("Address/PrefixLen = %q/%d, want fd42::8/64", leases[0].Address, leases[0].PrefixLen)
	}
}

// ---- neighbors ----

const rawNeighbors = `fe80::1 dev eth0 lladdr 00:11:22:33:44:55 REACHABLE
fd42::5 dev eth0 FAILED
192.168.1.1 dev eth0 lladdr aa:bb:cc:dd:ee:ff STALE
fe80::9 dev bad iface lladdr 00:11:22:33:44:55 REACHABLE
垃圾行
`

func TestParseIPv6NeighborsSamples(t *testing.T) {
	got := ParseIPv6Neighbors(rawNeighbors)
	if len(got) != 2 {
		t.Fatalf("邻居数 = %d, want 2: %+v", len(got), got)
	}
	if got[0] != (Neighbor{Address: "fe80::1", Iface: "eth0", MAC: "00:11:22:33:44:55", State: "REACHABLE"}) {
		t.Fatalf("第 1 条 = %+v", got[0])
	}
	// 没有 lladdr 的行：MAC 必须是空串，不能把状态词当 MAC。
	if got[1] != (Neighbor{Address: "fd42::5", Iface: "eth0", MAC: "", State: "FAILED"}) {
		t.Fatalf("第 2 条 = %+v", got[1])
	}
}

// IPv4 邻居、接口名非法、纯垃圾行都要被丢弃，且不得 panic。
func TestParseIPv6NeighborsSkipsInvalid(t *testing.T) {
	for _, n := range ParseIPv6Neighbors(rawNeighbors) {
		if n.Address == "192.168.1.1" {
			t.Fatalf("IPv4 邻居被计入: %+v", n)
		}
		if !ValidIface(n.Iface) {
			t.Fatalf("非法 iface 名漏进结果: %q", n.Iface)
		}
	}
	if got := ParseIPv6Neighbors(""); len(got) != 0 {
		t.Fatalf("空输入应返回空列表，实得 %+v", got)
	}
}

// 接口名白名单：只允许 [A-Za-z0-9_.:@-] 且 ≤15 字节。
func TestValidIface(t *testing.T) {
	ok := []string{"eth0", "br-lan", "wg0", "enp1s0.100", "br0:1", "eth0.4094"}
	for _, s := range ok {
		if !ValidIface(s) {
			t.Fatalf("%q 应通过白名单", s)
		}
	}
	bad := []string{"", "eth 0", "eth0;rm -rf /", "eth0/1", "aaaaaaaaaaaaaaaa", "e th0"}
	for _, s := range bad {
		if ValidIface(s) {
			t.Fatalf("%q 不应通过白名单", s)
		}
	}
}

// 真实内核输出带 router 尾巴时，state 仍取紧跟 MAC 的那个词。
func TestParseIPv6NeighborsRouterFlag(t *testing.T) {
	got := ParseIPv6Neighbors("fe80::1 dev eth0 lladdr 00:11:22:33:44:55 REACHABLE router")
	if len(got) != 1 {
		t.Fatalf("邻居数 = %d, want 1: %+v", len(got), got)
	}
	if got[0].State != "REACHABLE" || got[0].MAC != "00:11:22:33:44:55" {
		t.Fatalf("解析结果 = %+v", got[0])
	}
}
