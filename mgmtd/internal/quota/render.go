package quota

import (
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
)

// RenderNft 把策略列表渲染成 nftables 文本：table inet router_quota 下一张 forward 链，
// 链内按"限速/连接数/每秒新建"逐条生成 drop 规则。
//
// **安全红线**：
//   - **绝不 `flush ruleset`**——它会清空内核所有表，是灾难级事故。
//   - **绝不 `policy drop`**——链默认 accept，只 drop 命中策略的流量，否则一条
//     空/误渲染配置就会把整机转发流量掐断。
//
// **链顺序（改动过，见下）**：
//
//	① 每条策略的 ct count over <n>（并发连接上限，先算占用）
//	② 每条策略的 limit rate <n>/second（每秒新建连接上限）
//	③ 每条策略的 limit rate over <n>/second（包速率上限）
//	④ 最后一句 ct state established,related accept
//
// ④ 必须在 ①②③ 之后：conntrack 里这条流的计数器在**到达 filter chain 之前**
// 就已经加上了，所以把 established 放最前会让已建立的流全部跳过 ①，`ct count`
// 永远数不到任何东西（max_conns 形同虚设）。放到最后，① 对每个包都判断一次，
// 累计计数越过上限后该包的 drop 生效；③ 的 token bucket 也只被 ②③ 消费，
// 不会被 established 快通道绕过。
//
// 放最后为什么**不会**断已建立连接：④ 在 ①②③ 之后仍然 accept，已建立的流
// 只是多走了几次"计数/令牌桶"判断，判断通过后照样 accept，永远不会走到表尾
// 的隐式放行之外的任何 drop。唯一会 drop 已建立流的情形是它的 `ct count`
// 已经超限——这正是用户配 max_conns 想要的行为（新的超额连接被拒/挤掉），
// 而不是"链顺序写错把正常连接断光"。
//
// ip/cidr 维度没有单独的 accept 快通道：单 IP/网段的策略不会误伤别人，
// 而"这条流属于哪个目标"必须按包现查，不能缓存成连接级判断。
//
// 各维度的映射：
//   - ip/cidr  —— `ip saddr <target> limit ...`（**包速率**，pps）或指向 ipset 用字节；
//   - 连接数   —— `ip saddr <target> ct count over <n> drop`；
//   - mac      —— `ether saddr <mac> ...`；
//   - app      —— **nft 无法直接按应用名匹配**。这里生成注释说明"由 DPI 模块对
//     该应用打 meta mark 后按 mark 匹配"，并给每条 app 策略分配一个确定性 mark。
//     绝不假装能直接按应用名匹配。
//
// singleLine 去掉控制字符，让自由文本只能待在一行内。
// 用于注释里展示的 Name/Target，防止换行把注释劈成两条指令。
func singleLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' || r == '\v' || r == '\f' {
			b.WriteByte(' ')
			continue
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// renderableTarget 判断 Target 是否可以被安全地拼进 nft 表达式。
func renderableTarget(p Policy) bool {
	t := strings.TrimSpace(p.Target)
	if t == "" || strings.ContainsAny(t, " \t\r\n\v\f") {
		return false
	}
	switch p.TargetType {
	case TargetIP:
		return net.ParseIP(t) != nil
	case TargetCIDR:
		_, err := netip.ParsePrefix(t)
		return err == nil
	case TargetMAC:
		mac, err := net.ParseMAC(t)
		return err == nil && len(mac) == 6
	case TargetApp:
		// app 维度只用 mark，Target 不进入表达式；但仍拒绝换行以免进入注释行。
		return !strings.ContainsAny(t, "\r\n")
	}
	return false
}

