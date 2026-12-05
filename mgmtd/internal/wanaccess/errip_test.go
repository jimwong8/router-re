package wanaccess

import "testing"

func TestMatchErrorIP(t *testing.T) {
	ranges := []string{"100.64.0.0/10", "10.248.0.0/16", "203.0.113.7", "", "   "}

	cases := []struct {
		addr string
		want bool
		hit  string
	}{
		{"100.64.1.2", true, "100.64.0.0/10"},    // CGN 段
		{"10.248.130.77", true, "10.248.0.0/16"}, // 当前这条线的实际地址
		{"203.0.113.7", true, "203.0.113.7"},     // 裸 IP 等价 /32
		{"203.0.113.8", false, ""},
		{"117.182.225.252", false, ""}, // 真实公网
		{"", false, ""},
		{"not-an-ip", false, ""},
	}
	for _, c := range cases {
		hit, got := MatchErrorIP(c.addr, ranges)
		if got != c.want || (c.want && hit != c.hit) {
			t.Errorf("MatchErrorIP(%q) = (%q,%v)，期望 (%q,%v)", c.addr, hit, got, c.hit, c.want)
		}
	}
}

func TestMatchErrorIPEmptyRanges(t *testing.T) {
	// 没配网段 = 不检测。这条很关键：默认必须一个都不命中，
	// 否则等于给所有线路开了"拨到什么都重拨"。
	for _, r := range [][]string{nil, {}, {"", "  "}} {
		if _, hit := MatchErrorIP("10.0.0.1", r); hit {
			t.Errorf("空网段列表 %v 不应该命中", r)
		}
	}
}

func TestValidateRejectsBadRanges(t *testing.T) {
	sp := Spec{
		Iface:         "net1",
		Type:          TypePPPoE,
		PPPoE:         &PPPoE{Username: "u", Password: "p"},
		ErrorIPRanges: []string{"100.64.0.0/33"},
	}
	if err := Validate(sp); err == nil {
		t.Error("非法 CIDR 应该被拒收")
	}
	sp.ErrorIPRanges = []string{"100.64.0.0/10"}
	if err := Validate(sp); err != nil {
		t.Errorf("合法 CIDR 不该被拒: %v", err)
	}
	sp.ErrorIPMaxRetry = 101
	if err := Validate(sp); err == nil {
		t.Error("重拨上限越界应该被拒收")
	}
}
