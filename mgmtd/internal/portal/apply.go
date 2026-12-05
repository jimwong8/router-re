package portal

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// RenderNft generates nftables text for the portal authorization rules.
// The output is designed to be piped via nft -f -.
func RenderNft(clients []Client, portalPort int) string {
	var b strings.Builder
	// NOTE: never emit `flush ruleset` here. Apply() already deletes only
	// `table inet portal`; a full flush would wipe every other table on the
	// box (firewall, dpi, client-qos) and take the router's ruleset offline.
	// 先把合法 MAC 收集齐，再决定要不要写 elements 行。
	//
	// nft 不接受空集合字面量：`elements = { }` 直接报
	// "syntax error, unexpected '}'"。全集为空是正常状态（所有人都撤销了），
	// 但那样生成的规则会让整个 -f 失败，结果是**撤销了却不生效**——
	// 设备还在放行名单里。
	//
	// 正确写法是空集合时整行省略。实测：
	//   elements = {  }      → Error: syntax error
	//   （不写 elements 行） → ok
	var macs []string
	for _, c := range clients {
		if !c.Authorized {
			continue
		}
		// 渲染层兜底：NormalizeMAC 只做小写+去空白，不做格式校验。
		// 原样拼进 elements = { ... } 后，一个带 "\n}" 的 MAC 就能提前闭合
		// 集合并追加任意 nft 规则。这里用 ParseMAC 规整成标准形态，
		// 解析失败的直接跳过。
		parsed, err := net.ParseMAC(NormalizeMAC(c.MAC))
		if err != nil {
			continue
		}
		macs = append(macs, parsed.String())
	}

	b.WriteString("table inet portal {\n")
	b.WriteString("\tset authorized {\n")
	b.WriteString("\t\ttype ether_addr;\n")
	if len(macs) > 0 {
		b.WriteString("\t\telements = { ")
		b.WriteString(strings.Join(macs, ", "))
		b.WriteString(" }\n")
	}
	b.WriteString("\t}\n")
	b.WriteString("\tchain forward {\n")
	b.WriteString("\t\ttype filter hook forward priority filter;\n")
	b.WriteString("\t\tether saddr @authorized accept\n")
	b.WriteString("\t\tudp dport 53 accept\n")
	b.WriteString(fmt.Sprintf("\t\ttcp dport %d accept\n", portalPort))
	b.WriteString("\t\tip protocol icmp accept\n")
	b.WriteString("\t\tdrop\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return b.String()
}

// Apply writes portal nft rules to the host nftables subsystem.
//
// 用**单个 nft 事务**完成"删旧表 + 建新表"，而不是两次独立调用。
//
// 原来是这样：
//
//	r.Run(nft, "delete", "table", "inet", "portal")
//	r.RunWithInput(RenderNft(...), nft, "-f", "-")
//
// 两条命令之间 portal 表不存在，几十毫秒的窗口里：已认证的客户端被断网，
// 未认证的客户端可能正好溜过去。改个授权就要全网闪断一次，不该这样。
//
// iKuai 那套用 ipset 只改集合不动规则表，天然没有这个窗口；
// nft 这边靠单事务达到同样的效果——整个 -f 文件是一条 netlink 事务，
// 中间状态对外不可见。
func Apply(r execx.Runner, clients []Client, portalPort int) error {
	ip, err := execx.Lookup("nft")
	if err != nil {
		return fmt.Errorf("nft command not found: %w", err)
	}
	// RenderNft 的输出已经带 `table inet portal` + `delete table inet portal`
	// 前缀，一起走 -f - 就是原子的。
	_, err = r.RunWithInput(renderNftTransaction(clients, portalPort), ip, "-f", "-")
	if err != nil {
		return fmt.Errorf("nft apply failed: %w", err)
	}
	return nil
}

// renderNftTransaction 在 RenderNft 前面补上"声明存在 + 删除"两条，
// 使整段成为一个可重复执行、无中间状态的原子事务。
//
// 第一行 `table inet portal` 的作用是保证删除时表一定存在：
// 直接 delete 一个不存在的表，nft 会报错并让整个文件失败，
// 那样首次应用就永远失败。
func renderNftTransaction(clients []Client, portalPort int) string {
	return "table inet portal\ndelete table inet portal\n" + RenderNft(clients, portalPort)
}

// Remove 卸载认证页的 nft 表。
//
// 用途：portal 关闭时调用。RenderNft 的 forward 链末尾是无条件 drop，
// 所以只要这张表还在，未列入白名单的 LAN 客户端就发不出任何包。关闭
// portal 而不摘表，等于把整个局域网锁死——而且没有 portal 服务在跑，
// 用户连认证页都打不开，只能进控制台救。
//
// 表不存在时不算错误：这正是"本来就没装"的正常状态。
func Remove(r execx.Runner) error {
	ip, err := execx.Lookup("nft")
	if err != nil {
		return fmt.Errorf("nft command not found: %w", err)
	}
	// 先声明再删除，避免表不存在时整条命令失败（与 apply 同理）。
	_, err = r.RunWithInput("table inet portal\ndelete table inet portal\n", ip, "-f", "-")
	if err != nil {
		return fmt.Errorf("nft remove failed: %w", err)
	}
	return nil
}
