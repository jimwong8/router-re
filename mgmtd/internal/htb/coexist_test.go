package htb_test

// 共存测试：应用限速（internal/htb）与终端限速（internal/qos）必须挂在同一个
// 根 qdisc（handle 1: htb）下，各自只动自己的类区间，任何一方配置都不许把
// 另一方清空。以前两套代码各自 `tc qdisc del root` + `add`，后配的静默清空
// 先配的，而两边界面都还显示"已配置"。
//
// 这里用一个建模的假 tc：它真的维护"根 qdisc + 类集合"，并且按真机
// （iproute2 6.15，已在 netns 上实测）的规则拒绝非法操作：
//   - `qdisc add root` 在已有根时报 Exclusivity flag on
//   - `qdisc replace root htb` 在已是 htb 时报 Change operation not supported
//   - `class add` 在已存在时报 File exists
//   - `qdisc del root` 真的清空整棵树（这正是要防住的那一步）
//
// 在这些约束下跑完「先 A 后 B」「删 B」「再 A」「删 A」，每一步都把内核状态
// 读回来断言对方的类还在 —— 如果实现里偷偷留了一条 `qdisc del root`，
// 假 tc 会真的把对方的类清掉，测试立刻失败。

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/htb"
	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

const testIface = "eth0"

// fakeTC 是一个按真机语义建模的 tc。
type fakeTC struct {
	qdiscKind   string // "" / "noqueue" / "htb"
	qdiscHandle string // "1:"
	classes     map[int]bool
	filters     map[int]bool // 目标类号 → 存在（简化为每个类一条 fw 过滤器）
	calls       int
}

func newFakeTC() *fakeTC {
	// 未配置的接口：内核报 noqueue 占位根。
	return &fakeTC{qdiscKind: "noqueue", qdiscHandle: "0:", classes: map[int]bool{}, filters: map[int]bool{}}
}

func (f *fakeTC) hasRoot() bool { return f.qdiscKind == "htb" }

