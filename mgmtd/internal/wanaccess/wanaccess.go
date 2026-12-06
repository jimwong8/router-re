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
	_ "embed"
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
	// MTU / MRU 仅对 PPPoE 生效，0 表示用默认 1492。两者独立：
	// 下行/上行路径 MTU 不一致时（常见于隧道化的上联、部分移动宽带）
	// 需要分别指定，pppd 的 mtu/mru 本来就是两个参数。
	//
	// MRU 单独一个新字段，存量配置里没有它——所以 0 必须回落到 MTU，
	// 不能回落到默认 1492。现网线路的 MTU 多半是 1400 一类的非默认值，
	// 拿 1492 当 MRU 会让旧线路重新协商出一个它本来就不想要的 MRU。
	// 回落逻辑只在 RenderPeers 里做一处（见 effectiveMTUMRU），
	// Validate 对 0 放行。
	MTU int `json:"mtu,omitempty"`
	MRU int `json:"mru,omitempty"`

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
	// AC 是接入集中器（BRAS）名称，留空表示接受任意 AC。
	//
	// 同一个物理口上接了多台 BRAS（或者运营商在不同时间段重定向到不同
	// AC）时，靠 rp-pppoe 的 AC-Name 字段锁定其中一台才不会在两个会话
	// 之间来回跳。注意它和 Service 不是一个东西：Service 匹配的是 AC
	// 宣告的服务名，AC 匹配的是 AC 自己的名字，pppd 在发现阶段分别比对。
	//
	// 必须带 rp_pppoe_ 前缀：裸写 ac 不是 pppd 认识的选项，会被当成
	// 无关 token 忽略，界面显示"配了"而实际没生效。
	AC string `json:"ac,omitempty"`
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
		if s.PPPoE.AC != "" {
			if err := noFieldBreak(s.PPPoE.AC, "AC 名称"); err != nil {
				return err
			}
		}
		if s.MTU != 0 && (s.MTU < 576 || s.MTU > 1500) {
			return fmt.Errorf("MTU 超出范围（576-1500）")
		}
		// MRU 0 = 跟随 MTU（存量配置与"只改了 MTU 没填 MRU"都是这个意思），
		// 非 0 时和 MTU 同一区间。
		if s.MRU != 0 && (s.MRU < 576 || s.MRU > 1500) {
			return fmt.Errorf("MRU 超出范围（576-1500）")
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
	mtu := s.EffectiveMTU()
	var b strings.Builder
	b.WriteString("# 由 router-re 生成，请勿手工修改：界面保存会整体覆盖\n")
	b.WriteString("plugin rp-pppoe.so\n")
	fmt.Fprintf(&b, "nic-%s\n", s.Iface)
	// AC 必须先于 user 声明也无所谓（rp-pppoe 按 token 解析），但和
	// rp_pppoe_service 放一起是为了让人读文件时能对上「发现阶段约束」。
	// 名字里可能有空格（"SZ-BRAS-01"），必须加引号；rcfile 解析器
	// 会把空格拆成两个 token，pppd 报警告并忽略第二条。
	if s.PPPoE.AC != "" {
		fmt.Fprintf(&b, "rp_pppoe_ac \"%s\"\n", s.PPPoE.AC)
	}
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
	fmt.Fprintf(&b, "mru %d\n", s.EffectiveMRU())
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

// defaultMTU 是 PPPoE 未配置时的标准值（1500 减去 8 字节 PPPoE 头）。
const defaultMTU = 1492

// EffectiveMTU / EffectiveMRU 是真正写进 peers 的值，0 已按默认补齐。
//
// 单独暴露成方法而不是在 RenderPeers 里就地算：状态页和预览都要显示
// "这条线实际协商多少"，如果各算各的，界面说 1492 而 peers 里是 1400
// 这种不一致迟早会出现。规则只有两条：
//   - MTU 0 → 1492（PPPoE 头 8 字节之后的标准值）；
//   - MRU 0 → 跟随 MTU，而不是跟随 1492（存量配置兼容，见 Spec.MTU 注释）。
func (s Spec) EffectiveMTU() int {
	if s.MTU == 0 {
		return defaultMTU
	}
	return s.MTU
}

// EffectiveMRU 返回实际生效的 MRU。
func (s Spec) EffectiveMRU() int {
	if s.MRU != 0 {
		return s.MRU
	}
	return s.EffectiveMTU()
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

// unitTemplate 直接嵌仓库里的 scripts/pppoe-wan@.service，不再在 Go 源码
// 里另抄一份。
//
// 此前这里是一份手抄的模板，每保存一次配置就把仓库脚本（多了
// Conflicts=shutdown.target、AmbientCapabilities 和注释）冲成这份精简版，
// 真机 10.100.1.132 上看到的就是被冲掉之后的版本：仓库里改好的 unit
// 永远上不了线，两处内容各自漂移，没人说得清哪份才是"对的"。
//
// go:embed 只能嵌包目录内部的文件，所以
// mgmtd/internal/wanaccess/scripts/pppoe-wan@.service 是
// scripts/pppoe-wan@.service 的逐字节副本（不放在 mgmtd/scripts：
// 那在包目录之外，embed 看不到）。`scripts/check-wan-unit-sync.sh`
// 校验两者一致；改 unit 时先改仓库根 scripts 那份，再复制过来。
//
//go:embed scripts/pppoe-wan@.service
var unitTemplate string

// UnitTemplate 是应该落盘的 unit 内容，测试和预览用。
func UnitTemplate() string { return unitTemplate }

// unitWritePath / unitReload 是可替换的落盘位置与 reload 动作。
//
// 只是为了测试：UnitPath 在真机上是 /etc/systemd/system，普通用户跑
// `go test` 写不进去，也就没法验证"保存配置之后落盘的到底是不是仓库那份"。
// 生产路径不变（不覆盖就是 UnitPath + `systemctl daemon-reload`）。
var (
	unitWritePath = func() string { return UnitPath }
	unitReload    = func() error {
		out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput()
		if err != nil {
			return fmt.Errorf("daemon-reload 失败: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
)

// EnsureUnit 确保 systemd 模板单元存在且与仓库版本一致，并在内容变化后
// 让 systemd 重新加载。返回是否发生了改动。
//
// 注意这是"以仓库为准"的单向覆盖：手工改过 /etc/systemd/system 里那份的话，
// 保存配置时会被改回来。要改 unit 就改 scripts/pppoe-wan@.service。
func EnsureUnit() (changed bool, err error) {
	path := unitWritePath()
	cur, readErr := os.ReadFile(path)
	if readErr == nil && string(cur) == unitTemplate {
		return false, nil
	}
	if err := os.WriteFile(path, []byte(unitTemplate), 0o644); err != nil {
		return false, fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	if err := unitReload(); err != nil {
		return true, err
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
