// Package dhcp 的地址池用量计算。
//
// 背景：配置结构里只有一个 v4 地址池（DHCPConfig.RangeStart/RangeEnd），
// dnsmasq 虽然允许写多条 dhcp-range，但 RenderDnsmasq 只渲染这一条。
// 所以这里按「一个池」算，同时把异常情况（start>end、跨子网、端点非法、
// 池内被网关/静态租约占用）显式报出来，而不是算一个看起来合理的负数或
// 超 100% 的占用率。
package dhcp

import (
	"fmt"
	"net"
)

// PoolUsage 是一个 v4 地址池的用量快照。
type PoolUsage struct {
	// Interface 是配置里的绑定网卡（仅作标识，参与 used 判定的是池范围）。
	Interface string `json:"interface"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Netmask   string `json:"netmask"`
	// Valid 为 false 时 Total/Free/UsedPct 均为 0，Errors 里有原因。
	Valid bool `json:"valid"`
	// Total 是池内地址总数 = end - start + 1（仅 Valid 时有效）。
	Total int64 `json:"total"`
	// Used 是池范围内的动态租约数（不含静态租约、不含池外租约）。
	Used int64 `json:"used"`
	// Free = Total - Used，Used > Total 时按 0 计，不会出现负数。
	Free int64 `json:"free"`
	// UsedPct 保留两位小数；Total=0 时为 0。
	UsedPct float64 `json:"used_pct"`
	// StaticInPool 是静态租约中落在池范围内的条数。
	// 正常配置下 ValidateConfig 禁止这种重合；它是「配置存在但没生效」
	// 情形下的告警来源，单独计数，不并进 Used。
	StaticInPool int64 `json:"static_in_pool"`
	// OutOfPool 是租约里 IP 不在本池范围内的条数（v6 池、其它接口、旧租约）。
	OutOfPool int `json:"out_of_pool"`
	// Leases 是参与本次计算的全部租约数（含静态、含过期）。
	Leases int `json:"leases"`
	// Errors 列出异常，Valid=false 时必有；Valid=true 时可能带警告。
	Errors []string `json:"errors"`
}

// PoolUsageReport 是 GET /api/v1/dhcp/pool-usage 的返回体。
type PoolUsageReport struct {
	Enabled bool `json:"enabled"`
	// Pools 目前最多一个元素：配置结构只存一段 v4 池。
	// 用数组是为了前端按池渲染，将来改成多段时接口不变。
	Pools []PoolUsage `json:"pools"`
	// StaticLeases 是静态租约总数（来自 dhcp/server 配置）。
	StaticLeases int `json:"static_leases"`
	// LeaseSource 说明 used 的数据来源，空串表示没读到租约文件。
	LeaseSource string `json:"lease_source"`
	// Note 是给人看的说明，比如「未配置地址池」「租约文件不可读」。
	Note string `json:"note,omitempty"`
}

// poolStartEnd 把点分 IPv4 解析成 32 位无符号整数。
func ipv4ToUint32(s string) (uint32, bool) {
	ip := net.ParseIP(s)
	if ip == nil {
		return 0, false
	}
	v4 := ip.To4()
	if v4 == nil {
		return 0, false
	}
	return uint32(v4[0])<<24 | uint32(v4[1])<<16 | uint32(v4[2])<<8 | uint32(v4[3]), true
}

// AnalyzePool 计算一个 v4 地址池的用量。
//
// leases 应传 dnsmasq 租约文件的解析结果（Applier.Leases 的返回值），
// 这样 is_static 已经按静态租约集合标好；statics 再单独用于 StaticInPool。
// 函数本身不读文件、不执行命令，便于单测。
func AnalyzePool(cfg ServerConfig, leases []Lease) PoolUsage {
	pu := PoolUsage{
		Interface: cfg.Interface,
		Start:     cfg.RangeStart,
		End:       cfg.RangeEnd,
		Netmask:   cfg.Netmask,
		Leases:    len(leases),
		Errors:    []string{},
	}

	if cfg.RangeStart == "" && cfg.RangeEnd == "" {
		pu.Errors = append(pu.Errors, "未配置 v4 地址池（range_start/range_end 为空）")
		return pu
	}
	if cfg.RangeStart == "" || cfg.RangeEnd == "" {
		pu.Errors = append(pu.Errors, "地址池只填了一端（start/end 需同时填写）")
		return pu
	}

	start, okS := ipv4ToUint32(cfg.RangeStart)
	end, okE := ipv4ToUint32(cfg.RangeEnd)
	if !okS {
		pu.Errors = append(pu.Errors, fmt.Sprintf("range_start 不是合法 IPv4: %s", cfg.RangeStart))
	}
	if !okE {
		pu.Errors = append(pu.Errors, fmt.Sprintf("range_end 不是合法 IPv4: %s", cfg.RangeEnd))
	}
	if !okS || !okE {
		return pu
	}

	// 先看顺序：start > end 时总量无从谈起，直接判无效。
	// 不做 swap —— 那会把用户写反的配置「修好」成一个他没配过的池。
	if start > end {
		pu.Errors = append(pu.Errors, fmt.Sprintf("range_start %s 大于 range_end %s，地址池无效", cfg.RangeStart, cfg.RangeEnd))
		return pu
	}

	// 跨子网：两端必须在同一掩码下。掩码缺失或非法时只能跳过这项检查，
	// 并在 Errors 里说明——不猜一个掩码。
	if cfg.Netmask == "" {
		pu.Errors = append(pu.Errors, "未配置子网掩码，无法校验地址池是否跨子网")
	} else if mask := net.ParseIP(cfg.Netmask).To4(); mask == nil {
		pu.Errors = append(pu.Errors, fmt.Sprintf("子网掩码不合法: %s", cfg.Netmask))
	} else {
		ipNet := &net.IPNet{
			IP:   net.IPv4(byte(start>>24), byte(start>>16), byte(start>>8), byte(start)).To4(),
			Mask: net.IPMask(mask),
		}
		if !ipNet.Contains(net.IPv4(byte(end>>24), byte(end>>16), byte(end>>8), byte(end))) {
			pu.Errors = append(pu.Errors, fmt.Sprintf("range_start %s 与 range_end %s 不在同一子网 /%s 内",
				cfg.RangeStart, cfg.RangeEnd, cfg.Netmask))
			return pu
		}
	}

	total := int64(end-start) + 1
	if total <= 0 {
		// uint32 相减不会溢出（上面已保证 start<=end），这里只是防御。
		pu.Errors = append(pu.Errors, "地址池容量计算失败")
		return pu
	}
	// dnsmasq 不接受超过 /16 的巨型池（默认 rc 配置下不建议）；
	// 这里不拦截，但在总量异常大时提醒，避免「剩余 16M 个地址」这种误导。
	if total > 65536 {
		pu.Errors = append(pu.Errors, fmt.Sprintf("地址池包含 %d 个地址，超过 /16 常规上限", total))
	}

	// 逐条租约归类：
	//   - 落在本池内且非静态 → Used
	//   - 落在本池内且静态   → StaticInPool（配置冲突告警）
	//   - 不在本池内         → OutOfPool
	for i := range leases {
		l := &leases[i]
		v, ok := ipv4ToUint32(l.IP)
		if !ok {
			// 非 v4 租约（v6，租约文件里也确有 IPv6 行）不参与 v4 池统计。
			continue
		}
		if v < start || v > end {
			pu.OutOfPool++
			continue
		}
		if l.IsStatic {
			pu.StaticInPool++
			continue
		}
		pu.Used++
	}

	pu.Total = total
	pu.Valid = true
	if pu.Used > pu.Total {
		pu.Errors = append(pu.Errors, fmt.Sprintf("池内动态租约 %d 超过容量 %d（可能残留旧租约）", pu.Used, pu.Total))
	}
	pu.Free = pu.Total - pu.Used
	if pu.Free < 0 {
		pu.Free = 0
	}
	if pu.Total > 0 {
		pu.UsedPct = float64(pu.Used) * 100 / float64(pu.Total)
		// 保留两位小数：0.004 这样的池在整数百分比里看不出变化。
		pu.UsedPct = float64(int64(pu.UsedPct*100+0.5)) / 100
	}
	if pu.StaticInPool > 0 {
		pu.Errors = append(pu.Errors,
			fmt.Sprintf("%d 条静态租约落在动态池内，dnsmasq 实际不会生效（保存时应被拒绝）", pu.StaticInPool))
	}
	return pu
}

// AnalyzePoolUsage 汇总整份 ServerConfig 的池用量。
// 目前配置里只有一个 v4 池；多段 dhcp-range 需要先改配置结构，见包注释。
func AnalyzePoolUsage(cfg ServerConfig, leases []Lease, leaseSource string, leaseErr error) PoolUsageReport {
	rep := PoolUsageReport{
		Enabled:      cfg.Enabled,
		StaticLeases: len(cfg.StaticLeases),
		LeaseSource:  leaseSource,
	}
	if leaseErr != nil {
		rep.Note = "租约读取失败，used 仅统计已读到的部分: " + leaseErr.Error()
	}
	rep.Pools = []PoolUsage{AnalyzePool(cfg, leases)}
	if cfg.RangeStart == "" && cfg.RangeEnd == "" {
		if rep.Note == "" {
			rep.Note = "未配置 v4 地址池"
		}
	}
	return rep
}
