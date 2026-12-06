package qos

import (
	"fmt"
	"net"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// per-client 限速的 fwmark 与应用限速共用 dpi 的位域（bit 17 在场 + bit 0-7
// 编号），因为两者挂同一个 egress 根 qdisc，各自需要不同的 class。区分靠
// **编号区间**而不是不同的位：应用占 200-255，per-client 占 1-199。
//
// 曾经用 ClientMarkBase=0x100（bit 8）做区分，但 0x100 不在 MarkMask 里，
// 内核 `skb->mark & mask` 会把它抹掉，两条链的过滤器塌成同一个 id。
const (
	// ClientMarkMax 是 per-client 规则数上限。编号 1-127 留给客户端，
	// 128-199 给 app_ports（dpiflow），200-255 给应用限速（dpi.markAppLo），不重叠。
	ClientMarkMax = 127
)

// clientMark 计算第 i 条 per-client 规则的 fwmark。
//
// 编号从 1 起（0 留给"未打标"），落在 bit 0-7。与 dpi.MarkForApp 的
// 编号区间 [200,255] 互不相交，因此同一个 mark 不会同时代表"某个应用"
// 和"某个终端"。超出范围返回错误，而不是静默生成一个匹配不上的过滤器。
func clientMark(i int) (int, error) {
	if i < 0 || i+1 > ClientMarkMax {
		return 0, fmt.Errorf("per-client 限速最多 %d 条，当前索引 %d", ClientMarkMax, i)
	}
	// 用 MarkBase 组合编号，不用 MarkMask：MarkMask 含 0xFF，或上去会让
	// 编号消失（0x200ff|1 == 0x200ff|2），所有规则塌成同一个 id。
	return dpi.MarkBase | (i + 1), nil
}

// ClientLimit 描述对单个 IP 或 MAC 的上/下行速率限制。
//
// Groups 是对 netgroup 分组的引用（按组名），展开后每个成员得到同速率的
// 一条 mark + 一条 tc class。存组名而不是展开结果：改组后重新提交就生效，
// 而落盘展开结果会让「这个类是从哪来的」无从追查（见 portmap.Policy 同款理由）。
//
// Selector 与 Groups 可以同时为空吗？不行：Rules() 在 Selector 为空时会把
// 每个分组成员包成 `ip:...`/`mac:...` 选择器；两者都空则这条规则没有任何
// 匹配对象，校验阶段直接拒绝。
type ClientLimit struct {
	Selector     string   `json:"selector"`         // "ip:1.2.3.4" 或 "mac:aa:bb:cc:dd:ee:ff"，可为空（纯分组规则）
	Groups       []string `json:"groups,omitempty"` // IP / MAC 分组名，可空
	UploadKbps   int      `json:"upload_kbps"`      // 上传限速（kbps），<=0 表示不限制
	DownloadKbps int      `json:"download_kbps"`    // 下载限速（kbps），<=0 表示不限制
	Comment      string   `json:"comment"`          // 备注
}

// GroupKinds 是终端限速允许引用的分组类型：IP 分组与 MAC 分组都能落到
// `ip saddr` / `ether saddr` 打 mark；终端分组是混合条目，不能保证可匹配。
var GroupKinds = netgroup.IPOrMAC

// Rules 把一条 ClientLimit 展开成「下游真正认识的那一组」ClientLimit：
// Selector 保留原值，Groups 展开后每个成员追加一个 Selector。
//
// 返回的是副本，不改原规则——原规则要原样落盘（组名才是身份）。
// 不在这里分配 mark：mark/classid 由调用方按展开后的索引统一分配，
// 展开函数只管「一条规则 = 哪几个选择器」。
func (c ClientLimit) Rules(groups []netgroup.Group) ([]ClientLimit, error) {
	if len(c.Groups) == 0 {
		return []ClientLimit{c}, nil
	}
	if err := netgroup.CheckRefs(groups, c.Groups, GroupKinds); err != nil {
		return nil, err
	}
	out := make([]ClientLimit, 0, len(c.Groups)+1)
	// 手填 Selector 优先占第一位：它代表「这一条规则自己的目标」，
	// 组展开出来的成员排在后面，两条路径互不覆盖。
	if strings.TrimSpace(c.Selector) != "" {
		out = append(out, ClientLimit{Selector: c.Selector, UploadKbps: c.UploadKbps,
			DownloadKbps: c.DownloadKbps, Comment: c.Comment})
	}
	seen := make(map[string]bool, len(c.Groups))
	for _, rr := range netgroup.ResolveRefs(groups, c.Groups, GroupKinds) {
		if err := rr.Err(); err != nil {
			return nil, err
		}
		for _, m := range rr.Members {
			var sel string
			if rr.Kind == netgroup.KindMAC {
				mac, err := net.ParseMAC(m)
				if err != nil {
					return nil, fmt.Errorf("分组 %q 的 MAC 条目 %q 非法: %v", rr.Name, m, err)
				}
				sel = "mac:" + mac.String()
			} else {
				ip := net.ParseIP(m)
				if ip == nil {
					return nil, fmt.Errorf("分组 %q 的 IP 条目 %q 非法（限速按单个 IP 匹配，不支持 CIDR）", rr.Name, m)
				}
				sel = "ip:" + ip.String()
			}
			// 去重：两个分组里都有同一个 IP 时不该分配两个 mark 抢同一个
			// 地址（后一条永远不命中，但会多占一个 tc class）。
			if seen[sel] {
				continue
			}
			seen[sel] = true
			out = append(out, ClientLimit{Selector: sel, UploadKbps: c.UploadKbps,
				DownloadKbps: c.DownloadKbps, Comment: c.Comment})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("规则没有任何匹配对象：selector 为空且引用的分组展开后为空")
	}
	return out, nil
}

// ExpandLimits 把一批 ClientLimit 按分组表展开，供渲染与下发共用。
//
// 一条限速规则引用 20 个成员的组，就变成 20 条单选择器规则（各自一个 mark
// 与 tc class）。为什么不用 nft 集合 + 一个 mark：tc 的 fw filter 只认
// skb mark，mark 是唯一的下游钥匙；一个 mark 对应一个 class，所有成员共用一个
// mark 就只能共用一条 class —— 实际上这正是「整组限速」的正确含义，但当前
// tc 渲染按索引分配 classid，共用 mark 会把 mark 与类号的对应关系弄乱。
// 逐成员分配是保守且可验证的做法（界面上能直接看到每个 IP 的速率）。
//
// 展开条数有硬上限：per-client mark 的编号位只有 8 位（见 qos.clientMark），
// 最多 254 条。分组把条数放大到几百条时必须在入口拒绝——否则渲染层会报一个
// 「最多 254 条」的错，管理员却只配了一条规则，完全对不上号。
func ExpandLimits(limits []ClientLimit, groups []netgroup.Group) ([]ClientLimit, error) {
	const maxExpanded = 254
	out := make([]ClientLimit, 0, len(limits))
	for i, lim := range limits {
		expanded, err := lim.Rules(groups)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条限速规则: %w", i+1, err)
		}
		if len(out)+len(expanded) > maxExpanded {
			return nil, fmt.Errorf("展开后共 %d 条限速规则，超过上限 %d 条（第 %d 条规则引用的分组太大，请拆小）",
				len(out)+len(expanded), maxExpanded, i+1)
		}
		out = append(out, expanded...)
	}
	return out, nil
}

// GroupRefs 返回限速列表里引用到的全部分组名（去重）。
func GroupRefs(limits []ClientLimit) []string {
	seen := make(map[string]bool)
	var out []string
	for _, l := range limits {
		for _, raw := range l.Groups {
			name := strings.TrimSpace(raw)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// ParseSelector 校验并拆分解 Selector 为 (kind, value)。
// kind 为 "ip" 或 "mac"，value 为去掉前缀后的真实值。
func ParseSelector(s string) (kind, value string, err error) {
	s = strings.TrimSpace(s)
	kind, val, ok := strings.Cut(s, ":")
	if !ok {
		return "", "", fmt.Errorf("invalid selector %q: expected \"ip:1.2.3.4\" or \"mac:aa:bb:cc:dd:ee:ff\"", s)
	}
	val = strings.TrimSpace(val)
	switch kind {
	case "ip":
		if ip := net.ParseIP(val); ip == nil {
			return "", "", fmt.Errorf("invalid IP %q", val)
		}
	case "mac":
		if _, e := net.ParseMAC(val); e != nil {
			return "", "", fmt.Errorf("invalid MAC %q: %v", val, e)
		}
	default:
		return "", "", fmt.Errorf("invalid selector kind %q: must be \"ip\" or \"mac\"", kind)
	}
	return kind, val, nil
}

// RenderClientMarkNft 生成 per-client mark 的 nftables 规则文本。
//
// 生成 table inet router_client_qos，含两个 chain：
//   - mark_prerouting  (hook prerouting,  priority mangle)：按 ip saddr / ether saddr 匹配并打 mark
//   - mark_postrouting (hook postrouting, priority mangle)：按 ip daddr / ether daddr 匹配并打 mark（上传方向）
//
// 每条 limit 分配一个 mark = MarkBase | (i+1)，编号区间 1-199。
func RenderClientMarkNft(limits []ClientLimit) (string, error) {
	if len(limits) == 0 {
		return "", fmt.Errorf("no client limits")
	}
	// 上传限速尚未实现：RenderClientTcCommands 只对 download class 下发
	// tc 规则，这里若继续给上传流量打 mark，只会让运维以为限速已生效。
	// 拒绝在渲染入口，保证 API 不会拿到"看起来成功"的配置。
	for _, lim := range limits {
		if lim.UploadKbps > 0 {
			return "", fmt.Errorf("upload_kbps 尚未实现：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
		}
	}
	var b strings.Builder
	b.WriteString("table inet router_client_qos {\n")

	// prerouting chain：匹配下行（download），按 IP 源地址或 MAC 源地址
	b.WriteString("  chain mark_prerouting {\n")
	b.WriteString("    type filter hook prerouting priority mangle; policy accept;\n")
	for i, lim := range limits {
		kind, val, err := ParseSelector(lim.Selector)
		if err != nil {
			return "", err
		}
		if lim.DownloadKbps <= 0 {
			continue
		}
		// per-client mark：低 8 位编号必须从 1 起，和 dpi.MarkForApp 的默认
		// 编号 0xff（251）区分开；同时带上 DPI 位域，egress 的 fw 与本包
		// skb->mark 用同一个值，两条链不会互相抢流。
		mark, err := clientMark(i)
		if err != nil {
			return "", err
		}
		if kind == "mac" {
			b.WriteString(fmt.Sprintf("    ether saddr %s meta mark set %#x\n", val, mark))
		} else {
			b.WriteString(fmt.Sprintf("    ip saddr %s meta mark set %#x\n", val, mark))
		}
	}
	b.WriteString("  }\n")

	b.WriteString("}\n")
	return b.String(), nil
}

// RenderClientTcCommands 生成 per-client 的 tc HTB 整形命令。
//
// 每个 ClientLimit 生成 4 条命令（针对 Download 方向）：
//  1. tc qdisc replace dev <dev> root handle 1: htb default 9999（幂等重建根qdisc）
//  2. tc class replace dev <dev> parent 1: classid 1:<i+1> htb rate <down>kbit（每客户端一个下行类）
//  3. tc filter replace dev <dev> parent 1: protocol ip handle <mark> fw classid 1:<i+1>（按 mark 分流）
//
// 注意：本实现只做 download 方向（htb 挂在 root，match fw mark 到下行类）。
// Upload 方向需要 ifb 把 wan ingress 镜像到虚拟接口；多 WAN 下 ifb 只有一个
// 重定向点，无法可靠分流，所以当前明确拒绝 UploadKbps>0，而不是静默忽略。
func RenderClientTcCommands(limits []ClientLimit, dev string) ([]string, error) {
	if dev == "" {
		dev = "eth0"
	}
	// 渲染层兜底：dev 直接进 tc 命令行，而 ApplyClientLimits 会把每行
	// 按空白切分后 exec —— dev 里的换行等于凭空多出一条被执行的命令。
	// 本包 apply.go 已有同一套 ifaceNameRe，这里再拦一次。
	if err := validateIface(dev); err != nil {
		return nil, err
	}
	if len(limits) == 0 {
		return nil, fmt.Errorf("no client limits")
	}
	// 上传限速没有 tc class 消费 mark：接受它等于"界面显示已设置但完全无效"。
	// 必须在下发任何命令之前拒绝，避免半下发。
	for _, lim := range limits {
		if lim.UploadKbps > 0 {
			return nil, fmt.Errorf("upload_kbps 尚未实现：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
		}
	}
	cmds := make([]string, 0, len(limits)*3+2)
	// 根 qdisc：先 del 再 add。`tc qdisc replace` 在 root 已是 htb 时会报
	// "Change operation not supported by specified qdisc"，而 `add` 在已存在
	// 时报 "Exclusivity flag on, cannot modify" —— 只有 del+add 幂等可靠。
	// del 在不存在时返回非零，调用方需忽略这条命令的错误。
	cmds = append(cmds, fmt.Sprintf("tc qdisc del dev %s root", dev))
	cmds = append(cmds, fmt.Sprintf("tc qdisc add dev %s root handle 1: htb default 9999", dev))
	for i, lim := range limits {
		if _, _, err := ParseSelector(lim.Selector); err != nil {
			return nil, err
		}
		if lim.DownloadKbps <= 0 {
			continue // 只对 downloadKbps > 0 的下发下行类
		}
		classID := i + 1
		// 下载类
		cmds = append(cmds,
			fmt.Sprintf("tc class replace dev %s parent 1: classid 1:%d htb rate %dkbit", dev, classID, lim.DownloadKbps),
		)
		// 按 mark 分流
		mark, err := clientMark(i)
		if err != nil {
			return nil, err
		}
		cmds = append(cmds,
			fmt.Sprintf("tc filter replace dev %s parent 1: protocol ip handle %#x/%#x fw classid 1:%d", dev, mark, dpi.MarkMask, classID),
		)
	}
	return cmds, nil
}

// ApplyClientLimits 真实下发 per-client 限速：
//
//  1. nft delete table inet router_client_qos（幂等，忽略\"不存在\"错误）
//  2. nft -f - 下发 mark 规则（stdin 喂渲染文本）
//  3. 逐条执行 tc 命令
//
// 使用传入的 execx.Runner（测试可注入 FakeRunner 断言命令序列）。
// isNoSuchQdiscErr 判断 tc 报的错是不是"根 qdisc 不存在"。
// 只认这几种措辞，其它（Operation not permitted / Device or resource busy）
// 必须上抛。
func isNoSuchQdiscErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"cannot find qdisc",
		"no such file or directory",
		"cannot delete qdisc with handle of zero",
		"rtnetlink answers: invalid argument",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func ApplyClientLimits(r execx.Runner, limits []ClientLimit, dev string) error {
	if len(limits) == 0 {
		return fmt.Errorf("no client limits")
	}
	// 上传限速没有实际生效路径：在下发任何 nft/tc 命令前拒绝，
	// 避免"API 返回成功但上传完全不限速"的假象。
	for _, lim := range limits {
		if lim.UploadKbps > 0 {
			return fmt.Errorf("upload_kbps 尚未实现：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
		}
	}
	// 1. 幂等删除旧 table（首次不存在时 tc/nft 会返回非零，仅这种情况可忽略）。
	// 不用 `_ = err` 吞掉：其它错误必须显式判定，避免真实故障被静默掩盖。
	if _, err := r.Run("nft", "delete", "table", "inet", "router_client_qos"); err != nil {
		msg := strings.ToLower(err.Error())
		if !strings.Contains(msg, "no such file") &&
			!strings.Contains(msg, "does not exist") &&
			!strings.Contains(msg, "no such table") {
			return fmt.Errorf("nft delete table: %w", err)
		}
	}
	// 2. 下发 mark 规则
	markNft, err := RenderClientMarkNft(limits)
	if err != nil {
		return err
	}
	if _, err := r.RunWithInput(markNft, "nft", "-f", "-"); err != nil {
		return fmt.Errorf("nft -f - (mark rules): %w", err)
	}
	// 3. 逐条执行 tc 命令
	tcCmds, err := RenderClientTcCommands(limits, dev)
	if err != nil {
		return err
	}
	for _, cmd := range tcCmds {
		fields := strings.Fields(cmd)
		if len(fields) == 0 {
			continue
		}
		// 执行侧白名单：渲染文本只有 tc 命令，其余形态一律拒绝。
		if fields[0] != "tc" {
			return fmt.Errorf("refusing to execute unexpected line %q", cmd)
		}
		if _, err := r.Run(fields[0], fields[1:]...); err != nil {
			// `tc qdisc del` 在根 qdisc 不存在时返回非零，这是新接口上的
			// 正常情况，不该中断后续命令。但只有这一种情况能忽略：
			// 权限不足、设备忙必须报出来，否则会失败在后面更难懂的地方。
			if strings.Contains(cmd, "qdisc del") && isNoSuchQdiscErr(err) {
				continue
			}
			return fmt.Errorf("tc 命令 %q 失败: %w", cmd, err)
		}
	}
	return nil
}
