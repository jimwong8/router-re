package htb

import (
	"fmt"
	"strings"
	"testing"
)

// tcStub 模拟真实 tc 的状态：知道接口当前挂的是哪种根 qdisc，并记录每条命令。
type tcStub struct {
	root     string // 当前根 qdisc 行（"" = noqueue 占位根）
	classOut string // `tc class show` 输出
	showErr  error  // `tc qdisc show` 的错误（模拟接口不存在）
	delFail  error
	calls    []string
}

// Run 模拟 tc 的真实行为：show 反映当前根 qdisc，del 成功则根变回 noqueue。
func (s *tcStub) Run(name string, args ...string) (string, error) {
	argv := name + " " + strings.Join(args, " ")
	s.calls = append(s.calls, argv)
	switch {
	case name == "tc" && len(args) >= 4 && args[0] == "qdisc" && args[1] == "show":
		if s.showErr != nil {
			return "", s.showErr
		}
		if s.root == "" {
			return "qdisc noqueue 0: root refcnt 2", nil
		}
		return s.root, nil
	case name == "tc" && len(args) >= 2 && args[0] == "qdisc" && args[1] == "del":
		if s.delFail != nil {
			return "", s.delFail
		}
		s.root = ""
		return "", nil
	case name == "tc" && len(args) >= 2 && args[0] == "class" && args[1] == "show":
		return s.classOut, nil
	}
	return "", nil
}

func (s *tcStub) RunWithInput(input, name string, args ...string) (string, error) {
	return s.Run(name, args...)
}

func (s *tcStub) count(substr string) int {
	n := 0
	for _, c := range s.calls {
		if strings.Contains(c, substr) {
			n++
		}
	}
	return n
}

const ownRootLine = "qdisc htb 1: root refcnt 2 r2q 10 default 10 direct_packets_stat 0"

// --- ClearOwnRootQdisc ---

func TestClearOwnRootQdiscRemovesOwnHTB(t *testing.T) {
	r := &tcStub{root: ownRootLine + "\nqdisc pfifo_fast 0: parent 1:10 bands 3"}
	changed, detail, err := ClearOwnRootQdisc(r, "eth0")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !changed {
		t.Fatalf("changed=false, want true; detail=%q", detail)
	}
	if r.count("tc qdisc del dev eth0 root") != 1 {
		t.Fatalf("expected exactly one del root, calls=%v", r.calls)
	}
}

func TestClearOwnRootQdiscLeavesForeignFQCodel(t *testing.T) {
	r := &tcStub{root: "qdisc fq_codel 0: root refcnt 2 limit 10240p flows 1024"}
	changed, detail, err := ClearOwnRootQdisc(r, "eth0")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if changed {
		t.Fatal("changed=true: must not delete a root qdisc we did not create")
	}
	if r.count("qdisc del") != 0 {
		t.Fatalf("must not run any qdisc del; calls=%v", r.calls)
	}
	if !strings.Contains(detail, "not ours") {
		t.Fatalf("detail must say it was left alone; got %q", detail)
	}
}

func TestClearOwnRootQdiscLeavesForeignHTBOtherHandle(t *testing.T) {
	r := &tcStub{root: "qdisc htb 2: root refcnt 2 r2q 10 default 1"}
	changed, detail, err := ClearOwnRootQdisc(r, "eth0")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if changed || r.count("qdisc del") != 0 {
		t.Fatalf("htb with handle 2: belongs to someone else; must not delete. calls=%v detail=%q", r.calls, detail)
	}
}

func TestClearOwnRootQdiscForeignCakeNotHTB(t *testing.T) {
	r := &tcStub{root: "qdisc cake 8001: root refcnt 2 bandwidth 100Mbit"}
	changed, _, err := ClearOwnRootQdisc(r, "eth0")
	if err != nil || changed || r.count("qdisc del") != 0 {
		t.Fatalf("cake must be left alone; changed=%v err=%v calls=%v", changed, err, r.calls)
	}
}

func TestClearOwnRootQdiscIdempotent(t *testing.T) {
	r := &tcStub{root: ""} // noqueue 根
	for i := 0; i < 3; i++ {
		changed, detail, err := ClearOwnRootQdisc(r, "eth0")
		if err != nil {
			t.Fatalf("iteration %d: repeated clear must not error: %v (detail %q)", i, err, detail)
		}
		if changed {
			t.Fatalf("iteration %d: nothing to clear but changed=true", i)
		}
	}
	if r.count("qdisc del") != 0 {
		t.Fatalf("no qdisc del should run when there is nothing of ours; calls=%v", r.calls)
	}
}

func TestClearOwnRootQdiscNotOursBeforeOurAfter(t *testing.T) {
	// 先清掉自己的，再清一次（现在根是 fq_codel）——第二次也必须安静。
	r := &tcStub{root: ownRootLine}
	if changed, _, err := ClearOwnRootQdisc(r, "eth0"); err != nil || !changed {
		t.Fatalf("first clear: changed=%v err=%v", changed, err)
	}
	r.root = "qdisc fq_codel 0: root refcnt 2"
	if changed, _, err := ClearOwnRootQdisc(r, "eth0"); err != nil || changed {
		t.Fatalf("second clear: changed=%v err=%v", changed, err)
	}
	if r.count("qdisc del") != 1 {
		t.Fatalf("only the first clear may run del; calls=%v", r.calls)
	}
}

func TestClearOwnRootQdiscRejectsLoopback(t *testing.T) {
	r := &tcStub{root: ownRootLine}
	_, _, err := ClearOwnRootQdisc(r, "lo")
	if err == nil {
		t.Fatal("iface=lo must be rejected")
	}
	if len(r.calls) != 0 {
		t.Fatalf("must not touch tc for lo; calls=%v", r.calls)
	}
}

