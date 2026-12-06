package qos

import (
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
)

// 回归：per-client 限速的 mark 必须能被 egress 上的 fw 过滤器区分。
//
// 内核语义：tc fw 过滤器 `handle <id>/<mask> fw` 命中条件是
// `skb->mark & mask == id`。因此 mask 必须覆盖 id 里**每一位**，
// 否则那些位会被掩掉、所有规则塌成同一个 id。
//
// 踩过的两个坑：
//  1. 不带掩码 → 默认 0xFFFFFFFF 全位比较，策略路由写进去的 0x1000
//     会让 mark 永不等于裸编号；
//  2. 掩码 0x20100（不含低 8 位）→ 编号被抹掉，0x200c8 & 0x20100 = 0x20000。
//
// 正确不变量：`mark & dpi.MarkMask == mark`。这个测试按内核语义逐对重放。
func TestClientMarkDistinctValues(t *testing.T) {
	const n = 5
	var ids []int
	seen := make(map[int]int, n)
	for i := 0; i < n; i++ {
		m, err := clientMark(i)
		if err != nil {
			t.Fatalf("clientMark(%d): %v", i, err)
		}
		if prev, dup := seen[m]; dup {
			t.Fatalf("第 %d 条与第 %d 条 per-client 规则分到同一个 mark %#x", i, prev, m)
		}
		seen[m] = i
		// 内核语义（cls_fw fw_classify）：过滤器 id 是**完整** mark，命中条件是
		// `skb->mark & mask == id`。掩码若含低位（如 0x200ff），id 里的编号会被
		// 掩掉，所有客户端落到同一个 id —— 下面按内核判定逐对重放。
		ids = append(ids, m)
	}
	// 逐对检查：每条过滤器只命中自己，别条的 mark 不会命中同一个 id。
	for i := range ids {
		for j := range ids {
			got := ids[j] & dpi.MarkMask
			hit := got == ids[i]
			if hit != (i == j) {
				t.Fatalf("id %#x (i=%d) vs mark %#x (j=%d): got=%#x hit=%v",
					ids[i], i, ids[j], j, got, hit)
			}
		}
	}
}

// 与应用限速编号不能撞车：应用默认编号 0xff（251），per-client 从 1 起。
func TestClientMarkDoesNotCollideWithAppDefault(t *testing.T) {
	m, err := clientMark(0)
	if err != nil {
		t.Fatal(err)
	}
	if m&0xff == 0xff {
		t.Fatalf("per-client 第 0 条 mark %#x 的低 8 位与应用默认编号 0xff 撞车", m)
	}
}

func TestClientMarkRejectsOverflow(t *testing.T) {
	// per-client 编号占 1..ClientMarkMax，与应用限速的 [200,255] 不重叠，
	// 所以上限是 ClientMarkMax 条（i 取 0..ClientMarkMax-1）。
	if _, err := clientMark(ClientMarkMax - 1); err != nil {
		t.Fatalf("第 %d 条应当合法: %v", ClientMarkMax, err)
	}
	if _, err := clientMark(ClientMarkMax); err == nil {
		t.Fatal("编号溢出必须报错，不能静默生成重复/无效 mark")
	}
	// 与应用限速编号区间不能相交，否则同一个 mark 同时代表一个终端和一个应用。
	if ClientMarkMax >= dpi.MarkForAppLo() {
		t.Fatalf("per-client 上限 %d 撞进应用限速编号区间（起点 %d）", ClientMarkMax, dpi.MarkForAppLo())
	}
}
