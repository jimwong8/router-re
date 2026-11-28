package kvm

import (
	"sync"
	"time"
)

// detectCache 缓存能力探测结果。
//
// Detect() 会跑 virsh list --all（3s 超时）和若干 exec.LookPath；每次 API
// 请求都跑一遍，libvirtd 卡住时每个请求都要等满 3 秒。能力本身在进程运行
// 期间几乎不变，缓存 30s 足以避免击穿，又不会让"新装了 libvirt"永远看不到。
type detectCache struct {
	mu        sync.Mutex
	cap       Capability
	expiresAt time.Time
	ttl       time.Duration
}

var defaultDetectCache = &detectCache{ttl: 30 * time.Second}

// DetectCached 返回缓存的能力探测；过期或从未探测则重新跑。
// 并发请求只会有一个真正执行 Detect（互斥锁串行化，命中后直接返回）。
func DetectCached() Capability {
	return defaultDetectCache.get(false)
}

// ForceDetect 强制重新探测并刷新缓存（前端"刷新"按钮用）。
func ForceDetect() Capability {
	return defaultDetectCache.get(true)
}

func (c *detectCache) get(force bool) Capability {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !force && !c.expiresAt.IsZero() && now.Before(c.expiresAt) {
		return c.cap
	}
	c.cap = Detect()
	c.expiresAt = now.Add(c.ttl)
	return c.cap
}
