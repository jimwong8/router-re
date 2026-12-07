package qos

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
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

// isIPv6Selector 判定一个 (kind,value) 是否应按 IPv6 渲染。
// - kind == "ip6" → 是
// - kind == "ip" 且 value 实际是 v6 地址 → 是（防御旧数据）
// - 其它 → 否
func isIPv6Selector(kind, val string) bool {
	if kind == "ip6" {
		return true
	}
	if kind == "ip" {
		if ip := net.ParseIP(val); ip != nil && ip.To4() == nil {
			return true
		}
	}
	return false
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
	case "ip6":
		// 接受单个 IPv6 地址或 IPv6 CIDR；非法给中文错误。
		if a, err := netip.ParseAddr(val); err == nil {
			if !a.Is6() {
				return "", "", fmt.Errorf("invalid IPv6 address %q: 不是 IPv6 地址", val)
			}
		} else if p, err := netip.ParsePrefix(val); err == nil {
			if !p.Addr().Is6() {
				return "", "", fmt.Errorf("invalid IPv6 CIDR %q: 不是 IPv6 前缀", val)
			}
		} else {
			return "", "", fmt.Errorf("invalid IPv6 %q: 既不是合法 IPv6 地址也不是 CIDR", val)
		}
	case "mac":
		if _, e := net.ParseMAC(val); e != nil {
			return "", "", fmt.Errorf("invalid MAC %q: %v", val, e)
		}
	default:
		return "", "", fmt.Errorf("invalid selector kind %q: must be \"ip\", \"ip6\" or \"mac\"", kind)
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
	// 上传限速当前不受支持：RenderClientTcCommands 只对 download class 下发
	// tc 规则，这里若继续给上传流量打 mark，只会让运维以为限速已生效。
	// 拒绝在渲染入口，保证 API 不会拿到"看起来成功"的配置。
	for _, lim := range limits {
		if lim.UploadKbps > 0 {
			return "", fmt.Errorf("upload_kbps 不受支持：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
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
		} else if isIPv6Selector(kind, val) {
			b.WriteString(fmt.Sprintf("    ip6 saddr %s meta mark set %#x\n", val, mark))
		} else {
			b.WriteString(fmt.Sprintf("    ip saddr %s meta mark set %#x\n", val, mark))
		}
	}
	b.WriteString("  }\n")

	b.WriteString("}\n")
	return b.String(), nil
}

const (
	// ClassIDLo/ClassIDHi 是终端限速（per-client）独占的叶类编号区间。
	// 1:1 是两套限速共用的**根类**（EnsureRootQdisc 建的），永久占用；
	// 因此终端限速的叶类从 1:2 起，1:2-1:127 归终端限速，1:128-1:199 归
	// 应用端口规则，1:200-1:255 归应用限速（internal/htb）。
	ClassIDLo = 2
	ClassIDHi = 127
)

// ClassID 返回第 i 条 per-client 规则在根 qdisc（handle 1:）下的类号。
// 超出 1:1-1:127 直接报错，而不是溢出到应用限速的区间里去清别人的类。
func ClassID(i int) (int, error) {
	id := ClassIDLo + i
	if i < 0 || id > ClassIDHi {
		return 0, fmt.Errorf("终端限速最多 %d 条（类 1:%d-1:%d），当前索引 %d", ClassIDHi-ClassIDLo+1, ClassIDLo, ClassIDHi, i)
	}
	return id, nil
}

// ParseClientClassIDs 从 `tc class show dev <iface>` 解析出 1:1-1:127 区间内的类号。
func ParseClientClassIDs(out string) []int {
	ids := []int{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 || fields[0] != "class" {
			continue
		}
		for _, f := range fields[2:] {
			if !strings.HasPrefix(f, "1:") {
				continue
			}
			id, err := strconv.Atoi(strings.TrimPrefix(f, "1:"))
			if err != nil {
				continue
			}
			if id >= ClassIDLo && id <= ClassIDHi {
				ids = append(ids, id)
				break
			}
		}
	}
	return ids
}

// ParseRootQdisc 从 `tc qdisc show dev <iface>` 里认出根 qdisc：返回 (kind, handle)。
// 根行带 `root` 且不带 `parent`；没有根行返回 ("", "")。
func ParseRootQdisc(out string) (kind, handle string) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 || fields[0] != "qdisc" {
			continue
		}
		isRoot, isParent := false, false
		for _, f := range fields[2:] {
			switch f {
			case "root":
				isRoot = true
			case "parent":
				isParent = true
			}
		}
		if isRoot && !isParent {
			return fields[1], fields[2]
		}
	}
	return "", ""
}

