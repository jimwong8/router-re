package wanaccess

import (
	"encoding/json"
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

func boolPtr(b bool) *bool { return &b }

// TestLegacyJSONWithoutEnabledIsEnabled 是升级安全的底线。
//
// 存量配置是升级前的版本写的，里面没有 enabled 字段。如果 Enabled 是
// 普通 bool，json.Unmarshal 会给它 false，一次升级就把所有线路判成停用
// ——真机上表现为"升级完所有宽带都不拨号了"，而且界面上还看不出原因。
// 这里用真实形状的存量 JSON（含 pppoe、错误网段、定时重拨）解析，
// 断言解析后 IsEnabled() 为 true 且能生成完整的拨号配置。
func TestLegacyJSONWithoutEnabledIsEnabled(t *testing.T) {
	legacy := []byte(`{
		"iface": "net1",
		"type": "pppoe",
		"pppoe": {"username": "13800000000@cmnet", "password": "a1b2c3"},
		"mtu": 1492,
		"error_ip_ranges": ["10.248.130", "100.64.0.0/10"],
		"error_ip_max_retry": 5,
		"timing_reset": {"enabled": true, "time": "04:30", "days": [1,3,5]}
	}`)
	var sp Spec
	if err := json.Unmarshal(legacy, &sp); err != nil {
		t.Fatalf("存量 JSON 解析失败: %v", err)
	}
	if sp.Enabled != nil {
		t.Fatalf("存量 JSON 不应带 enabled，解析后却得到 %v", *sp.Enabled)
	}
	if !sp.IsEnabled() {
		t.Fatal("存量配置（无 enabled 字段）被判成停用——升级会把所有线路全停掉")
	}
	out, err := RenderPeers(sp)
	if err != nil {
		t.Fatalf("存量配置应能渲染 peers: %v", err)
	}
	if !strings.Contains(out, "nic-net1") || !strings.Contains(out, "persist") {
		t.Fatalf("存量配置渲染出的 peers 缺少拨号配置:\n%s", out)
	}
}

// TestExplicitEnabledFalseIsDisabled 确认显式 false 生效，而且写进去再读出来
// 仍然是 false（往返不丢字段）。
func TestExplicitEnabledFalseIsDisabled(t *testing.T) {
	sp := validPPPoE()
	sp.Enabled = boolPtr(false)
	if sp.IsEnabled() {
		t.Fatal("显式 enabled:false 应为停用")
	}
	raw, err := json.Marshal(sp)
	if err != nil {
		t.Fatal(err)
	}
	var back Spec
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Enabled == nil || back.IsEnabled() {
		t.Fatalf("enabled:false 往返后丢失或被当成启用，JSON=%s", raw)
	}
}

// TestRenderPeersDisabledHasNoDialConfig 停用时 peers 里不能残留任何拨号指令，
// 否则手工 `pppd call` 或残留的 persist 进程还能把线路拨起来。
func TestRenderPeersDisabledHasNoDialConfig(t *testing.T) {
	sp := validPPPoE()
	sp.Enabled = boolPtr(false)
	out, err := RenderPeers(sp)
	if err != nil {
		t.Fatalf("停用的线路也应能写文件: %v", err)
	}
	for _, bad := range []string{"nic-net1", "persist", "plugin rp-pppoe.so", "linkname"} {
		if strings.Contains(out, bad) {
			t.Errorf("停用的 peers 里不应出现 %q:\n%s", bad, out)
		}
	}
	if strings.Contains(out, "a1b2c3") {
		t.Error("peers 里出现明文密码")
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
