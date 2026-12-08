package portal

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// fakeRunner 记录调用顺序（不真正执行命令），用于断言
// 「删残留表在 apply 事务之前、失败不阻断」的启动路径语义。
type fakeRunner struct {
	mu        sync.Mutex
	calls     []string // 按发生顺序："RUN:<name> <args...>" / "INPUT:<首行>"
	failRun   bool     // 置 true 时 Run 返回错误（模拟删残留表失败）
	failInput bool     // 置 true 时 RunWithInput 返回错误
}

func (f *fakeRunner) Run(name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "RUN:"+name+" "+strings.Join(args, " "))
	if f.failRun {
		return "", fmt.Errorf("nft %s: No such file or directory", strings.Join(args, " "))
	}
	return "", nil
}

func (f *fakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	first := input
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	f.calls = append(f.calls, "INPUT:"+first)
	if f.failInput {
		return "", fmt.Errorf("nft -f -: syntax error")
	}
	return "", nil
}

func (f *fakeRunner) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	copy(out, f.calls)
	return out
}

// resetStartupHooks 还原包级注入点与 once 守卫，保证每个测试独立可复跑。
func resetStartupHooks(t *testing.T) {
	t.Helper()
	oldLookup := lookupNft
	t.Cleanup(func() {
		lookupNft = oldLookup
		staleTableCleanupOnce = sync.Once{}
	})
	staleTableCleanupOnce = sync.Once{}
	lookupNft = func(string) (string, error) { return "/usr/sbin/nft", nil }
}

// 本进程首次 Apply 必须先尝试删除残留表，再走原子建表事务。
func TestApplyCleansStaleTableBeforeFirstApply(t *testing.T) {
	resetStartupHooks(t)
	fk := &fakeRunner{}
	if err := Apply(fk, []Client{{MAC: "aa:bb:cc:dd:ee:ff", Authorized: true}}, 8080); err != nil {
		t.Fatalf("Apply 应成功: %v", err)
	}
	calls := fk.recorded()
	if len(calls) != 2 {
		t.Fatalf("应恰好两次调用（删残留表 + 建表事务），实际 %d: %v", len(calls), calls)
	}
	if !strings.HasPrefix(calls[0], "RUN:/usr/sbin/nft delete table inet portal") {
		t.Errorf("第一次调用应是删除残留表（参数为 slice）,实际: %q", calls[0])
	}
	if calls[1] != "INPUT:table inet portal" {
		t.Errorf("第二次调用应是建表事务（首行声明表），实际: %q", calls[1])
	}
}

// 删残留表失败（表不存在/权限/另一实例在跑）不得阻断启动，事务照常执行。
func TestApplyCleanupFailureDoesNotBlockApply(t *testing.T) {
	resetStartupHooks(t)
	fk := &fakeRunner{failRun: true}
	if err := Apply(fk, []Client{{MAC: "aa:bb:cc:dd:ee:ff", Authorized: true}}, 8080); err != nil {
		t.Fatalf("删残留表失败不应让 Apply 报错: %v", err)
	}
	calls := fk.recorded()
	if len(calls) != 2 || calls[1] != "INPUT:table inet portal" {
		t.Fatalf("失败后事务仍应执行，实际: %v", calls)
	}
}

// once 守卫：同进程多次 Apply 只在第一次前删一次残留表。
func TestApplyStartupCleanupRunsOnce(t *testing.T) {
	resetStartupHooks(t)
	fk := &fakeRunner{}
	_ = Apply(fk, []Client{{MAC: "aa:bb:cc:dd:ee:ff", Authorized: true}}, 8080)
	_ = Apply(fk, []Client{{MAC: "aa:bb:cc:dd:ee:01", Authorized: true}}, 8080)
	_ = Apply(fk, []Client{}, 8080)
	deletes := 0
	for _, c := range fk.recorded() {
		if strings.HasPrefix(c, "RUN:") {
			deletes++
		}
	}
	if deletes != 1 {
		t.Fatalf("删除残留表应只执行一次，实际 %d 次", deletes)
	}
}

// nft 不存在时清理是无害空操作（连 Run 都不发起），Apply 报 not found。
func TestApplyStartupCleanupNftMissingIsNoop(t *testing.T) {
	resetStartupHooks(t)
	lookupNft = func(string) (string, error) { return "", fmt.Errorf("not found") }
	fk := &fakeRunner{}
	err := Apply(fk, []Client{}, 8080)
	if err == nil || !strings.Contains(err.Error(), "nft command not found") {
		t.Fatalf("nft 缺失应如实报错,实际: %v", err)
	}
	if calls := fk.recorded(); len(calls) != 0 {
		t.Fatalf("nft 缺失不应发起任何命令,实际: %v", calls)
	}
}
