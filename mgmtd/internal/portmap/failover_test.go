package portmap

import (
	"errors"
	"strings"
	"testing"
)

// errRunner 让匹配前缀的命令返回错误，其余成功。
// 用来验证「某一步失败后，后面的关键步骤仍然照发」。
type errRunner struct {
	cmds  []string
	fail  string // 例："ip route change"
	fails int
}

func (e *errRunner) Run(name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	e.cmds = append(e.cmds, line)
	if e.fail != "" && strings.HasPrefix(line, e.fail) {
		e.fails++
		return "", errors.New("injected failure")
	}
	return "", nil
}

func (e *errRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return e.Run(name, args...)
}

func (e *errRunner) joined() string { return strings.Join(e.cmds, "\n") }

// twoWanFixture：table 100=eth1(wan1)、200=eth2(wan2)，主线 main 在 eth1。
func twoWanFixture() (map[int]string, map[string]WanIface, *FailoverConfig) {
	tableIfaces := map[int]string{100: "eth1", 200: "eth2"}
	ifaces := map[string]WanIface{
		"eth1": {Iface: "eth1", Gateway: "192.168.1.1", Member: "wan1"},
		"eth2": {Iface: "eth2", Gateway: "10.0.0.1", Member: "wan2"},
	}
	return tableIfaces, ifaces, &FailoverConfig{PrimaryIface: "eth1"}
}

