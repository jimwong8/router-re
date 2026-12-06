package server

// 合并回归测试：两套策略路由页面写同一份规则集合，不再互相覆盖。
//
// 这组测试直接调用两组 handler（不起 HTTP 服务、不读鉴权），因为要证明的是
// 「存储层只有一份数据」这件事，而不是路由是否注册——路由注册由主控调用
// registerPolicyRoutes，handler 本身已经可独立驱动。
//
// fakeIPRunner 只应答 `ip -j rule show` / `ip -j route show`（对账需要），
// 其余 ip 命令一律成功空输出——本测试不下发、不依赖 root。

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

// fakeIPRunner 模拟 iproute2：rule show 返回可控 live，其它命令视为成功。
type fakeIPRunner struct {
	live string
	cmds []string
}

func (f *fakeIPRunner) Run(name string, args ...string) (string, error) {
	f.cmds = append(f.cmds, name+" "+strings.Join(args, " "))
	if name == "ip" && len(args) >= 2 && args[1] == "rule" && args[len(args)-1] == "show" {
		if f.live != "" {
			return f.live, nil
		}
		return "[]", nil
	}
	return "[]", nil
}

func (f *fakeIPRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

// newMergeTestServer 建一个内存 store 的 server，预置一个 IP 分组「办公网段」。
func newMergeTestServer(t *testing.T, runner *fakeIPRunner) *Server {
	t.Helper()
	s := New(Config{Addr: ":0", AdminUser: "admin", AdminPassword: "admin123", SkipAsyncReconcile: true})
	// 换成可控 runner，并且 store 明确是内存实现（MGM_CONFIG_FILE 为空即 MockStore）。
	s.aclApplier = runner
	body := `{"groups":[{"name":"办公网段","kind":"ip","items":["192.168.10.0/24","10.1.1.5"]}]}`
	rr := httptest.NewRecorder()
	s.handleSetGroups(rr, httptest.NewRequest("POST", "/api/v1/objects/groups", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("seed groups: %d %s", rr.Code, rr.Body.String())
	}
	return s
}

// 读落盘的统一模型（确认 key 与结构）。
func loadUnified(t *testing.T, s *Server) []policyroute.Rule {
	t.Helper()
	rules, err := s.loadPolicyRules()
	if err != nil {
		t.Fatalf("loadPolicyRules: %v", err)
	}
	return rules
}

// findPriority 在规则集合里按 priority 找一条。
func findPriority(rules []policyroute.Rule, prio int) (policyroute.Rule, bool) {
	for _, r := range rules {
		if r.Priority == prio {
			return r, true
		}
	}
	return policyroute.Rule{}, false
}

// A 保存后 B 的规则还在（Async 方向）：端口映射页（旧 policies 写法）保存
// 之后，分流策略页（routing/rules）先前保存的规则必须原样存在——这正是合并
// 前会被整片冲掉的核心场景。
func TestMerge_PortmapSaveKeepsRoutingRules(t *testing.T) {
	r := &fakeIPRunner{}
	s := newMergeTestServer(t, r)

	// 1) 分流策略页保存一条规则。
	body := `{"rules":[{"priority":100,"from":"10.0.0.0/8","table":100}]}`
	rr := httptest.NewRecorder()
	s.handleSetPolicyRulesExt(rr, httptest.NewRequest("POST", "/api/v1/routing/rules", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("routing save: %d %s", rr.Code, rr.Body.String())
	}

	// 2) 端口映射页用旧写法保存另一条规则。
	body = `{"policies":[{"id":1,"name":"p1","src_cidr":"172.16.0.0/12","table":200,"priority":200,"enabled":true}],` +
		`"table_ifaces":{"100":"eth1","200":"eth2"}}`
	rr = httptest.NewRecorder()
	s.handleSetPolicyRouteRulesExt(rr, httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("portmap save: %d %s", rr.Code, rr.Body.String())
	}

	// 3) 两页共用的就是这份集合：读统一模型应含两条。
	rules := loadUnified(t, s)
	if _, ok := findPriority(rules, 100); !ok {
		t.Fatalf("分流策略页规则被端口映射页冲掉了；当前: %+v", rules)
	}
	if _, ok := findPriority(rules, 200); !ok {
		t.Fatalf("端口映射页规则没落盘；当前: %+v", rules)
	}

	// 4) 分流策略页读回也看到两条（同一份数据）。
	rr = httptest.NewRecorder()
	s.handleGetPolicyRulesExt(rr, httptest.NewRequest("GET", "/api/v1/routing/rules", nil))
	if rr.Code != 200 {
		t.Fatalf("routing get: %d %s", rr.Code, rr.Body.String())
	}
	var got struct {
		Rules []policyroute.Rule `json:"rules"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Rules) != 2 {
		t.Fatalf("routing get 应看到 2 条, got %d: %s", len(got.Rules), rr.Body.String())
	}

	// 5) 落盘内容必须只有一份、且是统一结构（from 字段而非 src_cidr）。
	raw, _ := s.store.Get(policyRulesSection, policyRulesOption)
	if strings.Contains(raw, "src_cidr") {
		t.Fatalf("落盘仍是旧的 portmap.Policy 结构: %s", raw)
	}
}

// B 保存后 A 的规则还在（Sync 方向）：分流策略页保存一条，必须保留端口映射页
// 先前保存的另一条，且不能把它们翻译成 «无源条件» 的错误规则。
func TestMerge_RoutingSaveKeepsPortmapRules(t *testing.T) {
	r := &fakeIPRunner{}
	s := newMergeTestServer(t, r)

	// 1) 端口映射页保存（旧写法）。
	body := `{"policies":[{"id":7,"name":"pm","src_cidr":"192.168.0.0/16","table":100,"priority":500,"enabled":true}]}`
	rr := httptest.NewRecorder()
	s.handleSetPolicyRouteRulesExt(rr, httptest.NewRequest("POST", "/api/v1/policyroute/rules", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("portmap save: %d %s", rr.Code, rr.Body.String())
	}

	// 2) 分流策略页保存（新写法）。
	body = `{"rules":[{"priority":10,"from":"@group:办公网段","table":100}]}`
	rr = httptest.NewRecorder()
	s.handleSetPolicyRulesExt(rr, httptest.NewRequest("POST", "/api/v1/routing/rules", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("routing save: %d %s", rr.Code, rr.Body.String())
	}

	rules := loadUnified(t, s)
	pm, ok := findPriority(rules, 500)
	if !ok {
		t.Fatalf("端口映射页规则被分流策略页冲掉了；当前: %+v", rules)
	}
	if pm.From != "192.168.0.0/16" {
		t.Fatalf("旧 portmap 的 src_cidr 没迁移成 From: %+v", pm)
	}
	dr, ok := findPriority(rules, 10)
	if !ok || len(dr.FromGroups) != 1 || dr.FromGroups[0] != "办公网段" {
		t.Fatalf("@group: 没归一化成 from_groups: %+v", dr)
	}
}

// 旧数据只有 portmap 形态时，读路径能迁移；GET 视图不报错。
func TestMerge_LegacyPortmapReadMigrates(t *testing.T) {
	r := &fakeIPRunner{live: `[{"priority":100,"src":"192.168.0.0/16","lookup":"100"}]`}
	s := newMergeTestServer(t, r)
	// 直接写入旧端口映射页形态（模拟未升级前的落盘）。
	legacy := `[{"id":3,"name":"old","src_cidr":"192.168.0.0/16","dst_cidr":"8.8.8.0/24","src_groups":["办公网段"],"table":100,"priority":100,"enabled":true}]`
	if err := s.store.Set(policyRulesSection, policyRulesOption, legacy); err != nil {
		t.Fatalf("seed legacy: %v", err)
	}
	rr := httptest.NewRecorder()
	s.handleGetPolicyRouteRulesExt(rr, httptest.NewRequest("GET", "/api/v1/policyroute/rules", nil))
	if rr.Code != 200 {
		t.Fatalf("get: %d %s", rr.Code, rr.Body.String())
	}
	rules := loadUnified(t, s)
	if len(rules) != 1 || rules[0].From != "192.168.0.0/16" || rules[0].To != "8.8.8.0/24" ||
		rules[0].ID != 3 || len(rules[0].FromGroups) != 1 {
		t.Fatalf("旧 portmap 形态迁移不正确: %+v", rules)
	}
}

// 空组 / 缺失组在保存时 422，而不是退化成「不限制源」。
func TestMerge_EmptyOrMissingGroupRejected(t *testing.T) {
	r := &fakeIPRunner{}
	s := newMergeTestServer(t, r)
	for _, body := range []string{
		`{"rules":[{"priority":10,"from":"@group:不存在","table":100}]}`,
		`{"rules":[{"priority":10,"from_groups":["不存在"],"table":100}]}`,
	} {
		rr := httptest.NewRecorder()
		s.handleSetPolicyRulesExt(rr, httptest.NewRequest("POST", "/api/v1/routing/rules", strings.NewReader(body)))
		if rr.Code != 422 {
			t.Fatalf("坏组应 422, got %d: %s", rr.Code, rr.Body.String())
		}
	}
}

// 带 fwmark 的规则无法投影成 ip rule（只支持 from/to），必须拒绝而不是静默丢条件。
func TestMerge_FwmarkRuleRejected(t *testing.T) {
	r := &fakeIPRunner{}
	s := newMergeTestServer(t, r)
	body := `{"rules":[{"priority":10,"fwmark":16,"table":100}]}`
	rr := httptest.NewRecorder()
	s.handleSetPolicyRulesExt(rr, httptest.NewRequest("POST", "/api/v1/routing/rules", strings.NewReader(body)))
	if rr.Code != 422 {
		t.Fatalf("fwmark-only rule must be 422, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "fwmark") {
		t.Fatalf("错误信息应点名 fwmark: %s", rr.Body.String())
	}
}

// 删除按 ID 生效，且删除后另一条规则仍在（不误删）。
func TestMerge_DeleteByIDKeepsOthers(t *testing.T) {
	r := &fakeIPRunner{}
	s := newMergeTestServer(t, r)
	body := `{"rules":[{"id":1,"priority":10,"from":"10.0.0.0/8","table":100},{"id":2,"priority":20,"from":"172.16.0.0/12","table":200}]}`
	rr := httptest.NewRecorder()
	s.handleSetPolicyRulesExt(rr, httptest.NewRequest("POST", "/api/v1/routing/rules", strings.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("save: %d %s", rr.Code, rr.Body.String())
	}
	req := httptest.NewRequest("DELETE", "/api/v1/policyroute/rules/1", nil)
	req.SetPathValue("id", "1")
	rr = httptest.NewRecorder()
	s.handleDeletePolicyRouteRuleExt(rr, req)
	if rr.Code != 200 {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body.String())
	}
	rules := loadUnified(t, s)
	if len(rules) != 1 || rules[0].ID != 2 {
		t.Fatalf("删 1 后应只剩 id=2: %+v", rules)
	}
}

// 编译期守卫：确认我用的 portmap.Policy 字段仍在（防止并行改动静默改字段名）。
var _ = portmap.Policy{SrcCIDR: "", DstCIDR: "", SrcGroups: nil, DstGroups: nil, Enabled: true}
var _ = netgroup.KindIP
