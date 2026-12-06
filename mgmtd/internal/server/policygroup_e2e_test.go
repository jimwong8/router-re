package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// captureRunner 记录 argv，`ip -j rule show` 返回可控的 live 规则，用于验证
// 「组 → 内核命令」这条链路端到端的行为。
type captureRunner struct {
	cmds [][]string
	live string
}

func (c *captureRunner) Run(name string, args ...string) (string, error) {
	c.cmds = append(c.cmds, append([]string{name}, args...))
	// ListRules 现在发的是 `ip -j -s rule show`（4 个参数，-s 用来读计数器）。
	// 这里只认 3 个参数的旧形态会让 live 恒为空 → 对账认为内核里什么都没有
	// → 旧成员永远不被删除，而这个测试恰恰要验证"旧成员被删"。
	// 这类替身与实现不同步是测试自己变成 bug 源的典型。
	if name == "ip" && args[0] == "-j" && args[len(args)-2] == "rule" && args[len(args)-1] == "show" {
		// live 为空表示"这个假环境里内核没有任何规则"，必须是合法 JSON。
		// 返回空串会让 ListRules 报 JSON 解析错误，而 ApplyPolicy 现在
		// 在读不到现状时会（正确地）拒绝下发，于是本该成功的用例全变 500。
		if c.live == "" {
			return "[]", nil
		}
		return c.live, nil
	}
	// 其余 ip 命令（add/del）返回空即可；非 ip 命令也返回空。
	if name != "ip" {
		return "", nil
	}
	return "", nil
}

func (c *captureRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return c.Run(name, args...)
}

func (c *captureRunner) joined() string {
	var parts []string
	for _, a := range c.cmds {
		parts = append(parts, strings.Join(a, " "))
	}
	return strings.Join(parts, "\n")
}

// newGroupTestServer 建一个带 ip 分组「办公网段」的 server。
func newGroupTestServer(t *testing.T, r *captureRunner) *Server {
	t.Helper()
	s := &Server{store: config.NewMockStore(), aclApplier: r}
	g := netgroup.Group{Name: "办公网段", Kind: netgroup.KindIP, Items: []string{"192.168.10.0/24", "10.1.1.5"}}
	if err := netgroup.ValidateGroup(g); err != nil {
		t.Fatalf("fixture group: %v", err)
	}
	g.ID = netgroup.GroupID(g.Kind, g.Name)
	b, _ := json.Marshal([]netgroup.Group{g})
	if err := s.store.Set("objects", "groups", string(b)); err != nil {
		t.Fatalf("seed groups: %v", err)
	}
	return s
}

// TestPolicyGroupEndToEnd 端到端：规则引用组 → 下发时展开成两条 ip rule（单 IP 补 /32）。
func TestPolicyGroupEndToEnd(t *testing.T) {
	r := &captureRunner{}
	s := newGroupTestServer(t, r)
	body := `{"policies":[{"id":1,"name":"office","table":100,"priority":100,"enabled":true,"src_groups":["办公网段"]}]}`
	req := httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSetPolicyRouteRules(rr, req)

	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body.String())
	}
	got := r.joined()
	for _, want := range []string{
		"ip rule add from 192.168.10.0/24 lookup 100 priority 100",
		"ip rule add from 10.1.1.5/32 lookup 100 priority 100",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// 落盘必须还是组名。
	raw, _ := s.store.Get("policyroute", "rules")
	if !strings.Contains(raw, "办公网段") || strings.Contains(raw, "10.1.1.5") {
		t.Fatalf("persisted rules should keep group name only, got: %s", raw)
	}
}

// TestPolicyGroupChangeReexpands 改组内容后重新下发，新成员进内核、旧成员被对账删除。
func TestPolicyGroupChangeReexpands(t *testing.T) {
	// live 里已经有上次下发的一条旧前缀。
	r := &captureRunner{live: `[{"priority":100,"src":"192.168.20.0/24","lookup":"100"}]`}
	s := newGroupTestServer(t, r)

	// 模拟"组变了"：把 192.168.20.0/24 换成 192.168.30.0/24。
	g := netgroup.Group{Name: "办公网段", Kind: netgroup.KindIP, Items: []string{"192.168.30.0/24"},
		ID: netgroup.GroupID(netgroup.KindIP, "办公网段")}
	b, _ := json.Marshal([]netgroup.Group{g})
	if err := s.store.Set("objects", "groups", string(b)); err != nil {
		t.Fatalf("update groups: %v", err)
	}

	body := `{"policies":[{"id":1,"name":"office","table":100,"priority":100,"enabled":true,"src_groups":["办公网段"]}]}`
	req := httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSetPolicyRouteRules(rr, req)
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body.String())
	}
	got := r.joined()
	if !strings.Contains(got, "ip rule del from 192.168.20.0/24 priority 100") {
		t.Errorf("old member must be pruned:\n%s", got)
	}
	if !strings.Contains(got, "ip rule add from 192.168.30.0/24 lookup 100 priority 100") {
		t.Errorf("new member must be added:\n%s", got)
	}
}

