package server

// w11-ac-core 端点测试：列表空/注册后列表/模板往返不回明文/未注册拉取404/
// 心跳刷新/非法MAC 422。与 wireless_clients_route_test.go 同一测试基建
//（New(Config) + loginToken，MGM_CONFIG_FILE="" 走 MockStore）。

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func acTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	t.Setenv("MGM_CONFIG_FILE", "")
	s := New(Config{
		Addr:               ":0",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	return s, loginToken(t, s)
}

func acDo(t *testing.T, s *Server, token, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// 空注册表：GET /aps 返回 200 + count 0，不是 404/500。
func TestACAPListEmpty(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if code != http.StatusOK {
		t.Fatalf("GET /aps = %d，期望 200: %v", code, body)
	}
	if n, _ := body["count"].(float64); int(n) != 0 {
		t.Fatalf("空注册表 count = %v，期望 0", body["count"])
	}
	if _, ok := body["aps"].([]interface{}); !ok {
		t.Fatalf("缺少 aps 数组: %v", body)
	}
}

// 注册后列表：MAC 归一化小写冒号形式；从未心跳过 online=false。
func TestACAPRegisterAndList(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps",
		`{"mac":"AA-BB-CC-DD-EE-FF","name":"走廊AP","ip":"192.168.1.20","model":"AX3000"}`)
	if code != http.StatusOK {
		t.Fatalf("POST /aps = %d: %v", code, body)
	}
	if got := body["mac"]; got != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("MAC 未归一化为小写冒号形式: %v", got)
	}
	if v, _ := body["online"].(bool); v {
		t.Fatalf("从未心跳的 AP 不应 online=true: %v", body)
	}
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if code != http.StatusOK {
		t.Fatalf("GET /aps = %d", code)
	}
	if n, _ := body["count"].(float64); int(n) != 1 {
		t.Fatalf("注册后 count = %v，期望 1", body["count"])
	}
	first, _ := body["aps"].([]interface{})[0].(map[string]interface{})
	if first["name"] != "走廊AP" || first["model"] != "AX3000" {
		t.Fatalf("条目字段丢失: %v", first)
	}
}

// 模板往返：POST 保存带口令，GET 只回 wpa_passphrase_set，任何响应都不得含明文。
func TestACTemplateRoundtripNoPlaintext(t *testing.T) {
	s, token := acTestServer(t)
	const secret = "super-secret-pass-123"
	code, body := acDo(t, s, token, "POST", "/api/v1/ac/template",
		`{"ssid":"Office","band":"5g","channel":149,"wpa_passphrase":"`+secret+`","hidden":true}`)
	if code != http.StatusOK {
		t.Fatalf("POST /template = %d: %v", code, body)
	}
	if v, _ := body["wpa_passphrase_set"].(bool); !v {
		t.Fatalf("POST 响应应报 wpa_passphrase_set=true: %v", body)
	}
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/template", "")
	if code != http.StatusOK {
		t.Fatalf("GET /template = %d", code)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("模板读取泄露明文口令: %s", raw)
	}
	if v, _ := body["wpa_passphrase_set"].(bool); !v {
		t.Fatalf("GET 应报 wpa_passphrase_set=true: %v", body)
	}
	if body["band"] != "5g" || body["channel"].(float64) != 149 || body["hidden"] != true {
		t.Fatalf("模板字段往返不一致: %v", body)
	}
	// 带宽白名单：非法 band 拒绝
	code, body = acDo(t, s, token, "POST", "/api/v1/ac/template",
		`{"ssid":"x","band":"7g"}`)
	if code != http.StatusUnprocessableEntity || body["code"] != "13961" {
		t.Fatalf("非法 band 应 422/13961，得到 %d/%v", code, body["code"])
	}
}

// 未注册 AP 拉取配置：404/13962。
func TestACConfigUnregisteredIs404(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:fe", "")
	if code != http.StatusNotFound {
		t.Fatalf("未注册拉取 = %d，期望 404: %v", code, body)
	}
	if body["code"] != "13962" {
		t.Fatalf("错误码 = %v，期望 13962", body["code"])
	}
}

