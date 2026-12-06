package iperf

import "testing"

// p122: 畸形 host（超长/emoji/非 ASCII）必须在 Validate 阶段被拒，
// 不能放进 argv 交给 iperf3 跑成 500。
func TestValidateRejectsMalformedHost(t *testing.T) {
	bad := []string{
		string(make([]byte, 0)) + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"测试🎉😀",
		"host name",
		"-c",
	}
	for _, h := range bad {
		if err := Validate(&Config{Host: h}); err == nil {
			t.Fatalf("host %q 未被拒绝", h[:min(len(h), 20)])
		}
	}
	for _, h := range []string{"127.0.0.1", "iperf.example.com", "fe80::1", "10.0.0.2"} {
		if err := Validate(&Config{Host: h}); err != nil {
			t.Fatalf("合法 host %q 被拒: %v", h, err)
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
