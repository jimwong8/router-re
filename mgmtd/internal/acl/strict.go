package acl

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// StrictMode 严格 IP-MAC 绑定模式（未绑定即阻断）。
type StrictMode struct {
	Enabled           bool            `json:"enabled"`
	Iface             string          `json:"iface"`
	AllowAllUnknown   bool            `json:"allow_all_unknown"`
	Bindings          []StrictBinding `json:"bindings"`
}

// StrictBinding 一条 IP-MAC 绑定。
type StrictBinding struct {
	IP  string `json:"ip"`
	MAC string `json:"mac"`
}

// StrictModeIfaceRe 严格模式接口白名单。
var StrictModeIfaceRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,15}$`)

var strictMACRe = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)

// Validate 校验严格模式配置。
func (m StrictMode) Validate() error {
	if m.Iface != "" && !StrictModeIfaceRe.MatchString(m.Iface) {
		return fmt.Errorf("接口名 %q 非法", m.Iface)
	}
	if len(m.Bindings) > 256 {
		return fmt.Errorf("绑定数超过 256")
	}
	seenIP := make(map[string]bool)
	seenMAC := make(map[string]bool)
	for _, b := range m.Bindings {
		ip := net.ParseIP(strings.TrimSpace(b.IP))
		if ip == nil {
			return fmt.Errorf("IP %q 格式非法", b.IP)
		}
		if !strictMACRe.MatchString(strings.TrimSpace(b.MAC)) {
			return fmt.Errorf("MAC %q 格式非法", b.MAC)
		}
		if seenIP[b.IP] {
			return fmt.Errorf("IP %q 重复", b.IP)
		}
		if seenMAC[b.MAC] {
			return fmt.Errorf("MAC %q 重复", b.MAC)
		}
		seenIP[b.IP] = true
		seenMAC[b.MAC] = true
	}
	return nil
}

// NftRule 一条 nft 规则或 set 定义。
type NftRule struct {
	Kind  string `json:"kind"` // "set" | "rule"
	Table string `json:"table"`
	Chain string `json:"chain"`
	Expr  string `json:"expr"`
}

// RenderNft 生成严格模式的 nft 规则集。
func (m StrictMode) RenderNft() ([]NftRule, error) {
	if !m.Enabled {
		return []NftRule{}, nil
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	const table = "inet strict_arpspoof"
	const chain = "forward"
	rules := []NftRule{}
	// set 定义行
	ips := make([]string, 0, len(m.Bindings))
	for _, b := range m.Bindings {
		ips = append(ips, b.IP)
	}
	if len(ips) > 0 {
		rules = append(rules, NftRule{
			Kind:  "set",
			Table: table,
			Chain: "",
			Expr:  "set bound_ips { type ipv4_addr; elements = { " + strings.Join(ips, ", ") + " } }",
		})
	}
	// 每条绑定：accept + 防冒用 drop
	for _, b := range m.Bindings {
		rules = append(rules, NftRule{Kind: "rule", Table: table, Chain: chain, Expr: fmt.Sprintf("ip saddr %s ether saddr %s accept", b.IP, b.MAC)})
		rules = append(rules, NftRule{Kind: "rule", Table: table, Chain: chain, Expr: fmt.Sprintf("ip saddr %s ether saddr != %s drop", b.IP, b.MAC)})
	}
	// AllowAllUnknown=false → 兜底 drop
	if !m.AllowAllUnknown {
		if len(ips) > 0 {
			rules = append(rules, NftRule{Kind: "rule", Table: table, Chain: chain, Expr: "ip saddr != @bound_ips drop"})
		} else {
			rules = append(rules, NftRule{Kind: "rule", Table: table, Chain: chain, Expr: "drop"})
		}
	}
	return rules, nil
}

// Warnings 返回严格模式的警告信息。
func (m StrictMode) Warnings() []string {
	out := []string{}
	if !m.Enabled {
		return out
	}
	if len(m.Bindings) == 0 {
		out = append(out, "严格模式已开但没有任何绑定，等于阻断所有未绑定终端")
	}
	if m.AllowAllUnknown {
		out = append(out, "允许未知终端，严格模式只防冒用不防新增")
	}
	return out
}