// WAN 断线：表内默认路由钉成 backup，主线 main 切到备用线路。顺序也必须如此。
func TestReconcileWANDownPinsThenSwitchesMain(t *testing.T) {
	ti, ifs, cfg := twoWanFixture()
	r := &errRunner{}
	if err := ReconcilePolicyRouting(r, ti, ifs, cfg, map[string]bool{"wan1": false, "wan2": true}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	want := []string{
		"ip route change default via 192.168.1.1 dev eth1 table 100 type backup",
		"ip route replace default via 10.0.0.1 dev eth2 table main",
	}
	if got := r.joined(); got != strings.Join(want, "\n") {
		t.Fatalf("命令序列不符\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), got)
	}
}

// 恢复：用 replace 把表内默认路由放回最初形态（default dev <iface>，无 via）。
// 这条 replace 同时取消 backup 标记，不需要（也拿不准）`type unspec` 变更。
func TestRestorePolicyRouteUndoesPin(t *testing.T) {
	ti, ifs, _ := twoWanFixture()
	r := &errRunner{}
	if err := RestorePolicyRoute(r, ti, ifs, map[string]bool{"wan1": true, "wan2": true}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	want := []string{
		"ip route replace default dev eth1 table 100",
		"ip route replace default dev eth2 table 200",
	}
	if got := r.joined(); got != strings.Join(want, "\n") {
		t.Fatalf("恢复序列不符\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), got)
	}
	if strings.Contains(r.joined(), "type ") {
		t.Fatalf("恢复时不应带 type 参数:\n%s", r.joined())
	}
}

// 仍断线的表不"恢复"：保持 backup 钉住。
func TestRestoreSkipsStillDownTables(t *testing.T) {
	ti, ifs, _ := twoWanFixture()
	r := &errRunner{}
	if err := RestorePolicyRoute(r, ti, ifs, map[string]bool{"wan1": false, "wan2": true}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := r.joined(); strings.Contains(got, "table 100") {
		t.Fatalf("wan1 仍断线，不应恢复 table 100:\n%s", got)
	}
}

// iface_band=true（断线不切）：只钉住，绝不动 main。
func TestReconcileIfaceBandPinsButKeepsMain(t *testing.T) {
	ti, ifs, cfg := twoWanFixture()
	cfg.NoSwitch = true
	r := &errRunner{}
	if err := ReconcilePolicyRouting(r, ti, ifs, cfg, map[string]bool{"wan1": false, "wan2": true}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := r.joined(); got != "ip route change default via 192.168.1.1 dev eth1 table 100 type backup" {
		t.Fatalf("断线不切时应只打 backup，实际:\n%s", got)
	}
}

// 无可用备用线路：仍钉住，但不把 main 改到一条同样断掉的线上。
func TestReconcileDownWithoutSpareKeepsMain(t *testing.T) {
	ti, ifs, cfg := twoWanFixture()
	r := &errRunner{}
	if err := ReconcilePolicyRouting(r, ti, ifs, cfg, map[string]bool{"wan1": false, "wan2": false}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	got := r.joined()
	if strings.Contains(got, "table main") {
		t.Fatalf("无备用线路时不应改 main:\n%s", got)
	}
	if !strings.Contains(got, "table 100 type backup") {
		t.Fatalf("应仍打 backup 钉住:\n%s", got)
	}
}

// 备用线路上没有策略表（没有被理想状态覆盖）时，按名字稳定挑选。
func TestPickSpareIfaceDeterministic(t *testing.T) {
	ifs := map[string]WanIface{
		"eth3": {Iface: "eth3", Member: "wan3"},
		"eth2": {Iface: "eth2", Member: "wan2"},
	}
	st := map[string]bool{"wan1": false, "wan2": true, "wan3": true}
	spare, ok := PickSpareIface(ifs, DownSet(ifs, st), UpSet(ifs, st), "eth1")
	if !ok || spare != "eth2" {
		t.Fatalf("期望 eth2，实际 %q ok=%v", spare, ok)
	}
	// 全部断线时无备用。
	all := map[string]bool{"wan1": false, "wan2": false, "wan3": false}
	if s, ok := PickSpareIface(ifs, DownSet(ifs, all), UpSet(ifs, all), "eth1"); ok {
		t.Fatalf("全部断线不应选出备用 %q", s)
	}
}

// 没配策略路由就不许碰内核。
func TestReconcileNoTablesNoop(t *testing.T) {
	_, ifs, cfg := twoWanFixture()
	r := &errRunner{}
	if err := ReconcilePolicyRouting(r, nil, ifs, cfg, map[string]bool{"wan1": false}); err != nil {
		t.Fatalf("无策略路由时不应报错: %v", err)
	}
	if len(r.cmds) != 0 {
		t.Fatalf("无策略路由时不应执行命令: %s", r.joined())
	}
}

// 安全红线：253/254/255 是内核保留表，reconcile 绝不能碰。
func TestReconcileRejectsReservedTable(t *testing.T) {
	ifs := map[string]WanIface{"eth1": {Iface: "eth1", Gateway: "192.168.1.1", Member: "wan1"}}
	for _, tbl := range []int{0, 253, 254, 255, 300} {
		r := &errRunner{}
		if err := ReconcilePolicyRouting(r, map[int]string{tbl: "eth1"}, ifs, &FailoverConfig{}, map[string]bool{"wan1": false}); err == nil {
			t.Errorf("table %d 应被拒绝", tbl)
		}
		if len(r.cmds) != 0 {
			t.Errorf("table %d 被拒后仍执行了命令: %s", tbl, r.joined())
		}
	}
}

// 钉住失败也不能中断 main 切换；失败必须回报。
func TestReconcileContinuesAfterPinFailure(t *testing.T) {
	ti, ifs, cfg := twoWanFixture()
	r := &errRunner{fail: "ip route change"}
	if err := ReconcilePolicyRouting(r, ti, ifs, cfg, map[string]bool{"wan1": false, "wan2": true}); err == nil {
		t.Fatal("失败的命令必须回报错误")
	}
	if got := r.joined(); !strings.Contains(got, "table main") {
		t.Fatalf("钉住失败后仍必须切换 main:\n%s", got)
	}
}

// 网关为空只写 dev，不能拼出 "via  dev"。
func TestReconcileNoGatewayUsesDevOnly(t *testing.T) {
	ifs := map[string]WanIface{"eth1": {Iface: "eth1", Member: "wan1"}}
	r := &errRunner{}
	if err := ReconcilePolicyRouting(r, map[int]string{100: "eth1"}, ifs, &FailoverConfig{PrimaryIface: "eth1"},
		map[string]bool{"wan1": false}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	want := "ip route change default dev eth1 table 100 type backup"
	if got := r.joined(); got != want {
		t.Fatalf("want %q\ngot  %q", want, got)
	}
}

// 非 MultiWAN 管理的接口（无 member）视为在线，不能被判成断线。
func TestMemberUpUnknownStateIsUp(t *testing.T) {
	ifs := map[string]WanIface{"pppoe-wan": {Iface: "pppoe-wan"}}
	if !UpSet(ifs, nil)["pppoe-wan"] {
		t.Fatal("无成员信息时应视为在线")
	}
}
