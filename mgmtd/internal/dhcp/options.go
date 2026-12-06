// Package dhcp —— 自定义 DHCP 选项（Option 60/43/66/67/121 等）。
//
// 家用路由器上自定义选项是刚需：IPTV 机顶盒不发 Option 60（厂商标识）和
// Option 43（厂商子选项）就不工作，PXE 要 Option 66/67，无分类静态路由要
// Option 121。dnsmasq 的写法有三条：
//
//	dhcp-option=tag:<tag>,<code>,<value>   # 只发给匹配了该 tag 的客户端
//	dhcp-option=<code>,<value>             # 发给所有客户端
//	dhcp-option=<code>,<v1>,<v2>,...       # 多值（121/66 等）
//
// 安全模型（本文件的核心）：
//
//	值最终会被原样拼进 dnsmasq 配置文件的一行。配置以行为单位，所以值里的
//	换行等于注入一条新的生效指令（`\nserver=/evil.corp/1.2.3.4` 把全网 DNS
//	劫持，`\nlog-facility=...` 泄露查询日志）。实测 `dnsmasq --test` 只能发现
//	语法错误，发现不了 `log-queries` 这种合法指令 —— 它通过语法检查，然后
//	真的生效。所以必须在这里挡，分三层：
//
//	1. 校验层 ValidateOptions：逐字节白名单（<0x20 与 0x7f 一律拒绝，含
//	   \n \r \t \v \f 和 NUL），并拒绝 dnsmasq 配置元字符 `#`（注释起始）、
//	   `\`（转义）、`[` `]`（force/encap 包装）。tag 额外只允许 [A-Za-z0-9_-]
//	   且不允许以 - 开头（与 dnsmasq 的 tag: 解析一致）。
//	2. 快照层：NewOptionsSnapshot 复制全部字符串，渲染与校验只看快照。
//	   并发保存时 http 请求体里的字符串可能被替换/改写，校验通过的值与
//	   写进文件的值必须逐字节相同（TOCTOU），快照把二者对齐。
//	3. 渲染层 sanitizeDHCPOptionValue：即使调用方跳过校验直接调渲染，
//	   也会把换行压成空格并剥掉 `#`/`\`/`[`/`]`，绝不产生活跃的第二行。
//
// 超过 254 字节的值在 dnsmasq 里要用 `encap:` / `force:` 包装，裸写会被截断
// 或解释成别的类型，所以直接拒绝而不是静默丢数据。
package dhcp

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// 与 dnsmasq 选项格式相关的上限。
const (
	dhcpOptionMinCode = 1
	dhcpOptionMaxCode = 254
	// 254 字节是 DHCP option 单个实例的上限；RFC 3396 的长选项需要
	// dnsmasq 的 encap:/force: 语法，本实现不支持，直接拒绝。
	dhcpOptionMaxValue = 254
	dhcpOptionMaxTag   = 64
)

// DHCPOption 是一条自定义 DHCP 选项。
//
//	Code  选项号，1-254
//	Type  值如何解释：string（默认）/ ip / ipv4list / hex / cidr_gw_list(121)
//	Value 值；多值用逗号分隔（只有 ipv4list / cidr_gw_list 允许多个）
//	Tag   可选。非空时渲染成 dhcp-option=tag:<tag>,<code>,<value>
type DHCPOption struct {
	Code  int    `json:"code"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value"`
	Tag   string `json:"tag,omitempty"`
}

// 支持的 Type 字面量。空串等价 optionTypeString。
const (
	optionTypeString     = "string"
	optionTypeIP         = "ip"
	optionTypeIPv4List   = "ipv4list"
	optionTypeHex        = "hex"
	optionTypeCIDRGwList = "cidr_gw_list"
)

