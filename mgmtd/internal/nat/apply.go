package nat

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// NftTable 是本模块独占的 nftables 表名。
//
// 表名用 ip family 且不与系统自带的 `nat` 表冲突：`nft` 自带有一张
// `table ip nat`（docker/incus 建出来，通常含 DOCKER 链）。如果我们也用
// `table ip nat`，`delete table ip nat` 会把别人的表一起删掉，而重建出来
// 的表里没有他们的链——等于顺手破坏了容器网络。
const NftTable = "router_nat"

// nftListArgs 是回读整张表用的参数，和 Apply 里删除/回读保持同一张表。
var nftListArgs = []string{"list", "table", "ip", NftTable}

// Validate 做字段级白名单校验。
//
// RenderNftables 把字段原样拼进 nft 脚本，只靠 `nft -c` 挡不住**语法合法**的
// 注入：DstAddr="10.0.0.5, 1.1.1.1" 拼出来仍是合法 nft，调用方等于能追加任意
// NAT 目标。先把每个字段限制成它本来该是的东西。
func Validate(rules []NATRule) error {
	if len(rules) > 512 {
		return fmt.Errorf("too many NAT rules: %d (max 512)", len(rules))
	}
	for i, r := range rules {
		switch r.Type {
		case "masquerade", "snat", "portforward", "dnat":
		case "":
			return fmt.Errorf("rule %d: type 不能为空（应为 masquerade 或 portforward）", i)
		default:
			return fmt.Errorf("rule %d: 不支持的 type %q（只允许 masquerade / portforward）", i, r.Type)
		}
		if r.Interface != "" && !ifnameRe.MatchString(r.Interface) {
			return fmt.Errorf("rule %d: 非法网卡名 %q", i, r.Interface)
		}
		if r.Proto != "" && !protoAllow[strings.ToLower(r.Proto)] {
			return fmt.Errorf("rule %d: 不支持的协议 %q（只允许 tcp/udp/sctp/udplite/dccp）", i, r.Proto)
		}
		for name, v := range map[string]string{"src_port": r.SrcPort, "dst_port": r.DstPort, "to_port": r.ToPort} {
			if v == "" {
				continue
			}
			if !portRe.MatchString(v) {
				return fmt.Errorf("rule %d: 非法端口 %s=%q（只允许 1-65535 或 a-b）", i, name, v)
			}
			if !portInRange(v) {
				return fmt.Errorf("rule %d: 端口 %s=%q 超出 1-65535", i, name, v)
			}
		}
		// 端口条件必须带协议：`sport 80 masquerade` 在 ip family 里可以解析，
		// 但语义上对 icmp 之类无意义的协议也会命中，属于容易写出的错配。
		if r.SrcPort != "" && r.Proto == "" {
			return fmt.Errorf("rule %d: 指定了 src_port 却没有 proto", i)
		}
		if r.DstPort != "" && r.Proto == "" {
			return fmt.Errorf("rule %d: 指定了 dst_port 却没有 proto", i)
		}
		if isDNAT(r.Type) {
			// dnat 目标必填：空 DstAddr 会渲染成 `tcp dport 80 dnat to`，
			// nft 报 syntax error，整份事务被拒。
			if r.DstAddr == "" {
				return fmt.Errorf("rule %d: portforward/dnat 必须指定 dst_addr（内网目标 IP）", i)
			}
			if net.ParseIP(r.DstAddr) == nil {
				return fmt.Errorf("rule %d: portforward 的 dst_addr %q 不是合法 IP（dnat 目标必须是单个地址）", i, r.DstAddr)
			}
			// 外部端口必填：没有 dport 匹配条件的 dnat 会把**所有**进站流量
			// 转发到内网那台机器（比语法错更危险，且 nft 会接受）。
			if r.DstPort == "" && r.SrcPort == "" {
				return fmt.Errorf("rule %d: portforward 必须指定 dst_port（外部访问端口），否则会把所有进站流量都转发到 %s", i, r.DstAddr)
			}
			if r.Proto == "" {
				return fmt.Errorf("rule %d: portforward 必须指定 proto（tcp/udp）", i)
			}
		} else if r.DstAddr != "" {
			return fmt.Errorf("rule %d: type=%s 是 SNAT 规则，不应带 dst_addr（%q）", i, r.Type, r.DstAddr)
		}
	}
	return nil
}

// isDNAT 判断类型是否走 prerouting/dnat。portforward 是 UI 用的主名，
// dnat 是旧接口/测试里用过的别名，两者语义相同（见 RenderNftables 分支）。
func isDNAT(typ string) bool { return typ == "portforward" || typ == "dnat" }

