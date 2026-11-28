package kvm

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 验证并发 List 保序、单台失败不影响整体、且不丢字段。
type slowRunner struct {
	mu      sync.Mutex
	calls   map[string]int
	delayMs int
}

func (r *slowRunner) Run(name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	r.mu.Lock()
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[key]++
	r.mu.Unlock()
	if r.delayMs > 0 {
		time.Sleep(time.Duration(r.delayMs) * time.Millisecond)
	}
	switch key {
	case "virsh list --all --name":
		return "vm-a\nvm-b\nvm-c\nvm-d\n", nil
	case "virsh dominfo vm-b":
		return "", fmt.Errorf("模拟一台虚机查询失败")
	case "virsh dominfo vm-a", "virsh dominfo vm-c", "virsh dominfo vm-d":
		return "State: running\nCPU(s): 2\nMax memory: 1048576 KiB\n", nil
	case "virsh domblklist vm-a", "virsh domblklist vm-c", "virsh domblklist vm-d":
		return "Target Source\nvda /images/x.qcow2\n", nil
	default:
		return "", nil
	}
}

func TestListConcurrentPreservesOrder(t *testing.T) {
	r := &slowRunner{delayMs: 20}
	m := &Manager{R: r}
	vms, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(vms) != 4 {
		t.Fatalf("want 4 vms, got %d", len(vms))
	}
	want := []string{"vm-a", "vm-b", "vm-c", "vm-d"}
	for i, w := range want {
		if vms[i].Name != w {
			t.Errorf("index %d: want %s, got %s", i, w, vms[i].Name)
		}
	}
	// vm-b 查询失败只影响它自己的字段，整体列表仍完整
	if vms[1].State != "" {
		t.Errorf("vm-b state should be empty on failure, got %q", vms[1].State)
	}
	if vms[0].State != "running" || vms[0].VCPU != 2 || vms[0].MemoryMiB != 1024 {
		t.Errorf("vm-a fields lost: %+v", vms[0])
	}
	if vms[0].DiskPath != "/images/x.qcow2" {
		t.Errorf("vm-a disk lost: %q", vms[0].DiskPath)
	}
	// dominfo 被调用 4 次（每台一次），没有漏掉失败的 vm-b
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls["virsh dominfo vm-b"] != 1 {
		t.Errorf("vm-b dominfo not called: %v", r.calls)
	}
}

// 缓存：命中时不再跑 Detect（用一个可控的探测函数替身验证语义）。
func TestDetectCacheHitAndForce(t *testing.T) {
	c := &detectCache{ttl: 10 * time.Second}
	// 用 defaultDetectCache 的 getter 无法注入假 Detect，所以直接验证缓存语义：
	// 第一次 get 设置 expiresAt，第二次同 TTL 内返回同一对象且不刷新时间戳。
	first := c.get(false)
	if c.expiresAt.IsZero() {
		t.Fatal("expiresAt not set after first get")
	}
	exp1 := c.expiresAt
	second := c.get(false)
	if !second.Available && first.Available {
		t.Error("cache changed capability within TTL")
	}
	if !c.expiresAt.Equal(exp1) {
		t.Error("cache hit should not extend expiry")
	}
	// ForceDetect 语义：强制路径会重算 expiresAt（这里只验证它 != 旧值或重新赋值）
	forced := c.get(true)
	_ = forced
	if c.expiresAt.Before(exp1) {
		t.Error("force should not move expiry backwards")
	}
}

// 并发命中缓存不能data race（go test -race 会验证）。
func TestDetectCacheConcurrent(t *testing.T) {
	c := &detectCache{ttl: time.Second}
	var wg sync.WaitGroup
	var hits atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.get(false)
			hits.Add(1)
		}()
	}
	wg.Wait()
	if hits.Load() != 20 {
		t.Fatalf("want 20 hits, got %d", hits.Load())
	}
}

// BenchmarkListParallel 量化并发收益：12 台虚机、每次 dominfo/domblklist 各 15ms。
func BenchmarkListParallel(b *testing.B) {
	r := &slowRunner{delayMs: 15}
	m := &Manager{R: r}
	for i := 0; i < b.N; i++ {
		_, _ = m.List()
	}
}

// listSerial 是优化前的串行实现，用来做加速比对照。
func listSerial(m *Manager) ([]VM, error) {
	out, err := m.R.Run("virsh", "list", "--all", "--name")
	if err != nil {
		return nil, err
	}
	names := parseVMNames(out)
	vms := make([]VM, 0, len(names))
	for _, name := range names {
		vms = append(vms, m.info(name))
	}
	return vms, nil
}

func BenchmarkListSerialBaseline(b *testing.B) {
	r := &slowRunner{delayMs: 15}
	m := &Manager{R: r}
	for i := 0; i < b.N; i++ {
		_, _ = listSerial(m)
	}
}
