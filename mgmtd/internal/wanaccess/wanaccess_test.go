package wanaccess

import (
	"strings"
	"testing"
)

func validPPPoE() Spec {
	return Spec{
		Iface: "net1",
		Type:  TypePPPoE,
		PPPoE: &PPPoE{Username: "13800000000@cmnet", Password: "a1b2c3"},
	}
}

func TestValidateRejectsFieldBreak(t *testing.T) {
	// chap-secrets 是 "client server secret IP" 四列，密码里一个空格就
	// 会把 IP 列顶掉，等于让用户输入改写配置文件结构。
	cases := []struct{ name, user, pass string }{
		{"密码含空格", "u", "a b"},
		{"密码含换行", "u", "a\nb"},
		{"密码含引号", "u", `a"b`},
		{"账号含空格", "us er", "p"},
	}
	for _, c := range cases {
		s := validPPPoE()
		s.PPPoE.Username = c.user
		s.PPPoE.Password = c.pass
		if err := Validate(s); err == nil {
			t.Errorf("%s：应当被拒绝，实际通过了", c.name)
		}
	}
}

func TestValidateRejectsBadIface(t *testing.T) {
	// 接口名会进 peers 路径，带 / 就能写到任意位置
	for _, bad := range []string{"../etc", "net/1", "", "1eth", "a b", "abcdefghijklmnopq"} {
		s := validPPPoE()
		s.Iface = bad
		if err := Validate(s); err == nil {
			t.Errorf("接口名 %q 应当被拒绝", bad)
		}
	}
}

func TestValidateAcceptsRealWorldValues(t *testing.T) {
	// 真实移动宽带账号形如 13800000000@139.gd，密码常含字母数字
	s := validPPPoE()
	s.PPPoE.Username = "13800000000@139.gd"
	s.PPPoE.Password = "Abc12345"
	if err := Validate(s); err != nil {
		t.Fatalf("合法配置被拒: %v", err)
	}
}

func TestRenderPeersHasReconnectOptions(t *testing.T) {
	out, err := RenderPeers(validPPPoE())
	if err != nil {
		t.Fatal(err)
	}
	// 少一个 persist/usepeerdns，运营商闪断后就再也不会自己连回来，
	// 或者界面上永远看不到运营商下发的 DNS
	for _, want := range []string{
		"plugin rp-pppoe.so", "nic-net1", `user "13800000000@cmnet"`,
		"persist", "replacedefaultroute", "usepeerdns",
		"lcp-echo-interval", "linkname router-re-net1",
		"mtu 1492", "mru 1492",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("peers 缺少 %q", want)
		}
	}
	// 密码绝不能出现在 peers 里
	if strings.Contains(out, "a1b2c3") {
		t.Error("peers 里出现明文密码，应该只写 chap-secrets")
	}
}

func TestRenderPeersCustomMTU(t *testing.T) {
	s := validPPPoE()
	s.MTU = 1400
	out, _ := RenderPeers(s)
	if !strings.Contains(out, "mtu 1400") || !strings.Contains(out, "mru 1400") {
		t.Errorf("MTU 没生效:\n%s", out)
	}
}

func TestChapLineFormat(t *testing.T) {
	line, err := ChapLine(validPPPoE())
	if err != nil {
		t.Fatal(err)
	}
	want := "\"13800000000@cmnet\" * \"a1b2c3\"\n"
	if line != want {
		t.Errorf("chap 行 = %q，期望 %q", line, want)
	}
}

func TestNonPPPoECannotRenderPeers(t *testing.T) {
	s := Spec{Iface: "net1", Type: TypeDHCP}
	if err := Validate(s); err != nil {
		t.Fatalf("dhcp 配置应当合法: %v", err)
	}
	if _, err := RenderPeers(s); err == nil {
		t.Error("dhcp 没有 peers 配置，应当报错而不是生成空文件")
	}
	if _, err := ChapLine(s); err == nil {
		t.Error("dhcp 不需要凭据，应当报错")
	}
}

func TestStaticValidation(t *testing.T) {
	good := Spec{Iface: "net1", Type: TypeStatic, Static: &Static{
		Address: "192.168.1.2", Netmask: "255.255.255.0", Gateway: "192.168.1.1",
		DNS: []string{"223.5.5.5"},
	}}
	if err := Validate(good); err != nil {
		t.Fatalf("合法静态配置被拒: %v", err)
	}
	bad := good
	bad.Static = &Static{Address: "192.168.1.999", Netmask: "255.255.255.0"}
	if err := Validate(bad); err == nil {
		t.Error("非法地址应当被拒绝")
	}
}

func TestValidateTimingReset(t *testing.T) {
	base := Spec{Iface: "net1", Type: TypePPPoE, PPPoE: &PPPoE{Username: "u", Password: "p"}}

	cases := []struct {
		tr   *TimingReset
		ok   bool
		desc string
	}{
		{nil, true, "不配"},
		{&TimingReset{Enabled: false}, true, "关闭"},
		{&TimingReset{Enabled: true, Time: "04:30"}, true, "定点"},
		{&TimingReset{Enabled: true, CycleMinutes: 1440}, true, "周期"},
		{&TimingReset{Enabled: true, Time: "04:30", Days: []int{1, 3, 5}}, true, "定点+星期"},
		{&TimingReset{Enabled: true}, false, "开着但什么都没填"},
		{&TimingReset{Enabled: true, Time: "4点半"}, false, "时间格式错"},
		{&TimingReset{Enabled: true, Time: "25:00"}, false, "小时越界"},
		{&TimingReset{Enabled: true, CycleMinutes: 43201}, false, "周期越界"},
		{&TimingReset{Enabled: true, Time: "04:00", Days: []int{0}}, false, "星期越界"},
	}
	for _, c := range cases {
		sp := base
		sp.TimingReset = c.tr
		err := Validate(sp)
		if c.ok && err != nil {
			t.Errorf("%s: 不该报错，得到 %v", c.desc, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: 应该报错", c.desc)
		}
	}
}
