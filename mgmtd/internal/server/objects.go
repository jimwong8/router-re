package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/acl"
	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

// 对象管理：IP 分组 / MAC 分组 / 终端分组。
//
// iKuai 把这三种分组做成独立对象（menu.json 里的「对象管理」一组），
// ACL、分流、限速都引用同一个分组 ID，改一处全生效。之前的实现只能在
// 每条 ACL 里内联写地址，同一个网段在 5 条规则里出现 5 次，改一次要改 5 处。
//
// 存储用单个 JSON 数组（键 objects/groups），规模是几十到几百个分组，
// 没必要为此引入一张表。

func (s *Server) loadGroups() []netgroup.Group {
	// 空集合返回 []，不返回 null：前端 v-for 遇到 null 会报错，
	// 仓库里 empty_arrays_test.go 也是按这条规范检查的。
	out := make([]netgroup.Group, 0)
	raw, _ := s.store.Get("objects", "groups")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Server) handleGetGroups(w http.ResponseWriter, r *http.Request) {
	groups := s.loadGroups()
	writeJSON(w, 200, map[string]interface{}{
		"groups": groups,
		"kinds":  []string{netgroup.KindIP, netgroup.KindMAC, netgroup.KindTerminal},
	})
}

// groupRefsInUse 返回「分组名 → 引用方」的映射（object_ref 的读侧）。
//
// 引用方覆盖三类：分流规则（policyroute）、ACL 规则（acl）、终端限速（qos）。
// 三者引用的是同一套 netgroup 对象，删分组时任何一处还在用都必须拦住——
// 只查分流会让一条 ACL 或限速规则在删组后静默失去源条件（ACL 尤其危险：
// 「只拦这 20 个网段」会变成「没有源条件」）。
//
// 读的是落盘规则里的组名，不是展开结果——展开结果里没有分组身份。
// 读不到分流规则现状时返回 error：调用方必须拒绝删除，不能把"读失败"当成"没有引用"
// ——那等于放行一次可能破坏规则的删除（与 policy_store_ext 的对账原则一致）。
func (s *Server) groupRefsInUse() (map[string][]string, error) {
	rules, err := s.loadPolicyRules()
	if err != nil {
		return nil, err
	}
	var prNames []string
	for _, rl := range rules {
		for _, raw := range []string{rl.From, rl.To} {
			if f := parseFieldQuiet(raw); f.IsRef() {
				prNames = append(prNames, f.Group)
			}
		}
		prNames = append(prNames, rl.FromGroups...)
		prNames = append(prNames, rl.ToGroups...)
	}
	var aclRules []acl.Rule
	s.loadJSON("acl", "rules", &aclRules)
	limits := s.clientLimitsFromStore()
	// 防火墙规则允许 src/dst 写 @group:<名>；之前不在阻断范围里，删组后该规则
	// 会失去集合定义（下发时才 422）。与 /objects/groups/usage 的口径保持一致。
	fwRules := s.defaultFirewallRulesForApply()

	return netgroup.CollectRefs(
		netgroup.Ref{Owner: "分流规则", Names: prNames},
		netgroup.Ref{Owner: "ACL 规则", Names: acl.GroupRefs(aclRules)},
		netgroup.Ref{Owner: "终端限速", Names: qos.GroupRefs(limits)},
		netgroup.Ref{Owner: "防火墙规则", Names: firewall.GroupRefs(fwRules)},
	), nil
}

func (s *Server) handleSetGroups(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Groups []netgroup.Group `json:"groups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11100, "json decode fail", err.Error()))
		return
	}
	if len(req.Groups) > 512 {
		writeJSON(w, 422, errBody(11101, "too many groups", "分组最多 512 个"))
		return
	}
	ids := map[string]bool{}
	names := map[string]bool{}
	// 反向引用检查（对应 iKuai 的 object_ref）：被分流规则、ACL 规则、终端
	// 限速按名字引用的分组不允许删掉。删了以后那条规则会失去来源定义，而下发
	// 路径又会把它当成「不限制源」，等于悄悄把定向分流/定向拦截放大成默认
	// 路由劫持或全量拦截——必须显式阻断，并说清楚是谁在引用。
	refs, err := s.groupRefsInUse()
	if err != nil {
		// 读不到引用现状就放行删除，等于用"不知道"冒充"没被引用"。
		s.logAudit(r, "objects.groups.set", "", "fail", "read refs: "+err.Error())
		writeJSON(w, 500, errBody(11109, "read group refs failed", err.Error()))
		return
	}
	oldByName := make(map[string]bool, len(req.Groups))
	for _, g := range s.loadGroups() {
		oldByName[g.Name] = true
	}
	cleaned := make([]netgroup.Group, 0, len(req.Groups))
	for i, g := range req.Groups {
		if err := netgroup.ValidateGroup(g); err != nil {
			writeJSON(w, 422, errBody(11102, "group invalid",
				"第 "+strconv.Itoa(i+1)+" 个分组非法："+err.Error()))
			return
		}
		// ID 由 (kind,name) 稳定推导：与列表顺序无关，中文名也不会撞车
		g.ID = netgroup.GroupID(g.Kind, g.Name)
		key := strings.ToLower(g.Kind + "/" + g.Name)
		if names[key] {
			writeJSON(w, 422, errBody(11103, "duplicate group name",
				"分组名重复："+g.Name+"（同类型下不能重名）"))
			return
		}
		names[key] = true
		// 走到这里还撞 ID 说明两个分组的还是同一个 (kind,name)，
		// 那是上面 names 检查漏了；保守起见仍加序号避免覆盖。
		if ids[g.ID] {
			g.ID = g.ID + "_" + strconv.Itoa(i+1)
		}
		ids[g.ID] = true
		g.Items = netgroup.NormalizeItems(g.Kind, g.Items)
		cleaned = append(cleaned, g)
	}
	// 逐名比对「原来有、现在没了」的分组，被规则引用就整批拒绝。
	// 判断依据是分组名而不是 ID：策略规则按名字引用，改名等于删掉旧名字。
	var kept = make(map[string]bool, len(cleaned))
	for _, g := range cleaned {
		kept[g.Name] = true
	}
	var blocked []string
	for name := range oldByName {
		if !kept[name] && len(refs[name]) > 0 {
			blocked = append(blocked, fmt.Sprintf("%s（被 %s 引用）", name, strings.Join(refs[name], "、")))
		}
	}
	if len(blocked) > 0 {
		sort.Strings(blocked)
		writeJSON(w, 422, errBody(11108, "group in use",
			"分组被规则引用，不能删除："+strings.Join(blocked, "；")+"。请先在这些规则里移除对该分组的引用"))
		return
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		writeJSON(w, 500, errBody(11104, "marshal fail", err.Error()))
		return
	}
	if err := s.store.Set("objects", "groups", string(b)); err != nil {
		writeJSON(w, 500, errBody(11105, "store fail", err.Error()))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"groups": cleaned, "saved": true})
}

// handleRenderGroupSet 把一个分组渲染成 nft 集合文本，前端用来预览/复制。
func (s *Server) handleRenderGroupSet(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	for _, g := range s.loadGroups() {
		if g.ID == id {
			set, err := netgroup.RenderNftSet(g)
			if err != nil {
				writeJSON(w, 422, errBody(11106, "render fail", err.Error()))
				return
			}
			writeJSON(w, 200, map[string]interface{}{"id": id, "nft": set})
			return
		}
	}
	writeJSON(w, 404, errBody(11107, "group not found", "分组不存在："+id))
}
