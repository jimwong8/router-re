package server

// 扫描端点契约：必须鉴权；iface 必填且只允许字母/数字/下划线。
// 注：真实 iw 扫描不在单测里跑（测试机没有无线网卡），只钉参数与鉴权层。

import (
	"net/http"
	"testing"
)

func TestScanRouteRequiresAuth(t *testing.T) {
	s, _ := acTestServer(t)
	code, body := acDo(t, s, "", "GET", "/api/v1/wireless/scan?iface=wlan0", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("无 token 扫描 = %d，期望 401: %v", code, body)
	}
}

func TestScanRouteParamValidation(t *testing.T) {
	s, token := acTestServer(t)

	code, body := acDo(t, s, token, "GET", "/api/v1/wireless/scan", "")
	if code != http.StatusUnprocessableEntity || body["code"] != "13971" {
		t.Fatalf("缺 iface 应 422/13971，得到 %d/%v", code, body["code"])
	}

	code, body = acDo(t, s, token, "GET", "/api/v1/wireless/scan?iface=..%2Fetc", "")
	if code != http.StatusUnprocessableEntity || body["code"] != "13971" {
		t.Fatalf("路径遍历 iface 应 422/13971，得到 %d/%v", code, body["code"])
	}
}
