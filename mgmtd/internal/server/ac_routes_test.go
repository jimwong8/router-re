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
//（ssid/channel/wpa_passphrase/hidden 行齐全，显式 channel 覆盖频段默认）。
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