var (
	ifnameRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,15}$`)
	portRe   = regexp.MustCompile(`^[0-9]{1,5}(-[0-9]{1,5})?$`)
	// NAT 只有这几个协议有端口语义。
	protoAllow = map[string]bool{"tcp": true, "udp": true, "sctp": true, "udplite": true, "dccp": true}
)

func portInRange(v string) bool {
	parts := strings.Split(v, "-")
	if len(parts) == 2 && parts[0] == parts[1] {
		return false // "80-80" 是用户写错了，不是需求
	}
	lo, hi := 0, 0
	for k, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
		if k == 0 {
			lo = n
		} else {
			hi = n
		}
	}
	if len(parts) == 2 && lo >= hi {
		return false
	}
	return true
}

// Apply 校验、原子下发、回读校验三步。
//
// 返回 (true, nft list 回读文本) 表示内核里已经是这份规则；
// 返回 (false, 说明) 表示内核**未改动**或者是回读失败（此时也返回 nft 原始错误）。
func Apply(r execx.Runner, rules []NATRule) (bool, string) {
	if err := Validate(rules); err != nil {
		return false, "校验失败: " + err.Error()
	}
	if r == nil {
		r = execx.DefaultRunner{}
	}

	// delete + create 必须放进同一份脚本、一次 nft -f -。
	//
	// 拆成两条命令的话，两条之间 router_nat 表不存在，prerouting/postrouting
	// 两条钩子链也跟着消失——这段时间所有 DNAT（端口映射）和 SNAT 同时失效，
	// 新建连接全部按原地址出去/进来；而且第二条命令失败时旧表已经没了，等于
	// 把 NAT 静默清空。nft -f 把整个文件当一条 netlink 事务提交，表内容只在
	// 事务提交那一刻整体替换，中间不存在"表已被删、新表还没建"的对外状态。
	//
	// 首行 `table ip router_nat` 的作用是让 delete 有东西可删：表不存在时
	// 裸 delete 会报错并让整个文件失败，那样首次应用永远失败。先声明（已存在
	// 时是无害的重复声明）再删除，两种状态都能过。
	script := "table ip " + NftTable + "\ndelete table ip " + NftTable + "\n" + RenderPreview(rules)
	if _, err := r.RunWithInput(script, "nft", "-f", "-"); err != nil {
		return false, "nft -f - 下发失败（内核未改动，原规则仍然生效）: " + err.Error()
	}

	// 回读确认：nft -f 的退出码不足以证明内核里是这份规则（并发修改、被
	// 外部 flush 都可能让它看起来成功）。按渲染出的规则逐类计数比对。
	out, err := r.Run("nft", nftListArgs...)
	if err != nil {
		return false, "下发命令已执行，但回读 " + NftTable + " 失败（请用 nft list table ip " + NftTable + " 核对）: " + err.Error()
	}
	wantMasq, wantDnat := countRendered(rules)
	gotMasq, gotDnat := countInList(out)
	if gotMasq != wantMasq || gotDnat != wantDnat {
		return false, fmt.Sprintf("回读不匹配: 期望 %d 条 masquerade / %d 条 dnat，内核实际 %d / %d",
			wantMasq, wantDnat, gotMasq, gotDnat)
	}
	return true, out
}

// Cleanup 删除整张 router_nat 表（不存在不算错）。调用方负责确认。
func Cleanup(r execx.Runner) error {
	if r == nil {
		r = execx.DefaultRunner{}
	}
	if _, err := r.Run("nft", "delete", "table", "ip", NftTable); err != nil {
		return fmt.Errorf("删除 %s 失败（可能表不存在）: %w", NftTable, err)
	}
	return nil
}

// renderForTable 生成 Apply 用的规则文本：只把表名换成 NftTable，规则体完全
// 沿用 RenderNftables，保证 GET 返回的预览和真正下发的脚本是同一份逻辑。
// RenderPreview 返回与真正下发完全一致的表名（NftTable），供 GET 预览用。
// 直接用 RenderNftables 会让预览显示 `table ip nat`——那是 iptables-nft 的表名，
// 和实际下发的 router_nat 不是一个表，排查时会找错地方。
func RenderPreview(rules []NATRule) string {
	return strings.Replace(RenderNftables(rules), "table ip nat {", "table ip "+NftTable+" {", 1)
}

// countRendered 统计渲染出的规则条数（与 RenderNftables 的分组逻辑一致）。
func countRendered(rules []NATRule) (masq, dnat int) {
	for _, r := range rules {
		if isDNAT(r.Type) {
			dnat++
		} else {
			masq++
		}
	}
	return masq, dnat
}

// countInList 统计 `nft list table` 输出里以 masquerade / dnat to 结尾的规则行。
func countInList(out string) (masq, dnat int) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasSuffix(line, "masquerade"):
			masq++
		case strings.Contains(line, "dnat to "):
			dnat++
		}
	}
	return masq, dnat
}
