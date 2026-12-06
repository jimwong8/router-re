package htb_test

import (
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

// Cleanup 曾经无条件 `tc qdisc del dev X root`。根 qdisc 现在是三方共用的
// （1:2-1:127 终端限速 / 1:128-1:199 应用端口 / 1:200-1:255 应用限速），
// 删根等于把另外两方一起清空 —— 用户只想撤销应用限速，终端限速静默消失。
//
// 这里锁住两条反向用例：根下还有别人的类时必须保留根。

func TestCleanupKeepsRootWhenClientLimitsLive(t *testing.T) {
	tc := newFakeTC()
	tc.qdiscKind, tc.qdiscHandle = "htb", "1:"
	tc.classes[2] = true   // 终端限速的叶类
	tc.classes[5] = true   // 再来一个
	tc.classes[201] = true // 应用限速自己的类

	kept, err := htb.CleanupKeepShared(tc, "eth0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !kept {
		t.Fatal("根下还有终端限速的类（1:2/1:5），必须保留根 qdisc")
	}
	if !tc.hasRoot() {
		t.Fatal("根 qdisc 被删掉了——终端限速会跟着消失")
	}
	if !tc.classes[2] || !tc.classes[5] {
		t.Fatalf("终端限速的类不该被删: 1:2=%v 1:5=%v", tc.classes[2], tc.classes[5])
	}
	if tc.classes[201] {
		t.Fatal("应用限速自己的类 1:201 应该被删")
	}
}

func TestCleanupRemovesRootWhenNoOneElseUsesIt(t *testing.T) {
	tc := newFakeTC()
	tc.qdiscKind, tc.qdiscHandle = "htb", "1:"
	tc.classes[200] = true // 只有应用限速自己的类

	kept, err := htb.CleanupKeepShared(tc, "eth0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kept {
		t.Fatal("根下只剩根类 1:1 时应当删根，否则该接口的默认排队行为被改变")
	}
	if tc.hasRoot() {
		t.Fatal("根 qdisc 应当已被删除")
	}
}

// 根不存在 / 是别人的 —— 都不该发任何 del。
func TestCleanupNoopWhenRootNotOurs(t *testing.T) {
	for _, kind := range []string{"noqueue", "fq_codel"} {
		tc := newFakeTC()
		if kind == "fq_codel" {
			tc.qdiscKind = "fq_codel"
		}
		kept, err := htb.CleanupKeepShared(tc, "eth0")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", kind, err)
		}
		if !kept {
			t.Fatalf("%s: 没有我们的根时不该报告已删除", kind)
		}
		if tc.qdiscKind != kind {
			t.Fatalf("%s: 别人的根被改成了 %q", kind, tc.qdiscKind)
		}
	}
}

func TestCleanupSharedRejectsLoopback(t *testing.T) {
	tc := newFakeTC()
	tc.qdiscKind, tc.qdiscHandle = "htb", "1:"
	before := tc.calls
	if _, err := htb.CleanupKeepShared(tc, "lo"); err == nil {
		t.Fatal("lo 必须被拒绝")
	}
	if tc.calls != before {
		t.Fatalf("lo 不该发出任何 tc 命令，实际发出 %d 条", tc.calls-before)
	}
}

// Cleanup（旧签名）必须与 CleanupKeepShared 行为一致，不能偷偷恢复成 del root。
func TestCleanupWrapperSharesSemantics(t *testing.T) {
	tc := newFakeTC()
	tc.qdiscKind, tc.qdiscHandle = "htb", "1:"
	tc.classes[3] = true // 终端限速在
	if err := htb.Cleanup(tc, "eth0"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !tc.hasRoot() {
		t.Fatal("Cleanup() 删掉了共用的根 qdisc——又回到连坐删终端限速的旧行为")
	}
	if !tc.classes[3] {
		t.Fatal("终端限速的类 1:3 被删了")
	}
}
