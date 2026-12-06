// Package wanaccess 管理 WAN 口的接入方式：PPPoE 拨号、DHCP、
// 或静态地址。
//
// 和前端的「PPPoE 服务」不是一回事——那是本机给下游当 AC 用的，
// 这里管的是本机自己怎么上联到运营商。
//
// 设计上沿用 vpnclient 的约定：
//   - 只生成配置文本，不在这里执行 pppd，方便单测；
//   - 凭据写 /etc/ppp/chap-secrets，不写进 peers 文件（peers 常被
//     cat 出来贴工单，chap-secrets 是 0600）；
//   - 用户名/密码严禁含空格换行，否则会改写 chap-secrets 的字段结构。
package wanaccess

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Type 是 WAN 口的接入方式。
type Type string

const (
	TypePPPoE  Type = "pppoe"
	TypeDHCP   Type = "dhcp"
	TypeStatic Type = "static"
)

// Spec 是一条 WAN 接入配置。Iface 是物理接口名，PPPoE 拨通后会多出
// 一个 pppN 逻辑接口。
type Spec struct {
	Iface  string  `json:"iface"`
	Type   Type    `json:"type"`
	PPPoE  *PPPoE  `json:"pppoe,omitempty"`
	Static *Static `json:"static,omitempty"`
	// MTU 仅对 PPPoE 生效，0 表示用默认 1492。
	MTU int `json:"mtu,omitempty"`

	// ErrorIPRanges 是"错误 IP"网段。拨号拿到的地址落在这些网段里就认为
	// 这次拨号无效，断开重拨。
	//
	// 为什么由用户填而不是内置：同样是 10.0.0.0/8，中国移动的 CGN 拨号
	// 拿到 10.248.x.x 仍然能正常上网（运营商 NAT 后是公网），而有些地区
	// 拿到私网就真的不通、或者端口映射全废。判断标准是地域和套餐相关的，
	// 只能让用户自己定。默认空 = 不检测。
	ErrorIPRanges []string `json:"error_ip_ranges,omitempty"`
	// ErrorIPMaxRetry 是连续重拨上限。0 = 不限制（默认）。
	//
	// iKuai 的行为是不限次数：ip-up 里一命中就 kill -1 pppd，拿到好地址
	// 才停。设上限是我们在它基础上加的可选项，所以默认要跟它一致——
	// 用户没配过的地方不该有"比原厂更早放弃"的行为差异。
	// 运营商一直给同段地址时，无限重拨确实可能触发风控，需要时再设上限。
	// 没有上限的话，只要运营商持续分配同一个网段，就会无限重拨，
	// 把线路打成反复掉线的状态，比一直连着更糟。
	ErrorIPMaxRetry int `json:"error_ip_max_retry,omitempty"`

	// TimingReset 是定时/周期重拨。
	TimingReset *TimingReset `json:"timing_reset,omitempty"`

	// Enabled 是线路开关。停用 = 保留配置但不再拨号（对齐 iKuai 每个 WAN
	// 的 enabled:yes/no），和"删掉配置"是两件事。
	//
	// 必须是指针，不能是 bool：存量配置里没有这个字段，json.Unmarshal 会
	// 给 bool 填 false，一次升级就把所有线路全停掉。nil 表示"升级前写的
	// 老配置"，按启用处理——老配置在升级前一直在拨号，升级后也必须继续拨。
	// 判断一律走 IsEnabled()，不要直接解引用。
	Enabled *bool `json:"enabled,omitempty"`
}

// IsEnabled 返回线路是否启用。Enabled 为 nil（老配置 / 未设置）视为启用。
func (s Spec) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

// TimingReset 按计划重拨。
//
// 用途是运营商侧：有些地区长时间不重拨会被限速，或者拿不到需要的公网段。
// 重拨本身会断网几秒，所以默认关闭，且两条规则互斥使用（都填时按周期优先）。
type TimingReset struct {
	Enabled bool `json:"enabled"`
	// Days 是星期几，1=周一 … 7=周日；留空表示每天。
	Days []int `json:"days,omitempty"`
	// Time 是 HH:MM（本机时区）。空表示不用"定点"。
	Time string `json:"time,omitempty"`
	// CycleMinutes 是每 N 分钟重拨一次，0 表示不用"周期"。
	//
	// 单位必须是分钟：iKuai 的 cycle_rst_time 直接乘 60 传给 pppd 的
	// maxconnect（pppd 收秒），所以它的单位就是分钟。用小时的话
	// 用户填 60 想表达"一小时"，实际会变成 60 小时。
	CycleMinutes int `json:"cycle_minutes,omitempty"`
}

