package server

// w12 收口（主控）：注册 AP 原先只能增不能删（upsert 只增不减），
// 探针/退役 AP 会永久留在列表里。这里钉死删除语义与错 X-AC-Token 的报错。

import (
	"net/http"
	"testing"
)

func TestACAPDelete(t *testing.T) {
	s, token := acTestServer(t)

	code, body := acDo(t, s, token, "POST", "/api/v1/ac/aps",
		`{"mac":"AA-BB-CC-DD-EE-11","name":"待删AP","ip":"10.0.0.11","model":"m"}`)
	if code != http.StatusOK {
		t.Fatalf("注册 AP = %d: %v", code, body)
	}

	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/aps/AA-BB-CC-DD-EE-11", "")
	if code != http.StatusOK {
		t.Fatalf("删除 AP = %d: %v", code, body)
	}
	if v, _ := body["deleted"].(bool); !v {
		t.Fatalf("删除响应应 deleted=true: %v", body)
	}

	code, body = acDo(t, s, token, "GET", "/api/v1/ac/aps", "")
	if code != http.StatusOK {
		t.Fatalf("列表 = %d", code)
	}
	if n, _ := body["count"].(float64); int(n) != 0 {
		t.Fatalf("删除后仍有 %v 台 AP", body["count"])
	}

	// 重复删除 → 404 / 13962
	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/aps/AA-BB-CC-DD-EE-11", "")
	if code != http.StatusNotFound || body["code"] != "13962" {
		t.Fatalf("重复删除应 404/13962，得到 %d/%v", code, body["code"])
	}

	// 非法 MAC → 422 / 13961
	code, body = acDo(t, s, token, "DELETE", "/api/v1/ac/aps/not-a-mac", "")
	if code != http.StatusUnprocessableEntity || body["code"] != "13961" {
		t.Fatalf("非法 MAC 应 422/13961，得到 %d/%v", code, body["code"])
	}

	// 删除需要鉴权
	code, _ = acDo(t, s, "", "DELETE", "/api/v1/ac/aps/AA-BB-CC-DD-EE-11", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("无 token 删除 = %d，期望 401", code)
	}
}

// 带错 X-AC-Token 必须明确 401（不能说成 missing token），
// 且管理员 Bearer 仍可用（回落路径不能被误伤）。
func TestACWrongDeviceTokenMessage(t *testing.T) {
	s, token := acTestServer(t)

	if code, body := acDo(t, s, token, "POST", "/api/v1/ac/token", `{"token":"apdev-secret-1"}`); code != http.StatusOK {
		t.Fatalf("设置设备 token = %d: %v", code, body)
	}

	code, body := acDoH(t, s, "", "wrong-token-xx", "GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:12", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("错误设备 token = %d，期望 401: %v", code, body)
	}
	if detail, _ := body["detail"].(string); detail == "" || detail == "missing token" {
		t.Fatalf("错误设备 token 的 detail 应为不匹配说明，实际 %v", body["detail"])
	}

	// 管理员 Bearer 仍可拉配置（未注册 AP → 404，说明已通过鉴权）
	code, body = acDo(t, s, token, "GET", "/api/v1/ac/config/aa:bb:cc:dd:ee:12", "")
	if code != http.StatusNotFound || body["code"] != "13962" {
		t.Fatalf("管理员 Bearer 应通过鉴权并命中未注册 404/13962，得到 %d/%v", code, body["code"])
	}
}