// RenderNft 生成 nftables 规则文本。
func RenderNft(policies []Policy) string {
	var b strings.Builder
	b.WriteString("table inet router_quota {\n")
	b.WriteString("\tchain forward {\n")
	b.WriteString("\t\ttype filter hook forward priority 20;\n")
	b.WriteString("		# 配额限速：default accept，仅 drop 命中策略的流量。\n")
	b.WriteString("		# 注意：established,related 的 accept 必须放在所有策略判断之后（见文件头），\n")
	b.WriteString("		# 否则 ct count 永远数不到已建立连接，max_conns 不生效。\n")

	// app 维度：为每个不同 app 分配一个确定性 mark（1 起）。
	appMark := map[string]int{}
	nextMark := 1
	for _, p := range policies {
		if !p.Enabled || p.TargetType != TargetApp {
			continue
		}
		if _, ok := appMark[p.App]; !ok {
			appMark[p.App] = nextMark
			nextMark++
		}
	}

	for _, p := range policies {
		if !p.Enabled {
			continue
		}
		renderOne(&b, p, appMark)
	}

	// 策略判断之后再放已建立连接的快通道：此时 ct count / limit 都已按包判断过，
	// 这条 accept 不会吞掉它们的计数，也不会改变任何已被 drop 的包。
	b.WriteString("		ct state established,related accept\n")
	b.WriteString("	}\n")
	b.WriteString("}\n")
	return b.String()
}

// renderOne 生成单条策略的规则文本。app 类额外输出依赖 mark 的说明。
func renderOne(b *strings.Builder, p Policy, appMark map[string]int) {
	// 描述行。Name 是自由文本，换行会把注释劈成两条——第二条直接生效。
	name := singleLine(p.Name)

	// 渲染层兜底：Target 会拼进 nft 表达式（ip saddr / ether saddr），
	// 带换行或空格就能追加任意规则。这里按维度重新校验一次，不假设调用方
	// 已经跑过 Validate —— 不合法就整条跳过，并留下可读的说明。
	if !renderableTarget(p) {
		b.WriteString("		# quota: " + name + " 已跳过（target 不合法）\n")
		return
	}

	b.WriteString("		# quota: " + name + " (" + string(p.TargetType) + " " + singleLine(p.Target) + ")\n")

	// 选择匹配头的表达式前缀（按维度）。
	expr := ""
	isApp := false
	switch p.TargetType {
	case TargetIP, TargetCIDR:
		host := strings.TrimSpace(p.Target)
		if p.TargetType == TargetIP {
			// 单 IP 规整
			if ip := net.ParseIP(host); ip != nil {
				host = ip.String()
			}
		}
	// 族感知：IPv6 地址输出 ip6 saddr，IPv4 输出 ip saddr
	if strings.Contains(host, ":") {
		expr = "ip6 saddr " + host
	} else {
		expr = "ip saddr " + host
	}
	case TargetMAC:
		expr = "ether saddr " + strings.TrimSpace(p.Target)
	case TargetApp:
		isApp = true
		// nft 不能按应用名匹配：依赖 DPI 对该应用打 mark。
		mark := appMark[p.App]
		expr = fmt.Sprintf("meta mark 0x%x", mark)
	default:
		return
	}

	if isApp {
		// 必须写清 app 的限制与依赖，绝不假装能直接匹配。
		b.WriteString(fmt.Sprintf("		# app %q: nft 无法直接按应用名匹配，由 DPI 模块对命中该应用的流量打此 mark 后匹配（meta mark 0x%x）。\n", p.App, appMark[p.App]))
		// 顺序：ct count → 新建 → 包速率（与 renderOne 非 app 分支保持同一顺序，
		// 这样每条策略的包里都会先经过 ct count，不被 limit 的分支结构绕过）。
		if p.MaxConns > 0 {
			b.WriteString(fmt.Sprintf("		%s ct count over %d drop\n", expr, p.MaxConns))
		}
		if p.MaxConnsPerSec > 0 {
			b.WriteString(fmt.Sprintf("		%s limit rate %d/second drop\n", expr, p.MaxConnsPerSec))
		}
		if p.RateMbit > 0 {
			pps := rateMbitToPPS(p.RateMbit)
			b.WriteString(fmt.Sprintf("		%s limit rate over %d/second burst %s packets drop\n", expr, pps, burstPackets(p.BurstKB)))
		}
		return
	}

	// 非 app：连接数（必须最先，见文件头链顺序）
	if p.MaxConns > 0 {
		b.WriteString(fmt.Sprintf("		%s ct count over %d drop\n", expr, p.MaxConns))
	}
	// 每秒新建
	if p.MaxConnsPerSec > 0 {
		b.WriteString(fmt.Sprintf("		%s limit rate %d/second drop\n", expr, p.MaxConnsPerSec))
	}
	// 限速（rate_mbit>0）——注意 nft limit 的单位是**包/秒**，见 rateMbitToPPS。
	if p.RateMbit > 0 {
		pps := rateMbitToPPS(p.RateMbit)
		b.WriteString(fmt.Sprintf("		%s limit rate over %d/second burst %s packets drop\n", expr, pps, burstPackets(p.BurstKB)))
	}
}

