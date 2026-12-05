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
	if !strings.Contains(joined, "-c 3") {
		t.Errorf("应该是 3 包，实际: %s", joined)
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
	got := strings.Join(args, " ")
	if got != "-c 3 -i 0.5 -W 3 223.5.5.5" {
		t.Errorf("空源地址应退回默认路由（不带 -I），实际: %v", args)
	}
	if strings.Contains(got, "-I") {
		t.Errorf("空源地址时不应出现 -I，实际: %v", args)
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
	got := strings.Join(args, " ")
	if got != "-c 3 -i 0.5 -W 2 1.1.1.1" {
		t.Errorf("ProbeArgs 行为变了: %v", args)
	}
}

// 改成 -c 3 后，"1 received" 不再是唯一可能的输出。
// 部分丢包时输出里仍有 "bytes from"，应该判通；
// 全丢时没有任何 "bytes from"，判失败。
func TestParseProbeOKWithThreePackets(t *testing.T) {
	tgt := Target{Kind: "icmp", Host: "223.5.5.5"}

	allOK := "PING 223.5.5.5 (223.5.5.5) 56(84) bytes of data.\n" +
		"64 bytes from 223.5.5.5: icmp_seq=1 ttl=117 time=31.7 ms\n" +
		"64 bytes from 223.5.5.5: icmp_seq=2 ttl=117 time=31.8 ms\n" +
		"64 bytes from 223.5.5.5: icmp_seq=3 ttl=117 time=31.9 ms\n" +
		"--- 223.5.5.5 ping statistics ---\n3 packets transmitted, 3 received, 0% packet loss"
	if ok, _ := ParseProbeOK(tgt, allOK, nil); !ok {
		t.Error("3/3 应判通")
	}

	partial := "PING 223.5.5.5 (223.5.5.5) 56(84) bytes of data.\n" +
		"64 bytes from 223.5.5.5: icmp_seq=1 ttl=117 time=31.7 ms\n" +
		"--- 223.5.5.5 ping statistics ---\n3 packets transmitted, 1 received, 66% packet loss"
	if ok, _ := ParseProbeOK(tgt, partial, nil); !ok {
		t.Error("1/3 丢包但链路通，应判通")
	}

	allLost := "PING 192.0.2.1 (192.0.2.1) 56(84) bytes of data.\n" +
		"--- 192.0.2.1 ping statistics ---\n3 packets transmitted, 0 received, 100% packet loss"
	if ok, _ := ParseProbeOK(tgt, allLost, nil); ok {
		t.Error("全丢应判失败")
	}
}
