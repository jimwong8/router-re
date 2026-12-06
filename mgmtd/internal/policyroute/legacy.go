package policyroute

// 两套策略路由模型的合并层（可空 Enabled / 投影 / 迁移 / ID）。
//
// 合并前仓库里有两套互不相通的策略路由，写同一个 store key（policyroute/rules）：
//
//   - policyroute.Rule  字段多、有界面，但只落盘 + 渲染预览，从不写内核；
//   - portmap.Policy    字段少、真正 `ip rule add` 下发，但整片替换写回。
//
// 两者字段名不同（from/to 对 src_cidr/dst_cidr、enabled），各自按自己的结构体
// 整片反序列化再整片写回：A 存一次，B 读出来是一堆零值、B 一保存就把 A 的规则
// 整片覆盖。这不是并发问题，是两条路径对同一份数据用了两种互不兼容的结构。
//
// 合并方向：Rule 是唯一的落盘模型，下发沿用 portmap（它才是真正实现过
// ip rule + 对账的那套），通过 ToPolicies 把 Rule 投影成 portmap.Policy。
// 本文件补齐 Rule 原本缺的东西：可空 Enabled、稳定 ID、迁移（认旧
// portmap.Policy 形态）、安全投影。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/portmap"
)

// Enabled 是「首值 true」的可空布尔。
//
// 为什么不用裸 bool 绑 JSON：零值是 false，但规则默认应生效；更糟的是旧分流页
// 从来不写这个字段、旧端口映射页会写 "enabled":false。用裸 bool 时「缺失」与
// 「显式 false」都读成 false——旧数据里原本生效的规则升级后会悄悄不再下发。
// 这里让「没写过 / null」= 生效，只有显式 false 才停用。
type Enabled struct{ set, val bool }

// NewEnabled 构造一个显式取值。
func NewEnabled(v bool) Enabled { return Enabled{set: true, val: v} }

// Enabled 返回取值；未设置时默认 true。
func (e Enabled) Enabled() bool {
	if !e.set {
		return true
	}
	return e.val
}

// Set 表示字段是否在源 JSON 里出现过。
func (e Enabled) Set() bool { return e.set }

// MarshalJSON 未显式停用时不输出 false，避免一次读写往返把「缺失」写成「停用」。
func (e Enabled) MarshalJSON() ([]byte, error) {
	if e.set && !e.val {
		return []byte("false"), nil
	}
	return []byte("true"), nil
}

// UnmarshalJSON 接受布尔与 "true"/"false" 字符串；null/空视为未设置。
func (e *Enabled) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(strings.Trim(string(b), `"`))
	if s == "" || s == "null" {
		return nil
	}
	v, err := strconv.ParseBool(s)
	if err != nil {
		return fmt.Errorf("enabled 必须是布尔值, got %q", s)
	}
	e.set, e.val = true, v
	return nil
}

// ToPolicy 把一条 Rule 投影成 portmap.Policy（下发形态）。
//
// 只做字段搬运，不做校验；fwmark/iif 的拒绝在 ToPolicies 里统一做，因为那里
// 能给出「第几条规则」的上下文。
func (r Rule) ToPolicy() portmap.Policy {
	return portmap.Policy{
		ID:        r.ID,
		Name:      r.Iif,
		SrcCIDR:   r.From,
		DstCIDR:   r.To,
		SrcGroups: r.FromGroups,
		DstGroups: r.ToGroups,
		Table:     r.Table,
		Priority:  r.Priority,
		Enabled:   r.Enabled.Enabled(),
	}
}

// FromPolicy 把一条下发形态（旧端口映射页存的 JSON）还原成 Rule。
func FromPolicy(p portmap.Policy) Rule {
	return Rule{
		ID:         p.ID,
		Priority:   p.Priority,
		From:       p.SrcCIDR,
		To:         p.DstCIDR,
		Table:      p.Table,
		FromGroups: p.SrcGroups,
		ToGroups:   p.DstGroups,
		Enabled:    NewEnabled(p.Enabled),
	}
}

// ToPolicies 整批投影，并在任何一条规则带 fwmark/iif 时整批拒绝。
//
// 为什么整批拒绝而不是跳过那一条：跳过会让用户以为保存成功，而他的 fwmark
// 规则已经悄悄不在要下发的内容里；整批拒绝则明确告诉他哪一条表达不了、为什么。
// 丢一个 fwmark/iif 条件的后果是 `ip rule fwmark 0x10 lookup 100` 变成
// `ip rule lookup 100`——一条匹配全部流量、劫持整个默认路由的规则留在内核里。
func ToPolicies(rules []Rule) ([]portmap.Policy, error) {
	out := make([]portmap.Policy, len(rules))
	for i, r := range rules {
		if r.FWMark != 0 {
			return nil, fmt.Errorf("规则 #%d（priority %d）用了 fwmark %d：当前 ip rule 下发路径只支持 from/to，无法表达 fwmark，"+
				"若去掉这个条件下发，规则会变成匹配全部流量、劫持默认路由；请改用源/目的或分组限定流量",
				i+1, r.Priority, r.FWMark)
		}
		if strings.TrimSpace(r.Iif) != "" {
			return nil, fmt.Errorf("规则 #%d（priority %d）用了入接口 %q：当前 ip rule 下发路径只支持 from/to，无法表达 iif，"+
				"若去掉这个条件下发，规则会变成匹配全部流量、劫持默认路由；请改用源/目的或分组限定流量",
				i+1, r.Priority, r.Iif)
		}
		out[i] = r.ToPolicy()
	}
	return out, nil
}