// PPPoE 是运营商拨号凭据。
type PPPoE struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// Service 是 AC 的服务名，留空表示接受任意 AC。
	Service string `json:"service,omitempty"`
}

// Static 是静态地址接入。
type Static struct {
	Address string   `json:"address"`
	Netmask string   `json:"netmask"`
	Gateway string   `json:"gateway"`
	DNS     []string `json:"dns,omitempty"`
}

// ifaceRe 限制接口名：它会进 peers 文件的 nic-<iface> 参数和文件名。
var ifaceRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,14}$`)

// noFieldBreak 拒绝会破坏 chap-secrets 字段结构的字符。
// chap-secrets 每行是 "client server secret IP"，空格/引号/换行都会
// 改变字段数量，等于让用户输入改写配置文件。
func noFieldBreak(s, what string) error {
	if strings.ContainsAny(s, " \t\r\n\"") {
		return fmt.Errorf("%s 不能包含空格、引号或换行", what)
	}
	return nil
}

// Validate 校验一条接入配置。
func Validate(s Spec) error {
	if !ifaceRe.MatchString(s.Iface) {
		return fmt.Errorf("接口名 %q 不合法：字母开头，只含字母数字和 . _ -，最长 15", s.Iface)
	}
	switch s.Type {
	case TypePPPoE:
		if s.PPPoE == nil {
			return fmt.Errorf("type 为 pppoe 时必须提供 pppoe 段")
		}
		if s.PPPoE.Username == "" {
			return fmt.Errorf("PPPoE 账号不能为空")
		}
		if err := noFieldBreak(s.PPPoE.Username, "PPPoE 账号"); err != nil {
			return err
		}
		if s.PPPoE.Password == "" {
			return fmt.Errorf("PPPoE 密码不能为空")
		}
		if err := noFieldBreak(s.PPPoE.Password, "PPPoE 密码"); err != nil {
			return err
		}
		if s.PPPoE.Service != "" {
			if err := noFieldBreak(s.PPPoE.Service, "服务名"); err != nil {
				return err
			}
		}
		if s.MTU != 0 && (s.MTU < 576 || s.MTU > 1500) {
			return fmt.Errorf("MTU 超出范围（576-1500）")
		}
		// 错误网段写错会在每次拨号后静默不生效（MatchErrorIP 解析失败
		// 当作不匹配），用户会以为功能坏了。这里直接拒收。
		for _, r := range s.ErrorIPRanges {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			if strings.Contains(r, "/") {
				if _, _, err := net.ParseCIDR(r); err != nil {
					return fmt.Errorf("错误 IP 网段 %q 不是合法 CIDR（如 100.64.0.0/10）", r)
				}
				continue
			}
			// 前缀段：iKuai 的 pppoe_check_errip_list 用 `10.248.130` 这种
			// 写法表示"这一段地址全算错误"。从 iKuai 迁过来的配置不能报错。
			if strings.Count(r, ".") < 3 {
				segs := strings.Split(r, ".")
				for _, seg := range segs {
					n, err := strconv.Atoi(seg)
					if err != nil || n < 0 || n > 255 || seg == "" {
						return fmt.Errorf("错误 IP 前缀 %q 不合法：每段必须是 0-255 的数字（如 10.248.130）", r)
					}
				}
				continue
			}
			if net.ParseIP(r) == nil {
				return fmt.Errorf("错误 IP %q 不合法（可填 10.248.130 / 10.248.130.0/24 / 10.248.130.77）", r)
			}
		}
		if s.ErrorIPMaxRetry < 0 || s.ErrorIPMaxRetry > 100 {
			return fmt.Errorf("错误 IP 重拨上限超出范围（0-100，0 表示默认 5）")
		}
		if tr := s.TimingReset; tr != nil && tr.Enabled {
			if tr.CycleMinutes < 0 || tr.CycleMinutes > 43200 {
				return fmt.Errorf("周期重拨间隔超出范围（0-43200 分钟，即 30 天）")
			}
			if tr.CycleMinutes == 0 && tr.Time == "" {
				return fmt.Errorf("定时重拨开启了但既没填时间也没填周期，什么都不会发生")
			}
			if tr.Time != "" {
				if _, err := time.Parse("15:04", tr.Time); err != nil {
					return fmt.Errorf("重拨时间 %q 不是 HH:MM 格式", tr.Time)
				}
			}
			for _, d := range tr.Days {
				if d < 1 || d > 7 {
					return fmt.Errorf("星期取值必须在 1-7 之间，收到 %d", d)
				}
			}
		}
	case TypeDHCP:
		// 无需额外字段
	case TypeStatic:
		if s.Static == nil {
			return fmt.Errorf("type 为 static 时必须提供 static 段")
		}
		if net.ParseIP(s.Static.Address) == nil {
			return fmt.Errorf("静态地址 %q 不是合法 IPv4", s.Static.Address)
		}
		if net.ParseIP(s.Static.Netmask) == nil {
			return fmt.Errorf("子网掩码 %q 不是合法 IPv4", s.Static.Netmask)
		}
		if s.Static.Gateway != "" && net.ParseIP(s.Static.Gateway) == nil {
			return fmt.Errorf("网关 %q 不是合法 IPv4", s.Static.Gateway)
		}
		for _, d := range s.Static.DNS {
			if net.ParseIP(d) == nil {
				return fmt.Errorf("DNS %q 不是合法 IPv4", d)
			}
		}
	default:
		return fmt.Errorf("type 只能是 pppoe、dhcp 或 static")
	}
	return nil
}

// PeerName 是该接口对应的 pppd peers 名字。
// 加 router-re- 前缀，避免和手工创建的 peers 撞名。
func PeerName(iface string) string {
	return "router-re-" + iface
}

// RenderPeers 生成 /etc/ppp/peers/<PeerName> 的内容，不含密码。
//
// 几个选项的理由：
//   - persist + maxfail 0：运营商侧短暂闪断后自己重连，不需要人去点；
//   - replacedefaultroute：这条线是上联，默认路由就该指向它；
//   - holdoff 10：失败后等 10 秒再试，避免认证失败时空转刷日志；
//   - lcp-echo：对端掉线（常见于移动宽带空闲回收）能及时发现。
func RenderPeers(s Spec) (string, error) {
	if err := Validate(s); err != nil {
		return "", err
	}
	if s.Type != TypePPPoE {
		return "", fmt.Errorf("只有 pppoe 类型才有 peers 配置")
	}
	// 停用的线路照样落 peers 文件，但不生成 dial 配置。
	//
	// 不删文件的原因：界面要靠「文件存在」告诉用户配置还在（只是暂停），
	// 而且写完立刻 Hangup 会把 persist 的 pppd 停掉——peers 里只剩注释
	// 也起不来。用注释而不是空文件，是为了有人手工 `pppd call router-re-net1`
	// 时能从文件里看出「这是被界面停用的」，而不是以为配置坏了。
	if !s.IsEnabled() {
		return fmt.Sprintf("# 由 router-re 生成，请勿手工修改：界面保存会整体覆盖\n" +
			"# 该线路已在界面停用，不生成拨号配置；启用后重新保存即可\n"), nil
	}
	mtu := s.MTU
	if mtu == 0 {
		mtu = 1492
	}
	var b strings.Builder
	b.WriteString("# 由 router-re 生成，请勿手工修改：界面保存会整体覆盖\n")
	b.WriteString("plugin rp-pppoe.so\n")
	fmt.Fprintf(&b, "nic-%s\n", s.Iface)
	fmt.Fprintf(&b, "user \"%s\"\n", s.PPPoE.Username)
	if s.PPPoE.Service != "" {
		fmt.Fprintf(&b, "rp_pppoe_service \"%s\"\n", s.PPPoE.Service)
	}
	b.WriteString("noauth\n")
	b.WriteString("hide-password\n")
	b.WriteString("noipdefault\n")
	b.WriteString("defaultroute\n")
	b.WriteString("replacedefaultroute\n")
	b.WriteString("persist\n")
	b.WriteString("maxfail 0\n")
	b.WriteString("holdoff 10\n")
	fmt.Fprintf(&b, "mtu %d\n", mtu)
	fmt.Fprintf(&b, "mru %d\n", mtu)
	b.WriteString("lcp-echo-interval 20\n")
	b.WriteString("lcp-echo-failure 3\n")
	// 让 pppd 把运营商下发的 DNS 写出来，界面才能如实显示。
	b.WriteString("usepeerdns\n")
	fmt.Fprintf(&b, "ipparam %s\n", PeerName(s.Iface))
	// linkname 决定 pidfile 名（/run/ppp-<linkname>.pid），有了它才能
	// 精确判断"这条连接"在不在跑，而不是"本机有没有随便哪个 pppd"。
	fmt.Fprintf(&b, "linkname %s\n", PeerName(s.Iface))
	return b.String(), nil
}

// ChapLine 是写进 chap-secrets 的那一行。
// server 字段用 * ：PPPoE 对端的名字由 AC 决定，事先并不知道。
func ChapLine(s Spec) (string, error) {
	if err := Validate(s); err != nil {
		return "", err
	}
	if s.Type != TypePPPoE {
		return "", fmt.Errorf("只有 pppoe 类型才需要凭据")
	}
	return fmt.Sprintf("\"%s\" * \"%s\"\n", s.PPPoE.Username, s.PPPoE.Password), nil
}

// pppDir 是 ppp 配置根目录。
//
// 测试要把 peers/chap-secrets 指到临时目录：真机上 chap-secrets 是
// root 的 0600，普通用户跑 `go test` 永远写不进去，保存链路（写 peers →
// 更新凭据 → 拨号）就一条都验证不到。生产不受影响——不设变量就是 /etc/ppp。
func pppDir() string {
	if d := os.Getenv("ROUTERRE_PPP_DIR"); d != "" {
		return d
	}
	return "/etc/ppp"
}

// PeersPath / ChapPath 是落盘位置，单独暴露便于测试和日志。
func PeersPath(iface string) string {
	return pppDir() + "/peers/" + PeerName(iface)
}

// ChapPath 指向 chap-secrets。Debian 上 pap-secrets 通常是它的符号
// 链接，写一份两个协议都生效。
//
// 是函数不是常量：pppDir() 读环境变量，包级变量会在 init 时把测试设的
// ROUTERRE_PPP_DIR 钉死，后面设的同包测试反而写到 /etc/ppp。
func ChapPath() string {
	return pppDir() + "/chap-secrets"
}

// IfaceOK 判断接口名是否合法。用在处理请求前，避免把用户输入
// 直接拼进文件路径。
func IfaceOK(iface string) bool {
	return ifaceRe.MatchString(iface)
}

// UnitPath 是 PPPoE 连接的 systemd 模板单元。
const UnitPath = "/etc/systemd/system/pppoe-wan@.service"

// unitTemplate 由 mgmtd 自己维护：保存配置时确保它存在，
// 免得多一步"还要手工装个 unit"才能拨号。
const unitTemplate = `[Unit]
Description=PPPoE WAN connection (%i)
Documentation=man:pppd(8)
After=network-pre.target
Before=network.target

