package firewall

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// RenderNftables renders the rule list into a complete nftables ruleset.
// Each chain is declared exactly once (hook attributes + its rules), so the
// output can be applied idempotently after the old table is deleted.
//
// 等价于 RenderNftablesGroups(rules, nil)：规则引用了对象组但没有分组表可展开
// 时报错，而不是静默丢掉匹配条件。
func RenderNftables(rules []Rule) (string, error) {
	return RenderNftablesGroups(rules, nil)
}

// RenderNftablesGroups 渲染带对象组引用的规则集。
//
// 字段里的 `@group:<组名>` 先解析成命名集合（`ip saddr @set` / `ip daddr @set`），
// 集合定义写在表内、chain 之前。任何一条规则的引用解析失败都整体返回错误：
// 半份规则集下发比一条都不下发更难排查，而丢掉组条件会让 accept/drop 的
// 语义完全翻转。不含 `@group:` 的规则渲染行为与改动前一致。
func RenderNftablesGroups(rules []Rule, groups []netgroup.Group) (string, error) {
	setNames, sets, err := resolveGroupFields(rules, groups)
	if err != nil {
		return "", err
	}
	setDefs, err := sets.render()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("table inet router {\n")
	// 集合在 chain 之前定义：nft 要求使用前定义。
	for _, line := range setDefs {
		b.WriteString("  ")
		b.WriteString(line)
		b.WriteString("\n")
	}

	// Group rules by chain, preserving first-seen order.
	// ruleIdx[ch] 记下每条规则在 rules 里的原始下标，渲染时按它取回集合名
	// （chainRules[ch] 里的位置与原始下标不同：同 chain 的规则被聚到一起）。
	chainRules := map[string][]Rule{}
	ruleIdx := map[string][]int{}
	var order []string
	for i, r := range rules {
		ch := r.Chain
		if ch == "" {
			ch = "forward"
		}
		if _, ok := chainRules[ch]; !ok {
			chainRules[ch] = []Rule{}
			order = append(order, ch)
		}
		chainRules[ch] = append(chainRules[ch], r)
		ruleIdx[ch] = append(ruleIdx[ch], i)
	}

	// Always declare the three base chains so the hooks exist even when empty.
	for _, ch := range []string{"input", "forward", "output"} {
		if _, ok := chainRules[ch]; !ok {
			chainRules[ch] = []Rule{}
			order = append(order, ch)
		}
	}

	// 渲染顺序要求：base chains 先声明 → 自定义 chains 声明 → 规则。
	// nft 要求在使用前定义 chain（或至少在同一事务里声明），所以先把三个
	// base chain 全部声明出来，再声明自定义链，最后才渲染各链里的规则。
	baseOrder := []string{"input", "forward", "output"}
	var customOrder []string
	for _, ch := range order {
		isBase := false
		for _, b := range baseOrder {
			if ch == b {
				isBase = true
				break
			}
		}
		if !isBase {
			customOrder = append(customOrder, ch)
		}
	}
	renderOrder := append(append([]string{}, baseOrder...), customOrder...)

	for _, ch := range renderOrder {
		// 链名同样只允许标识符：换行会把 chain 声明拆成两行，后面那段
		// 就成了自由指令（例如 "forward\\nflush ruleset"）。非法链名绝
		// 不能被"跳过继续渲染"，否则会静默丢掉整条链的规则。
		if !chainRe.MatchString(ch) {
			return "", fmt.Errorf("非法链名 %q", ch)
		}
		hook := ""
		switch ch {
		case "input":
			hook = "type filter hook input priority 0; policy accept;"
		case "forward":
			hook = "type filter hook forward priority 0; policy accept;"
		case "output":
			hook = "type filter hook output priority 0; policy accept;"
		}
		if hook == "" {
			// Custom chain: no hook, just a rule list. 不带 hook 的普通 chain。
			b.WriteString(fmt.Sprintf("  chain %s {\n", ch))
		} else {
			b.WriteString(fmt.Sprintf("  chain %s {\n    %s\n", ch, hook))
		}
		for k, r := range chainRules[ch] {
			rs := ruleSets{}
			if ids := ruleIdx[ch]; k < len(ids) && ids[k] < len(setNames) {
				rs = setNames[ids[k]]
			}
			parts, err := renderMatchWithSets(r, rs)
			if err != nil {
				// 非法字段绝不能被"忽略掉条件后继续渲染"。那就是把
				// {src: "写错的地址", action: "drop"} 变成无条件 drop——
				// 规则没消失，反而变宽了，而且面板上看不出差别。
				return "", err
			}
			// jump 规则：渲染成 `jump <target>`，不走 actionAllow 白名单。
			if r.Jump != "" {
				if r.Action != "" && r.Action != "jump" {
					return "", fmt.Errorf("chain %q: action %q 与 jump 字段 %q 冲突（jump 规则的动作应为 jump 或为空）", ch, r.Action, r.Jump)
				}
				cond := ""
				if len(parts) > 0 {
					cond = strings.Join(parts, " ") + " "
				}
				b.WriteString("    " + cond + "jump " + r.Jump + "\n")
				continue
			}
			// 动作必须是白名单里的终结符。否则 "accept\\nflush ruleset" 这类值
			// 会直接写成两行——渲染层不能假设调用方一定先跑过 Validate。
			if !actionAllow[r.Action] {
				return "", fmt.Errorf("不支持的动作 %q（只允许 accept/drop/reject/return/jump）", r.Action)
			}
			cond := ""
			if len(parts) > 0 {
				cond = strings.Join(parts, " ") + " "
			}
			b.WriteString("    " + cond + r.Action + "\n")
		}
		b.WriteString("  }\n")
	}

	b.WriteString("}\n")
	return b.String(), nil
}