// dhcpOptionStringCodes 是 dnsmasq 按「字符串」解释的选项号：即使值写得
// 像一个 IP，dnsmasq 也不做 IP 校验。其它选项号（3/6/28/42/100/101/150…）
// dnsmasq 会自己按 IP 解析，非法值会让整个 dnsmasq 起不来（--test 报
// "bad IP address"），所以也必须在这里按类型校验。
var dhcpOptionStringCodes = map[int]bool{
	12:  true, // hostname
	14:  true, // domain-name（bootp）
	15:  true, // domain-name
	17:  true, // root-path
	18:  true, // extensions-path
	43:  true, // vendor-specific（IPTV PON 厂商标识就在这里）
	56:  true, // bootfile-size 在 dnsmasq 里也当字符串
	60:  true, // vendor class identifier（IPTV 机顶盒）
	66:  true, // tftp-server-name
	67:  true, // bootfile-name
	77:  true, // user-class
	119: true, // domain-search（保留给人手工填，本实现不推荐）
	209: true, // pxelinux.configfile
	210: true, // pxelinux.pathprefix
	224: true, // private
}

// NormalizeDHCPOption 返回补全默认类型、去空格后的选项。
func NormalizeDHCPOption(o DHCPOption) DHCPOption {
	o.Type = strings.ToLower(strings.TrimSpace(o.Type))
	if o.Type == "" {
		if dhcpOptionStringCodes[o.Code] {
			o.Type = optionTypeString
		} else if o.Code == 121 || o.Code == 249 {
			o.Type = optionTypeCIDRGwList
		} else {
			o.Type = optionTypeIP
		}
	}
	return o
}

// ValidateOptions 校验一组自定义选项。逐项报第几项出错，便于前端定位。
func ValidateOptions(opts []DHCPOption) error {
	seen := make(map[string]bool, len(opts))
	for i, raw := range opts {
		o := NormalizeDHCPOption(raw)
		if err := ValidateOption(o); err != nil {
			return fmt.Errorf("options[%d] (code %d): %w", i, o.Code, err)
		}
		// 同一 (tag, code) 出现两次时 dnsmasq 会两条都发，客户端拿到哪个
		// 取决于实现 —— 这种"配了但不一定生效"必须拒绝。
		key := o.Tag + "\x00" + strconv.Itoa(o.Code)
		if seen[key] {
			return fmt.Errorf("options[%d]: duplicate option code %d for tag %q", i, o.Code, o.Tag)
		}
		seen[key] = true
	}
	return nil
}

// ValidateOption 校验单个选项。
func ValidateOption(o DHCPOption) error {
	if o.Code < dhcpOptionMinCode || o.Code > dhcpOptionMaxCode {
		return fmt.Errorf("选项号必须在 %d-%d 之间（preamble/file 不是选项，直接用 dhcp-boot）",
			dhcpOptionMinCode, dhcpOptionMaxCode)
	}
	if o.Tag != "" {
		if err := validateOptionTag(o.Tag); err != nil {
			return err
		}
	}
	// 值里的每一个字节都要过白名单 —— 这是注入防护的第一道门。
	if err := validateOptionCharset(o.Value); err != nil {
		return err
	}
	if len(o.Value) > dhcpOptionMaxValue {
		return fmt.Errorf("值长度 %d 超过 %d 字节（长选项需要 encap:/force: 包装，本实现不支持）",
			len(o.Value), dhcpOptionMaxValue)
	}
	if err := validateOptionValueByType(o); err != nil {
		return err
	}
	// 值里不能出现 `,`，除非这个类型本身就是逗号分隔的列表 —— 否则
	// `dhcp-option=60,IPTV,extra` 会被 dnsmasq 当成"值列表"，其中非
	// IP 的第二段会被它的自适应解析当成字节串，结果不可预期。
	if !optionTypeAllowsList(o.Type) && strings.Contains(o.Value, ",") {
		return fmt.Errorf("类型 %s 的值里不能有逗号（多值请用 ipv4list / cidr_gw_list）", o.Type)
	}
	// 类型与选项号必须匹配：漏掉这条时，Option 121（无分类静态路由）填了
	// 普通 IP，dnsmasq 语法检查照样 OK，客户端却解析出一堆垃圾路由。
	if err := checkOptionTypeForCode(o); err != nil {
		return err
	}
	return nil
}

