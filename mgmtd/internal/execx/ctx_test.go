package execx

import (
	"context"
	"testing"
	"time"
)

// RunContext 必须在 ctx 到期时杀掉子进程并尽快返回。
// 无线扫描端点依赖它：没有超时的 `iw scan` 会永久占住 handler goroutine。
func TestRunContextDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := (DefaultRunner{}).RunContext(ctx, "sleep", "5")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("ctx 到期后应返回错误，实际 nil")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("超时后未及时终止，耗时 %v", elapsed)
	}
}

// 未超时的路径行为不变。
func TestRunContextSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := (DefaultRunner{}).RunContext(ctx, "echo", "ok")
	if err != nil {
		t.Fatalf("RunContext echo 失败: %v", err)
	}
	if out != "ok" {
		t.Fatalf("输出 = %q，期望 ok", out)
	}
}
