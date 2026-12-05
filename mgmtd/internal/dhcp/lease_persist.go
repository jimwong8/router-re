// Package dhcp 的租约持久化：把 dnsmasq 的运行时租约文件定期备份到
// /var/lib/router-re/leases.bak。
//
// 为什么需要：/var/lib/misc/dnsmasq.leases 是 dnsmasq 的运行时状态文件，
// 有的发行版把它放在 tmpfs（/var 未持久化）或开机由 dnsmasq 清空，
// 重启后所有租约消失——前端「剩余租期」全空，静态/动态判断也随之失真。
//
// 为什么只做备份、不做自动回灌：
//
//	dnsmasq 在启动时自己读写这个文件，外部写入的「未来过期时间」行它能识别
//	（格式完全相同），但那是「恢复上一次的客户端地址分配」，不是无损操作：
//	回灌的行如果与当前 dhcp-host / dhcp-range 冲突，dnsmasq 会在启动时丢弃
//	或按自己的规则重分地址，而失败是静默的。没有在真机 dnsmasq 上验证过
//	这一行为之前，覆盖运行时文件属于「赌一把」，收益（少几条租约记录）
//	远小于风险（启动直接带错租约、排查不出来）。所以这里只备份 + 提供回灌
//	检查函数 RestoreLeasesIfMissing，由调用方显式决定是否执行，默认不自动跑。
package dhcp

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	// DefaultLeaseBackupPath 是租约备份文件位置。
	DefaultLeaseBackupPath = "/var/lib/router-re/leases.bak"
	// DefaultLeaseInterval 是定时备份间隔（30 分钟）。
	DefaultLeaseInterval = 30 * 60 // 秒
)

// BackupLeases 把租约文件 src 复制到 dst，原子写（先写临时文件再 rename）。
//
// 源文件不存在时返回 (false, nil)：没有租约不是错误，不该让调用方告警。
// 其它错误原样返回，由调用方决定记录还是忽略——备份失败不该拖垮 dhcp 下发。
func BackupLeases(src, dst string) (bool, error) {
	if src == "" {
		src = DefaultLeasesPath
	}
	if dst == "" {
		dst = DefaultLeaseBackupPath
	}
	f, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("open %s: %w", src, err)
	}
	defer f.Close()

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".leases.bak.*")
	if err != nil {
		return false, fmt.Errorf("create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	// rename 成功后再 Remove 是无害的 no-op，失败路径则不留下半截文件。
	defer os.Remove(tmpName)

	if _, err := io.Copy(tmp, f); err != nil {
		tmp.Close()
		return false, fmt.Errorf("copy leases: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return false, fmt.Errorf("sync leases backup: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return false, fmt.Errorf("close leases backup: %w", err)
	}
	if err := os.Chmod(tmpName, 0644); err != nil {
		return false, fmt.Errorf("chmod leases backup: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return false, fmt.Errorf("rename leases backup: %w", err)
	}
	return true, nil
}

// RestoreLeasesIfMissing 在 src 不存在而 backup 存在时，把备份复制到 src。
//
// 返回 (restored, reason, err)：
//   - src 已存在          → (false, "leases file exists", nil)，不做任何事
//   - backup 不存在       → (false, "no backup", nil)
//   - 备份为空文件        → (false, "backup empty", nil)
//   - 其它               → (true, "", nil) 或错误
//
// 注意：本函数只做文件复制，不在包内自动调用；dnsmasq 是否接受外部写入
// 的 leases 文件尚未在真机上验证（见文件头注释），调用方需自行决定。
func RestoreLeasesIfMissing(src, backup string) (bool, string, error) {
	if src == "" {
		src = DefaultLeasesPath
	}
	if backup == "" {
		backup = DefaultLeaseBackupPath
	}
	if _, err := os.Stat(src); err == nil {
		return false, "leases file exists", nil
	} else if !os.IsNotExist(err) {
		return false, "", fmt.Errorf("stat %s: %w", src, err)
	}
	st, err := os.Stat(backup)
	if err != nil {
		if os.IsNotExist(err) {
			return false, "no backup", nil
		}
		return false, "", fmt.Errorf("stat %s: %w", backup, err)
	}
	if st.Size() == 0 {
		return false, "backup empty", nil
	}
	if _, err := BackupLeases(backup, src); err != nil {
		return false, "", fmt.Errorf("restore leases: %w", err)
	}
	return true, "", nil
}

// BackupLeasesOnce 用本 Applier 的租约文件路径备份到 dst（默认
// DefaultLeaseBackupPath）。返回是否真的备份了（源文件不存在 → false, nil）。
func (a *Applier) BackupLeasesOnce(dst string) (bool, error) {
	return BackupLeases(a.leaseFile(), dst)
}

// WatchLeases 每 interval 秒把租约文件备份到 dst，直到 stop 关闭。
//
// 返回的 channel 在 goroutine 退出后关闭；备份错误只通过 onErr 上报
// （可为 nil），不中断循环——一次读失败不该让后续 30 分钟的备份都没了。
// interval <= 0 时用 DefaultLeaseInterval。
func (a *Applier) WatchLeases(stop <-chan struct{}, interval int, dst string, onErr func(error)) <-chan struct{} {
	if interval <= 0 {
		interval = DefaultLeaseInterval
	}
	if dst == "" {
		dst = DefaultLeaseBackupPath
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// 启动时立即备份一次：上次运行到现在的租约在重启后仍然有效，
		// 等满 30 分钟才第一次备份，中间崩溃就又丢了一整轮。
		if _, err := a.BackupLeasesOnce(dst); err != nil && onErr != nil {
			onErr(err)
		}
		ticker := time.NewTicker(time.Duration(interval) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if _, err := a.BackupLeasesOnce(dst); err != nil && onErr != nil {
					onErr(err)
				}
			}
		}
	}()
	return done
}

// randomToken 仅用于日志相关性时区分不同备份轮次（可选辅助）。
func randomToken() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000"
	}
	return hex.EncodeToString(b[:])
}
