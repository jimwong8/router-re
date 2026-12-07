package server

// IPv6 联动校验：RA/DHCPv6 配置与 IPv6 防火墙规则是否互相冲突。
//
// 典型事故：开了 IPv6 防火墙默认 drop，却忘了放行 ICMPv6 的
// Router Advertisement 与 Neighbor Discovery，于是同网段设备拿不到地址、
// 邻居解析全灭，而界面上看每一项都「配置正确」。
// 本端点把两边凑在一起只读比对，产出冲突清单，不自动改配置。
//
// 只读：绝不写 store、不下发任何配置。读不到的配置标 unknown（warn 冲突
// 并说明缺哪个键），绝不当成 ok。

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/ipv6"
)

func (s *Server) registerIPv6LinkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ipv6/link-check", s.auth(s.handleIPv6LinkCheck))
}

// ipv6LinkConflict 是一条联动冲突。
type ipv6LinkConflict struct {
	Severity string `json:"severity"` // "error" | "warn"
	Check    string `json:"check"`    // "ra" | "dhcpv6" | "firewall" | "consistency"
	Detail   string `json:"detail"`
	Fix      string `json:"fix"`
}

// ipv6LinkCheckResp 是 GET /api/v1/ipv6/link-check 的响应。
type ipv6LinkCheckResp struct {
	OK        bool               `json:"ok"`
	Conflicts []ipv6LinkConflict `json:"conflicts"`
	CheckedAt string             `json:"checked_at"`
}

// handleIPv6LinkCheck 只读比对 RA/DHCPv6/防火墙 IPv6 规则。
// 配置来源与各设置页共用同一份 store 键：ipv6/ra（ipv6.RAConfig）、
// dhcp/server（dhcp.ServerConfig，dnsmasq 路径）、dhcpv6/server
// （dhcp.V6Server），防火墙走 loadIPv6FwRules（firewall/<i>.* 索引键）。
func (s *Server) handleIPv6LinkCheck(w http.ResponseWriter, r *http.Request) {
	conflicts := []ipv6LinkConflict{}

	// ① RA 配置
	raCfg := ipv6.RAConfig{}
	raKnown := false
	raParseErr := false
	if raw, err := s.store.Get("ipv6", "ra"); err == nil && raw != "" {
		if err := json.Unmarshal([]byte(raw), &raCfg); err == nil {
			raKnown = true
		} else {
			raParseErr = true
			conflicts = append(conflicts, ipv6LinkConflict{
				Severity: "warn", Check: "ra",
				Detail: "RA 配置 JSON 解析失败：无法确认 RA 是否开启（" + err.Error() + "）",
				Fix:    "重新保存 IPv6 → RA 配置，或检查 store 中 ipv6/ra 的 JSON 是否合法。",
			})
		}
	}
	if !raKnown && !raParseErr {
		conflicts = append(conflicts, ipv6LinkConflict{
			Severity: "warn", Check: "ra",
			Detail: "未读到 RA 配置（store: ipv6/ra 为空）：unknown，无法确认 RA 是否开启。",
			Fix:    "先在 IPv6 → RA 页面保存一次配置，再重新校验。",
		})
	}

	// ② DHCPv6 配置：同时读 dhcp/server（dnsmasq 路径）与 dhcpv6/server（独立 DHCPv6 服务端）。
	dhcpV6Enabled := false
	dhcpV6Known := false
	var dhcpNotes []string
	if raw, err := s.store.Get("dhcp", dhcpServerStoreKey); err == nil && raw != "" {
		var cfg dhcp.ServerConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			dhcpV6Known = true
			if cfg.EnableRA || strings.TrimSpace(cfg.V6RangeStart) != "" || strings.TrimSpace(cfg.V6RangeEnd) != "" {
				dhcpV6Enabled = true
			}
		} else {
			dhcpNotes = append(dhcpNotes, "dhcp/server 解析失败："+err.Error())
		}
	}
	if raw, err := s.store.Get("dhcpv6", "server"); err == nil && raw != "" {
		var cfg dhcp.V6Server
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			dhcpV6Known = true
			if cfg.Enabled {
				dhcpV6Enabled = true
			}
		} else {
			dhcpNotes = append(dhcpNotes, "dhcpv6/server 解析失败："+err.Error())
		}
	}
	if !dhcpV6Known {
		detail := "未读到 DHCPv6 配置（store: dhcp/server 与 dhcpv6/server 均为空）：unknown，无法确认 DHCPv6 是否开启。"
		if len(dhcpNotes) > 0 {
			detail += " 已尝试的键均解析失败：" + strings.Join(dhcpNotes, "；")
		}
		conflicts = append(conflicts, ipv6LinkConflict{
			Severity: "warn", Check: "dhcpv6",
			Detail: detail,
			Fix:    "先在 DHCP → IPv6 页面保存一次配置，再重新校验。",
		})
	}

	// ③ RA 与 DHCPv6 一致性
	if raKnown && dhcpV6Known {
		if raCfg.Enabled && raCfg.ManagedFlag && !dhcpV6Enabled {
			conflicts = append(conflicts, ipv6LinkConflict{
				Severity: "warn", Check: "consistency",
				Detail: "RA 已开启且 ManagedFlag=true（告诉客户端走 DHCPv6 取地址），但 DHCPv6 未开启，客户端将无法获取地址。",
				Fix:    "在 DHCP → IPv6 页面开启 DHCPv6，或把 RA 的 ManagedFlag 关闭（SLAAC 模式）。",
			})
		}
		if !raCfg.Enabled && dhcpV6Enabled {
			conflicts = append(conflicts, ipv6LinkConflict{
				Severity: "warn", Check: "consistency",
				Detail: "DHCPv6 已开启但 RA 未开启：客户端收不到 Router Advertisement，DHCPv6 通常无法被触发。",
				Fix:    "在 IPv6 → RA 页面开启 RA（AdvSendAdvert on），或确认客户端能通过其它方式触发 DHCPv6。",
			})
		}
	}

	// ④ IPv6 防火墙规则是否会拦下关键流量（仅在对应功能开启时检查，
	// 关闭时不需要放行对应流量，报了也是噪音）。
	rules, _, fwMissing := s.loadIPv6FwRules()
	if fwMissing != "" {
		conflicts = append(conflicts, ipv6LinkConflict{
			Severity: "warn", Check: "firewall",
			Detail: "无法读取 IPv6 防火墙规则（unknown）：" + fwMissing,
			Fix:    "先在防火墙页面保存 IPv6 规则，或确认 store 中 firewall/<i>.chain 存在 IPv6 条目。",
		})
	} else {
		raOn := raKnown && raCfg.Enabled
		dhcpOn := dhcpV6Enabled
		if raOn || dhcpOn {
			// ICMPv6 RA(134)/NS(135)/NA(136)：ND 是 IPv6 基础连通的一部分，
			// RA 开启时必须放行 134，NS/NA 在 RA/DHCPv6 任一开启时也需要。
			for _, t := range []string{"134", "135", "136"} {
				if blocksIPv6Traffic(rules, "icmp", t) {
					conflicts = append(conflicts, ipv6LinkConflict{
						Severity: "error", Check: "firewall",
						Detail: "IPv6 防火墙存在规则会拦下 ICMPv6 type " + t + "（RA=134/NS=135/NA=136 之一），ND/RA 将失败。",
						Fix:    "在 forward 链加一条 accept：nft 'accept icmpv6 type " + t + "'（或整组 accept icmpv6 type { 133, 134, 135, 136 }），并确保排在 drop 规则之前。",
					})
				}
			}
			// DHCPv6 端口 546 (client) / 547 (server)
			if dhcpOn {
				for _, port := range []string{"546", "547"} {
					if blocksIPv6Traffic(rules, "udp", port) {
						conflicts = append(conflicts, ipv6LinkConflict{
							Severity: "error", Check: "firewall",
							Detail: "IPv6 防火墙存在规则会拦下 DHCPv6 UDP 端口 " + port + "，DHCPv6 租约将失败。",
							Fix:    "在 forward/input 链加一条 accept：nft 'udp dport " + port + " accept'（以及 sport " + port + "），并确保排在 drop 规则之前。",
						})
					}
				}
			}
		}
	}

	ok := len(conflicts) == 0
	writeJSON(w, http.StatusOK, ipv6LinkCheckResp{
		OK:        ok,
		Conflicts: conflicts,
		CheckedAt: time.Now().Format(time.RFC3339),
	})
}