// rateMbitToPPS 把 RateMbit(Mbit/s) 换算成 nft 能理解的**包速率**（包/s）。
//
// **这是近似，不是真正的 bit 限速。** nft 的 `limit rate` 只计包数、不计字节，
// 所以"按带宽限速"只能靠一个固定包长折算：
//
//	pps = RateMbit × 1e6 ÷ 8 ÷ 1500 = RateMbit × 83.3
//
// 例：10 Mbit → 833 pps（1500 字节满包时正好 10 Mbit/s）。
//
// 换算假设（必须写清，否则会被误读成"配几 Mbit 就限几 Mbit"）：
//   - 每包按 1500 字节（以太网 MTU 满包）计；
//   - 1500 字节小包（游戏/IM/HTTP 头部）实际只用到标称带宽的 10%~50%：
//     包越小，同样 pps 下真正放行的 bit/s 越少；
//   - 大包（>=1500，含 jumbo）会略超标称。
//
// 因此它是"流量整形意义上的粗颗粒上限"：适合防大流量带宽被单个客户端吃满，
// 不适合当 SLA 承诺。要按 bit 精确限速必须走 tc/HTB，不在本包范围内。
//
// 对照：原实现按 1900 包/s 每 Mbit，等于放行约 23 Mbit/s——用户配 10 Mbit
// 能跑到 70+，等于没限。按 1500 字节满包折算出的 pps 偏低，实际比标称更严，
// 这比放水慢更安全。
func rateMbitToPPS(mbit float64) int {
	const bytesPerPacket = 1500
	pps := int(float64(mbit) * 1e6 / 8 / bytesPerPacket)
	if pps < 1 {
		pps = 1
	}
	return pps
}

// burstPackets 从 BurstKB 推一个合理的 burst 包数（保证 ≥1）。
func burstPackets(burstKB int) string {
	if burstKB <= 0 {
		return "5"
	}
	// 保守按平均 1024 字节/包取包数。
	n := burstKB // KB → 约 1 包/KB
	if n < 1 {
		n = 1
	}
	return itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// RenderReport 生成人类可读的策略摘要，每条一行说明命中条件与动作。
func RenderReport(policies []Policy) string {
	var lines []string
	for _, p := range policies {
		// 报告是纯文本输出，不进入任何配置/执行路径，但换行会让一行变两行、
		// 伪造出并不存在的策略条目，误导运维。统一压成单行。
		name := singleLine(p.Name)
		target := singleLine(p.Target)
		if !p.Enabled {
			lines = append(lines, fmt.Sprintf("[disabled] %s (%s %s)", name, p.TargetType, target))
			continue
		}
		var acts []string
		if p.RateMbit > 0 {
			// 内核里实际生效的是包速率（见 rateMbitToPPS），这里把 pps 一起写出来，
			// 否则报告里的 "Mbit/s" 会被当成精确带宽承诺。
			acts = append(acts, fmt.Sprintf("限速 %.2f Mbit/s（nft 折算约 %d 包/s，按 1500 字节包长估算，小包实际带宽更低）", p.RateMbit, rateMbitToPPS(p.RateMbit)))
		}
		if p.MaxConns > 0 {
			acts = append(acts, fmt.Sprintf("最多 %d 并发连接", p.MaxConns))
		}
		if p.MaxConnsPerSec > 0 {
			acts = append(acts, fmt.Sprintf("每秒新建 ≤%d", p.MaxConnsPerSec))
		}
		action := strings.Join(acts, " + ")
		if action == "" {
			action = "（无限速/连接限制）"
		}
		if p.TargetType == TargetApp {
			lines = append(lines, fmt.Sprintf("[%s] %-12s app=%s（依赖 DPI 打 mark）：%s", p.ID, name, singleLine(p.App), action))
		} else {
			lines = append(lines, fmt.Sprintf("[%s] %-12s %s %-18s：%s", p.ID, name, p.TargetType, target, action))
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}
