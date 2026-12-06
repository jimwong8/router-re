package server

// 回归测试：对象组被「分流规则（真实存储路径）」与「防火墙规则」引用时，删除必须被拦。
//
// 背景（2026-12-06 worker-d 探针发现）：
//   - groupRefsInUse 曾用 []portmap.Policy 反序列化 policyroute/rules，而统一存储层落盘的是
//     []policyroute.Rule（字段 from_groups/to_groups），字段名不匹配导致分流引用全部读丢。
//   - 旧的 TestDeleteReferencedGroupBlocked 调用的是已不再注册的 handleSetPolicyRouteRules
//     （它直接写 []portmap.Policy），所以一直通过——测的是死代码路径，给了假信心。
//   - 防火墙规则（src/dst 写 @group:<名>）不在阻断范围，删组后该规则失去集合定义。
//
// 本测试走真实路径：POST /api/v1/routing/rules（policy_routes_ext）落盘 → groupRefsInUse
// 必须收集到引用 → POST /api/v1/objects/groups 删除该组必须 422。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// newRealPathGroupServer 建一个带路由、鉴权、内存 store 的完整 Server，并预置分组「办公网段」。
// 不能用 policygroup_e2e_test.go 的 newGroupTestServer：那是个裸 Server{store, aclApplier}，
// 没有注册路由也没有鉴权，ServeHTTP 走不到真实 handler。
func newRealPathGroupServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("MGM_CONFIG_FILE", "")
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	// 分流规则保存会真实下发 ip rule add；用替身 runner 拦住，并让 ip rule list 返回空现状。
	s.aclApplier = &captureRunner{}
	g := netgroup.Group{Name: "办公网段", Kind: netgroup.KindIP, Items: []string{"192.168.10.0/24"}}
	g.ID = netgroup.GroupID(g.Kind, g.Name)
	b, _ := json.Marshal([]netgroup.Group{g})
	if err := s.store.Set("objects", "groups", string(b)); err != nil {
		t.Fatalf("seed groups: %v", err)
	}
	return s
}

// postJSONWithAuth 以管理员 token 发 JSON 请求，返回状态码与响应体。
func postJSONWithAuth(t *testing.T, s *Server, token, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

// TestGroupRefsCollectPolicyRouteRealPath：分流规则经真实接口保存后，组引用必须被收集到。
func TestGroupRefsCollectPolicyRouteRealPath(t *testing.T) {
	s := newRealPathGroupServer(t)
	token := getAdminToken(t, s)

	if err := s.store.Set("policyroute", "rules", ""); err != nil {
		t.Fatal(err)
	}

	// 走真实接口落盘一条引用「办公网段」的分流规则（与前端保存路径一致）。
	body := `{"rules":[{"priority":3000,"from_groups":["办公网段"],"table":100,"enabled":true}]}`
	code, resp := postJSONWithAuth(t, s, token, http.MethodPost, "/api/v1/routing/rules", body)
	if code != http.StatusOK {
		t.Fatalf("POST /routing/rules 失败 %d: %s", code, resp)
	}

	// 落盘的必须是统一模型（带 from_groups），而不是旧的 portmap.Policy。
	raw, _ := s.store.Get("policyroute", "rules")
	if !strings.Contains(raw, `"from_groups"`) {
		t.Fatalf("分流规则未按统一模型落盘，groupRefsInUse 修复的前提不成立: %s", raw)
	}

	refs, err := s.groupRefsInUse()
	if err != nil {
		t.Fatalf("groupRefsInUse: %v", err)
	}
	if got := strings.Join(refs["办公网段"], ","); !strings.Contains(got, "分流规则") {
		t.Fatalf("分流规则引用的分组未被收集（DEFECT-A 回归）: refs=%+v raw=%s", refs, raw)
	}
}

// TestGroupRefsCollectFirewallRule：防火墙规则 src/dst 写 @group: 时引用必须被收集到。
func TestGroupRefsCollectFirewallRule(t *testing.T) {
	s := newRealPathGroupServer(t)

	// 整份快照形态（defaultFirewallRulesForApply 优先读它）。
	fw := `[{"chain":"FORWARD","src":"@group:办公网段","dst":"","proto":"tcp","dport":"443","action":"accept"}]`
	if err := s.store.Set("firewall", "ruleset", fw); err != nil {
		t.Fatal(err)
	}

	refs, err := s.groupRefsInUse()
	if err != nil {
		t.Fatalf("groupRefsInUse: %v", err)
	}
	if got := strings.Join(refs["办公网段"], ","); !strings.Contains(got, "防火墙规则") {
		t.Fatalf("防火墙规则引用的分组未被收集（DEFECT-B 回归）: refs=%+v", refs)
	}
}

// TestDeleteGroupReferencedByPolicyRouteBlocked：被分流规则引用的组，删除必须 422（真实路径）。
func TestDeleteGroupReferencedByPolicyRouteBlocked(t *testing.T) {
	s := newRealPathGroupServer(t)
	token := getAdminToken(t, s)

	// 先建组。
	code, resp := postJSONWithAuth(t, s, token, http.MethodPost, "/api/v1/objects/groups",
		`{"groups":[{"name":"办公网段","kind":"ip","items":["192.168.10.0/24"]}]}`)
	if code != http.StatusOK {
		t.Fatalf("建组失败 %d: %s", code, resp)
	}
	// 再建一条引用它的分流规则（真实接口）。
	code, resp = postJSONWithAuth(t, s, token, http.MethodPost, "/api/v1/routing/rules",
		`{"rules":[{"priority":3000,"from_groups":["办公网段"],"table":100,"enabled":true}]}`)
	if code != http.StatusOK {
		t.Fatalf("建分流规则失败 %d: %s", code, resp)
	}

	// 删除该组 → 必须 422，且不能真的删掉。
	code, resp = postJSONWithAuth(t, s, token, http.MethodPost, "/api/v1/objects/groups", `{"groups":[]}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("删除被分流规则引用的分组应 422，实际 %d: %s", code, resp)
	}
	if !strings.Contains(resp, "分流规则") {
		t.Fatalf("422 文案应指明是分流规则在引用: %s", resp)
	}
	var still struct {
		Groups []map[string]any `json:"groups"`
	}
	if err := json.Unmarshal([]byte(resp), &still); err == nil && len(still.Groups) == 0 {
		// 422 响应体不带 groups 属正常；这里只防御性地确认 store 里组还在。
	}
	if names := groupNames(s); !strings.Contains(strings.Join(names, ","), "办公网段") {
		t.Fatalf("被拒绝的删除不应真的删掉分组，store 现有: %v", names)
	}
}

// groupNames 读回当前分组名，用于断言"删除被拒后组仍在"。
func groupNames(s *Server) []string {
	var out []string
	for _, g := range s.loadGroups() {
		out = append(out, g.Name)
	}
	return out
}
