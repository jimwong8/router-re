package wanaccess

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- AC 名称 ----

func TestRenderPeersACName(t *testing.T) {
	s := validPPPoE()
	s.PPPoE.AC = "SZ-BRAS-01"
	out, err := RenderPeers(s)
	if err != nil {
		t.Fatal(err)
	}
	// 前缀必须是 rp_pppoe_ac：裸写 ac 不是 pppd 选项，会被静默忽略。
	if !strings.Contains(out, "rp_pppoe_ac \"SZ-BRAS-01\"") {
		t.Fatalf("AC 名称没有按 rp_pppoe_ac 渲染:\n%s", out)
	}
	// 不能和 service 混淆
	if strings.Contains(out, "rp_pppoe_service \"SZ-BRAS-01\"") {
		t.Fatal("AC 名称被写进了 service 选项")
	}
}

func TestRenderPeersEmptyACHasNoLine(t *testing.T) {
	s := validPPPoE()
	s.PPPoE.Service = "internet"
	out, _ := RenderPeers(s)
	if strings.Contains(out, "rp_pppoe_ac") {
		t.Fatalf("AC 为空时不该出现 rp_pppoe_ac:\n%s", out)
	}
	if !strings.Contains(out, `rp_pppoe_service "internet"`) {
		t.Fatal("service 被误删")
	}
}

func TestValidateACRejectsFieldBreak(t *testing.T) {
	// 带换行的 AC 名会往 peers 里插新指令（比如 defaultroute 之外的
	// 任何行），必须拒收。
	for _, bad := range []string{"a b", "a\nb", "a\rb", `a"b`} {
		s := validPPPoE()
		s.PPPoE.AC = bad
		if err := Validate(s); err == nil {
			t.Errorf("AC %q 应当被拒绝", bad)
		}
	}
	s := validPPPoE()
	s.PPPoE.AC = "SZ-BRAS-01"
	if err := Validate(s); err != nil {
		t.Errorf("合法 AC 名被拒: %v", err)
	}
}

// ---- MTU / MRU 分开 ----

func TestRenderPeersMTUMRUSplit(t *testing.T) {
	s := validPPPoE()
	s.MTU = 1492
	s.MRU = 1400
	out, err := RenderPeers(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\nmtu 1492\n") {
		t.Fatalf("mtu 不是 1492:\n%s", out)
	}
	if !strings.Contains(out, "\nmru 1400\n") {
		t.Fatalf("mru 不是 1400（mtu/mru 又被绑在一起了）:\n%s", out)
	}
}

func TestEffectiveMTUMRU(t *testing.T) {
	cases := []struct {
		name     string
		mtu, mru int
		wantM    int
		wantR    int
	}{
		{"都不填", 0, 0, 1492, 1492},
		{"只填 MTU", 1400, 0, 1400, 1400},
		{"只填 MRU", 0, 1400, 1492, 1400},
		{"都填", 1460, 1420, 1460, 1420},
	}
	for _, c := range cases {
		s := Spec{Iface: "net1", Type: TypePPPoE, MTU: c.mtu, MRU: c.mru}
		if got := s.EffectiveMTU(); got != c.wantM {
			t.Errorf("%s: EffectiveMTU=%d want %d", c.name, got, c.wantM)
		}
		if got := s.EffectiveMRU(); got != c.wantR {
			t.Errorf("%s: EffectiveMRU=%d want %d", c.name, got, c.wantR)
		}
	}
}

func TestValidateMRURange(t *testing.T) {
	for _, bad := range []int{575, 1501, 9000, -1} {
		s := validPPPoE()
		s.MRU = bad
		if err := Validate(s); err == nil {
			t.Errorf("MRU=%d 应当被拒绝", bad)
		}
	}
	for _, ok := range []int{0, 576, 1400, 1500} {
		s := validPPPoE()
		s.MRU = ok
		if err := Validate(s); err != nil {
			t.Errorf("MRU=%d 不该报错: %v", ok, err)
		}
	}
}

// ---- 存量配置迁移：这是最容易出事的地方 ----

// TestLegacyJSONMTUOnlyKeepsMRUEqualToMTU 覆盖现网真实形状：升级前的配置
// 只有 mtu，没有 mru，也没有 ac / enabled。渲染出的 peers 必须和升级前
// 逐字节行为一致——mru=mtu、没有 rp_pppoe_ac 行、dial 配置完整。
func TestLegacyJSONMTUOnlyKeepsMRUEqualToMTU(t *testing.T) {
	legacy := []byte(`{
		"iface": "net1",
		"type": "pppoe",
		"pppoe": {"username": "13800000000@cmnet", "password": "a1b2c3"},
		"mtu": 1400
	}`)
	var sp Spec
	if err := json.Unmarshal(legacy, &sp); err != nil {
		t.Fatalf("存量 JSON 解析失败: %v", err)
	}
	if sp.MRU != 0 || sp.PPPoE.AC != "" {
		t.Fatalf("存量配置不该凭空长出 mru/ac: mru=%d ac=%q", sp.MRU, sp.PPPoE.AC)
	}
	if !sp.IsEnabled() {
		t.Fatal("存量配置被判成停用")
	}
	out, err := RenderPeers(sp)
	if err != nil {
		t.Fatalf("存量配置应能渲染: %v", err)
	}
	if !strings.Contains(out, "\nmtu 1400\n") || !strings.Contains(out, "\nmru 1400\n") {
		t.Fatalf("存量配置 mru 没有回落到 mtu=1400:\n%s", out)
	}
	if strings.Contains(out, "rp_pppoe_ac") {
		t.Fatalf("存量配置凭空出现了 AC 约束:\n%s", out)
	}
	for _, must := range []string{"plugin rp-pppoe.so", "nic-net1", `user "13800000000@cmnet"`, "persist"} {
		if !strings.Contains(out, must) {
			t.Fatalf("存量配置 peers 缺 %q:\n%s", must, out)
		}
	}
}