// renderMatch builds the match expression for a single rule.
//
// 每个字段都先过白名单：这里是渲染层，不能假设调用方一定跑了 Validate。
// 任何一个值带换行/分号/空格都会让一行规则变成多条指令。
// addrFamily 返回该地址在 nft 里该用的地址族关键字：IPv6 用 "ip6"，其余用 "ip"。
// 之前这里硬编码 "ip saddr"，导致 IPv6 规则在 nft -c 阶段报
// "Address family for hostname not supported"——规则看着合法却永远存不进去。
func addrFamily(v string) string {
	s := strings.TrimSpace(v)
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	if ip := net.ParseIP(s); ip != nil && ip.To4() == nil {
		return "ip6"
	}
	return "ip"
}

// checkAddr 校验一个地址字段：裸 IP 或 CIDR 都要真解析一遍。
func checkAddr(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return fmt.Errorf("为空")
	}
	if strings.Contains(v, "/") {
		if _, _, err := net.ParseCIDR(v); err != nil {
			return fmt.Errorf("不是合法的网段")
		}
		return nil
	}
	if net.ParseIP(v) == nil {
		return fmt.Errorf("不是合法的 IP 地址")
	}
	return nil
}

// renderMatch 生成一条规则的匹配子句。
//
// 任何写错的字段都返回错误，绝不"跳过这个条件继续渲染"。丢弃条件的后果
// 是规则变宽：{src: "写错的地址", action: "drop"} 会变成无条件 drop，
// 把整个转发流量掐掉，而界面上看不出和原来有什么区别。
//
// 等价于 renderMatchWithSets(r, ruleSets{})，但 `@group:` 字段要给出明确错误——
// 否则会被 checkAddr 当成非法地址，文案误导管理员去查地址。
func renderMatch(r Rule) ([]string, error) {
	if netgroup.IsRef(r.Src) || netgroup.IsRef(r.Dst) {
		return nil, fmt.Errorf("规则引用了对象组（src=%q dst=%q）：渲染需要分组表", r.Src, r.Dst)
	}
	return renderMatchWithSets(r, ruleSets{})
}

// renderMatchWithSets 是 renderMatch 的带集合版本：rs.src / rs.dst 非空时用
// `ip saddr @<set>` / `ip daddr @<set>` 替代该字段的字面地址。
//
// 集合优先：resolveGroupFields 已确认该字段是分组引用，同一侧不可能再有字面
// 地址（同一侧写两个 saddr 在 nft 里是 AND 语义，只会得到空集）。
func renderMatchWithSets(r Rule, rs ruleSets) ([]string, error) {
	var parts []string

	// 地址校验必须真解析，不能只靠字符集正则：addrRe 的
	// `[0-9A-Fa-f:.]+(/\d+)?` 会放过 192.168.1.999 这种"看起来像地址"的串，
	// 而 nft 拿到它会直接报错，或者更糟——被上游当成别的东西。
	if rs.src != "" {
		parts = append(parts, "ip saddr @"+rs.src)
	} else if r.Src != "" {
		if netgroup.IsRef(r.Src) {
			return nil, fmt.Errorf("源地址 %q 是分组引用，但调用方未提供分组集合", r.Src)
		}
		if err := checkAddr(r.Src); err != nil {
			return nil, fmt.Errorf("源地址 %q: %w", r.Src, err)
		}
		parts = append(parts, addrFamily(r.Src)+" saddr "+r.Src)
	}
	if rs.dst != "" {
		parts = append(parts, "ip daddr @"+rs.dst)
	} else if r.Dst != "" {
		if netgroup.IsRef(r.Dst) {
			return nil, fmt.Errorf("目标地址 %q 是分组引用，但调用方未提供分组集合", r.Dst)
		}
		if err := checkAddr(r.Dst); err != nil {
			return nil, fmt.Errorf("目标地址 %q: %w", r.Dst, err)
		}
		parts = append(parts, addrFamily(r.Dst)+" daddr "+r.Dst)
	}
	// 同一规则里不能混用 IPv4 与 IPv6：nft 一条语句只能有一个地址族，
	// 混着写会报 "Address family for hostname not supported"（在 apply 阶段才炸，
	// 用户看到的是保存失败但不知道为什么）。这里提前拒绝并说清原因。
	if r.Src != "" && r.Dst != "" && rs.src == "" && rs.dst == "" &&
		addrFamily(r.Src) != addrFamily(r.Dst) {
		return nil, fmt.Errorf("源地址 %q 与目标地址 %q 不是同一地址族，"+
			"nft 单条规则不能混用 IPv4/IPv6，请拆成两条", r.Src, r.Dst)
	}
	if r.Proto != "" {
		proto := strings.ToLower(r.Proto)
		if !protoAllow[proto] {
			return nil, fmt.Errorf("不支持的协议 %q", r.Proto)
		}
		if r.DPort != "" {
			ports, err := ParsePortSet(r.DPort)
			if err != nil {
				return nil, fmt.Errorf("端口 %q: %w", r.DPort, err)
			}
			parts = append(parts, fmt.Sprintf("%s dport %s", proto, renderPortSet(ports)))
		} else {
			parts = append(parts, proto)
		}
	} else if r.DPort != "" {
		// 有端口没协议：nft 语法上不成立，不能把端口条件悄悄丢掉
		// （那会把"只允许 22 端口"变成"允许全部"）。
		return nil, fmt.Errorf("指定了端口 %q 但没有协议", r.DPort)
	}
	return parts, nil
}