func optionTypeAllowsList(t string) bool {
	return t == optionTypeIPv4List || t == optionTypeCIDRGwList
}

// checkOptionTypeForCode 约束「哪些选项号必须/只能用哪种类型」。
func checkOptionTypeForCode(o DHCPOption) error {
	switch o.Type {
	case optionTypeString, optionTypeIP, optionTypeIPv4List, optionTypeHex, optionTypeCIDRGwList:
	default:
		return fmt.Errorf("未知类型 %q（可选 string/ip/ipv4list/hex/cidr_gw_list）", o.Type)
	}
	switch o.Code {
	case 121, 249:
		if o.Type != optionTypeCIDRGwList {
			return fmt.Errorf("Option %d（无分类静态路由）类型必须是 cidr_gw_list", o.Code)
		}
	case 6, 42, 44, 45, 150:
		// dnsmasq 对这些选项号按 IP 解析，字符串会让它起不来。
		if o.Type != optionTypeIP && o.Type != optionTypeIPv4List {
			return fmt.Errorf("Option %d 类型必须是 ip 或 ipv4list", o.Code)
		}
	}
	if o.Code == 43 && o.Type == optionTypeCIDRGwList {
		return fmt.Errorf("Option 43 是厂商自定义数据，请用 hex 或 string 类型")
	}
	if o.Code == 60 && o.Type != optionTypeString && o.Type != optionTypeHex {
		return fmt.Errorf("Option 60（厂商标识）类型必须是 string 或 hex")
	}
	if (o.Code == 66 || o.Code == 67) && o.Type == optionTypeCIDRGwList {
		return fmt.Errorf("Option %d 不支持 cidr_gw_list 类型", o.Code)
	}
	return nil
}

// validateOptionCharset 逐字节白名单。
//
// 允许：0x20-0x7e（可打印 ASCII）与 0x80-0xff（UTF-8 的高字节，中文主机名）。
// 拒绝：全部控制字符（\n \r \t \v \f NUL 及其它 <0x20）和 DEL；
// 以及 dnsmasq 配置元字符：
//   - '#'  行内注释起始，`dhcp-option=60,a#b` 之后的内容全被忽略，静默截断。
//   - '\\'  dnsmasq 对配置值里的反斜杠做转义处理，行为随版本变化。
//   - '['、']'  是 force:/encap: 长选项包装语法，混进值里会改变解析。
func validateOptionCharset(v string) error {
	if v == "" {
		return fmt.Errorf("值不能为空")
	}
	for _, r := range v {
		// 0x85 (NEL) 与 0x2028/0x2029 在部分解析器里是换行；Unicode 的其它
		// 行/段分隔符、双向控制符一并没有正当理由出现在 DHCP 选项值里。
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 ||
			(r >= 0x200e && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) ||
			(r >= 0x2066 && r <= 0x2069) {
			return fmt.Errorf("值里不能含控制字符 %U（换行可以注入额外的 dnsmasq 配置行）", r)
		}
		switch r {
		case '#':
			return fmt.Errorf("值里不能含 '#'（dnsmasq 行内注释，会静默截断）")
		case '\\':
			return fmt.Errorf("值里不能含反斜杠")
		case '[', ']':
			return fmt.Errorf("值里不能含 '[' 或 ']'（长选项包装语法）")
		}
	}
	// 首尾空白：dnsmasq 会原样发出去，客户端侧经常要"看起来不一样"，
	// 绝大多数情况下是误输入。
	if v != strings.TrimSpace(v) {
		return fmt.Errorf("值首尾不能有空白")
	}
	return nil
}

