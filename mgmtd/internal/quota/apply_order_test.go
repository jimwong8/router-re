package quota

import (
	"testing"
)

// TestApplyOrderInSentTransaction -- 真正下发的 stdin 里，
// established,related accept 必须出现在所有 drop 规则之后。
// 渲染顺序对，但下发时拼接顺序错，同样会让 max_conns 失效。
func TestApplyOrderInSentTransaction(t *testing.T) {
	s := newStub()
	ps := []Policy{validPolicy()}
	s.listOutput = RenderNft(ps)
	if ok, msg := Apply(s, ps); !ok {
		t.Fatalf("apply 失败: %s", msg)
	}
	lines := ruleLines(s.lastInput)
	est := indexOf(lines, "ct state established,related accept")
	if est < 0 {
		t.Fatalf("下发内容缺少 established accept:\n%s", s.lastInput)
	}
	if est != len(lines)-1 {
		t.Fatalf("下发内容里 established accept 必须是最后一条 drop/accept 规则, pos=%d/%d:\n%s", est, len(lines)-1, s.lastInput)
	}
	ct := indexOf(lines, "ct count over 100 drop")
	if ct < 0 || ct > est {
		t.Fatalf("ct count 必须在下发内容里、且在 accept 之前, ct=%d est=%d:\n%s", ct, est, s.lastInput)
	}
}
