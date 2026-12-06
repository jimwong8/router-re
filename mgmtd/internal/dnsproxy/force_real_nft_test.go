package dnsproxy

import (
	"os/exec"
	"strings"
	"testing"
)

// 真实内核验证强制 DNS 代理：假 runner 只能证明「发了什么脚本」，证明不了
// nft 拿到这份脚本后内核实际生成什么规则。这里在真实 nft 上：
//
//  1. 开启 → 回读表里必须有 redirect 规则，且用户 NAT 表 router_nat 不受影响；
//  2. 关闭 → 表不存在（还原彻底）。
//
// 无 nft / 无权限时 skip 并打印真实原因，不假装通过。
func TestForcedProxyRealNft(t *testing.T) {
	if _, err := exec.LookPath("nft"); err != nil {
		t.Skip("nft 未安装")
	}
	probe := func(args ...string) (string, error) {
		out, err := exec.Command("nft", args...).CombinedOutput()
		return string(out), err
	}
	// 先建一张「用户的」router_nat 表做共存验证。
	seed := "table ip router_nat\ndelete table ip router_nat\n" +
		"table ip router_nat {\n  chain postrouting {\n    type nat hook postrouting priority srcnat; policy accept;\n    oifname \"eth9\" masquerade\n  }\n}\n"
	seedCmd := exec.Command("nft", "-f", "-")
	seedCmd.Stdin = strings.NewReader(seed)
	if o, e := seedCmd.CombinedOutput(); e != nil {
		t.Skipf("nft 需要 root/写权限（或 netlink 不可用），跳过真实内核测试: %v %s", e, o)
	}
	t.Cleanup(func() {
		_ = exec.Command("nft", "delete", "table", "ip", "router_nat").Run()
		_ = exec.Command("nft", "delete", "table", "inet", NftTableForce).Run()
	})

	var real realNftRunner
	ok, msg := ApplyForcedProxy(real, true, "192.168.1.1")
	if !ok {
		out, _ := probe("list", "table", "inet", NftTableForce)
		t.Fatalf("开启失败: %s\n内核回读:\n%s", msg, out)
	}
	out, err := probe("list", "table", "inet", NftTableForce)
	if err != nil {
		t.Fatalf("回读失败: %v\n%s", err, out)
	}
	for _, want := range []string{"redirect to :53", "udp dport { 53, 853 }", "tcp dport { 53, 853 }"} {
		if !strings.Contains(out, want) {
			t.Errorf("内核里缺少 %q:\n%s", want, out)
		}
	}
	if got := countRedirect(out); got != wantRedirectRules {
		t.Errorf("内核 redirect 条数 = %d, want %d:\n%s", got, wantRedirectRules, out)
	}
	// 用户 NAT 表仍在。
	if natOut, err := probe("list", "table", "ip", "router_nat"); err != nil || !strings.Contains(natOut, "router_nat") {
		t.Errorf("强制代理开启后用户 router_nat 表丢失: %v %s", err, natOut)
	}

	ok, msg = ApplyForcedProxy(real, false, "192.168.1.1")
	if !ok {
		t.Fatalf("关闭失败: %s", msg)
	}
	if out, err := probe("list", "table", "inet", NftTableForce); err == nil {
		t.Fatalf("关闭后表仍在（未还原）:\n%s", out)
	}
	if natOut, _ := probe("list", "table", "ip", "router_nat"); !strings.Contains(natOut, "oifname \"eth9\" masquerade") {
		t.Errorf("关闭后用户 NAT 规则被破坏:\n%s", natOut)
	}
}

// realNftRunner 调用真实 nft。
type realNftRunner struct{}

func (realNftRunner) Run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (realNftRunner) RunWithInput(input, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