// legacySrcGroupKeys / legacyDstGroupKeys 是迁移时要认的旧分组字段名。
var (
	legacySrcGroupKeys = []string{"from_groups", "src_groups"}
	legacyDstGroupKeys = []string{"to_groups", "dst_groups"}
)

// Migrate 把「任意历史形态」的落盘 JSON 迁移成 []Rule。
//
// 同一个 store key 里历史上出现过两种结构：
//
//	{"priority":10,"from":"10.0.0.0/8","table":100}             ← 旧分流页
//	{"id":1,"name":"p1","src_cidr":"10.0.0.0/8","table":100,   ← 旧端口映射页
//	 "priority":100,"enabled":true}
//
// 直接按 []Rule 反序列化，后者的 src_cidr/dst_cidr 读进空字段，一条带源的
// 规则变成「无源条件 = 匹配所有流量」——校验会拒，但用户看到的只是一条莫名
// 报错的规则，根源是旧数据没人认。这里按 map 逐条识别字段名补齐，并给缺 ID
// 的行补上稳定 ID。
func Migrate(raw []byte) ([]Rule, error) {
	var rows []map[string]interface{}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("policyroute/rules 不是合法的规则数组: %w", err)
	}
	out := make([]Rule, 0, len(rows))
	seenID := make(map[int]bool, len(rows))
	nextID := 1
	for _, row := range rows {
		r := Rule{}
		r.ID = intField(row, "id")
		r.Priority = intField(row, "priority")
		r.Table = intField(row, "table")
		r.FWMark = intField(row, "fwmark")
		r.From = strField(row, "from")
		if r.From == "" {
			r.From = strField(row, "src_cidr")
		}
		// 来源判定：出现 src_cidr/dst_cidr 键说明这条是旧端口映射页写的
		// portmap.Policy；否则按分流页（routing）。合并保存靠它区分两页规则。
		if _, ok := row["src_cidr"]; ok {
			r.Source = "portmap"
		} else if _, ok := row["dst_cidr"]; ok {
			r.Source = "portmap"
		} else {
			r.Source = "routing"
		}
		if s := strField(row, "source"); s != "" {
			r.Source = s // 已经是统一格式（带 source），原样尊重
		}
		r.To = firstStr(row, "to", "dst_cidr")
		r.Iif = firstStr(row, "iif", "name")
		r.FromGroups = firstStrList(row, legacySrcGroupKeys)
		r.ToGroups = firstStrList(row, legacyDstGroupKeys)
		// 只有显式 "enabled":false 才停用；缺失 = 生效（见 Enabled 类型）。
		if v, ok := row["enabled"]; ok && v != nil {
			var e Enabled
			if b, err := json.Marshal(v); err == nil {
				if err := e.UnmarshalJSON(b); err == nil {
					r.Enabled = e
				}
			}
		}
		// 补 ID：缺 ID 或与前面重复的行按顺序补，保证同一份数据迁移两次结果一致。
		if r.ID <= 0 || seenID[r.ID] {
			for seenID[nextID] {
				nextID++
			}
			r.ID = nextID
		}
		seenID[r.ID] = true
		out = append(out, r)
	}
	return out, nil
}

// NormalizeIDs 给缺 ID 的规则补号，返回补过号的副本与「是否有改动」。
func NormalizeIDs(rules []Rule) ([]Rule, bool) {
	seen := make(map[int]bool, len(rules))
	max := 0
	for _, r := range rules {
		if r.ID > 0 {
			seen[r.ID] = true
			if r.ID > max {
				max = r.ID
			}
		}
	}
	changed := false
	out := make([]Rule, len(rules))
	copy(out, rules)
	for i := range out {
		if out[i].ID > 0 {
			continue
		}
		max++
		out[i].ID = max
		changed = true
	}
	return out, changed
}

// ValidateRules 校验整批：逐条校验 + 优先级不得重复。
//
// 优先级重复为什么要拒：两条同 priority 的规则在内核里次序由 iproute2 决定，
// 谁是「先匹配」说不清；而且 ApplyPolicy 对 "File exists" 静默忽略，后一条会
// 直接丢失，界面却显示成功。
func ValidateRules(rules []Rule) error {
	prios := make(map[int]bool, len(rules))
	for i, r := range rules {
		if err := ValidateRule(r); err != nil {
			return fmt.Errorf("rules[%d]: %v", i, err)
		}
		if prios[r.Priority] {
			return fmt.Errorf("rules[%d]: 优先级 %d 与前面的规则重复——同 priority 的两条规则在内核里次序不确定，后一条会被 iproute2 当成已存在静默丢弃", i, r.Priority)
		}
		prios[r.Priority] = true
	}
	return nil
}

// ---- 宽松 JSON 取值 ----

func intField(m map[string]interface{}, key string) int {
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	}
	return 0
}

func strField(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func firstStr(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if s := strField(m, k); s != "" {
			return s
		}
	}
	return ""
}

func firstStrList(m map[string]interface{}, keys []string) []string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		arr, ok := v.([]interface{})
		if !ok {
			continue
		}
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}
