package dnsproxy

import (
	"strings"
	"testing"
)

// TestValidateRejectsUnusableUpstreams 逐段验证「配了就有害」的上游地址被拒绝，
// 并且报错带位置（第 N 个）与具体原因。
func TestValidateRejectsUnusableUpstreams(t *testing.T) {
	cases := []struct {
		addr   string
		reason string // 报错里必须出现的片段
	}{
		{"0.0.0.0", "未指定"},
		{"::", "未指定"},
		{"255.255.255.255", "广播"},
		{"224.0.0.1", "组播"},
		{"239.255.255.250", "组播"},
		{"ff02::1", "组播"},
		{"127.0.0.1", "回环"},
		{"127.10.20.30", "回环"},
		{"::1", "回环"},
		{"169.254.1.1", "链路本地"},
		{"fe80::1", "链路本地"},
		{"240.0.0.1", "保留地址段"},
		{"250.1.2.3", "保留地址段"},
	}
	for _, tc := range cases {
		c := validConfig()
		c.Upstreams = []Upstream{{Address: "223.5.5.5"}, {Address: tc.addr}}
		err := Validate(c)
		if err == nil {
			t.Errorf("%s: expected rejection, got nil", tc.addr)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, "第 2 个上游") || !strings.Contains(msg, tc.addr) {
			t.Errorf("%s: error lacks position/address: %s", tc.addr, msg)
		}
		if !strings.Contains(msg, tc.reason) {
			t.Errorf("%s: error lacks reason %q: %s", tc.addr, tc.reason, msg)
		}
	}
}

// TestValidateAcceptsUsableUpstreams 合法上游（公网、RFC1918 内网 DNS、IPv6 单播）。
func TestValidateAcceptsUsableUpstreams(t *testing.T) {
	for _, addr := range []string{
		"223.5.5.5", "8.8.8.8", "1.1.1.1",
		"192.168.1.2", "10.0.0.53", "172.16.5.5", // 内网 DNS 常见
		"2400:3200::1", "2001:4860:4860::8888", "fd00::53",
	} {
		c := validConfig()
		c.Upstreams = []Upstream{{Address: addr}}
		if err := Validate(c); err != nil {
			t.Errorf("%s: legal upstream rejected: %v", addr, err)
		}
	}
}

func TestValidateForceProxyRequiresLocalIP(t *testing.T) {
	c := validConfig()
	c.ForceProxy = true
	c.ForceProxyIP = ""
	if err := Validate(c); err == nil {
		t.Fatal("force_proxy without local ip: expected error")
	}
	c.ForceProxyIP = "0.0.0.0"
	if err := Validate(c); err == nil {
		t.Fatal("force_proxy with 0.0.0.0: expected error")
	}
	c.ForceProxyIP = "224.0.0.1"
	if err := Validate(c); err == nil {
		t.Fatal("force_proxy with multicast: expected error")
	}
	c.ForceProxyIP = "192.168.1.1"
	if err := Validate(c); err != nil {
		t.Fatalf("force_proxy with LAN ip rejected: %v", err)
	}
}

// fakeRunner 在 dnsproxy_test.go 里定义；这里复用。
func TestRenderForcedProxyNftDisabled(t *testing.T) {
	out, err := RenderForcedProxyNft(false, "192.168.1.1")
	if err != nil {
		t.Fatalf("disabled render error: %v", err)
	}
	if out != "" {
		t.Fatalf("disabled render must be empty, got:\n%s", out)
	}
}