// blocksIPv6Traffic 判断指定协议/端口的流量是否会被这组规则拦下。
//
// 判定按规则顺序、第一条匹配的终结规则为准（与 nft 链内自上而下求值的
// 语义一致）：先 accept 的流量不会因为后面有一条 drop-all 就被误报阻断。
// 规则没有写 Proto 表示匹配所有协议；DPort 为空表示匹配全部端口/类型，
// 端口按 firewall.ParsePortSet 的集合语义精确比对（"1546" 不会误配 546，
// "546,547" / "546-547" / "{ 546, 547 }" 都能正确命中）。
// jump/return 等非终结规则跳过、继续往后看。
//
// 局限：loadIPv6FwRules 返回的是跨链拍平的列表，链间跳转图不在这里展开，
// 本判定是「列表序近似」——足以发现「accept 在 drop 之前」这类常见排法。
func blocksIPv6Traffic(rules []firewall.Rule, proto, port string) bool {
	want, err := strconv.Atoi(strings.TrimSpace(port))
	if err != nil {
		return false
	}
	for _, r := range rules {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if action != "accept" && action != "drop" && action != "reject" {
			continue
		}
		if !ipv6ProtoMatches(r.Proto, proto) {
			continue
		}
		if !ipv6PortMatches(r.DPort, want) {
			continue
		}
		return action == "drop" || action == "reject"
	}
	return false
}

// ipv6ProtoMatches 判断规则协议是否覆盖目标协议：空 Proto 表示全部，
// icmp 目标与 icmpv6 家族别名（icmpv6/ipv6-icmp/icmp6/数字 58）互认。
func ipv6ProtoMatches(ruleProto, want string) bool {
	rp := strings.ToLower(strings.TrimSpace(ruleProto))
	if rp == "" || rp == want {
		return true
	}
	if want == "icmp" {
		switch rp {
		case "icmpv6", "ipv6-icmp", "icmp6", "58":
			return true
		}
	}
	return false
}

// ipv6PortMatches 按端口集合语义精确匹配：空 DPort 匹配全部，
// "{ 546, 547 }" 形式先剥掉外层花括号再交给 firewall.ParsePortSet 解析，
// 解析失败（非法写法）按不匹配处理，避免误报阻断。
func ipv6PortMatches(dport string, want int) bool {
	trimmed := strings.TrimSpace(dport)
	if trimmed == "" {
		return true
	}
	trimmed = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "{"), "}"))
	if trimmed == "" {
		return true
	}
	parts, err := firewall.ParsePortSet(trimmed)
	if err != nil {
		return false
	}
	for _, part := range parts {
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			l, e1 := strconv.Atoi(lo)
			h, e2 := strconv.Atoi(hi)
			if e1 == nil && e2 == nil && want >= l && want <= h {
				return true
			}
			continue
		}
		if n, err := strconv.Atoi(part); err == nil && n == want {
			return true
		}
	}
	return false
}