// 心跳：未注册自动注册；心跳后列表 online=true 且 last_seen 有值。
func TestACHeartbeatRegistersAndRefreshes(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "POST", "/api/v1/ac/heartbeat",
		`{"mac":"aa:bb:cc:dd:ee:99","ip":"192.168.1.50","model":"AX2"}`)
	if code != http.StatusOK {
		t.Fatalf("POST /heartbeat = %d: %v", code, body)
	}
	if v, _ := body["online"].(bool); !v {
		t.Fatalf("刚心跳过的 AP 应 online=true: %v", body)
	}
	if _, ok := body["last_seen"].(float64); !ok {
		t.Fatalf("心跳响应缺少 last_seen: %v", body)
	}
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if code != http.StatusOK {
		t.Fatalf("GET /aps = %d", code)
	}
	if n, _ := body["count"].(float64); int(n) != 1 {
		t.Fatalf("心跳自动注册后 count = %v，期望 1", body["count"])
	}
	first, _ := body["aps"].([]interface{})[0].(map[string]interface{})
	if first["online"] != true || first["ip"] != "192.168.1.50" {
		t.Fatalf("列表未反映心跳结果: %v", first)
	}
}

// 非法 MAC：422/13961，且不落盘。
func TestACInvalidMACIs422(t *testing.T) {
	s, token := acTestServer(t)
	for _, bad := range []string{"not-a-mac", "aa:bb:cc:dd:ee", "zz:bb:cc:dd:ee:ff", ""} {
		code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps",
			`{"mac":"`+bad+`","name":"x"}`)
		if code != http.StatusUnprocessableEntity || body["code"] != "13961" {
			t.Fatalf("非法 MAC %q 应 422/13961，得到 %d/%v", bad, code, body["code"])
		}
	}
	_, body := acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if n, _ := body["count"].(float64); int(n) != 0 {
		t.Fatalf("被拒的 MAC 不应落盘，count = %v", body["count"])
	}
}

// 已注册 + 模板已配置：拉取含模板 JSON（口令明文，鉴权后）+ hostapd 片段
// （ssid/channel/wpa_passphrase/hidden 行齐全，显式 channel 覆盖频段默认）。
func TestACConfigPullRendersSnippet(t *testing.T) {
	s, token := acTestServer(t)
	const secret = "sniff-me-123456"
	if code, _ := acDo(t, s, token, "POST", "/api/v1/ac/aps",
		`{"mac":"aa:bb:cc:dd:ee:01"}`); code != http.StatusOK {
		t.Fatal("注册 AP 失败")
	}
	if code, _ := acDo(t, s, token, "POST", "/api/v1/ac/template",
		`{"ssid":"Office","band":"5g","channel":44,"wpa_passphrase":"`+secret+`","hidden":true}`); code != http.StatusOK {
		t.Fatal("保存模板失败")
	}
	code, body := acDo(t, s, token, "GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:01", "")
	if code != http.StatusOK {
		t.Fatalf("拉取配置 = %d: %v", code, body)
	}
	snippet, _ := body["hostapd"].(string)
	for _, want := range []string{"ssid=Office", "channel=44", "hw_mode=a", "wpa=2", "wpa_passphrase=" + secret, "ignore_broadcast_ssid=1"} {
		if !strings.Contains(snippet, want) {
			t.Fatalf("hostapd 片段缺 %q: %q", want, snippet)
		}
	}
	tpl, _ := body["template"].(map[string]interface{})
	if tpl == nil || tpl["wpa_passphrase"] != secret {
		t.Fatalf("AP 拉取应含明文口令（鉴权后）: %v", body["template"])
	}
}

// ---- w12-ac-token：AC AP 侧设备 token 鉴权 ----

