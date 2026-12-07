package ipmatch

import (
	"net/netip"
	"testing"
)

func mustParse(t *testing.T, s string) *Pattern {
	t.Helper()
	p, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q) 意外失败: %v", s, err)
	}
	return p
}

func TestParseAndMatch(t *testing.T) {
	tests := []struct {
		name   string
		pat    string
		addr   string
		expect bool
	}{
		{
			name:   "尾部通配命中第三段任意值",
			pat:    "fd00:200:*",
			addr:   "fd00:200:1::1",
			expect: true,
		},
		{
			name:   "尾部通配不命中第二段不同",
			pat:    "fd00:200:*",
			addr:   "fd00:201::1",
			expect: false,
		},
		{
			name:   "精确零填充命中",
			pat:    "fd00::1",
			addr:   "fd00:0:0:0:0:0:0:1",
			expect: true,
		},
		{
			name:   "精确零填充不命中",
			pat:    "fd00::1",
			addr:   "fd00:0:0:0:0:0:0:2",
			expect: false,
		},
		{
			name:   "单独星号命中任意",
			pat:    "*",
			addr:   "2001:db8::dead:beef",
			expect: true,
		},
		{
			name:   "星号整段匹配十六进制值",
			pat:    "2001:db8:*:1::",
			addr:   "2001:db8:abcd:1::",
			expect: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := mustParse(t, tc.pat)
			addr, err := netip.ParseAddr(tc.addr)
			if err != nil {
				t.Fatalf("解析地址 %q 失败: %v", tc.addr, err)
			}
			if got := p.Match(addr); got != tc.expect {
				t.Fatalf("Match(%q, %q)=%v, 期望 %v", tc.pat, tc.addr, got, tc.expect)
			}
		})
	}
}

func TestPrefixLen(t *testing.T) {
	if got := mustParse(t, "fd00:200:*").PrefixLen(); got != -1 {
		t.Fatalf("无 /len 应为 -1，得到 %d", got)
	}
	if got := mustParse(t, "2001:db8:*:*/48").PrefixLen(); got != 48 {
		t.Fatalf("/48 应返回 48，得到 %d", got)
	}
}

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	a, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("解析地址 %q 失败: %v", s, err)
	}
	return a
}

func TestResolveMaskAndDedup(t *testing.T) {
	p := mustParse(t, "2001:db8:*:*/48")
	cands := []netip.Addr{
		mustAddr(t, "2001:db8:1::1"),
		mustAddr(t, "2001:db8:1::2"), // 同 /48，应被去重
		mustAddr(t, "2001:db8:2::1"),
		mustAddr(t, "2001:db9:1::1"), // 不命中
	}
	got := Resolve(p, cands)
	want := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/48"),
		netip.MustParsePrefix("2001:db8:2::/48"),
	}
	if len(got) != len(want) {
		t.Fatalf("Resolve 结果数量=%d，期望 %d：%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Resolve 第 %d 项=%v，期望 %v", i, got[i], want[i])
		}
	}
}

func TestResolveHostPrefix(t *testing.T) {
	p := mustParse(t, "fd00:200:*")
	cands := []netip.Addr{
		mustAddr(t, "fd00:200:1::1"),
		mustAddr(t, "fd00:200:1::1"), // 重复
		mustAddr(t, "fd00:201::1"),   // 不命中
	}
	got := Resolve(p, cands)
	want := []netip.Prefix{netip.MustParsePrefix("fd00:200:1::1/128")}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("Resolve 主机前缀结果=%v，期望 %v", got, want)
	}
}

func TestIsPattern(t *testing.T) {
	if !IsPattern("fd00:200:*") {
		t.Fatal("含 '*' 应判定为模式")
	}
	if IsPattern("fd00::1") {
		t.Fatal("不含 '*' 不应判定为模式")
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"空串", ""},
		{"IPv4 形式", "192.168.1.1"},
		{"多点号", "fd00:1.2.3.4"},
		{"超过 8 段", "1:2:3:4:5:6:7:8:9"},
		{"非法十六进制", "fd00:zz::1"},
		{"hextet 超长", "fd000::1"},
		{"len 越界", "fd00::1/129"},
		{"len 负数", "fd00::1/-1"},
		{"len 非数字", "fd00::1/abc"},
		{"两个双冒号", "1::2::3"},
		{"空段", "fd00:::1"},
		{"星号混写", "fd0*::1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.in); err == nil {
				t.Fatalf("Parse(%q) 期望报错，实际成功", tc.in)
			}
		})
	}
}