func TestRenderForcedProxyNftEnabled(t *testing.T) {
	out, err := RenderForcedProxyNft(true, "192.168.1.1")
	if err != nil {
		t.Fatalf("render error: %v", err)
	}
	for _, want := range []string{
		"table inet " + NftTableForce,
		"type nat hook prerouting priority -95",
		"fib daddr type != local udp dport { 53, 853 } redirect to :53",
		"fib daddr type != local tcp dport { 53, 853 } redirect to :53",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// 绝不能碰用户 NAT 表，也不能出现 flush。
	if strings.Contains(out, "router_nat") || strings.Contains(out, "flush ruleset") {
		t.Errorf("forced proxy render touches user NAT:\n%s", out)
	}
}

func TestRenderForcedProxyNftBadIP(t *testing.T) {
	for _, ip := range []string{"", "not-an-ip", "0.0.0.0", "::"} {
		if _, err := RenderForcedProxyNft(true, ip); err == nil {
			t.Errorf("%q: expected error", ip)
		}
	}
}

// TestApplyForcedProxyEnableDisable 验证开启后脚本里出现 redirect 规则，
// 关闭后 delete 自己的表、绝不删除用户 NAT 表。
func TestApplyForcedProxyEnableDisable(t *testing.T) {
	fr := &nftForceRunner{}
	ok, msg := ApplyForcedProxy(fr, true, "192.168.1.1")
	if !ok {
		t.Fatalf("enable failed: %s", msg)
	}
	want := "fib daddr type != local udp dport { 53, 853 } redirect to :53"
	if !strings.Contains(fr.lastInput, want) {
		t.Fatalf("nft script lacks redirect rule:\n%s", fr.lastInput)
	}
	if strings.Contains(fr.lastInput, "router_nat") {
		t.Fatalf("forced proxy delete/create touches user NAT table:\n%s", fr.lastInput)
	}
	if !strings.Contains(fr.lastInput, "delete table inet "+NftTableForce) {
		t.Fatalf("enable script must delete own table first (idempotent):\n%s", fr.lastInput)
	}

	// 关闭：应当只删除自己的表，且回读确认表已不在。
	fr.reset()
	ok, msg = ApplyForcedProxy(fr, false, "192.168.1.1")
	if !ok {
		t.Fatalf("disable failed: %s", msg)
	}
	joined := strings.Join(fr.cmds, "\n")
	if !strings.Contains(joined, "nft delete table inet "+NftTableForce) {
		t.Fatalf("disable must delete own table, cmds:\n%s", joined)
	}
	if strings.Contains(joined, "router_nat") {
		t.Fatalf("disable touches user NAT table:\n%s", joined)
	}
	if fr.lastInput != "" {
		t.Fatalf("disable must not submit any nft -f script, got:\n%s", fr.lastInput)
	}
}

// nftForceRunner 模拟 nft：记录下发脚本，list 按「是否 enabled」返回 redirect 行。
type nftForceRunner struct {
	enabled   bool
	cmds      []string
	lastInput string
}

func (r *nftForceRunner) reset() {
	r.enabled = false
	r.cmds = nil
	r.lastInput = ""
}

func (r *nftForceRunner) Run(name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	r.cmds = append(r.cmds, line)
	if name == "nft" && len(args) >= 2 && args[0] == "delete" {
		if !r.enabled {
			return "", errString("Error: No such file or directory")
		}
		r.enabled = false
		return "", nil
	}
	if name == "nft" && len(args) >= 2 && args[0] == "list" {
		if !r.enabled {
			return "", errString("Error: No such file or directory")
		}
		return "table inet router_dnsforce {\n chain prerouting {\n  type nat hook prerouting priority -95; policy accept;\n" +
			"  fib daddr type != local udp dport { 53, 853 } redirect to :53\n" +
			"  fib daddr type != local tcp dport { 53, 853 } redirect to :53\n } }\n", nil
	}
	return "", nil
}

func (r *nftForceRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.cmds = append(r.cmds, name+" "+strings.Join(args, " ")+" <input>")
	r.lastInput = input
	if strings.Contains(input, "redirect to :53") {
		r.enabled = true
	}
	return "", nil
}

func TestDNSServerIPsPrefersLAN(t *testing.T) {
	ip, err := DNSServerIPs([]string{"127.0.0.1", "169.254.3.4", "100.64.0.1", "192.168.1.1", "10.0.0.1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ip != "192.168.1.1" {
		t.Fatalf("want first RFC1918 address 192.168.1.1, got %s", ip)
	}
	if _, err := DNSServerIPs([]string{"127.0.0.1", "fe80::1"}); err == nil {
		t.Fatal("no unicast v4: expected error")
	}
}