func validateOptionTag(t string) error {
	if len(t) > dhcpOptionMaxTag {
		return fmt.Errorf("tag 不能超过 %d 字节", dhcpOptionMaxTag)
	}
	for _, r := range t {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			return fmt.Errorf("tag 只能包含字母数字和 _-（发现 %q）", r)
		}
	}
	if t[0] == '-' {
		return fmt.Errorf("tag 不能以 - 开头")
	}
	return nil
}

func validateOptionValueByType(o DHCPOption) error {
	switch o.Type {
	case optionTypeString:
		return nil
	case optionTypeIP:
		if net.ParseIP(o.Value).To4() == nil {
			return fmt.Errorf("值 %q 不是合法 IPv4", o.Value)
		}
	case optionTypeIPv4List:
		for i, p := range strings.Split(o.Value, ",") {
			if net.ParseIP(p).To4() == nil {
				return fmt.Errorf("第 %d 个地址 %q 不是合法 IPv4", i+1, p)
			}
		}
	case optionTypeHex:
		if err := validateHex(o.Value); err != nil {
			return err
		}
	case optionTypeCIDRGwList:
		return validateCIDRGwList(o.Value)
	}
	return nil
}

// validateHex 接受 `01:02:0b` 形式（字节对，冒号分隔，冒号可省）。
func validateHex(v string) error {
	compact := strings.ReplaceAll(v, ":", "")
	if compact == "" {
		return fmt.Errorf("hex 值为空")
	}
	if len(compact)%2 != 0 {
		return fmt.Errorf("hex 值必须是偶数个十六进制字符（当前 %d 个）", len(compact))
	}
	for _, r := range compact {
		ok := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !ok {
			return fmt.Errorf("hex 值含非十六进制字符 %q", r)
		}
	}
	return nil
}

// validateCIDRGwList 校验 Option 121/249 的值：`<CIDR>,<gw>` 成对出现，
// 可以有多对（逗号分隔）。dnsmasq 也会接受可选的 `<gw>,<CIDR>,<gw>` 三元
// 形式（给 0.0.0.0/0 指定网关），这里同样接受。
//
// 顺序很重要：先剥掉前导的裸网关（可选），剩下的必须严格配对。写成
// `10.0.0.0/8`（只给网段不给网关）时 dnsmasq --test 照样 OK，但客户端
// 拿到的路由指向 0.0.0.0，表现为"整段不通"——实测确认语法检查发现不了。
func validateCIDRGwList(v string) error {
	parts := strings.Split(v, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
		if parts[i] == "" {
			return fmt.Errorf("第 %d 段为空（检查多余的逗号）", i+1)
		}
	}
	// 可选的前导网关：`dhcp-option=121,10.0.0.1,<cidr>,<gw>,...`
	if !strings.Contains(parts[0], "/") {
		if net.ParseIP(parts[0]).To4() == nil {
			return fmt.Errorf("第 1 段 %q 既不是 CIDR 也不是 IPv4 网关", parts[0])
		}
		parts = parts[1:]
		if len(parts) == 0 {
			return fmt.Errorf("只有网关没有路由（需要 <CIDR>,<网关> 成对出现）")
		}
	}
	if len(parts)%2 != 0 {
		return fmt.Errorf("路由必须成对出现 <CIDR>,<网关>（当前 %d 段，网段与网关数量不一致）", len(parts))
	}
	for i := 0; i < len(parts); i += 2 {
		cidr, gw := parts[i], parts[i+1]
		if _, ipnet, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("第 %d 对路由的网段 %q 不是合法 CIDR", i/2+1, cidr)
		} else if ones, bits := ipnet.Mask.Size(); bits != 32 || ones < 1 || ones > 32 {
			return fmt.Errorf("第 %d 对路由的网段 %q 必须是 IPv4 且前缀长度 1-32", i/2+1, cidr)
		}
		// 网段部分必须与主机位全零（10.0.0.5/24 这种写法 dnsmasq 能忍，
		// 但客户端算出来的路由是 10.0.0.0/24 —— 静默改变了用户输入，拒绝。
		if _, ipnet, _ := net.ParseCIDR(cidr); ipnet.String() != strings.ToLower(cidr) &&
			!strings.EqualFold(ipnet.String(), cidr) {
			return fmt.Errorf("第 %d 对路由的网段 %q 不是网络地址（应为 %s）", i/2+1, cidr, ipnet.String())
		}
		if net.ParseIP(gw).To4() == nil {
			return fmt.Errorf("第 %d 对路由的网关 %q 不是合法 IPv4", i/2+1, gw)
		}
	}
	return nil
}