// TestLegacyJSONDefaultMTUStill1492 存量配置连 mtu 都没填时仍然是 1492/1492。
func TestLegacyJSONDefaultMTUStill1492(t *testing.T) {
	var sp Spec
	if err := json.Unmarshal([]byte(`{"iface":"net1","type":"pppoe","pppoe":{"username":"u","password":"p"}}`), &sp); err != nil {
		t.Fatal(err)
	}
	out, _ := RenderPeers(sp)
	if !strings.Contains(out, "\nmtu 1492\n") || !strings.Contains(out, "\nmru 1492\n") {
		t.Fatalf("默认 MTU/MRU 不是 1492:\n%s", out)
	}
}

// TestSpecRoundTripNewFields 新字段存进去再读出来不能丢，且空值不带 omitempty 噪声。
func TestSpecRoundTripNewFields(t *testing.T) {
	s := validPPPoE()
	s.PPPoE.AC = "GZ-BRAS-3"
	s.MTU = 1460
	s.MRU = 1400
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back Spec
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.PPPoE == nil || back.PPPoE.AC != "GZ-BRAS-3" || back.MTU != 1460 || back.MRU != 1400 {
		t.Fatalf("往返丢字段: %s", raw)
	}
	// 空值应被 omitempty 省掉，存量前端不会被多出的 null 字段困扰
	empty := validPPPoE()
	raw2, _ := json.Marshal(empty)
	if strings.Contains(string(raw2), `"ac"`) || strings.Contains(string(raw2), `"mru"`) {
		t.Fatalf("空的 ac/mru 不该序列化出来: %s", raw2)
	}
}

// ---- unit 模板单一真源 ----

// TestUnitTemplateMatchesRepoScript 防止 Go 里嵌入的 unit 与仓库 scripts
// 那份分叉——历史上就是这里分叉，真机装的是精简版。
func TestUnitTemplateMatchesRepoScript(t *testing.T) {
	// 测试的 cwd 是这个包目录，仓库根在 ../../../..
	repo := filepath.Join("..", "..", "..", "scripts", "pppoe-wan@.service")
	b, err := os.ReadFile(repo)
	if err != nil {
		t.Fatalf("读仓库脚本失败（embed 副本应与之同步）: %v", err)
	}
	if string(b) != UnitTemplate() {
		t.Fatal("嵌入的 unit 与 scripts/pppoe-wan@.service 不一致；" +
			"运行 scripts/check-wan-unit-sync.sh 并重新复制")
	}
}

// TestUnitTemplateKeyDirectives 嵌入的必须是仓库那份完整版，而不是旧的精简版。
// 这几个指令如果真的丢了，pppd 会在关机时被 cgroup 带走、或者没有
// CAP_NET_ADMIN 配不了地址和路由。
func TestUnitTemplateKeyDirectives(t *testing.T) {
	tpl := UnitTemplate()
	for _, want := range []string{
		"Conflicts=shutdown.target",
		"AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW",
		"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW",
		"PIDFile=/run/ppp-%i.pid",
		"ExecStart=/usr/sbin/pppd call %i",
	} {
		if !strings.Contains(tpl, want) {
			t.Errorf("unit 模板缺 %q", want)
		}
	}
}

// EnsureUnit 的写入路径在本测试里重定向：真机上的 UnitPath 是
// /etc/systemd/system，普通用户跑 go test 写不进去，而"保存配置会不会把
// 仓库版冲掉"恰恰只能靠写在磁盘上的内容来验证。
func TestEnsureUnitWritesRepoVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pppoe-wan@.service")
	// 造一个旧精简版：带旧注释但缺 Conflicts/Capabilities
	if err := os.WriteFile(path, []byte("[Unit]\nDescription=old slim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// unitWritePath / unitReload 是包内钩子，默认指向真机路径与 systemctl。
	oldPath, oldReload := unitWritePath, unitReload
	unitWritePath = func() string { return path }
	unitReload = func() error { return nil }
	t.Cleanup(func() { unitWritePath, unitReload = oldPath, oldReload })

	changed, err := EnsureUnit()
	if err != nil {
		t.Fatalf("EnsureUnit 失败: %v", err)
	}
	if !changed {
		t.Fatal("内容不同时 EnsureUnit 应当报告已改动")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != UnitTemplate() {
		t.Fatal("落盘的 unit 不是仓库版本")
	}
	if !strings.Contains(string(got), "Conflicts=shutdown.target") {
		t.Fatal("落盘的 unit 缺 Conflicts（说明仍用了精简模板）")
	}
	// 第二次调用内容已一致，不应重复写、也不应再 daemon-reload
	changed, err = EnsureUnit()
	if err != nil || changed {
		t.Fatalf("内容一致时应为 (false, nil)，得到 (%v, %v)", changed, err)
	}
}
