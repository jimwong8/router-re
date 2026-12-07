package cloud

import "testing"

// w9-cloudfix：/api/v1/wireless/clients 在设备侧只读白名单里，设备端必须真有
// 该路由才能穿过隧道；本用例锁住「白名单放行」这一半，路由是否注册由
// internal/server 的 TestWirelessClientsRouteRegistered 负责。
func TestPolicyAllowsWirelessClients(t *testing.T) {
	if !PathAllowed("GET", "/api/v1/wireless/clients") {
		t.Fatal("GET /api/v1/wireless/clients 不在设备侧只读白名单内")
	}
	if NeedConfirm("GET", "/api/v1/wireless/clients") {
		t.Fatal("只读端点不应要求写操作确认")
	}
}