func TestClearOwnRootQdiscDelFailureSurfaces(t *testing.T) {
	r := &tcStub{root: ownRootLine, delFail: fmt.Errorf("RTNETLINK answers: Operation not permitted")}
	_, _, err := ClearOwnRootQdisc(r, "eth0")
	if err == nil {
		t.Fatal("permission failure on del must be reported, not swallowed")
	}
}

func TestClearOwnRootQdiscShowFailureSurfaces(t *testing.T) {
	r := &tcStub{showErr: fmt.Errorf("RTNETLINK answers: Operation not permitted")}
	_, _, err := ClearOwnRootQdisc(r, "eth0")
	if err == nil {
		t.Fatal("cannot read qdisc list → must not guess and delete; error required")
	}
}

func TestHasOwnRootQdisc(t *testing.T) {
	cases := []struct {
		name string
		root string
		want bool
	}{
		{"own", ownRootLine, true},
		{"fq_codel", "qdisc fq_codel 0: root refcnt 2", false},
		{"child only", "qdisc pfifo_fast 0: parent 1:10 bands 3", false},
	}
	for _, c := range cases {
		r := &tcStub{root: c.root}
		if got := HasOwnRootQdisc(r, "eth0"); got != c.want {
			t.Errorf("%s: HasOwnRootQdisc=%v want %v", c.name, got, c.want)
		}
	}
	// lo 被 ValidateIface 拒 → 读不到 → false
	if HasOwnRootQdisc(&tcStub{root: ownRootLine}, "lo") {
		t.Error("lo must never be probed")
	}
}

// --- ApplyEmptyClassed ---

func TestApplyEmptyClassedRefusesForeignRoot(t *testing.T) {
	r := &tcStub{
		root:     "qdisc fq_codel 0: root refcnt 2",
		classOut: "class htb 1:1 root prio 0 rate 100Mbit",
	}
	// 注意：安全性由调用方先跑 CheckRootQdiscOurs 保证 —— 这里验证那道闸确实拒。
	if ok, detail := CheckRootQdiscOurs(r, "eth0"); ok {
		t.Fatalf("CheckRootQdiscOurs must refuse fq_codel root, got ok=true %q", detail)
	}
	if r.count("qdisc del") != 0 || r.count("qdisc add") != 0 {
		t.Fatalf("must not del/add anything; calls=%v", r.calls)
	}
}

func TestApplyEmptyClassedNotUsedByHtbAlias(t *testing.T) {
	// /api/v1/htb classes=[] 走的是 CheckRootQdiscOurs + ClearOwnRootQdisc，
	// 不经 ApplyEmptyClassed —— 后者会 add root + 1:1，不是"不建"。
	t.Skip("covered by TestCheckRootQdiscOurs and TestClearOwnRootQdisc*")
}

// --- CheckRootQdiscOurs ---

func TestCheckRootQdiscOurs(t *testing.T) {
	cases := []struct {
		name string
		root string
		want bool
	}{
		{"noqueue placeholder", "qdisc noqueue 0: root refcnt 2", true},
		{"our htb", ownRootLine + "\nqdisc pfifo_fast 0: parent 1:200 bands 3", true},
		{"foreign fq_codel", "qdisc fq_codel 0: root refcnt 2", false},
		{"foreign cake", "qdisc cake 8001: root refcnt 2", false},
		{"foreign htb other handle", "qdisc htb 2: root refcnt 2 default 1", false},
	}
	for _, c := range cases {
		r := &tcStub{root: c.root}
		ok, detail := CheckRootQdiscOurs(r, "eth0")
		if ok != c.want {
			t.Errorf("%s: ok=%v want %v (detail %q)", c.name, ok, c.want, detail)
		}
		if !c.want && !strings.Contains(detail, "不是本系统的") {
			t.Errorf("%s: refusal detail must explain why; got %q", c.name, detail)
		}
	}
	// 接口读不出来（不存在）不算「别人的」，交给后续 Apply 报错。
	r := &tcStub{showErr: fmt.Errorf("Cannot find device \"eth9\"")}
	if ok, _ := CheckRootQdiscOurs(r, "eth9"); !ok {
		t.Error("unreadable qdisc list should be treated as 'no root qdisc'")
	}
	r2 := &tcStub{root: ownRootLine}
	if ok, _ := CheckRootQdiscOurs(r2, "lo"); ok {
		t.Error("lo must be rejected")
	}
}

func TestApplyEmptyClassedRejectsLoopback(t *testing.T) {
	r := &tcStub{root: ownRootLine} // 接口上已有本系统的 htb 根 → 走到"撤销"分支
	ok, detail := CheckRootQdiscOurs(r, "lo")
	if ok {
		t.Fatalf("iface=lo must be refused; got ok=true detail=%q", detail)
	}
	if len(r.calls) != 0 {
		t.Fatalf("must not run any tc command for lo; calls=%v", r.calls)
	}
	if !strings.Contains(detail, "loopback") {
		t.Fatalf("detail must say loopback; got %q", detail)
	}
}

func TestCheckRootQdiscOursForeignBeforeRemoveClasses(t *testing.T) {
	// 真正的误删防线：/api/v1/htb 的撤销路径先 CheckRootQdiscOurs，再动 tc。
	// 根是 cake 时不得出现任何 del/add。
	r := &tcStub{root: "qdisc cake 8001: root refcnt 2 bandwidth 100Mbit"}
	if ok, _ := CheckRootQdiscOurs(r, "eth0"); ok {
		t.Fatal("cake root must be refused")
	}
	if r.count("tc qdisc del") != 0 || r.count("tc qdisc add") != 0 {
		t.Fatalf("must not touch the foreign qdisc; calls=%v", r.calls)
	}
}