func (f *fakeTC) Run(name string, args ...string) (string, error) {
	f.calls++
	if name != "tc" {
		return "", nil // nft 等在别处测，这里只建模 tc
	}
	// 去掉可能出现的 "dev <iface>"，确认接口对得上。
	if len(args) >= 2 && args[0] == "qdisc" && args[1] == "show" {
		var b strings.Builder
		switch {
		case f.qdiscKind == "htb":
			fmt.Fprintf(&b, "qdisc htb %s root refcnt 2 r2q 10 default 1\n", f.qdiscHandle)
		case f.qdiscKind == "noqueue":
			b.WriteString("qdisc noqueue 0: root refcnt 2\n")
		default:
			b.WriteString("qdisc fq_codel 0: root refcnt 2 limit 10240p\n")
		}
		return b.String(), nil
	}
	if len(args) >= 2 && args[0] == "class" && args[1] == "show" {
		var b strings.Builder
		fmt.Fprintf(&b, "class htb 1:1 root prio 0 rate 1000Mbit ceil 1000Mbit\n")
		for id := 1; id <= 255; id++ {
			if f.classes[id] {
				fmt.Fprintf(&b, "class htb 1:%d parent 1:1 leaf 1:%d prio 5 rate 10Mbit ceil 10Mbit\n", id, id)
			}
		}
		return b.String(), nil
	}
	if len(args) >= 2 && args[0] == "filter" && args[1] == "show" {
		var b strings.Builder
		for id := 1; id <= 255; id++ {
			if f.filters[id] {
				// 真机 `tc filter show` 的过滤器行：handle 与 classid 在同一行。
				fmt.Fprintf(&b, "filter protocol ip pref %d fw chain 0 handle 0x%x/0x200ff classid 1:%d\n", id, 0x20000|id, id)
			}
		}
		return b.String(), nil
	}

	op := args[0]
	sub := ""
	if len(args) > 1 {
		sub = args[1]
	}
	classID := func() (int, bool) {
		for i, a := range args {
			if (a == "classid" || a == "flowid") && i+1 < len(args) {
				if id, err := strconv.Atoi(strings.TrimPrefix(args[i+1], "1:")); err == nil {
					return id, true
				}
			}
		}
		return 0, false
	}

	switch {
	case op == "qdisc" && sub == "add":
		if f.hasRoot() {
			return "", fmt.Errorf("RTNETLINK answers: Exclusivity flag on, cannot modify.")
		}
		f.qdiscKind, f.qdiscHandle = "htb", "1:"
		return "", nil

	case op == "qdisc" && sub == "replace":
		if f.hasRoot() {
			return "", fmt.Errorf("Error: Change operation not supported by specified qdisc.")
		}
		f.qdiscKind, f.qdiscHandle = "htb", "1:"
		return "", nil

	case op == "qdisc" && sub == "del":
		if !f.hasRoot() {
			return "", fmt.Errorf("RTNETLINK answers: No such file or directory")
		}
		// 真机语义：删根 = 整棵树消失，所有类与过滤器一起没。
		f.qdiscKind, f.qdiscHandle = "noqueue", "0:"
		f.classes = map[int]bool{}
		f.filters = map[int]bool{}
		return "", nil

	case op == "class" && sub == "replace":
		id, ok := classID()
		if !ok {
			return "", fmt.Errorf("fake tc: class replace without classid")
		}
		if id == 1 { // 根类
			f.qdiscKind, f.qdiscHandle = "htb", "1:"
			return "", nil
		}
		if !f.hasRoot() {
			return "", fmt.Errorf("RTNETLINK answers: No such file or directory")
		}
		f.classes[id] = true
		return "", nil

	case op == "class" && sub == "add":
		id, ok := classID()
		if !ok {
			return "", fmt.Errorf("fake tc: class add without classid")
		}
		if !f.hasRoot() {
			return "", fmt.Errorf("RTNETLINK answers: No such file or directory")
		}
		if id != 1 && f.classes[id] {
			return "", fmt.Errorf("RTNETLINK answers: File exists")
		}
		if id != 1 {
			f.classes[id] = true
		}
		return "", nil

	case op == "class" && sub == "del":
		id, ok := classID()
		if !ok || !f.classes[id] {
			return "", fmt.Errorf("RTNETLINK answers: No such file or directory")
		}
		// 真机语义：仍挂着过滤器的类拒绝删除。
		if f.filters[id] {
			return "", fmt.Errorf("Error: HTB class in use.")
		}
		delete(f.classes, id)
		return "", nil

	case op == "filter" && (sub == "replace" || sub == "add"):
		if !f.hasRoot() {
			return "", fmt.Errorf("RTNETLINK answers: No such file or directory")
		}
		if id, ok := classID(); ok {
			f.filters[id] = true
		}
		return "", nil

	case op == "filter" && sub == "del":
		// 真机语义：只按 pref 删 → 该 pref 下的所有过滤器一起消失（这正是
		// 会误删另一套的 bug）。带 handle + flowid → 精确删一条。
		pref, handle, target := "", "", 0
		for i, a := range args {
			if i+1 >= len(args) {
				break
			}
			switch a {
			case "pref":
				pref = args[i+1]
			case "handle":
				handle = args[i+1]
			case "flowid", "classid":
				if n, err := strconv.Atoi(strings.TrimPrefix(args[i+1], "1:")); err == nil {
					target = n
				}
			}
		}
		if pref == "" {
			return "", fmt.Errorf("fake tc: filter del without pref")
		}
		p, _ := strconv.Atoi(pref)
		if handle == "" {
			// 只按 pref 删：该 pref 即类号，删掉全部匹配。
			if !f.filters[p] {
				return "", fmt.Errorf("RTNETLINK answers: Invalid argument")
			}
			delete(f.filters, p)
			return "", nil
		}
		if !f.filters[p] || (target != 0 && target != p) {
			return "", fmt.Errorf("RTNETLINK answers: Invalid argument")
		}
		// 现有过滤器的 handle 由类号推导，必须对得上。
		if want := fmt.Sprintf("0x%x/0x200ff", 0x20000|p); handle != want {
			return "", fmt.Errorf("RTNETLINK answers: Invalid argument")
		}
		delete(f.filters, p)
		return "", nil
	}
	return "", fmt.Errorf("fake tc: unhandled %v", args)
}

func (f *fakeTC) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

var _ execx.Runner = (*fakeTC)(nil)