// acDoH 与 acDo 相同，额外可带 X-AC-Token 请求头（admin token 仍走 Authorization）。
func acDoH(t *testing.T, s *Server, adminToken, acToken, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if adminToken != "" {
		req.Header.Set("Authorization", "Bearer "+adminToken)
	}
	if acToken != "" {
		req.Header.Set("X-AC-Token", acToken)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// acSeedRegisteredAP 注册 AP 并配置模板，供 config 拉取用例复用。
func acSeedRegisteredAP(t *testing.T, s *Server, adminToken, mac string) {
	t.Helper()
	if code, body := acDo(t, s, adminToken, "POST", "/api/v1/ac/aps", `{"mac":"`+mac+`"}`); code != http.StatusOK {
		t.Fatalf("注册 AP = %d: %v", code, body)
	}
	if code, body := acDo(t, s, adminToken, "POST", "/api/v1/ac/template",
		`{"ssid":"Office","band":"5g","channel":44,"wpa_passphrase":"device-pass-123456"}`); code != http.StatusOK {
		t.Fatalf("保存模板 = %d: %v", code, body)
	}
}

// 无任何凭据：config 拉取与心跳都必须 401（不能因为走 acAuth 就放行）。
func TestACDeviceEndpointsRequireAuth(t *testing.T) {
	s, admin := acTestServer(t)
	acSeedRegisteredAP(t, s, admin, "aa:bb:cc:dd:ee:11")
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:11", ""},
		{"POST", "/api/v1/ac/heartbeat", `{"mac":"aa:bb:cc:dd:ee:11"}`},
	} {
		code, body := acDoH(t, s, "", "", tc.method, tc.path, tc.body)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s %s 无凭据 = %d，期望 401: %v", tc.method, tc.path, code, body)
		}
		if body["code"] != "10003" {
			t.Fatalf("%s %s 错误码 = %v，期望 10003", tc.method, tc.path, body["code"])
		}
	}
	// store 未设 token 时，随便带一个 X-AC-Token 也不能通过。
	code, _ := acDoH(t, s, "", "any-device-token", "GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:11", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("store 未设 token 时设备头 = %d，期望 401", code)
	}
}

// token 管理端点：POST 设置 → GET 只回 token_set 布尔（无明文）；空串清除；
// 非法形态 422/11912；非管理员 401。
func TestACTokenAdminEndpoints(t *testing.T) {
	s, admin := acTestServer(t)
	const devTok = "dev-token-abcdef123456"

	code, body := acDoH(t, s, "", "", "GET", "/api/v1/ac/token", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("非管理员 GET /ac/token = %d，期望 401", code)
	}

	code, body = acDo(t, s, admin, "POST", "/api/v1/ac/token", `{"token":"short"}`)
	if code != http.StatusUnprocessableEntity || body["code"] != "11912" {
		t.Fatalf("过短 token 应 422/11912，得到 %d/%v", code, body["code"])
	}

	code, body = acDo(t, s, admin, "POST", "/api/v1/ac/token", `{"token":"`+devTok+`"}`)
	if code != http.StatusOK || body["token_set"] != true {
		t.Fatalf("设置 token = %d: %v", code, body)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), devTok) {
		t.Fatalf("设置响应泄露 token 明文: %s", raw)
	}

	code, body = acDo(t, s, admin, "GET", "/api/v1/ac/token", "")
	if code != http.StatusOK || body["token_set"] != true {
		t.Fatalf("GET token 状态 = %d: %v", code, body)
	}
	raw, _ = json.Marshal(body)
	if strings.Contains(string(raw), devTok) {
		t.Fatalf("GET token 泄露明文: %s", raw)
	}
	if _, ok := body["token"]; ok {
		t.Fatalf("GET token 不应有 token 字段: %v", body)
	}

	code, body = acDo(t, s, admin, "POST", "/api/v1/ac/token", `{"token":""}`)
	if code != http.StatusOK || body["token_set"] != false {
		t.Fatalf("清除 token = %d: %v", code, body)
	}
	code, body = acDo(t, s, admin, "GET", "/api/v1/ac/token", "")
	if code != http.StatusOK || body["token_set"] != false {
		t.Fatalf("清除后 GET token 状态 = %d: %v", code, body)
	}
}

