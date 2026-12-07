// Package wireless renders hostapd / wpa_supplicant configuration for the
// router's own radio (local AP mode).
//
// It deliberately does NOT implement an AC (Access Controller): managing
// remote access points requires a CAPWAP/vendor protocol and real hardware
// to verify, so that capability was removed rather than shipped as a stub.
package wireless

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SSID is an SSID profile.
type SSID struct {
	Name     string `json:"name"`
	Security string `json:"security"` // "wpa2"/"wpa3"/"open"
	Password string `json:"password"`
	VLAN     int    `json:"vlan"`
	Enabled  bool   `json:"enabled"`
	Band     string `json:"band"` // "2.4g"/"5g"/"6g"，空值默认 2.4g（兼容旧数据）
	// 802.11r 快速漫游 (FT) 配置
	// hostapd 渲染：当 ft_enabled=true 时输出 ieee80211r=1/mobility_domain/ft_reassociation_timeout
	// wpa_supplicant 侧：默认不需要这些字段，保持空即可
	FtEnabled            bool   `json:"ft_enabled,omitempty"`            // 是否启用快速漫游
	MobilityDomain       string `json:"mobility_domain,omitempty"`       // 4 位十六进制字符串，如 "01020304"
	FtReassociationTimeout int   `json:"ft_reassociation_timeout,omitempty"` // 秒数，0 表示不写入配置
}

// BandModes 是唯一允许的频段取值。空值由 normalizeBand 归一为 2.4g。
var BandModes = map[string]bool{"2.4g": true, "5g": true, "6g": true}

// normalizeBand 把空值视为 2.4g，保持旧配置（没有 band 字段）的行为不变。
func normalizeBand(b string) string {
	if b == "" {
		return "2.4g"
	}
	return b
}

// bandFrequency 把 band 的默认信道换算成 wpa_supplicant 的 frequency=（MHz）。
// wpa_supplicant 没有 hw_mode/channel 指令，只有 frequency；换算规则：
// 2.4g ch1=2412、5g ch36=5180、6g ch5=5975（hostapd 6GHz 信道 1=5955MHz）。
func bandFrequency(b string) int {
	switch normalizeBand(b) {
	case "5g":
		return 5000 + 5*36
	case "6g":
		return 5955 + 5*(5-1)
	default:
		return 2407 + 5*1
	}
}

// bandParams 返回 hostapd 惯例下的 hw_mode 与默认信道：
//   - 2.4g：hw_mode=g，channel=1
//   - 5g：  hw_mode=a，channel=36（5GHz 常用默认控制信道）
//   - 6g：  hw_mode=a，channel=5 （hostapd 6GHz 用 1/5/9... 编号，5 = 5975MHz 首个信道）
//
// 未知取值不会走到这里：Validate 会先拒绝；渲染层仍按 2.4g 兜底，
// 与旧数据行为一致，不引入新的失败模式。
func bandParams(b string) (hwMode string, channel int) {
	switch normalizeBand(b) {
	case "5g":
		return "a", 36
	case "6g":
		return "a", 5
	default:
		return "g", 1
	}
}

// SecurityModes 是唯一允许的取值。
//
// 以前 RenderHostapd 用 switch 的 default 分支兜底成 wpa=0，于是
// Security 传 "WPA2"（大写）或 "wpa-psk" 之类的错值会**静默变成开放网络**：
// 管理端以为开了加密，实际谁都能连。而同一个字段在 RenderWpaSupplicant
// 里又被当成 WPA2 —— 两个渲染器对同一输入给出相反的语义。
var SecurityModes = map[string]bool{"open": true, "wpa2": true, "wpa3": true}

// Validate 校验一个 SSID 配置。
func Validate(s SSID) error {
	if s.Name == "" {
		return errors.New("SSID 名称不能为空")
	}
	// 802.11 规定 SSID 最多 32 字节
	if len(s.Name) > 32 {
		return fmt.Errorf("SSID 名称最多 32 字节，当前 %d", len(s.Name))
	}
	if err := noControl("SSID 名称", s.Name); err != nil {
		return err
	}
	if err := noControl("密码", s.Password); err != nil {
		return err
	}
	sec := s.Security
	if sec == "" {
		sec = "open" // 兼容旧数据：未指定即开放
	}
	if !SecurityModes[sec] {
		return fmt.Errorf("security 只能是 open / wpa2 / wpa3，收到 %q", s.Security)
	}
	if sec != "open" {
		if n := len(s.Password); n < 8 || n > 63 {
			return fmt.Errorf("%s 密码长度必须为 8-63，当前 %d", sec, n)
		}
	}
	if s.VLAN < 0 || s.VLAN > 4094 {
		return fmt.Errorf("VLAN 必须在 0-4094，收到 %d", s.VLAN)
	}
	// 频段白名单：空值 = 2.4g（旧数据没有该字段），非法值直接拒绝，
	// 否则渲染层会静默按 2.4g 出配置，管理端选的频段与实际不符。
	if !BandModes[normalizeBand(s.Band)] {
		return fmt.Errorf("band 只能是 2.4g / 5g / 6g，收到 %q（空值默认 2.4g）", s.Band)
	}
	// 802.11r 快速漫游校验
	if s.FtEnabled {
		if s.MobilityDomain == "" {
			return fmt.Errorf("启用 ft_enabled 时 mobility_domain 不能为空")
		}
		// mobility_domain 必须是 4 位十六进制
		if len(s.MobilityDomain) != 8 {
			return fmt.Errorf("mobility_domain 必须是 4 位十六进制串，当前 %d 位", len(s.MobilityDomain))
		}
		for _, r := range s.MobilityDomain {
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return fmt.Errorf("mobility_domain 只能包含十六进制字符，发现 %q", r)
			}
		}
		if s.FtReassociationTimeout < 0 {
			return fmt.Errorf("ft_reassociation_timeout 不能为负数，当前 %d", s.FtReassociationTimeout)
		}
	}
	return nil
}

