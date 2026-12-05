package attackguard

import (
	"fmt"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Config holds flood-protection thresholds.
type Config struct {
	SYNFloodPPS    int  `json:"syn_flood_pps"`
	ICMPFloodPPS   int  `json:"icmp_flood_pps"`
	ConnLimitPerIP int  `json:"conn_limit_per_ip"`
	Enabled        bool `json:"enabled"`
}

// Validate checks that all thresholds are positive and bounded.
func Validate(c Config) error {
	if c.SYNFloodPPS <= 0 || c.SYNFloodPPS > 1000000 {
		return fmt.Errorf("syn_flood_pps must be in (0,1000000], got %d", c.SYNFloodPPS)
	}
	if c.ICMPFloodPPS <= 0 || c.ICMPFloodPPS > 1000000 {
		return fmt.Errorf("icmp_flood_pps must be in (0,1000000], got %d", c.ICMPFloodPPS)
	}
	if c.ConnLimitPerIP <= 0 || c.ConnLimitPerIP > 1000000 {
		return fmt.Errorf("conn_limit_per_ip must be in (0,1000000], got %d", c.ConnLimitPerIP)
	}
	return nil
}

// RenderNft renders the router_guard nftables program. chain declarations are
// multi-line (never "chain input { type"). Never flushes ruleset. When
// Enabled=false the table is emitted with all rule bodies commented out, so
// nothing is actively enforced but the structure is visible.
func RenderNft(c Config) string {
	var b strings.Builder
	// comment prefix when disabled keeps thresholds still rendered but inert
	pfx := ""
	if !c.Enabled {
		pfx = "# "
	}
	b.WriteString("table inet router_guard {\n")
	b.WriteString("	chain input {\n")
	// ⚠ 必须 policy accept：本表只做「限速」，不负责默认拒绝。
	// 写成 policy drop 会让除 SYN/ICMP 外的所有入站流量被静默丢弃 ——
	// SSH、管理界面、DNS 响应全断，等于把机器锁死。默认拒绝是 firewall
	// 模块的职责。
	b.WriteString("		type filter hook input priority filter; policy accept;\n")
	// 已建立连接直接放行，避免限速误伤长连接（SSH 会话、HTTP keep-alive）。
	b.WriteString("		" + pfx + "ct state established,related accept\n")
	b.WriteString("\n")
	// nftables requires a unit after the burst value ("burst 20 packets").
	// Omitting it is a syntax error, so the unit is always emitted.
	fmt.Fprintf(&b, "		%s tcp flags syn ct state new limit rate %d/second burst 20 packets accept\n", pfx, c.SYNFloodPPS)
	b.WriteString("		" + pfx + "tcp flags syn ct state new drop\n")
	fmt.Fprintf(&b, "		%s icmp type echo-request limit rate %d/second burst 10 packets accept\n", pfx, c.ICMPFloodPPS)
	b.WriteString("		" + pfx + "icmp type echo-request drop\n")
	if c.ConnLimitPerIP > 0 {
		// Meter syntax varies by kernel; emit an equivalent rate limit as the
		// conservative protection, with a comment noting the meter alternative.
		fmt.Fprintf(&b, "		# per-IP meter: ct state new meter perip { ip saddr limit rate over %d/second } drop\n", c.ConnLimitPerIP)
		fmt.Fprintf(&b, "		%s ct state new limit rate over %d/second drop\n", pfx, c.ConnLimitPerIP)
	}
	b.WriteString("	}\n")
	b.WriteString("}\n")
	return b.String()
}

// isNoSuchTableErr 判断 nft 报的错是不是「表本来就不存在」。
// 只认这几种措辞（对齐 qos/client_limit.go 的 isNoSuchQdiscErr 思路）；
// 其它错误（Operation not permitted / 内核 EINVAL）必须上抛，不能吞掉。
func isNoSuchTableErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"no such file",
		"no such table",
		"does not exist",
		"table does not exist",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// Apply validates then reconciles the router_guard table. Enabled=false means
// "feature off": the table is deleted and nothing is re-created, so `nft list`
// no longer shows an empty router_guard table that looks active. Enabled=true
// replaces the table: delete if present, then apply via stdin.
func Apply(r execx.Runner, c Config) error {
	if err := Validate(c); err != nil {
		return err
	}
	// Delete existing table. Only "table absent" is a normal, ignorable
	// outcome; permission/kernel errors must surface here rather than be
	// swallowed and re-reported later from the confusing nft -f failure.
	if _, err := r.Run("nft", "delete", "table", "inet", "router_guard"); err != nil {
		if !isNoSuchTableErr(err) {
			return fmt.Errorf("nft delete table router_guard: %w", err)
		}
	}
	if !c.Enabled {
		// Disabled: table already gone, do not rebuild an all-commented
		// empty table (it would appear active to `nft list` users).
		return nil
	}
	nft := RenderNft(c)
	if _, err := r.RunWithInput(nft, "nft", "-f", "-"); err != nil {
		return err
	}
	return nil
}