// isOwnHTBRoot 判断根 qdisc 是不是本系统的 handle 1: htb。
func isOwnHTBRoot(kind, handle string) bool {
	return handle == "1:" && kind == "htb"
}

// EnsureRootQdisc 保证接口上存在本系统的根 qdisc（handle 1: htb），并让根类
// 1:1 的速率与 rootMbit 一致；根 qdisc 已经存在时**不做任何拆建**。
//
// 这是两套限速共用根 qdisc 的唯一入口：
//   - 不存在（内核返回 noqueue 占位 / 读取无结果）：`tc qdisc add ... root htb`。
//   - 是别人的（fq_codel、cake、别人建的 htb 2:）：拒绝，不静默删。
//   - 已经是本系统的 htb：只 replace 根类 1:1，叶子类一个都不动。
//
// 为什么不能用 `tc qdisc replace ... root htb`：真机（iproute2 6.15）只在根
// qdisc 不存在时建得起来，第二次直接报 "Change operation not supported by
// specified qdisc"。所以"存在就不动"只能先 show 再判断 —— 以前两套代码各自
// `del root + add`，后配的会静默清空先配的，就是这个函数要收口的原因。
func EnsureRootQdisc(r execx.Runner, iface string, rootMbit float64) (created bool, detail string, err error) {
	if err := validateIface(iface); err != nil {
		return false, "", err
	}
	if rootMbit <= 0 {
		return false, "", fmt.Errorf("root rate must be > 0, got %g", rootMbit)
	}
	out, e := r.Run("tc", "qdisc", "show", "dev", iface)
	kind, handle := "", ""
	if e == nil {
		kind, handle = ParseRootQdisc(out)
	} else if !strings.Contains(strings.ToLower(e.Error()), "device") &&
		!strings.Contains(strings.ToLower(e.Error()), "no such file") {
		return false, "", fmt.Errorf("tc qdisc show dev %s → %v", iface, e)
	}
	switch {
	case isOwnHTBRoot(kind, handle):
		// 复用：不建、不删。
	case kind == "" || kind == "noqueue":
		// 没有真正的根 qdisc：建一个。类还没建，default 先指 1（之后随类生效）。
		if _, e := r.Run("tc", "qdisc", "add", "dev", iface, "root", "handle", "1:",
			"htb", "default", strconv.Itoa(ClassIDLo)); e != nil {
			return false, "", fmt.Errorf("tc qdisc add dev %s root handle 1: htb → %v", iface, e)
		}
		created = true
	default:
		return false, "", fmt.Errorf("%s: 根 qdisc %s %s 已存在且不是本系统的 handle 1: htb，"+
			"不自动拆除（会清空别人建的队列）；请先人工处理该接口的根 qdisc", iface, kind, handle)
	}
	// 根类（HTB 要求根下有一个 class 才能挂叶子类）：replace 幂等。
	if _, e := r.Run("tc", "class", "replace", "dev", iface, "parent", "1:",
		"classid", "1:1", "htb", "rate", fmt.Sprintf("%gmbit", rootMbit)); e != nil {
		return created, "", fmt.Errorf("tc class replace dev %s classid 1:1 → %v", iface, e)
	}
	verb := "reused"
	if created {
		verb = "created"
	}
	return created, fmt.Sprintf("%s: root qdisc (1: htb, %gmbit) %s", iface, rootMbit, verb), nil
}

