// Package dhcp 的租约写操作：一键回收、一键加入静态。
//
// 数据源（审计用，别再猜）：
//   - 租约行来自 dnsmasq 租约文件（默认 /var/lib/misc/dnsmasq.leases，
//     可用 MGM_DHCP_LEASES_FILE 或 Applier.LeasesPath 覆盖）。每行 5 段，
//     空格分隔：<过期unix秒> <MAC> <IP> <主机名|*> <客户端ID|*>。
//     过期时间戳为 0 表示「无限期」（dnsmasq 对 infinite lease 的写盘形式）。
//   - 静态保留来自 ServerConfig.StaticLeases（store 键 dhcp/server 的
//     static_leases 数组），渲染为 dhcp-host=<mac>,<ip>[,<hostname>]。
//
// 回收能不能真的「踢掉」客户端，取决于 dnsmasq 是否支持 DHCPFORCERENEW。
// dnsmasq 2.90 的 --help 里没有 force-renew 这类选项（只有 dhcp-option-force，
// 那是「强制下发 option」不是「强制客户端续租」），所以本实现不去发那种报文，
// 而是做两件真实生效的事：删租约行（路由器这边释放 IP）+ 删邻居表项
// （ip neigh del，让数据面不再把包转发到那台设备）。客户端要等到自己续租
// （T1 = 租期的 50%）或重新 DHCPDISCOVER 才会拿到新地址——这一点在
// ReclaimResult 里用 Note 如实告诉调用方，不假装「已强制断开」。
package dhcp

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// 租约状态取值，供前端区分「无限期」「已过期」与「进行中」。
// 之前 RemainingSec=0 把这两种都吞成 0，前端只能一律显示「已过期」。
const (
	LeaseStateActive   = "active"   // 有到期时间且未到
	LeaseStateExpired  = "expired"  // 有到期时间且已过
	LeaseStateInfinite = "infinite" // 过期时间戳 <= 0，dnsmasq 表示无限期
)

// ReclaimResult 是「强制断开」一次操作的真实结果。
type ReclaimResult struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
	// LeaseRemoved 表示租约文件里确实删掉了一行（路由器侧释放了 IP）。
	LeaseRemoved bool `json:"lease_removed"`
	// NeighRemoved 表示删掉了邻居表项（ip neigh del 成功）。
	NeighRemoved bool `json:"neigh_removed"`
	// ForcedRenew 恒为 false：dnsmasq 不支持 DHCPFORCERENEW，见文件头。
	ForcedRenew bool `json:"forced_renew"`
	// Note 是给用户看的一句话，说明实际发生了什么、还差什么。
	Note string `json:"note"`
}