[Service]
Type=forking
PIDFile=/run/ppp-%i.pid
ExecStart=/usr/sbin/pppd call %i
ExecStop=/usr/bin/poff %i
Restart=no

[Install]
WantedBy=multi-user.target
`

// EnsureUnit 确保 systemd 模板单元存在且是最新的，并在内容变化后
// 让 systemd 重新加载。返回是否发生了改动。
func EnsureUnit() (changed bool, err error) {
	cur, readErr := os.ReadFile(UnitPath)
	if readErr == nil && string(cur) == unitTemplate {
		return false, nil
	}
	if err := os.WriteFile(UnitPath, []byte(unitTemplate), 0o644); err != nil {
		return false, fmt.Errorf("写入 %s 失败: %w", UnitPath, err)
	}
	if out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return true, fmt.Errorf("daemon-reload 失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return true, nil
}

// MatchErrorIP 判断 addr 是否落在用户配置的错误网段里。
// 只做字面网段匹配；解析失败一律当作不匹配（宁可多连一会儿，
// 也不要把用户写错的网段当成"全部命中"导致无限掉线）。
//
// 三种写法都认，因为要和 iKuai 的既有配置兼容：
//
//	10.248.130        前缀段（iKuai 的 pppoe_check_errip_list 就是这个格式，
//	                  它把逗号换成正则 `^(10\.248\.130\.|...)` 做前缀匹配）
//	10.248.130.0/24   CIDR
//	10.248.130.77     精确地址
func MatchErrorIP(addr string, ranges []string) (string, bool) {
	addr = strings.TrimSpace(addr)
	ip := net.ParseIP(addr)
	if ip == nil || len(ranges) == 0 {
		return "", false
	}
	for _, r := range ranges {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}

		if strings.Contains(r, "/") {
			if _, cidr, err := net.ParseCIDR(r); err == nil && cidr.Contains(ip) {
				return r, true
			}
			continue
		}

		// 少于四段的是前缀段。按段边界匹配：`10.248.130` 只吃
		// `10.248.130.x`，不能把 `10.248.13.5` 也吃进去——
		// 直接 HasPrefix(r) 会犯这个错，必须带上结尾的点。
		if strings.Count(r, ".") < 3 {
			if strings.HasPrefix(addr, r+".") {
				return r, true
			}
			continue
		}

		// 完整地址：精确匹配
		if single := net.ParseIP(r); single != nil && single.Equal(ip) {
			return r, true
		}
	}
	return "", false
}
