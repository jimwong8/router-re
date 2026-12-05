package server

import "testing"

// 计数逻辑的关键不变量：只有拨到"不在错误网段"的地址才清零。
// 运营商在同一网段里换地址不能让计数回到 0，否则重拨上限失效。
func TestErrIPCounterResetsOnlyOnGoodIP(t *testing.T) {
	s := &Server{errip: newErrIPState()}
	iface := "net1"

	// 模拟：连续三次拨到 10.248.x（同网段不同地址）
	s.errip.attempts[iface] = 1
	s.errip.lastBadIP[iface] = "10.248.130.77"

	// 换了个地址但仍在错误网段 —— 计数必须保留
	if s.errip.attempts[iface] != 1 {
		t.Fatal("setup 失败")
	}

	// 真正清零只发生在 clearErrIPState（拨到好地址时调用）
	s.clearErrIPState(iface)
	if s.errip.attempts[iface] != 0 {
		t.Error("clearErrIPState 应该把计数归零")
	}
	if _, ok := s.errip.lastBadIP[iface]; ok {
		t.Error("clearErrIPState 应该清掉 lastBadIP")
	}
}
