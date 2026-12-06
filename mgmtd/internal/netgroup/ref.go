package netgroup

import (
	"fmt"
	"strings"
)

// Ref 是「某条规则引用了哪些分组」的描述，供各下发路径做反向引用检查。
//
// 为什么要抽到 netgroup：ACL、限速、分流三处都要回答同一个问题——
// 「这个分组现在还被谁引用着，能不能删」。如果每处各写一份收集函数，
// 迟早有一处漏了，删分组时就会静默放过一个还在用的引用。
type Ref struct {
	// Owner 是引用方的中文名（如「ACL 规则」「终端限速」「分流规则」），
	// 直接拼进给管理员看的错误信息里。
	Owner string
	// Names 是这条规则引用的分组名（可按分组类型过滤）。
	Names []string
}

// KindSet 表示「允许引用哪些分组类型」。
//
// iKuai 的 object_group 对 ACL/限速/分流是同一套对象，但实际可用的类型不同：
// 分流落在 `ip rule from <cidr>`，只认 IP；ACL 的源匹配是 `ip saddr`，
// 只认 IP；限速按 `ip saddr`/`ether saddr` 打 mark，IP 与 MAC 分组都能用。
type KindSet struct {
	IP  bool
	MAC bool
	// Terminal 终端分组是 MAC/IP/主机名的混合条目，语义上不保证能落成
	// 纯 IP 或纯 MAC 匹配，默认一律不允许。
	Terminal bool
}

// IPOnly 是「只接受 IP 分组」的 KindSet（分流、ACL 源地址）。
var IPOnly = KindSet{IP: true}

// IPOrMAC 是「接受 IP 分组与 MAC 分组」的 KindSet（终端限速）。
var IPOrMAC = KindSet{IP: true, MAC: true}

// Allows 判断 KindSet 是否允许该分组类型。
func (k KindSet) Allows(kind string) bool {
	switch kind {
	case KindIP:
		return k.IP
	case KindMAC:
		return k.MAC
	case KindTerminal:
		return k.Terminal
	default:
		return false
	}
}

// kindLabel 是错误信息里用的类型描述。
func (k KindSet) kindLabel() string {
	var parts []string
	if k.IP {
		parts = append(parts, "IP")
	}
	if k.MAC {
		parts = append(parts, "MAC")
	}
	if k.Terminal {
		parts = append(parts, "终端")
	}
	if len(parts) == 0 {
		return "（无）"
	}
	return strings.Join(parts, "/")
}

// 解析结果状态（与 portmap 的 resolveStatus 同义）。
const (
	// StatusResolved 引用有效，MemberCount/Members 可用。
	StatusResolved = "ok"
	// StatusGroupMissing 引用的分组不存在（可能已被删除）。
	StatusGroupMissing = "missing"
	// StatusWrongKind 分组存在，但类型不在调用方允许的范围内。
	StatusWrongKind = "wrong_kind"
)

// RefResolution 是单个分组引用的解析结果。
type RefResolution struct {
	// Name 是规则里写的分组名。
	Name string
	// Status 取 StatusResolved / StatusGroupMissing / StatusWrongKind。
	Status string
	// Kind 是分组表里的实际类型（missing 时为空）。
	Kind string
	// Members 是归一化后的条目（仅 StatusResolved 有值）。
	Members []string
	// MemberCount 是条目数（仅 StatusResolved 有值）。
	MemberCount int
}

// Err 把解析结果转成给用户看的错误；有效引用返回 nil。
func (r RefResolution) Err() error {
	switch r.Status {
	case StatusGroupMissing:
		return fmt.Errorf("分组 %q 不存在（可能已被删除）", r.Name)
	case StatusWrongKind:
		return fmt.Errorf("分组 %q 的类型是 %s，此处不适用", r.Name, r.Kind)
	}
	return nil
}

// ResolveRefs 按名字解析分组引用，并记录每个引用的条目数。
//
// 展开（把条目摊平成规则）不在本函数里做：三类下游各有各的落地形态
// （ip rule 要 CIDR、nft 要 saddr、tc 要 mark），强行统一会把差异藏进
// 一个巨大的 switch。这里只回答「这个引用指向谁、有多少条目、能不能用」，
// 调用方据此决定展开成几条规则。
//
// 引用可以被写成分组 ID（GroupID 派生的哈希）——前端下拉提交名字，
// 但导入的配置里可能带 ID，直接按 ID 拒绝会让一条本来有效的规则失效。
func ResolveRefs(groups []Group, names []string, kinds KindSet) []RefResolution {
	byName := make(map[string]Group, len(groups)*2)
	for _, g := range groups {
		if g.Name != "" {
			byName[g.Name] = g
		}
		if g.ID != "" {
			if _, ok := byName[g.ID]; !ok {
				byName[g.ID] = g
			}
		}
	}
	out := make([]RefResolution, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		g, ok := byName[name]
		if !ok {
			out = append(out, RefResolution{Name: name, Status: StatusGroupMissing})
			continue
		}
		if !kinds.Allows(g.Kind) {
			out = append(out, RefResolution{Name: name, Status: StatusWrongKind, Kind: g.Kind})
			continue
		}
		items := NormalizeItems(g.Kind, g.Items)
		out = append(out, RefResolution{
			Name:        name,
			Status:      StatusResolved,
			Kind:        g.Kind,
			Members:     items,
			MemberCount: len(items),
		})
	}
	return out
}

// CheckRefs 校验一组引用：未知分组、类型不对、空分组都报错。
//
// 空分组单独报错是必要的：一条「源地址＝某分组」的 ACL 如果分组成员被清空，
// 展开后这条规则就没有源条件了，等于把「只拦这 20 个网段」放宽成「拦所有人」。
// 显式拒绝，让管理员自己决定是删规则还是补成员。
func CheckRefs(groups []Group, names []string, kinds KindSet) error {
	for _, r := range ResolveRefs(groups, names, kinds) {
		if err := r.Err(); err != nil {
			return err
		}
		if r.MemberCount == 0 {
			return fmt.Errorf("分组 %q 是空的：展开后规则会失去筛选条件，请先给分组添加成员", r.Name)
		}
	}
	return nil
}

// ValidateRefNames 校验引用的写法：名字非空、不超长、不重复。
//
// 是否存在、类型对不对不在这里查——那需要分组表。分成两步是为了让
// handler 在没有分组表的时候也能给出明确的 422。
func ValidateRefNames(names []string, side string) error {
	seen := make(map[string]bool, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			return fmt.Errorf("%s 里有空分组名", side)
		}
		if n := len([]rune(name)); n > MaxNameLen {
			return fmt.Errorf("%s 分组名 %q 长度 %d 超过上限 %d", side, name, n, MaxNameLen)
		}
		if seen[name] {
			return fmt.Errorf("%s 重复引用分组 %q", side, name)
		}
		seen[name] = true
	}
	return nil
}

// CollectRefs 把多组 Ref 里的分组名合并去重，返回「名字 → 引用方」的映射。
//
// 反向引用检查（删分组前）需要知道「还被谁用着」，只返回名字不够——
// 错误信息要能说清楚是 ACL 还是限速，否则 20 个分组被拦下来时管理员
// 不知道去哪个页面改。
func CollectRefs(refs ...Ref) map[string][]string {
	out := make(map[string][]string, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, r := range refs {
		for _, raw := range r.Names {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			key := r.Owner + "\x00" + name
			if seen[key] {
				continue
			}
			seen[key] = true
			out[name] = append(out[name], r.Owner)
		}
	}
	return out
}
