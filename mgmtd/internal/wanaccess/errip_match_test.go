package wanaccess

import "testing"

// iKuai 的 pppoe_check_errip_list 存的是 `10.248.130,172.33.178` 这种前缀段，
// 它在 ip-up 里换成正则 `^(10\.248\.130\.|172\.33\.178\.)` 做前缀匹配。
// 我们从 iKuai 迁配置过来必须认这个写法，否则用户填了会被判非法。
func TestMatchErrorIP_PrefixSegment(t *testing.T) {
	ranges := []string{"10.248.130", "172.33.178"}

	cases := []struct {
		addr string
		hit  bool
	}{
		{"10.248.130.77", true},   // 段内任意
		{"10.248.130.1", true},
		{"172.33.178.99", true},
		{"10.248.131.1", false},   // 相邻段不算
		{"10.248.13.5", false},    // 前缀相同但不是同一段——直接 HasPrefix 会误命中
		{"10.248.1300.5", false},  // 非法地址，解析失败即不匹配
	}

	for _, c := range cases {
		_, hit := MatchErrorIP(c.addr, ranges)
		if hit != c.hit {
			t.Errorf("MatchErrorIP(%q) = %v, 期望 %v", c.addr, hit, c.hit)
		}
	}
}

func TestMatchErrorIP_CIDRAndExact(t *testing.T) {
	if _, hit := MatchErrorIP("100.64.5.5", []string{"100.64.0.0/10"}); !hit {
		t.Error("CIDR 应命中")
	}
	if _, hit := MatchErrorIP("100.128.5.5", []string{"100.64.0.0/10"}); hit {
		t.Error("CIDR 不应命中网段外地址")
	}
	if _, hit := MatchErrorIP("10.1.2.3", []string{"10.1.2.3"}); !hit {
		t.Error("完整地址应精确命中")
	}
	if _, hit := MatchErrorIP("10.1.2.4", []string{"10.1.2.3"}); hit {
		t.Error("完整地址不应命中相邻地址")
	}
}

func TestValidateErrorIPPrefix(t *testing.T) {
	mk := func(ranges []string) error {
		s := Spec{Iface: "net1", Type: TypePPPoE, PPPoE: &PPPoE{Username: "u", Password: "p"}}
		s.ErrorIPRanges = ranges
		return Validate(s)
	}
	// iKuai 风格前缀段必须通过
	if err := mk([]string{"10.248.130"}); err != nil {
		t.Errorf("前缀段应通过校验，实际: %v", err)
	}
	// 段值越界要拒绝
	if err := mk([]string{"10.248.300"}); err == nil {
		t.Error("段值 300 应被拒绝")
	}
	// 非数字段要拒绝
	if err := mk([]string{"10.248.abc"}); err == nil {
		t.Error("非数字段应被拒绝")
	}
}
