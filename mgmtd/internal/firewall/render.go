package firewall

import (
	"fmt"
	"net"
	"strings"
)

// RenderNftables renders the rule list into a complete nftables ruleset.
// Each chain is declared exactly once (hook attributes + its rules), so the
// output can be applied idempotently after the old table is deleted.
func RenderNftables(rules []Rule) (string, error) {
	var b strings.Builder
	b.WriteString("table inet router {\n")

	// Group rules by chain, preserving first-seen order.
	chainRules := map[string][]Rule{}
	var order []string
	for _, r := range rules {
		ch := r.Chain
		if ch == "" {
			ch = "forward"
		}
		if _, ok := chainRules[ch]; !ok {
			chainRules[ch] = []Rule{}
			order = append(order, ch)
		}
		chainRules[ch] = append(chainRules[ch], r)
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
		for _, r := range chainRules[ch] {
			parts, err := renderMatch(r)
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
func renderMatch(r Rule) ([]string, error) {
	var parts []string

	// 地址校验必须真解析，不能只靠字符集正则：addrRe 的
	// `[0-9A-Fa-f:.]+(/\d+)?` 会放过 192.168.1.999 这种"看起来像地址"的串，
	// 而 nft 拿到它会直接报错，或者更糟——被上游当成别的东西。
	if r.Src != "" {
		if err := checkAddr(r.Src); err != nil {
			return nil, fmt.Errorf("源地址 %q: %w", r.Src, err)
		}
		parts = append(parts, fmt.Sprintf("ip saddr %s", r.Src))
	}
	if r.Dst != "" {
		if err := checkAddr(r.Dst); err != nil {
			return nil, fmt.Errorf("目标地址 %q: %w", r.Dst, err)
		}
		parts = append(parts, fmt.Sprintf("ip daddr %s", r.Dst))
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