// ReclaimLease 从租约文件删掉 MAC/IP 匹配的那一行，并尝试删除邻居表项。
//
// 删除策略：以 IP 为主键、MAC 为次键——同一 IP 只可能有一条租约，而 MAC
// 理论上也能对应一行；先按 IP 命中，IP 为空再退回 MAC。找不到返回
// LeaseRemoved=false 并在 Note 里说明，而不是假装删了。
//
// 租约文件用「读全量 → 过滤 → 原子写回（临时文件 + rename）」。
// rename 在同一目录内是原子的，dnsmasq 读到的要么是旧文件要么是新文件，
// 不会读到半截。
func ReclaimLease(path, mac, ip string, runner execx.Runner) (ReclaimResult, error) {
	res := ReclaimResult{MAC: mac, IP: ip}
	if path == "" {
		path = defaultLeasesPath()
	}
	macN := normalizeMAC(mac)

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			// 没有租约文件不是错误：可能 DHCP 没开/没客户端。
			res.Note = "租约文件不存在（dnsmasq 未运行或从未分配），无可回收条目"
			return res, nil
		}
		return res, fmt.Errorf("read leases: %w", err)
	}

	matchedIP := strings.TrimSpace(ip)
	var kept strings.Builder
	removedLine := ""
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		f := strings.Fields(trimmed)
		// 至少要有 expiry/mac/ip 三段才可能是租约行；其余原样保留。
		if len(f) >= 3 && removedLine == "" {
			lineIP := f[2]
			lineMAC := normalizeMAC(f[1])
			hit := false
			if matchedIP != "" {
				hit = lineIP == matchedIP
			} else if macN != "" {
				hit = lineMAC == macN
			}
			if hit {
				removedLine = trimmed
				matchedIP = lineIP // 回填真实 IP，邻居表要用
				res.IP = lineIP
				continue
			}
		}
		kept.WriteString(line)
		kept.WriteString("\n")
	}

	if removedLine == "" {
		res.Note = "租约文件中未找到匹配条目（可能已过期或被客户端释放）"
		return res, nil
	}

	if err := writeFileAtomic(path, []byte(kept.String())); err != nil {
		return res, fmt.Errorf("rewrite leases: %w", err)
	}
	res.LeaseRemoved = true

	// 删邻居表项：让数据面立刻不再把包发去那台设备。尽力而为——
	// 没 iproute2 / 没该表项都会失败，失败不影响租约已删的事实。
	if runner != nil && matchedIP != "" {
		if _, err := runner.Run("ip", "neigh", "del", matchedIP); err == nil {
			res.NeighRemoved = true
		} else {
			// 退回 flush：有的 busybox ip 不认「del <ip>」这种简写。
			if _, err2 := runner.Run("ip", "neigh", "flush", "to", matchedIP); err2 == nil {
				res.NeighRemoved = true
			}
		}
	}

	res.Note = "已删除租约行并释放路由器侧 IP"
	if res.NeighRemoved {
		res.Note += "、已清除邻居表项"
	}
	res.Note += "；dnsmasq 不支持 DHCPFORCERENEW，客户端不会立即被踢下线，" +
		"将在下次续租（T1 ≈ 租期一半）或重新 DHCPDISCOVER 时拿到新地址"
	return res, nil
}

// BuildStaticFromLease 从一条租约生成一条静态保留（dhcp-host）。
//
// 直接复用租约里的 MAC/IP/主机名，调用方无需手抄。主机名清洗为 dnsmasq
// 接受的字符集（字母数字 -._），清洗后为空则不带主机名。MAC 为空或非法、
// IP 为空或非法都返回错误——宁可拒绝，不写一条 dnsmasq 会忽略的坏行。
func BuildStaticFromLease(mac, ip, hostname string) (StaticLease, error) {
	m, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil {
		return StaticLease{}, fmt.Errorf("invalid mac %q: %w", mac, err)
	}
	if net.ParseIP(strings.TrimSpace(ip)) == nil {
		return StaticLease{}, fmt.Errorf("invalid ip %q", ip)
	}
	hn := sanitizeDHCPHostname(hostname)
	return StaticLease{
		MAC:      m.String(), // 归一成 aa:bb:cc:dd:ee:ff
		IP:       strings.TrimSpace(ip),
		Hostname: hn,
	}, nil
}

// sanitizeDHCPHostname 只保留 dnsmasq dhcp-host 主机名允许的字符，
// 去掉首尾连字符（RFC 952/1123 约束，和 ValidateConfig 一致）。
func sanitizeDHCPHostname(s string) string {
	var b strings.Builder
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_'
		if ok {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 253 {
		out = out[:253]
	}
	return out
}

// writeFileAtomic 原子写：同目录临时文件 → fsync → rename。
// 保留原文件权限；新文件用 0644（dnsmasq 租约文件常规权限）。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	mode := os.FileMode(0644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".leases.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// LeaseState 依据到期时间戳与当前时间判定状态。
// 与 Frontend 的「无限期/已过期/剩余」三态对应。
func LeaseState(expiry int64, now time.Time) string {
	switch {
	case expiry <= 0:
		return LeaseStateInfinite
	case expiry > now.Unix():
		return LeaseStateActive
	default:
		return LeaseStateExpired
	}
}
