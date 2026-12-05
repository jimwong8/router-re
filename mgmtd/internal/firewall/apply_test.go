package firewall

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// fakeNft 替换 nftRunner，记录每次调用的 args 和 stdin。
//
// 关键点：它把「同一份 -f 脚本」当成一次调用，而不是按行拆开看。以前的
// 实现是 `nft delete table ...` + `nft -f -` 两次调用，两步之间任何失败都
// 会让旧表已经没了；所以断言「只有一次下发调用」本身就是原子性的结构证明。
type fakeNft struct {
	mu    sync.Mutex
	calls []fakeCall
	// failOn 非空时，stdin 里包含该子串的那次调用返回错误（模拟 -f 事务失败）。
	failOn string
}

type fakeCall struct {
	args  string
	stdin string
}

func (f *fakeNft) run(args []string, stdin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakeCall{args: strings.Join(args, " "), stdin: stdin})
	if f.failOn != "" && strings.Contains(stdin, f.failOn) {
		return errors.New("netlink: simulated failure")
	}
	return nil
}

// withFakeNft 在测试期间把 nftRunner 换成 f，测试结束恢复。
func withFakeNft(t *testing.T, f *fakeNft) {
	t.Helper()
	old := nftRunner
	nftRunner = f.run
	t.Cleanup(func() { nftRunner = old })
}

// applyCalls 只保留下发调用（-f -），语法检查（-c -f -）单独统计，
// 两者混在一起会掩盖「下发是不是两次」这个问题。
func (f *fakeNft) applyCalls() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, c := range f.calls {
		if c.args == "-f -" {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeNft) checkCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.args == "-c -f -" {
			n++
		}
	}
	return n
}

// 原子性核心断言：delete 和新表必须出现在**同一份** -f 脚本里，整次下发
// 只有一次 nft 调用。
//
// 旧实现是两次调用（nft delete table ... 然后 nft -f -）。拆开后 delete 先
// 提交，第二步失败时内核里 router 表已经没了——不是「失败」，是「失败且状态
// 更差」。这条测试把「一次调用、一份脚本、delete 在前、无外泄指令」钉死。
func TestApplyIsSingleAtomicTransaction(t *testing.T) {
	f := &fakeNft{}
	withFakeNft(t, f)

	rules := []Rule{{Chain: "input", Proto: "tcp", DPort: "9090", Action: "accept"}}
	if err := Apply(rules); err != nil {
		t.Fatalf("Apply 在假 nft 上失败: %v", err)
	}
	applies := f.applyCalls()
	if len(applies) != 1 {
		t.Fatalf("下发必须是一次 nft -f -，实际 %d 次: %+v", len(applies), applies)
	}
	script := applies[0].stdin

	// 除了语法检查这一次，不允许出现任何额外 nft 调用（尤其是裸的
	// `nft delete table ...`）——拆成多条命令就失去了事务性。
	f.mu.Lock()
	for _, c := range f.calls {
		if c.args != "-f -" && c.args != "-c -f -" {
			t.Errorf("出现额外 nft 调用 %q —— 拆成多条命令就失去了事务性", c.args)
		}
	}
	f.mu.Unlock()

	// 语法顺序：先（无害的）table 声明、再 delete、再新表。
	// 首行 table 声明必须存在，否则目标表不存在时 delete 会失败，首次应用永远失败。
	wantPrefix := "table inet router\ndelete table inet router\ntable inet router {\n"
	if !strings.HasPrefix(script, wantPrefix) {
		t.Fatalf("下发脚本必须以 %q 开头，实际开头:\n%s", wantPrefix, head(script))
	}
	// 只删 router，绝不能出现 flush ruleset 之类的全局操作。
	if strings.Contains(script, "flush ruleset") {
		t.Fatalf("下发脚本里出现 flush ruleset，会清掉其它表")
	}
	// 新规则确实在这份脚本里，而不是被静默丢掉。
	if !strings.Contains(script, "tcp dport 9090 accept") {
		t.Fatalf("下发脚本缺少新规则:\n%s", script)
	}
	// 语法检查仍然跑了一次。
	if f.checkCalls() != 1 {
		t.Errorf("应保留一次 nft -c -f - 语法检查，实际 %d 次", f.checkCalls())
	}
}

// 失败路径：nft -f 返回错误时 Apply 必须报错，而且上报的错误要说明旧规则
// 没有被动过（调用方据此决定不写 store）。
//
// 注入点在 Validate 的语法检查之后：直接让「下发」那一次失败，模拟的是
// nft 解析通过、内核提交阶段报错（端口范围、链已存在等）。语法阶段就失败
// 的情况内核什么都没动，由 TestApplyRenderErrorDoesNotTouchKernel 覆盖。
func TestApplyFailureReturnsErrorNotSuccess(t *testing.T) {
	var mu sync.Mutex
	var calls []fakeCall
	old := nftRunner
	nftRunner = func(args []string, stdin string) error {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, fakeCall{args: strings.Join(args, " "), stdin: stdin})
		if strings.Join(args, " ") == "-f -" {
			return errors.New("netlink: simulated failure")
		}
		return nil
	}
	t.Cleanup(func() { nftRunner = old })

	err := Apply([]Rule{{Chain: "input", Proto: "tcp", DPort: "9090", Action: "accept"}})
	if err == nil {
		t.Fatal("nft -f 失败时 Apply 返回 nil —— 这是在失败报成功")
	}
	if !strings.Contains(err.Error(), "left untouched") {
		t.Errorf("错误信息应说明旧规则未被改动，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "simulated failure") {
		t.Errorf("错误信息应包含 nft 原始报错，实际: %v", err)
	}
	// 失败时也只有一次下发尝试：不存在「先删表成功、再下发失败」的序列。
	n := 0
	for _, c := range calls {
		if c.args == "-f -" {
			n++
		}
		if c.args != "-f -" && c.args != "-c -f -" {
			t.Errorf("失败路径出现额外 nft 调用 %q", c.args)
		}
	}
	if n != 1 {
		t.Errorf("失败路径下发调用应为 1 次，实际 %d 次", n)
	}
}

// 渲染失败时连 nft 都不该碰——旧表自然保留。
func TestApplyRenderErrorDoesNotTouchKernel(t *testing.T) {
	f := &fakeNft{}
	withFakeNft(t, f)
	// 有端口没协议：渲染层直接拒绝。
	if err := Apply([]Rule{{Chain: "forward", DPort: "80", Action: "accept"}}); err == nil {
		t.Fatal("渲染应当失败")
	}
	if n := len(f.applyCalls()); n != 0 {
		t.Errorf("渲染失败时不应下发任何规则，实际下发 %d 次", n)
	}
}

func head(s string) string {
	lines := strings.SplitN(s, "\n", 6)
	if len(lines) > 5 {
		lines = lines[:5]
	}
	return strings.Join(lines, "\n")
}
