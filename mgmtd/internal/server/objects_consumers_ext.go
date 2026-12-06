package server

// 对象组（IP 组 / MAC 组）在下发路径上的接线。
//
// 本文件把「展开 + 下发」交给 mgmtd 里已经实现好的包：
//   - netgroup：`@group:<名>` 语法、归一化、空组校验；
//   - policyroute：策略路由（ip rule）—— Rule 的 From/To 可写 `@group:`；
//   - firewall：防火墙 ACL（nft 表 inet router）—— Src/Dst 可写 `@group:`；
//   - qos：终端限速 —— ClientLimit.Groups 走 netgroup.IPOrMAC。
//
// 三处共同约定（与现有 ACL / 分流规则一致，不另起一套语义）：
//   1. 落盘只存分组名，下发前才展开成具体地址/前缀。展开结果不落盘——落盘
//      就丢失了分组身份，改组成员后再也追不回来。
//   2. 保存时校验：分组不存在 / 类型不对 / **是空的** → 422。空组展开后字段
//      没有任何条件：ACL 里等于「拦所有人」或「谁都没拦」，分流里等于
//      「所有源都走这张表」，限速里等于「谁也匹配不到」。这些静默失效必须
//      在保存那一刻暴露，而不是下发时。
//   3. 保存成功的响应里带 warnings：每个引用展开了几个地址。分组是独立对象、
//      可能被别的入口改小；成员变少时用户能在 warnings 里看到数字变化，而不是
//      等到「规则突然不生效」。
//
// 路由注册：registerObjectConsumerRoutes 需要在 mux 建好后调用。这里只新增
// 「引用体检」这一组只读接口，不替换任何已有 handler。

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

// registerObjectConsumerRoutes 注册对象组消费者的只读体检接口：
//
//	GET /api/v1/objects/groups/usage   每个分组被谁引用、是否空组、是否已不存在
//
// 只读的理由：三处规则各自的保存接口已经做了阻断式校验（policyroute 的
// NormalizeRules、firewall 的 RenderNftablesGroups/ValidateGroups、qos 的
// ExpandLimits）。同一份配置有两个写入口，迟早有一处校验漏了。
func registerObjectConsumerRoutes(mux *http.ServeMux, s *Server) {
	if mux == nil || s == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/objects/groups/usage", s.auth(s.handleGroupUsage))
}

// groupUsageView 是体检接口里单个分组的视图。
type groupUsageView struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Items    int      `json:"items"`
	Empty    bool     `json:"empty"`
	Dangling bool     `json:"dangling"`
	UsedBy   []string `json:"used_by"`
}

// loadFirewallRulesFromStore 按索引读回防火墙规则（与 GET handler 同款）。
//
// 单独抽一个函数：体检接口与 GET 必须读同一份数据，否则「界面上有这条规则
// 但体检说没引用」会变成另一种静默不一致。
func (s *Server) loadFirewallRulesFromStore() []firewall.Rule {
	var rules []firewall.Rule
	for i := 0; ; i++ {
		chain, err := s.store.Get("firewall", itoa(i)+".chain")
		if err != nil || chain == "" {
			break
		}
		proto, _ := s.store.Get("firewall", itoa(i)+".proto")
		dport, _ := s.store.Get("firewall", itoa(i)+".dport")
		action, _ := s.store.Get("firewall", itoa(i)+".action")
		src, _ := s.store.Get("firewall", itoa(i)+".src")
		dst, _ := s.store.Get("firewall", itoa(i)+".dst")
		jump, _ := s.store.Get("firewall", itoa(i)+".jump")
		rules = append(rules, firewall.Rule{
			Chain: chain, Src: src, Dst: dst, Proto: proto, DPort: dport, Action: action, Jump: jump,
		})
	}
	return rules
}