// 正确 X-AC-Token 可拉配置与心跳；错误 token 401；管理员 token 仍可用；
// 清除 token 后设备头失效。
func TestACDeviceTokenAuthFlow(t *testing.T) {
	s, admin := acTestServer(t)
	const devTok = "dev-token-abcdef123456"
	const mac = "aa:bb:cc:dd:ee:22"
	acSeedRegisteredAP(t, s, admin, mac)

	if code, body := acDo(t, s, admin, "POST", "/api/v1/ac/token", `{"token":"`+devTok+`"}`); code != http.StatusOK {
		t.Fatalf("设置 token = %d: %v", code, body)
	}

	// 正确设备 token 拉取配置：200，且含 hostapd 片段。
	code, body := acDoH(t, s, "", devTok, "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusOK {
		t.Fatalf("正确 X-AC-Token 拉取 = %d: %v", code, body)
	}
	if snip, _ := body["hostapd"].(string); !strings.Contains(snip, "channel=44") {
		t.Fatalf("设备 token 拉取缺 hostapd 片段: %v", body)
	}

	// 错误 token：401，且不回任何配置内容。
	code, body = acDoH(t, s, "", "wrong-token-999999", "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusUnauthorized {
		t.Fatalf("错误 X-AC-Token 拉取 = %d，期望 401: %v", code, body)
	}
	if _, ok := body["hostapd"]; ok {
		t.Fatalf("401 响应不应含配置: %v", body)
	}

	// 心跳同样接受设备 token。
	code, body = acDoH(t, s, "", devTok, "POST", "/api/v1/ac/heartbeat",
		`{"mac":"`+mac+`","ip":"192.168.1.30"}`)
	if code != http.StatusOK {
		t.Fatalf("设备 token 心跳 = %d: %v", code, body)
	}
	if v, _ := body["online"].(bool); !v {
		t.Fatalf("设备 token 心跳后应 online=true: %v", body)
	}

	// 错误 token 心跳：401。
	code, _ = acDoH(t, s, "", "wrong-token-999999", "POST", "/api/v1/ac/heartbeat", `{"mac":"`+mac+`"}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("错误 X-AC-Token 心跳 = %d，期望 401", code)
	}

	// 管理员 Bearer token 仍然可用（两种鉴权并存）。
	code, body = acDoH(t, s, admin, "", "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusOK {
		t.Fatalf("管理员 token 拉取 = %d: %v", code, body)
	}
	code, body = acDoH(t, s, admin, "", "POST", "/api/v1/ac/heartbeat", `{"mac":"`+mac+`"}`)
	if code != http.StatusOK {
		t.Fatalf("管理员 token 心跳 = %d: %v", code, body)
	}

	// 清除 token 后，原设备 token 立刻失效（失败关闭 → 401），管理员不受影响。
	if code, body := acDo(t, s, admin, "POST", "/api/v1/ac/token", `{"token":""}`); code != http.StatusOK {
		t.Fatalf("清除 token = %d: %v", code, body)
	}
	code, _ = acDoH(t, s, "", devTok, "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusUnauthorized {
		t.Fatalf("清除后设备 token 拉取 = %d，期望 401", code)
	}
	code, _ = acDoH(t, s, admin, "", "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusOK {
		t.Fatalf("清除设备 token 后管理员拉取 = %d，期望 200", code)
	}
}

// ---- w13-ac-delete：AP 注册表删除 + 模板清空 ----

// AP 删除往返：注册（连字符 MAC）→ DELETE（连字符路径）→ 列表空 → 重复删 404/13962
// → 非法 MAC 422/13961。MAC 归一化必须贯穿路径与 store 键，否则删不掉。
func TestACAPDeleteRoundTrip(t *testing.T) {
	s, token := acTestServer(t)

	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps",
		`{"mac":"AA-BB-CC-DD-EE-31","name":"退役AP"}`); code != http.StatusOK {
		t.Fatalf("注册 AP = %d: %v", code, body)
	}

	code, body := acDo(t, s, token, "DELETE", "/api/v1/ac/aps/AA-BB-CC-DD-EE-31", "")
	if code != http.StatusOK {
		t.Fatalf("DELETE /aps/{mac} = %d，期望 200: %v", code, body)
	}
	if v, _ := body["deleted"].(bool); !v {
		t.Fatalf("删除响应应 deleted=true: %v", body)
	}
	if mac, _ := body["mac"].(string); mac != "aa:bb:cc:dd:ee:31" {
		t.Fatalf("删除响应 mac 未归一化: %v", body["mac"])
	}

	code, body = acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if code != http.StatusOK {
		t.Fatalf("删除后列表 = %d: %v", code, body)
	}
	if n, _ := body["count"].(float64); int(n) != 0 {
		t.Fatalf("删除后 count = %v，期望 0", body["count"])
	}

	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/aps/aa:bb:cc:dd:ee:31", "")
	if code != http.StatusNotFound || body["code"] != "13962" {
		t.Fatalf("重复删除应 404/13962，得到 %d/%v", code, body["code"])
	}

	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/aps/not-a-mac", "")
	if code != http.StatusUnprocessableEntity || body["code"] != "13961" {
		t.Fatalf("非法 MAC 应 422/13961，得到 %d/%v", code, body["code"])
	}
}

// 模板清空往返：设模板 → GET 有 ssid → DELETE 200 cleared:true → GET 回默认视图
// → 重复 DELETE 幂等 200 → 已注册 AP 拉配置回到 422/13961 template not configured。
func TestACTemplateDeleteRoundTrip(t *testing.T) {
	s, token := acTestServer(t)
	const mac = "aa:bb:cc:dd:ee:41"

	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps", `{"mac":"`+mac+`"}`); code != http.StatusOK {
		t.Fatalf("注册 AP = %d: %v", code, body)
	}
	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/template",
		`{"ssid":"Probe-Temp","band":"5g","channel":44,"wpa_passphrase":"probe-pass-1234"}`); code != http.StatusOK {
		t.Fatalf("保存模板 = %d: %v", code, body)
	}

	code, body := acDo(t, s, token, "GET", "/api/v1/ac/template", "")
	if code != http.StatusOK || body["ssid"] != "Probe-Temp" {
		t.Fatalf("清空前模板 = %d: %v", code, body)
	}

	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/template", "")
	if code != http.StatusOK {
		t.Fatalf("DELETE /template = %d，期望 200: %v", code, body)
	}
	if v, _ := body["cleared"].(bool); !v {
		t.Fatalf("清空响应应 cleared=true: %v", body)
	}

	// 清空后 GET 回默认视图：ssid 空、band 归一 2.4g、口令未设置。
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/template", "")
	if code != http.StatusOK {
		t.Fatalf("清空后 GET 模板 = %d: %v", code, body)
	}
	if body["ssid"] != "" || body["band"] != "2.4g" || body["wpa_passphrase_set"] != false {
		t.Fatalf("清空后模板应回默认视图，实际 %v", body)
	}

	// 幂等：再删一次仍 200 + cleared:true。
	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/template", "")
	if code != http.StatusOK {
		t.Fatalf("重复清空 = %d，期望 200: %v", code, body)
	}
	if v, _ := body["cleared"].(bool); !v {
		t.Fatalf("重复清空应 cleared=true: %v", body)
	}

	// AP 已注册但模板没了：422/13961（显性失败，不下发半截配置）。
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/config/"+mac, "")
	if code != http.StatusUnprocessableEntity || body["code"] != "13961" {
		t.Fatalf("清空后拉配置应 422/13961，得到 %d/%v", code, body["code"])
	}
}

// 未鉴权的 DELETE 两个端点都是 401，且不得改动 store（模板仍在）。
func TestACDeleteRequiresAuth(t *testing.T) {
	s, token := acTestServer(t)
	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps", `{"mac":"aa:bb:cc:dd:ee:51"}`); code != http.StatusOK {
		t.Fatalf("注册 AP = %d: %v", code, body)
	}
	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/template",
		`{"ssid":"Keep-Me","wpa_passphrase":"keep-pass-1234"}`); code != http.StatusOK {
		t.Fatalf("保存模板 = %d: %v", code, body)
	}

	for _, path := range []string{"/api/v1/ac/aps/aa:bb:cc:dd:ee:51", "/api/v1/ac/template"} {
		code, body := acDo(t, s, "", "DELETE", path, "")
		if code != http.StatusUnauthorized {
			t.Fatalf("无凭据 DELETE %s = %d，期望 401: %v", path, code, body)
		}
	}

	if code, body := acDo(t, s, token, "GET", "/api/v1/ac/aps", ""); code != http.StatusOK || body["count"] != float64(1) {
		t.Fatalf("未鉴权删除不应影响注册表: %d %v", code, body)
	}
	if code, body := acDo(t, s, token, "GET", "/api/v1/ac/template", ""); code != http.StatusOK || body["ssid"] != "Keep-Me" {
		t.Fatalf("未鉴权删除不应清空模板: %d %v", code, body)
	}
}
