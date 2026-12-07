package server

// w11 收口（2026-12-08 主控）：mesh 三条路由原先未挂 s.auth —— 132 实测
// 不带 token 的 POST /api/v1/mesh/nodes 直接 200 写进生产 config store。
// 这里钉死：所有 mesh 路由无 token 必须 401；带 token 的增删查必须真实生效；
// 删除不存在的节点必须 404/13983，而不是静默 200。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 无 token 一律 401，且不能写坏数据。
func TestMeshRoutesRequireAuth(t *testing.T) {
	s, _ := acTestServer(t)
	cases := []struct{ method, path, body string }{
		{"GET", "/api/v1/mesh/nodes", ""},
		{"POST", "/api/v1/mesh/nodes", `{"mac":"aa:bb:cc:dd:ee:01","name":"x"}`},
		{"DELETE", "/api/v1/mesh/nodes/aa:bb:cc:dd:ee:01", ""},
		{"GET", "/api/v1/mesh/status", ""},
	}
	for _, c := range cases {
		code, body := acDo(t, s, "", c.method, c.path, c.body)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s %s 无 token = %d，期望 401: %v", c.method, c.path, code, body)
		}
	}
	// 401 的 POST 不能留下副作用
	if n := len(s.getMeshNodes()); n != 0 {
		t.Fatalf("未鉴权的 POST 写入了 %d 个节点", n)
	}
}

// 带 token：新增 → 列表可见 → 删除 → 列表为空；重复删除 404/13983。
func TestMeshNodeCRUD(t *testing.T) {
	s, token := acTestServer(t)

	code, body := acDo(t, s, token, "POST", "/api/v1/mesh/nodes",
		`{"mac":"AA-BB-CC-DD-EE-02","name":"节点A","ip":"10.0.0.2","note":"n"}`)
	if code != http.StatusOK {
		t.Fatalf("POST = %d: %v", code, body)
	}
	node, _ := body["mesh_node"].(map[string]interface{})
	if node["mac"] != "aa:bb:cc:dd:ee:02" {
		t.Fatalf("MAC 未归一化: %v", node["mac"])
	}

	code, body = acDo(t, s, token, "GET", "/api/v1/mesh/nodes", "")
	if code != http.StatusOK {
		t.Fatalf("GET = %d: %v", code, body)
	}
	if n, _ := body["count"].(float64); int(n) != 1 {
		t.Fatalf("注册后 count = %v，期望 1", body["count"])
	}

	code, body = acDo(t, s, token, "DELETE", "/api/v1/mesh/nodes/AA-BB-CC-DD-EE-02", "")
	if code != http.StatusOK {
		t.Fatalf("DELETE = %d: %v", code, body)
	}
	if v, _ := body["deleted"].(bool); !v {
		t.Fatalf("DELETE 响应应 deleted=true: %v", body)
	}
	if n := len(s.getMeshNodes()); n != 0 {
		t.Fatalf("删除后仍有 %d 个节点", n)
	}

	// 重复删除：404 + 13983
	code, body = acDo(t, s, token, "DELETE", "/api/v1/mesh/nodes/AA-BB-CC-DD-EE-02", "")
	if code != http.StatusNotFound {
		t.Fatalf("重复删除 = %d，期望 404: %v", code, body)
	}
	if body["code"] != "13983" {
		t.Fatalf("重复删除错误码 = %v，期望 13983", body["code"])
	}
}

// 请求体带尾随垃圾：必须 400，不能被当合法请求写入。
func TestMeshUpsertRejectsTrailingGarbage(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "POST", "/api/v1/mesh/nodes",
		`{"mac":"aa:bb:cc:dd:ee:03"}{"mac":"aa:bb:cc:dd:ee:04"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("尾随垃圾 = %d，期望 400: %v", code, body)
	}
	if n := len(s.getMeshNodes()); n != 0 {
		t.Fatalf("被拒请求留下了 %d 个节点", n)
	}
}

// mesh/status 的 iface 与扫描端点同一白名单：非法值 422/13981。
func TestMeshStatusInvalidIface(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "GET", "/api/v1/mesh/status?iface=mesh0%3Bid", "")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 iface = %d，期望 422: %v", code, body)
	}
	if body["code"] != "13981" {
		t.Fatalf("错误码 = %v，期望 13981", body["code"])
	}
}

// 空列表必须是 JSON 数组而不是 null（前端按数组遍历）。
func TestMeshNodesEmptyIsArray(t *testing.T) {
	s, token := acTestServer(t)
	code, _ := acDo(t, s, token, "GET", "/api/v1/mesh/nodes", "")
	if code != http.StatusOK {
		t.Fatalf("GET = %d", code)
	}
	req := httptest.NewRequest("GET", "/api/v1/mesh/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"nodes":[]`) {
		t.Fatalf("空列表应为 []，实际 %s", rec.Body.String())
	}
}

// 非法 MAC：422/13981，且不产生节点。
func TestMeshDeleteInvalidMAC(t *testing.T) {
	s, token := acTestServer(t)
	code, body := acDo(t, s, token, "DELETE", "/api/v1/mesh/nodes/not-a-mac", "")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 MAC 删除 = %d，期望 422: %v", code, body)
	}
	if body["code"] != "13981" {
		t.Fatalf("错误码 = %v，期望 13981", body["code"])
	}
}