// TestPolicyGroupUnknownIs422 引用不存在的组 → 422，不能静默变成"不限制源"。
func TestPolicyGroupUnknownIs422(t *testing.T) {
	r := &captureRunner{}
	s := newGroupTestServer(t, r)
	body := `{"policies":[{"id":1,"table":100,"priority":100,"enabled":true,"src_groups":["不存在"]}]}`
	req := httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSetPolicyRouteRules(rr, req)
	if rr.Code != 422 {
		t.Fatalf("want 422, got %d: %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(r.joined(), "ip rule add") {
		t.Fatalf("nothing should be applied on resolve failure:\n%s", r.joined())
	}
}

// TestDeleteReferencedGroupBlocked 被规则引用的分组不允许删（object_ref 反向阻断）。
func TestDeleteReferencedGroupBlocked(t *testing.T) {
	r := &captureRunner{}
	s := newGroupTestServer(t, r)

	body := `{"policies":[{"id":1,"table":100,"priority":100,"enabled":true,"src_groups":["办公网段"]}]}`
	req := httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body))
	s.handleSetPolicyRouteRules(httptest.NewRecorder(), req)

	// 尝试把分组列表清空（= 删除唯一分组）。
	req2 := httptest.NewRequest("POST", "/api/v1/objects/groups", strings.NewReader(`{"groups":[]}`))
	rr2 := httptest.NewRecorder()
	s.handleSetGroups(rr2, req2)
	if rr2.Code != 422 {
		t.Fatalf("deleting a referenced group must be 422, got %d: %s", rr2.Code, rr2.Body.String())
	}
	if !strings.Contains(rr2.Body.String(), "办公网段") {
		t.Fatalf("error should name the group: %s", rr2.Body.String())
	}
	// 分组必须还在。
	if raw, _ := s.store.Get("objects", "groups"); !strings.Contains(raw, "办公网段") {
		t.Fatalf("group was deleted anyway: %s", raw)
	}
}

// TestRenameReferencedGroupAllowed 改内容（不删名）不受影响。
func TestRenameReferencedGroupAllowed(t *testing.T) {
	r := &captureRunner{}
	s := newGroupTestServer(t, r)
	body := `{"policies":[{"id":1,"table":100,"priority":100,"enabled":true,"src_groups":["办公网段"]}]}`
	s.handleSetPolicyRouteRules(httptest.NewRecorder(),
		httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body)))

	req := httptest.NewRequest("POST", "/api/v1/objects/groups",
		strings.NewReader(`{"groups":[{"name":"办公网段","kind":"ip","items":["10.9.0.0/16"]}]}`))
	rr := httptest.NewRecorder()
	s.handleSetGroups(rr, req)
	if rr.Code != 200 {
		t.Fatalf("editing a referenced group's items must succeed, got %d: %s", rr.Code, rr.Body.String())
	}
}

// TestClearPolicyRulesDeletesKernel 清空必须真的把内核里的 ip rule 删掉。
//
// 真机上出现过：POST {"rules":[]} 返回 applied:true、store 变 0，
// 但 ip rule 里规则还在跑（继续按旧策略分流）。原因有两层：
//
//	① StaleRules 用本次要下发的规则划定"归属"，清空时为空 → 一条都不删
//	② ip -j rule show 把前缀拆成 addr+len，键比对不上 → 删除坐标缺 /24
//
// 这个测试用真机 JSON 形态（src + srclen）覆盖两层。
func TestClearPolicyRulesDeletesKernel(t *testing.T) {
	// live 里已有上一次下发的规则（真机 JSON 形态）。
	r := &captureRunner{live: `[{"priority":3000,"src":"203.0.113.0","srclen":24,"lookup":"100"}]`}
	s := newGroupTestServer(t, r)

	// 先让 store 里也有这条（模拟"已经配过并下发"）。
	body := `{"rules":[{"id":1,"priority":3000,"from":"203.0.113.0/24","table":100,"enabled":true}]}`
	s.handleSetPolicyRouteRulesExt(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body)))
	r.cmds = nil // 清掉上一步的命令记录

	// 清空
	rr := httptest.NewRecorder()
	s.handleSetPolicyRouteRulesExt(rr, httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(`{"rules":[]}`)))
	if rr.Code != 200 {
		t.Fatalf("清空应返回 200，得到 %d: %s", rr.Code, rr.Body.String())
	}

	got := r.joined()
	if !strings.Contains(got, "ip rule del") {
		t.Fatalf("清空必须下发 ip rule del，实际命令：\n%s", got)
	}
	if !strings.Contains(got, "from 203.0.113.0/24") {
		t.Fatalf("删除坐标必须是完整 CIDR（缺 /24 内核会回 No such file 并被视为幂等）：\n%s", got)
	}
	if !strings.Contains(got, "priority 3000") {
		t.Fatalf("删除命令要带 priority：\n%s", got)
	}
}