// sanitizeDHCPOptionValue 是渲染层兜底：把一段值压成不会产生新配置行的
// 安全片段。校验层已经挡住了所有危险字符，这里再兜一次，保证「即使调用方
// 跳过 ValidateConfig 直接渲染」，也无法在配置里多出第二条生效指令。
func sanitizeDHCPOptionValue(v string) string {
	var b strings.Builder
	for _, r := range v {
		switch {
		case r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 ||
			(r >= 0x200e && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) ||
			(r >= 0x2066 && r <= 0x2069):
			b.WriteByte(' ')
		case r == '#' || r == '\\' || r == '[' || r == ']':
			// 直接丢弃，不做转义：dnsmasq 没有通用的值转义语法。
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// sanitizeDHCPOptionTag 与 sanitizeDHCPOptionValue 同理，只保留合法 tag 字符。
func sanitizeDHCPOptionTag(t string) string {
	var b strings.Builder
	for _, r := range t {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-'
		if ok {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DHCPOptionLine 渲染单条选项为 dnsmasq 配置行（不含换行）。
//
//	dhcp-option=tag:<tag>,<code>,<value>
//	dhcp-option=<code>,<value>
func DHCPOptionLine(o DHCPOption) string {
	var b strings.Builder
	b.WriteString("dhcp-option=")
	if tag := sanitizeDHCPOptionTag(o.Tag); tag != "" && tag[0] != '-' {
		b.WriteString("tag:")
		b.WriteString(tag)
		b.WriteByte(',')
	}
	b.WriteString(strconv.Itoa(o.Code))
	val := sanitizeDHCPOptionValue(o.Value)
	if val != "" {
		b.WriteByte(',')
		b.WriteString(val)
	}
	return b.String()
}

// RenderOptions 渲染全部自定义选项，每行一条。
//
// 调用方负责在渲染前做 ValidateOptions；这里依然对每条值做兜底清洗。
//
// 不静默排序：用户添加的顺序通常是父选项在前（43 的子选项顺序有意义），
// 前端按数组顺序展示，这里保持同一顺序，便于逐行对照。
func RenderOptions(opts []DHCPOption) []string {
	lines := make([]string, 0, len(opts))
	for _, o := range opts {
		lines = append(lines, DHCPOptionLine(o))
	}
	return lines
}

// OptionsSnapshot 是选项列表的不可变副本，用于「校验通过的值」与
// 「写进配置的值」逐字节一致。
type OptionsSnapshot []DHCPOption

// NewOptionsSnapshot 复制 opts 里所有字符串（Go 的 string header 不可变，
// 但 []DHCPOption 本身可以被并发追加/替换，切片与结构体的副本必须同时做）。
func NewOptionsSnapshot(opts []DHCPOption) OptionsSnapshot {
	if opts == nil {
		return nil
	}
	cp := make([]DHCPOption, len(opts))
	for i, o := range opts {
		cp[i] = DHCPOption{
			Code:  o.Code,
			Type:  strings.Clone(o.Type),
			Value: strings.Clone(o.Value),
			Tag:   strings.Clone(o.Tag),
		}
	}
	return OptionsSnapshot(cp)
}

// Validate 校验快照。
func (s OptionsSnapshot) Validate() error { return ValidateOptions(s) }

// Render 渲染快照。
func (s OptionsSnapshot) Render() []string { return RenderOptions(s) }
