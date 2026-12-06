package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 这里单独建 mux 并调用 s.registerWANDetailRoutes(mux)，和 dhcp_lease_ext_test.go
// 同一套路：server.go 的路由装配由别的任务接那一行，本测试只验证
// 注册函数把路由挂对了、处理器返回值形状正确。
func newWanDetailTestHandler(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	t.Setenv("MGM_CONFIG_FILE", "") // 内存 Store
	s := New(Config{
		Addr:          ":0",
		SecretKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUser:     "admin",
		AdminPassword: "admin123",
	})
	mux := http.NewServeMux()
	s.registerWANDetailRoutes(mux)
	return s, mux
}

func getDetail(t *testing.T, h http.Handler, path string, token string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]interface{}
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

// TestWANDetailNonPPPoEHasGatewayAndOnline：这是「状态列恒为 —」的回归测试。
// 非 PPPoE 线路的 detail 必须拿得到地址、对端（网关）、默认路由标志，
// 而不是像 StatusOf 那样只报 pppd 没在运行。
func TestWANDetailNonPPPoEHasGatewayAndOnline(t *testing.T) {
	s, h := newWanDetailTestHandler(t)
	token := getAdminToken(t, s)

	// 静态线路：地址来自真实网卡（用本机存在的接口名），网关来自默认路由
	// 或配置。这里选一个几乎一定存在的接口：回环不行（被 skip），
	// 所以用 "lo" 来验证"拿不到就说明原因"这一支，用配置里的网关验证兜底。
	sp := `{"iface":"eth-test","type":"static","enabled":true,` +
		`"static":{"address":"192.168.9.2","netmask":"255.255.255.0","gateway":"192.168.9.1","dns":["223.5.5.5"]}}`
	if _, err := postWanAccess(t, s, token, sp); err != nil {
		_ = err
	}
	code, out := getDetail(t, h, "/api/v1/wan/access/detail?iface=eth-test", token)
	if code != 200 {
		t.Fatalf("detail 状态码 %d: %v", code, out)
	}
	d, _ := out["detail"].(map[string]interface{})
	if d == nil {
		t.Fatalf("响应缺 detail: %v", out)
	}
	if d["type"] != "static" {
		t.Fatalf("type = %v，期望 static", d["type"])
	}
	// 不存在的接口：必须 online=false 且给出 Note，不能沉默地返回空
	if d["online"] != false {
		t.Fatalf("不存在的接口不该 online: %v", d)
	}
	note, _ := d["note"].(string)
	if note == "" {
		t.Fatalf("读不到状态时必须有 note 说明原因: %v", d)
	}
	// 对端：没有走该接口的默认路由时退回配置网关
	if d["gateway"] != "192.168.9.1" {
		t.Fatalf("gateway = %v，期望回落到配置里的 192.168.9.1", d["gateway"])
	}
}

// TestWANDetailDisabledForcesOffline 停用的线路即使有地址也不能画成在线。
func TestWANDetailDisabledForcesOffline(t *testing.T) {
	s, h := newWanDetailTestHandler(t)
	token := getAdminToken(t, s)
	if code, resp := postWanAccess(t, s, token,
		`{"iface":"wxd1","type":"dhcp","enabled":false}`); code != 200 {
		t.Fatalf("保存失败 %d: %v", code, resp)
	}
	code, out := getDetail(t, h, "/api/v1/wan/access/detail?iface=wxd1", token)
	if code != 200 {
		t.Fatalf("状态码 %d", code)
	}
	d, _ := out["detail"].(map[string]interface{})
	if d == nil || d["online"] != false {
		t.Fatalf("停用线路不该 online: %v", d)
	}
	if d["type"] != "dhcp" {
		t.Fatalf("type = %v", d["type"])
	}
}

// TestWANDetailBatch 批量接口按请求顺序返回、跳过非法名、去重。
func TestWANDetailBatch(t *testing.T) {
	s, h := newWanDetailTestHandler(t)
	token := getAdminToken(t, s)
	for _, ifc := range []string{"wxa", "wxb"} {
		if code, resp := postWanAccess(t, s, token,
			`{"iface":"`+ifc+`","type":"dhcp","enabled":true}`); code != 200 {
			t.Fatalf("保存 %s 失败 %d: %v", ifc, code, resp)
		}
	}
	code, out := getDetail(t, h, "/api/v1/wan/access/details?ifaces=wxa,../etc,wxb,wxa", token)
	if code != 200 {
		t.Fatalf("批量状态码 %d: %v", code, out)
	}
	list, _ := out["details"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("期望 2 条（非法名被跳过、重复被去重），得到 %d: %v", len(list), out)
	}
	first, _ := list[0].(map[string]interface{})
	second, _ := list[1].(map[string]interface{})
	if first["iface"] != "wxa" || second["iface"] != "wxb" {
		t.Fatalf("顺序不对: %v", list)
	}
	if out["count"] != float64(2) {
		t.Fatalf("count = %v", out["count"])
	}
}

func TestWANDetailRejectsBadIface(t *testing.T) {
	s, h := newWanDetailTestHandler(t)
	token := getAdminToken(t, s)
	code, out := getDetail(t, h, "/api/v1/wan/access/detail?iface=../etc", token)
	if code != 422 {
		t.Fatalf("非法接口名应 422，得到 %d: %v", code, out)
	}
}

// TestWANDetailRequiresAuth 没 token 必须拒，不能因为挂在详情路径上就绕过鉴权。
func TestWANDetailRequiresAuth(t *testing.T) {
	_, h := newWanDetailTestHandler(t)
	req := httptest.NewRequest("GET", "/api/v1/wan/access/detail?iface=net1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == 200 {
		t.Fatalf("未鉴权请求返回 200: %s", strings.TrimSpace(rec.Body.String()))
	}
}

// TestHexLEToDotted 用真实 /proc/net/route 的样本值验证字节序：
// 6E01640A 必须还原成 10.100.1.110，而不是 10.64.1.110。
func TestHexLEToDotted(t *testing.T) {
	cases := map[string]string{
		"6E01640A": "10.100.1.110",
		"0101A8C0": "192.168.1.1",
		"00000000": "0.0.0.0",
		"zzzz":     "",
		"0102":     "",
	}
	for in, want := range cases {
		if got := hexLEToDotted(in); got != want {
			t.Errorf("hexLEToDotted(%q) = %q want %q", in, got, want)
		}
	}
}