// RenderClientTcCommands 生成 per-client 的 tc HTB 整形命令。
//
// 不再包含任何 `tc qdisc ... root` 命令 —— 根 qdisc 的建立/拆除只由
// EnsureRootQdisc 负责。以前这里 `del root + add`，用户先配应用限速再配终端
// 限速，应用的类会被整棵树删掉，两边界面却都显示"已配置"。
//
// 每条 ClientLimit 生成（针对 Download 方向）：
//  1. tc class replace dev <dev> parent 1:1 classid 1:<i+1> htb rate <down>kbit（类号 1:1-1:127）
//  2. tc filter replace dev <dev> parent 1: protocol ip handle <mark>/<mask> fw flowid 1:<i+1>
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
			return nil, fmt.Errorf("upload_kbps 不受支持：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
		}
	}
	cmds := make([]string, 0, len(limits)*2)
	for i, lim := range limits {
		kind, val, err := ParseSelector(lim.Selector)
		if err != nil {
			return nil, err
		}
		if lim.DownloadKbps <= 0 {
			continue // 只对 downloadKbps > 0 的下发下行类
		}
		classID, err := ClassID(i)
		if err != nil {
			return nil, err
		}
		// 下载类：parent 是根类 1:1（不是根 qdisc），与应用限速的类是兄弟。
		cmds = append(cmds,
			fmt.Sprintf("tc class replace dev %s parent 1:1 classid 1:%d htb rate %dkbit", dev, classID, lim.DownloadKbps),
		)
		mark, err := clientMark(i)
		if err != nil {
			return nil, err
		}
		proto := "ip"
		if isIPv6Selector(kind, val) {
			proto = "ipv6"
		}
		cmds = append(cmds,
			fmt.Sprintf("tc filter replace dev %s parent 1: protocol %s pref %d handle %#x/%#x fw flowid 1:%d", dev, proto, classID, mark, dpi.MarkMask, classID),
		)
	}
	return cmds, nil
}

// ApplyClientLimits 真实下发 per-client 限速：
//
//  1. nft delete table inet router_client_qos（幂等，忽略"不存在"错误）
//  2. nft -f - 下发 mark 规则（stdin 喂渲染文本）
//  3. EnsureRootQdisc（根 qdisc 不存在才建，存在只对齐根类 1:1 —— 绝不 del root）
//  4. RemoveClientClasses（只删 1:1-1:127，应用限速的 1:200-1:255 一个不碰）
//  5. 逐条执行 RenderClientTcCommands 的类与过滤器
//
// 调用方必须持有 htbMu：与应用限速（htb.Apply）共用同一个根 qdisc，两边的
// "读现状 → 建类" 必须串行，否则会在同一个根下交错建类。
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

// RemoveClientClasses 只删 1:2-1:127 内的类（删类会连带删掉它的 fw filter）。
// 应用限速的 1:200-1:255 不在这个区间，所以永远不会被这里清掉。
//
// 先删过滤器、后删类：HTB 对"仍挂着过滤器"的类拒绝删除（真机上报
// "Error: HTB class in use."），顺序反了第二次保存就会失败在半路。
func RemoveClientClasses(r execx.Runner, dev string) error {
	if err := removeClientFilters(r, dev); err != nil {
		return err
	}
	out, err := r.Run("tc", "class", "show", "dev", dev)
	if err != nil {
		if isNoSuchQdiscErr(err) || strings.Contains(strings.ToLower(err.Error()), "device") {
			return nil
		}
		return fmt.Errorf("tc class show dev %s: %w", dev, err)
	}
	for _, id := range ParseClientClassIDs(out) {
		if _, err := r.Run("tc", "class", "del", "dev", dev, "classid", fmt.Sprintf("1:%d", id)); err != nil {
			if isNoSuchQdiscErr(err) || strings.Contains(strings.ToLower(err.Error()), "no such file") {
				continue
			}
			return fmt.Errorf("tc class del dev %s classid 1:%d: %w", dev, id, err)
		}
	}
	return nil
}