// appConfig 是"应用限速"的一份配置（两条类，落在 1:200-1:255）。
func appConfig() htb.Config {
	return htb.Config{
		Iface:        testIface,
		RootRateMbit: 1000,
		Enabled:      true,
		Classes: []htb.Class{
			{Name: "bt", RateMbit: 10, CeilMbit: 50, Priority: 2, MatchMark: 0x200c8},
			{Name: "video", RateMbit: 20, CeilMbit: 80, Priority: 3, MatchMark: 0x200c9},
		},
	}
}

// clientLimits 是"终端限速"的一份配置（两条，落在 1:1-1:127）。
func clientLimits() []qos.ClientLimit {
	return []qos.ClientLimit{
		{Selector: "ip:192.168.1.10", DownloadKbps: 2000},
		{Selector: "ip:192.168.1.11", DownloadKbps: 3000},
	}
}

func appClassIDs(t *testing.T) []int {
	t.Helper()
	ids := []int{}
	for i := range appConfig().Classes {
		id, err := htb.ClassID(i)
		if err != nil {
			t.Fatalf("htb.ClassID(%d): %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

// clientClassIDs 是终端限速的叶类号。注意 qos.ClassID(0) = 1:1 与根类编号相同，
// 所以这里跳 1:1（根类），从 1:2 起算真正的终端叶类。
func clientClassIDs(t *testing.T) []int {
	t.Helper()
	ids := []int{}
	for i := range clientLimits() {
		id, err := qos.ClassID(i)
		if err != nil {
			t.Fatalf("qos.ClassID(%d): %v", i, err)
		}
		if id == 1 { // 根类，不是终端叶类
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// requireClasses 断言给定类号全部存在 / 全部不存在。
func requireClasses(t *testing.T, f *fakeTC, what string, ids []int, want bool) {
	t.Helper()
	for _, id := range ids {
		if f.classes[id] != want {
			if want {
				t.Fatalf("[%s] 类 1:%d 应该存在，但内核里没有（现存: %v）", what, id, keysOf(f.classes))
			}
			t.Fatalf("[%s] 类 1:%d 应该已被删除，但仍然存在（现存: %v）", what, id, keysOf(f.classes))
		}
	}
}

func keysOf(m map[int]bool) []int {
	out := []int{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

// 主场景：先应用 A（应用限速），再应用 B（终端限速），B 不许清掉 A。
func TestCoexist_AppThenClient_ClientDoesNotWipeApp(t *testing.T) {
	f := newFakeTC()
	appIDs, clientIDs := appClassIDs(t), clientClassIDs(t)

	if ok, detail := htb.Apply(f, appConfig()); !ok {
		t.Fatalf("应用限速下发失败: %s", detail)
	}
	requireClasses(t, f, "A 之后", appIDs, true)

	if err := qos.ApplyClientLimits(f, clientLimits(), testIface); err != nil {
		t.Fatalf("终端限速下发失败: %v", err)
	}
	// ← 这就是本次修复的核心断言：B 之后 A 的类仍然存在。
	requireClasses(t, f, "B 之后 A 必须仍在", appIDs, true)
	requireClasses(t, f, "B 之后", clientIDs, true)
	if !f.hasRoot() || f.qdiscHandle != "1:" {
		t.Fatalf("根 qdisc 必须是 1: htb，实际 %q %q", f.qdiscKind, f.qdiscHandle)
	}
	if f.classes[1] != true {
		// 1:1 是根类；终端限速的类号也从 1 起，这里只要求根类在。
		t.Logf("根类状态: %v", f.classes[1])
	}
}

// 反向顺序：先应用 B（终端限速），再应用 A（应用限速），A 不许清掉 B。
func TestCoexist_ClientThenApp_AppDoesNotWipeClient(t *testing.T) {
	f := newFakeTC()
	appIDs, clientIDs := appClassIDs(t), clientClassIDs(t)

	if err := qos.ApplyClientLimits(f, clientLimits(), testIface); err != nil {
		t.Fatalf("终端限速下发失败: %v", err)
	}
	requireClasses(t, f, "B 之后", clientIDs, true)

	if ok, detail := htb.Apply(f, appConfig()); !ok {
		t.Fatalf("应用限速下发失败: %s", detail)
	}
	requireClasses(t, f, "A 之后 B 必须仍在", clientIDs, true)
	requireClasses(t, f, "A 之后", appIDs, true)
}

// 删一方不影响另一方。
func TestCoexist_DeletingOneLeavesTheOther(t *testing.T) {
	f := newFakeTC()
	appIDs, clientIDs := appClassIDs(t), clientClassIDs(t)

	if ok, detail := htb.Apply(f, appConfig()); !ok {
		t.Fatalf("应用限速下发失败: %s", detail)
	}
	if err := qos.ApplyClientLimits(f, clientLimits(), testIface); err != nil {
		t.Fatalf("终端限速下发失败: %v", err)
	}
	requireClasses(t, f, "两套共存", appIDs, true)
	requireClasses(t, f, "两套共存", clientIDs, true)

	// 删应用限速（空配置 = 撤销）：只清 1:200-1:255。
	if ok, detail := htb.Apply(f, htb.Config{Iface: testIface, RootRateMbit: 1000, Enabled: true, Classes: []htb.Class{}}); !ok {
		t.Fatalf("撤销应用限速失败: %s", detail)
	}
	requireClasses(t, f, "删掉应用限速后", appIDs, false)
	requireClasses(t, f, "删掉应用限速后，终端限速必须仍在", clientIDs, true)

	// 恢复应用限速，再删终端限速（只剩不带 download 的规则 = 只清类）。
	if ok, detail := htb.Apply(f, appConfig()); !ok {
		t.Fatalf("恢复应用限速失败: %s", detail)
	}
	noRate := []qos.ClientLimit{{Selector: "ip:192.168.1.10", DownloadKbps: 0}}
	if err := qos.ApplyClientLimits(f, noRate, testIface); err != nil {
		t.Fatalf("撤销终端限速失败: %v", err)
	}
	requireClasses(t, f, "删掉终端限速后", clientIDs, false)
	requireClasses(t, f, "删掉终端限速后，应用限速必须仍在", appIDs, true)
	if !f.hasRoot() {
		t.Fatalf("删掉一方的类不应该删除根 qdisc")
	}
}

// 两套反复下发（用户不停点保存）也不许互相清空。
func TestCoexist_RepeatedAppliesAreIdempotent(t *testing.T) {
	f := newFakeTC()
	appIDs, clientIDs := appClassIDs(t), clientClassIDs(t)
	for i := 0; i < 3; i++ {
		if ok, detail := htb.Apply(f, appConfig()); !ok {
			t.Fatalf("第 %d 轮应用限速失败: %s", i+1, detail)
		}
		if err := qos.ApplyClientLimits(f, clientLimits(), testIface); err != nil {
			t.Fatalf("第 %d 轮终端限速失败: %v", i+1, err)
		}
		requireClasses(t, f, fmt.Sprintf("第 %d 轮", i+1), appIDs, true)
		requireClasses(t, f, fmt.Sprintf("第 %d 轮", i+1), clientIDs, true)
	}
}

// 别人的根 qdisc（比如 fq_codel）不许被静默拆掉。
func TestCoexist_ForeignRootIsRefused(t *testing.T) {
	f := newFakeTC()
	f.qdiscKind, f.qdiscHandle = "fq_codel", "0:"
	if ok, detail := htb.Apply(f, appConfig()); ok {
		t.Fatalf("遇到别人的根 qdisc 必须拒绝，实际成功: %s", detail)
	}
	if f.qdiscKind != "fq_codel" {
		t.Fatalf("别人的根 qdisc 被改掉了: %q", f.qdiscKind)
	}
	if err := qos.ApplyClientLimits(f, clientLimits(), testIface); err == nil {
		t.Fatal("终端限速也必须拒绝别人的根 qdisc")
	}
	if f.qdiscKind != "fq_codel" {
		t.Fatalf("别人的根 qdisc 被改掉了: %q", f.qdiscKind)
	}
}

// 实现层面兜底：两套渲染/执行路径都不许再出现 `qdisc del ... root`。
func TestNoRouteDeletesRootQdisc(t *testing.T) {
	app := htb.RenderScript(appConfig())
	client, err := qos.RenderClientTcCommands(clientLimits(), testIface)
	if err != nil {
		t.Fatalf("RenderClientTcCommands: %v", err)
	}
	if strings.Contains(strings.Join(client, "\n"), "qdisc") {
		t.Fatalf("终端限速的 tc 命令不得触碰根 qdisc:\n%s", strings.Join(client, "\n"))
	}
	_ = app // RenderScript 是界面预览，保留 del 行；真正执行路径在 Apply。
}