// defaultFirewallRulesForApply 返回真正要下发的防火墙规则集。
//
// 为什么不用 s.loadFirewallRulesFromStore()：那个循环以 `chain == ""` 作为结束
// 判据，而 handler 的持久化是「逐条写 field、不写任何哨兵」，一旦某条规则的
// chain 为空（历史数据/手工导入），它后面的规则会被整段跳过——用它下发就是
// 静默丢掉防火墙规则。下发路径沿用 handleSetFirewallRules 存的那份整份快照：
// 这份快照永远与 store 的索引形态同源（同一个写入循环产出）。
func (s *Server) defaultFirewallRulesForApply() []firewall.Rule {
	var rules []firewall.Rule
	if s.loadJSON("firewall", "ruleset", &rules) {
		return rules
	}
	return s.loadFirewallRulesFromStore()
}

// handleGroupUsage 汇总三处规则对分组表的引用健康情况。
//
// 读的是各规则集落盘形态里的组名（不是展开结果）——展开结果里没有分组身份。
// ACL 规则（internal/acl）不在这里：它本来就有自己的反向引用检查，且不在
// 本次接线的三处之列。
func (s *Server) handleGroupUsage(w http.ResponseWriter, r *http.Request) {
	groups := s.loadGroups()
	refs := map[string][]string{}

	var prRules []policyroute.Rule
	s.loadJSON("policyroute", "rules", &prRules)
	var prNames []string
	for _, rl := range prRules {
		for _, raw := range []string{rl.From, rl.To} {
			if f := parseFieldQuiet(raw); f.IsRef() {
				prNames = append(prNames, f.Group)
			}
		}
		prNames = append(prNames, rl.FromGroups...)
		prNames = append(prNames, rl.ToGroups...)
	}
	mergeRefs(refs, "策略路由规则", prNames)

	// 防火墙：规则是索引式存储（0.chain / 1.chain…），与 GET 的读取方式一致；
	// 兼容整份 JSON 存在 rules 键的历史形态。
	var fwRules []firewall.Rule
	if raw, _ := s.store.Get("firewall", "0.chain"); raw != "" {
		fwRules = s.loadFirewallRulesFromStore()
	} else if raw, _ := s.store.Get("firewall", "rules"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &fwRules)
	}
	mergeRefs(refs, "防火墙规则", firewall.GroupRefs(fwRules))

	mergeRefs(refs, "终端限速", qos.GroupRefs(s.clientLimitsFromStore()))

	views := make([]groupUsageView, 0, len(groups))
	exists := make(map[string]bool, len(groups))
	for _, g := range groups {
		exists[g.Name] = true
		n := len(netgroup.NormalizeItems(g.Kind, g.Items))
		views = append(views, groupUsageView{
			Name:   g.Name,
			Kind:   g.Kind,
			Items:  n,
			Empty:  n == 0,
			UsedBy: append([]string{}, refs[g.Name]...),
		})
	}
	// 被引用但已经不存在（分组被绕过接口直接删掉）：单独列出来，否则前端只会
	// 看到一个不存在的名字出现在规则里，查无可查。
	var dangling []string
	for name, by := range refs {
		if exists[name] {
			continue
		}
		dangling = append(dangling, name)
		views = append(views, groupUsageView{
			Name:     name,
			Dangling: true,
			UsedBy:   append([]string{}, by...),
		})
	}

	writeJSON(w, 200, map[string]interface{}{
		"groups":   views,
		"warnings": netgroup.GlobalRefIssues(refs, groups),
		"dangling": dangling,
	})
}

// loadFirewallRulesFromStore 已上移至文件上半部分（handleGroupUsage 之前）。

// parseFieldQuiet 解析字段；失败返回零值——体检接口不因一条脏数据整份失败
// （脏数据本身会体现在「引用了不存在的分组」或前端回显里）。
func parseFieldQuiet(s string) netgroup.Field {
	f, err := netgroup.ParseField(s)
	if err != nil {
		return netgroup.Field{}
	}
	return f
}

// mergeRefs 把一批分组名并入 refs：名字 → 引用方（去重，保持首次出现顺序）。
func mergeRefs(refs map[string][]string, owner string, names []string) {
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		dup := false
		for _, o := range refs[name] {
			if o == owner {
				dup = true
				break
			}
		}
		if !dup {
			refs[name] = append(refs[name], owner)
		}
	}
}