// RemoveClientClassesAndMaybeRoot 是清空终端限速用的完整撤销：删本区间的类，
// 并在根 qdisc 上**再无任何叶子类**时把根也拆掉。
//
// 只删类不拆根会留下 `htb 1: default N`：该接口的排队行为从内核默认的
// fq_codel 变成 HTB，用户"清空所有限速"后期望的是完全恢复原状，而不是
// 换一种队列算法。根上还有别人的类（应用限速 1:128-1:255）就保留根。
//
// 返回 rootRemoved 供接口层如实回报，而不是笼统一个 "removed"。
func RemoveClientClassesAndMaybeRoot(r execx.Runner, dev string) (rootRemoved bool, err error) {
	if err := RemoveClientClasses(r, dev); err != nil {
		return false, err
	}
	out, e := r.Run("tc", "class", "show", "dev", dev)
	if e != nil {
		if isNoSuchQdiscErr(e) || strings.Contains(strings.ToLower(e.Error()), "device") {
			return false, nil
		}
		return false, fmt.Errorf("tc class show dev %s: %w", dev, e)
	}
	for _, id := range parseAnyClassIDs(out) {
		if id > 1 {
			// 还有别人的类（应用限速 1:128-1:255、应用端口 1:128-1:199）—— 保留根。
			return false, nil
		}
	}
	if _, err := r.Run("tc", "qdisc", "del", "dev", dev, "root"); err != nil {
		if isNoSuchQdiscErr(err) || strings.Contains(strings.ToLower(err.Error()), "no such file") {
			return false, nil
		}
		return false, fmt.Errorf("tc qdisc del dev %s root: %w", dev, err)
	}
	return true, nil
}

// parseAnyClassIDs 从 `tc class show` 里取出所有 `class htb 1:<n> ...` 的 n
// （含根类 1:1 与 1:128-1:255 这类别的框架的类）。
func parseAnyClassIDs(out string) []int {
	var ids []int
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "class" {
			continue
		}
		for _, tok := range f[2:] {
			if !strings.HasPrefix(tok, "1:") {
				continue
			}
			if n, err := strconv.Atoi(strings.TrimPrefix(tok, "1:")); err == nil {
				ids = append(ids, n)
				break
			}
		}
	}
	return ids
}

// removeClientFilters 删掉父 1: 上指向 1:2-1:127 的过滤器。
//
// 逐条精确删除（pref + handle + flowid）。不能只按 pref 删：真机实测同一
// prio 下的多条 filter 共享同一个 pref，按 pref 删会连同应用限速的过滤器
// 一起删掉。pref 用类号（见 RenderClientTcCommands），handle 是 fwmark，
// 两者加上 flowid 才能唯一确定一条。
//
// 真机上 `tc filter show` 的 fw 行形如：
//
//	filter protocol ip pref 2 fw chain 0 handle 0x20001/0x200ff classid 1:2
//
// （注意：**classid**，不是 flowid。）
func removeClientFilters(r execx.Runner, dev string) error {
	out, err := r.Run("tc", "filter", "show", "dev", dev, "parent", "1:")
	if err != nil {
		if isNoSuchQdiscErr(err) || strings.Contains(strings.ToLower(err.Error()), "device") {
			return nil
		}
		return fmt.Errorf("tc filter show dev %s: %w", dev, err)
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != "filter" {
			continue
		}
		id, ok := clientFilterMinor(f)
		if !ok || id < ClassIDLo || id > ClassIDHi {
			continue
		}
		pref, handle, proto := "", "", "ip"
		for i, tok := range f {
			if i+1 >= len(f) {
				break
			}
			switch tok {
			case "pref":
				pref = f[i+1]
			case "handle":
				handle = f[i+1]
			case "protocol":
				// 必须按过滤器实际协议删：写死 ip 时 ipv6 过滤器删不掉，
				// 且下面对 cannot find 的吞错会把失败完全藏起来，类删除随即报
				// 「HTB class in use」。这是 IPv6 限速下发后无法更新/清空的真根因。
				proto = f[i+1]
			}
		}
		if pref == "" || handle == "" {
			return fmt.Errorf("%s: 终端限速过滤器 1:%d 缺少 pref/handle，无法精确删除（%q）", dev, id, strings.TrimSpace(line))
		}
		if _, err := r.Run("tc", "filter", "del", "dev", dev, "parent", "1:", "protocol", proto,
			"pref", pref, "handle", handle, "fw", "flowid", fmt.Sprintf("1:%d", id)); err != nil {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "no such file") || strings.Contains(msg, "not found") ||
				strings.Contains(msg, "cannot find") {
				continue
			}
			return fmt.Errorf("tc filter del dev %s pref %s handle %s: %w", dev, pref, handle, err)
		}
	}
	return nil
}