// noControl 拒绝控制字符：它们会把一行配置拆成两行。
func noControl(field, v string) error {
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s 不能包含控制字符或换行（发现 %#U）", field, r)
		}
	}
	return nil
}

// oneLine 把任意字符串压成单行，并去掉会破坏 hostapd / wpa_supplicant
// 语法的引号与反斜杠。渲染层兜底用，不依赖调用方跑过 Validate。
func oneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '	' || r == '\n' || r == '\r' || r == '\v' || r == '\f':
			b.WriteByte(' ')
		case r == '"' || r == '\\':
			// 丢弃：在 wpa_supplicant 的 ssid="..." / psk="..." 里会破坏引号
		case r < 0x20 || r == 0x7f:
			// 丢弃
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// RenderHostapd generates hostapd.conf text for an SSID profile.
func RenderHostapd(ssid SSID) string {
	// 渲染层兜底：名称/密码压成单行。hostapd 配置以行为单位，
	// 密码里一个换行就能追加 "wpa=0" 把加密关掉。
	name := oneLine(ssid.Name)
	pass := oneLine(ssid.Password)
	hwMode, channel := bandParams(ssid.Band)
	var b strings.Builder
	b.WriteString("# hostapd.conf generated by router-re mgmtd\n")
	b.WriteString("interface=wlan0\n")
	b.WriteString(fmt.Sprintf("ssid=%s\n", name))
	b.WriteString(fmt.Sprintf("hw_mode=%s\n", hwMode))
	b.WriteString(fmt.Sprintf("channel=%d\n", channel))
	switch ssid.Security {
	case "wpa3":
		b.WriteString("wpa=2\n")
		b.WriteString("rsn_pairwise=CCMP\n")
		b.WriteString("ieee80211w=2\n")
		b.WriteString("wpa_key_mgmt=SAE\n")
		if pass != "" {
			b.WriteString(fmt.Sprintf("wpa_passphrase=%s\n", pass))
		}
	case "wpa2":
		b.WriteString("wpa=2\n")
		b.WriteString("rsn_pairwise=CCMP\n")
		b.WriteString("wpa_key_mgmt=WPA-PSK\n")
		if pass != "" {
			b.WriteString(fmt.Sprintf("wpa_passphrase=%s\n", pass))
		}
	case "open":
		b.WriteString("wpa=0\n")
	default:
		// 失败关闭：未知取值不再回落成 "开放网络"。
		// 宁可 hostapd 起不来（看得见、可排查），也不能静默变成无密码 AP
		// ——那等于把管理端的"已加密"认知直接推翻。
		b.WriteString("wpa=2\n")
		b.WriteString("rsn_pairwise=CCMP\n")
		b.WriteString("wpa_key_mgmt=WPA-PSK\n")
		if pass != "" {
			b.WriteString(fmt.Sprintf("wpa_passphrase=%s\n", pass))
		}
	}
	if ssid.VLAN > 0 {
		b.WriteString(fmt.Sprintf("vlan_id=%d\n", ssid.VLAN))
	}
	// 802.11r 快速漫游渲染
	if ssid.FtEnabled {
		b.WriteString("ieee80211r=1\n")
		b.WriteString(fmt.Sprintf("mobility_domain=%s\n", strings.ToUpper(ssid.MobilityDomain)))
		if ssid.FtReassociationTimeout > 0 {
			b.WriteString(fmt.Sprintf("ft_reassociation_timeout=%d\n", ssid.FtReassociationTimeout))
		}
	}
	return b.String()
}

// RenderWpaSupplicant generates wpa_supplicant.conf text for an SSID profile.
func RenderWpaSupplicant(ssid SSID) string {
	name := oneLine(ssid.Name)
	pass := oneLine(ssid.Password)
	var b strings.Builder
	b.WriteString("# wpa_supplicant.conf generated by router-re mgmtd\n")
	b.WriteString("ctrl_interface=/var/run/wpa_supplicant\n")
	// wpa_supplicant 用 frequency=<MHz> 表达频段（没有 hw_mode/channel）。
	freq := "\tfrequency=" + strconv.Itoa(bandFrequency(ssid.Band)) + "\n"
	if ssid.Security == "open" {
		b.WriteString("network={\n")
		b.WriteString("\tssid=\"" + name + "\"\n")
		b.WriteString(freq)
		b.WriteString("\tkey_mgmt=NONE\n")
		b.WriteString("}\n")
		return b.String()
	}
	proto := "WPA2"
	keyMgmt := "WPA-PSK"
	if ssid.Security == "wpa3" {
		proto = "WPA3"
		keyMgmt = "SAE"
	}
	b.WriteString("network={\n")
	b.WriteString("\tssid=\"" + name + "\"\n")
	b.WriteString(freq)
	b.WriteString(fmt.Sprintf("\tproto=%s\n", proto))
	b.WriteString(fmt.Sprintf("\tkey_mgmt=%s\n", keyMgmt))
	if pass != "" {
		b.WriteString("\tpsk=\"" + pass + "\"\n")
	}
	b.WriteString("}\n")
	return b.String()
}
