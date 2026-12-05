package linkcheck

import (
	"strings"
	"testing"
)

// PPPoE 场景下不能把配置里的接口名当 -I 参数：
// ping -I net1 实测 3/3 失败（net1 只承载 PPPoE 帧，包要从 ppp0 出）。
// 必须用拨号拿到的源 IP。
func TestProbeArgsOnUsesSourceIP(t *testing.T) {
	args, err := ProbeArgsOn(Target{Kind: "icmp", Host: "223.5.5.5", Timeout: 3}, "10.248.173.26")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-I 10.248.173.26") {
		t.Errorf("应该绑定源 IP，实际: %s", joined)
	}
	if !strings.Contains(joined, "-c 1") {
		t.Errorf("保留单包，实际: %s", joined)
	}
	// 不能出现接口名
	if strings.Contains(joined, "net1") {
		t.Errorf("不应出现接口名，实际: %s", joined)
	}
}

func TestProbeArgsOnEmptyFallsBackToDefaultRoute(t *testing.T) {
	args, err := ProbeArgsOn(Target{Kind: "icmp", Host: "223.5.5.5", Timeout: 3}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(args, " ") != "-c 1 -W 3 223.5.5.5" {
		t.Errorf("空源地址应退回默认路由，实际: %v", args)
	}
}

func TestProbeArgsOnHTTPUsesInterfaceFlag(t *testing.T) {
	args, err := ProbeArgsOn(Target{Kind: "http", URL: "http://example.com", Timeout: 3}, "10.1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	// curl 绑源地址的参数是 --interface，不是 -I
	if !strings.Contains(joined, "--interface 10.1.2.3") {
		t.Errorf("curl 应该用 --interface，实际: %s", joined)
	}
}

// ProbeArgs 要保持向后兼容（p18.go 的手动探测在用）
func TestProbeArgsStillWorksWithoutSource(t *testing.T) {
	args, err := ProbeArgs(Target{Kind: "icmp", Host: "1.1.1.1", Timeout: 2})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(args, " ") != "-c 1 -W 2 1.1.1.1" {
		t.Errorf("ProbeArgs 行为变了: %v", args)
	}
}