// clientFilterMinor 从一行 `tc filter show` 取出它指向的类号。
func clientFilterMinor(fields []string) (int, bool) {
	for i, tok := range fields {
		if tok != "classid" && tok != "flowid" {
			continue
		}
		if i+1 >= len(fields) {
			return 0, false
		}
		val := fields[i+1]
		if !strings.HasPrefix(val, "1:") {
			return 0, false
		}
		if id, err := strconv.Atoi(strings.TrimPrefix(val, "1:")); err == nil {
			return id, true
		}
	}
	return 0, false
}

// clientRootMbit 推导根 qdisc 的速率：取所有下行限速之和，最低 100mbit。
//
// 根类 1:1 的速率是整棵树的带宽池。若取单条规则的速率，多终端叠加后
// ceil 会被根卡死；若写死一个值，又和用户看到的配置无关。相加是保守上界：
// 每台终端各自封顶，整树封顶（即物理带宽）。
func clientRootMbit(limits []ClientLimit) float64 {
	kb := 0
	for _, l := range limits {
		if l.DownloadKbps > 0 {
			kb += l.DownloadKbps
		}
	}
	mbit := float64(kb) / 1000
	if mbit < 100 {
		mbit = 100
	}
	return mbit
}

// classidInCommand 从一条 tc 命令行里取出它写的 classid / flowid 的 minor 号。
func classidInCommand(cmd string) (int, bool) {
	fields := strings.Fields(cmd)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] != "classid" && fields[i] != "flowid" {
			continue
		}
		if !strings.HasPrefix(fields[i+1], "1:") {
			return 0, false
		}
		id, err := strconv.Atoi(strings.TrimPrefix(fields[i+1], "1:"))
		if err != nil {
			return 0, false
		}
		return id, true
	}
	return 0, false
}

func ApplyClientLimits(r execx.Runner, limits []ClientLimit, dev string) error {
	if len(limits) == 0 {
		return fmt.Errorf("no client limits")
	}
	// 上传限速没有实际生效路径：在下发任何 nft/tc 命令前拒绝，
	// 避免"API 返回成功但上传完全不限速"的假象。
	for _, lim := range limits {
		if lim.UploadKbps > 0 {
			return fmt.Errorf("upload_kbps 不受支持：tc 层无对应 class 消费上传 mark（请只用 download_kbps）")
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
	// 3. 根 qdisc：不存在才建（存在则只对齐根类 1:1）。绝不 del root ——
	//    应用限速的类 1:200-1:255 就挂在它下面。
	if _, _, err := EnsureRootQdisc(r, dev, clientRootMbit(limits)); err != nil {
		return fmt.Errorf("root qdisc: %w", err)
	}
	// 4. 只清本区间的类（1:1-1:127）。应用限速的 1:200-1:255 不属于这里。
	if err := RemoveClientClasses(r, dev); err != nil {
		return err
	}
	// 5. 逐条执行 tc 命令（本区间的类 + fw 过滤器）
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
		// 渲染层已保证只含本区间的类号；这里按文本再兜一道，绝不写别人的类。
		if id, ok := classidInCommand(cmd); ok && (id < ClassIDLo || id > ClassIDHi) {
			return fmt.Errorf("refusing to touch class 1:%d outside client range 1:%d-1:%d: %s", id, ClassIDLo, ClassIDHi, cmd)
		}
		if _, err := r.Run(fields[0], fields[1:]...); err != nil {
			return fmt.Errorf("tc 命令 %q 失败: %w", cmd, err)
		}
	}
	return nil
}
