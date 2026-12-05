// Package dhcp 提供 DHCP 配置应用（真实执行 dnsmasq 写入与重载）与租约解析。
package dhcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// Lease 描述 dnsmasq 租约文件中的一条租约记录。
// 解析自 /var/lib/misc/dnsmasq.leases。
type Lease struct {
	Expiry   int64  `json:"expiry"`
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	ClientID string `json:"client_id"`
}

// Applier 执行 DHCP 配置的真实应用（写配置文件 + 重载 dnsmasq）。
// 使用 execx.Runner 执行外部命令（可被测试 FakeRunner 替代）。
type Applier struct {
	R        execx.Runner
	ConfPath string
}

// NewApplier 创建真实 Applier（使用 DefaultRunner 与标准配置路径）。
func NewApplier() *Applier {
	return &Applier{
		R:        execx.DefaultRunner{},
		ConfPath: "/etc/dnsmasq.d/router-re.conf",
	}
}

// Apply 将 DHCPConfig 渲染为 dnsmasq 配置并写入 ConfPath，
// 然后尝试重载 dnsmasq。
//
// Deprecated: 用 ApplyServer。这个路径只渲染 DHCPConfig，不含 domain 和
// 静态租约，而它写的正是 /etc/dnsmasq.d/router-re.conf——和 ApplyServer
// 同一个文件。用它保存一次，另一个入口配好的静态租约就被整份覆盖没了。
// 保留它只是为了不破坏已有调用方，内部已经转调 ApplyServer。
func (a *Applier) Apply(cfg DHCPConfig) error {
	return a.ApplyServer(ServerConfig{DHCPConfig: cfg, Enabled: true})
}

// ApplyServer 把完整的 ServerConfig（含 domain、静态租约、v6、RA）
// 渲染成 dnsmasq 配置并重启服务。
//
// 用 restart 而不是 reload：dnsmasq 的 dhcp-range 变更在 SIGHUP 下不保证
// 生效，只换文件不换运行态，会出现"保存成功但新地址池不生效"。iKuai 的
// dhcp_server.sh 也是 restart。
func (a *Applier) ApplyServer(cfg ServerConfig) error {
	content := cfg.RenderDnsmasq()
	dir := filepath.Dir(a.ConfPath)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}

	// 写之前先留一份旧的：重启失败要能退回去，否则坏配置留在磁盘上，
	// 下次开机 dnsmasq 直接带着它起不来。
	old, hadOld := []byte(nil), false
	if b, err := os.ReadFile(a.ConfPath); err == nil {
		old, hadOld = b, true
	}

	if err := os.WriteFile(a.ConfPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("写 dnsmasq 配置 %s 失败: %w", a.ConfPath, err)
	}

	if err := a.restartDnsmasq(); err != nil {
		// 回滚：有旧内容就写回，没有就删掉这个新文件
		if hadOld {
			if werr := os.WriteFile(a.ConfPath, old, 0644); werr != nil {
				return fmt.Errorf("dnsmasq 重启失败且回滚失败（配置可能已损坏）: 重启=%v 回滚=%v", err, werr)
			}
			return fmt.Errorf("dnsmasq 重启失败，已恢复上一版配置: %w", err)
		}
		_ = os.Remove(a.ConfPath)
		return fmt.Errorf("dnsmasq 重启失败（该配置此前不存在，已删除）: %w", err)
	}
	return nil
}

// restartDnsmasq 重启 dnsmasq，并把两条路径的真实错误都带出来。
//
// 不用 reload：dhcp-range 的变更在 SIGHUP 下不保证生效。
// 失败时不再"重跑一遍"——原实现把所有方法试完后又跑一遍 systemctl 和
// init.d，返回的错误来自第二轮，第一轮的真实原因被覆盖，而且一次失败
// 要等四次超时。
func restartDnsmasq(r execx.Runner) error {
	sysOut, sysErr := r.Run("systemctl", "restart", "dnsmasq")
	if sysErr == nil {
		return nil
	}
	initOut, initErr := r.Run("/etc/init.d/dnsmasq", "restart")
	if initErr == nil {
		return nil
	}
	return fmt.Errorf("systemctl restart: %v (%s); init.d restart: %v (%s)",
		sysErr, strings.TrimSpace(sysOut), initErr, strings.TrimSpace(initOut))
}

// restartDnsmasq 是 Applier 方法的薄封装，供外部调用方（如 server_config.go
// 的包级 Apply）复用同一套重启逻辑，避免两处实现分叉。
func (a *Applier) restartDnsmasq() error {
	return restartDnsmasq(a.R)
}

// parseLeases 解析 dnsmasq 租约文件内容（每行 5 字段：expiry mac ip hostname clientid）。
// hostname 为 "*" 表示无主机名，转为空串。字段不足 4 的行跳过。
func parseLeases(data string) []Lease {
	var result []Lease
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		l := Lease{}
		if len(fields) >= 1 {
			_, _ = fmt.Sscanf(fields[0], "%d", &l.Expiry)
		}
		if len(fields) >= 2 {
			l.MAC = fields[1]
		}
		if len(fields) >= 3 {
			l.IP = fields[2]
		}
		if len(fields) >= 4 {
			l.Hostname = fields[3]
			if l.Hostname == "*" {
				l.Hostname = ""
			}
		}
		if len(fields) >= 5 {
			l.ClientID = fields[4]
		}
		result = append(result, l)
	}
	return result
}

// Leases 解析 /var/lib/misc/dnsmasq.leases，文件不存在时返回空切片和 nil 错误。
func (a *Applier) Leases() ([]Lease, error) {
	data, err := os.ReadFile("/var/lib/misc/dnsmasq.leases")
	if err != nil {
		if os.IsNotExist(err) {
			return []Lease{}, nil
		}
		return nil, fmt.Errorf("read leases: %w", err)
	}
	return parseLeases(string(data)), nil
}
