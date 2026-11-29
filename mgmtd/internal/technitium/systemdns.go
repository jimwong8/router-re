package technitium

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

const (
	// SystemDNSNameserver 是接管后系统解析器唯一使用的上游。
	SystemDNSNameserver = "127.0.0.1"

	resolverModeFile            = "file"
	resolverModeSystemdResolved = "systemd-resolved"
	resolverModeUnsupported     = "unsupported"
)

// SystemDNSStatus 是系统主 DNS 接管的运行态。Active 只根据真实系统配置判断，
// 不信任 Config 里的开关值；UI 可据此发现"配置关了但系统仍被接管"的漂移。
type SystemDNSStatus struct {
	Active            bool     `json:"active"`
	Mode              string   `json:"mode"`
	Nameservers       []string `json:"nameservers"`
	OriginalAvailable bool     `json:"original_available"`
	Drift             bool     `json:"drift"`
	Message           string   `json:"message,omitempty"`
}

// PreflightError 表示接管前的安全检查失败（本机实例/53 端口/上游死循环）。
// handler 据此返回 422，而不是把配置/连通性问题误报成 500。
type PreflightError struct{ Err error }

func (e *PreflightError) Error() string {
	if e == nil || e.Err == nil {
		return "preflight error"
	}
	return e.Err.Error()
}
func (e *PreflightError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// SystemDNSManager 管理"系统主 DNS → 本机 Technitium"的接管与回滚。
//
// 支持两种解析器：
//   - 普通 /etc/resolv.conf 文件（当前 132）：原子替换，原文件备份到 StateDir。
//   - /etc/resolv.conf -> /run/systemd/resolve/stub-resolv.conf：写 resolved.conf.d
//     drop-in 并重启 systemd-resolved，关闭时删除 drop-in。
//
// 其它软链（例如 NetworkManager 直接托管）拒绝接管，避免替换软链后破坏网络管理。
type SystemDNSManager struct {
	Runner execx.Runner

	ResolvConfPath      string
	StateDir            string
	ResolvedDropInPath  string
	InstallerBackupPath string

	// ProbeSystem 在切换后通过系统解析器验证真实 DNS；测试可注入失败以验证回滚。
	ProbeSystem func(context.Context) error

	mu sync.Mutex
}

func runnerIsNil(r execx.Runner) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

// NewSystemDNSManager 返回生产默认路径的 manager。测试应显式覆盖路径与 ProbeSystem。
func NewSystemDNSManager(r execx.Runner) *SystemDNSManager {
	if runnerIsNil(r) {
		r = execx.DefaultRunner{}
	}
	return &SystemDNSManager{
		Runner:              r,
		ResolvConfPath:      "/etc/resolv.conf",
		StateDir:            "/var/lib/router-re/technitium",
		ResolvedDropInPath:  "/etc/systemd/resolved.conf.d/technitium.conf",
		InstallerBackupPath: "/opt/technitium/dns/resolv.conf.bak",
	}
}

// IsLocalBaseURL 只允许回环地址或 localhost。远程 Technitium 无权接管本机 DNS。
func IsLocalBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// LocalIPs 返回本机所有接口 IP，用于拒绝把本机自己配成 Technitium 上游。
func LocalIPs() ([]net.IP, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip != nil {
			out = append(out, ip)
		}
	}
	return out, nil
}

// ValidateNoLocalForwarders 拒绝 loopback、未指定地址和本机接口 IP，避免
// Technitium 把查询再次发回自己形成 DNS 死循环。forwarder 必须是 IP 或 IP:port。
func ValidateNoLocalForwarders(forwarders []string, localIPs []net.IP) error {
	for _, raw := range forwarders {
		f := strings.TrimSpace(raw)
		if f == "" {
			continue
		}
		ip := parseForwarderIP(f)
		if ip == nil {
			return fmt.Errorf("转发器 %q 不是合法 IP 或 IP:port", f)
		}
		if ip.IsLoopback() {
			return fmt.Errorf("转发器 %q 指向回环地址，会形成 DNS 死循环", f)
		}
		if ip.IsUnspecified() {
			return fmt.Errorf("转发器 %q 不能是未指定地址", f)
		}
		for _, local := range localIPs {
			if local != nil && ip.Equal(local) {
				return fmt.Errorf("转发器 %q 指向本机自身，会形成 DNS 死循环", f)
			}
		}
	}
	return nil
}

// ParseForwarderIP 供 server 层复用同一套 IP / IP:port 解析规则。
func ParseForwarderIP(raw string) net.IP { return parseForwarderIP(raw) }

func parseForwarderIP(raw string) net.IP {
	if ip := net.ParseIP(strings.Trim(raw, "[]")); ip != nil {
		return ip
	}
	host, port, err := net.SplitHostPort(raw)
	if err != nil || port == "" {
		return nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return nil
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

// RenderTakeover 保留 search/domain/options 等非 nameserver 行，删除所有旧
// nameserver，只写入 127.0.0.1，保证"全权接管"而不是多服务器并存。
func RenderTakeover(original []byte) []byte {
	lines := strings.Split(strings.ReplaceAll(string(original), "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			out = append(out, line)
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "nameserver") {
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	out = append(out, "", "nameserver "+SystemDNSNameserver)
	return []byte(strings.Join(out, "\n") + "\n")
}

// RenderResolvedDropIn 让 systemd-resolved 把所有域名(~.)路由到本机 Technitium，
// 关闭 resolved 自身缓存与二次 DNSSEC/DoT，避免和 Technitium 叠加。
func RenderResolvedDropIn() []byte {
	return []byte(`# Managed by router-re Technitium DNS module.
[Resolve]
DNS=127.0.0.1
Domains=~.
FallbackDNS=
Cache=no
DNSSEC=no
DNSOverTLS=no
`)
}

func (m *SystemDNSManager) originalPath() string {
	return filepath.Join(m.StateDir, "resolv.conf.original")
}

func (m *SystemDNSManager) detectMode() (string, error) {
	fi, err := os.Lstat(m.ResolvConfPath)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", m.ResolvConfPath, err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return resolverModeFile, nil
	}
	target, err := os.Readlink(m.ResolvConfPath)
	if err != nil {
		return "", fmt.Errorf("读取 resolv.conf 软链失败: %w", err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(m.ResolvConfPath), target)
	}
	target = filepath.Clean(target)
	base := filepath.Base(target)
	isResolved := (base == "stub-resolv.conf" || base == "resolv.conf") &&
		strings.Contains(filepath.ToSlash(filepath.Dir(target)), "/systemd/resolve")
	if !isResolved {
		return resolverModeUnsupported, fmt.Errorf("不支持直接替换软链 %s -> %s；请先交由 systemd-resolved 管理", m.ResolvConfPath, target)
	}
	return resolverModeSystemdResolved, nil
}

func (m *SystemDNSManager) resolvedActive() bool {
	out, err := m.Runner.Run("systemctl", "is-active", "systemd-resolved")
	return err == nil && strings.TrimSpace(out) == "active"
}

func parseNameservers(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "nameserver") {
			out = append(out, fields[1])
		}
	}
	return out
}

func isFullTakeover(data []byte) bool {
	ns := parseNameservers(data)
	return len(ns) == 1 && ns[0] == SystemDNSNameserver
}

func validateOriginal(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("原解析器配置为空")
	}
	ns := parseNameservers(data)
	if len(ns) == 0 {
		return fmt.Errorf("原解析器配置没有 nameserver")
	}
	for _, n := range ns {
		if n == SystemDNSNameserver || n == "::1" {
			return fmt.Errorf("原解析器备份仍指向 Technitium，不能作为回滚配置")
		}
	}
	return nil
}

// loadOriginal 按优先级取原配置：当前非接管配置 → manager 备份 → 官方安装脚本备份。
// 当前非接管配置优先，确保用户关闭接管后外部修改过 DNS，再次开启会备份最新值。
// 安装脚本可能已先把 resolv.conf 改成 127.0.0.1，此时必须用备份才能恢复。
func (m *SystemDNSManager) loadOriginal() ([]byte, error) {
	if current, err := os.ReadFile(m.ResolvConfPath); err == nil {
		if !isFullTakeover(current) {
			if err := validateOriginal(current); err == nil {
				return current, nil
			}
		}
	}
	if data, err := os.ReadFile(m.originalPath()); err == nil {
		if err := validateOriginal(data); err != nil {
			return nil, fmt.Errorf("原解析器备份损坏: %w", err)
		}
		return data, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("读取原解析器备份失败: %w", err)
	}
	if m.InstallerBackupPath != "" {
		if data, err := os.ReadFile(m.InstallerBackupPath); err == nil {
			if err := validateOriginal(data); err == nil {
				return data, nil
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取安装脚本备份失败: %w", err)
		}
	}
	return nil, fmt.Errorf("找不到可用的原系统 DNS 配置；请确认 %s 或 %s 存在且有效", m.originalPath(), m.InstallerBackupPath)
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	closeWithError := func(op string, cause error) error {
		if closeErr := f.Close(); closeErr != nil {
			return fmt.Errorf("%s: %v; 关闭临时文件也失败: %w", op, cause, closeErr)
		}
		return fmt.Errorf("%s: %w", op, cause)
	}
	if err := f.Chmod(mode); err != nil {
		return closeWithError("设置权限失败", err)
	}
	if _, err := f.Write(data); err != nil {
		return closeWithError("写入临时文件失败", err)
	}
	if err := f.Sync(); err != nil {
		return closeWithError("同步临时文件失败", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("原子替换 %s 失败: %w", path, err)
	}
	return nil
}

func (m *SystemDNSManager) probeSystem(ctx context.Context) error {
	if m.ProbeSystem != nil {
		return m.ProbeSystem(ctx)
	}
	// getent 每次重新读取 resolv.conf，不像 Go net.DefaultResolver 可能缓存旧配置。
	out, err := m.Runner.Run("timeout", "5", "getent", "ahosts", "example.com")
	if err != nil {
		return fmt.Errorf("系统解析器验证失败: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("系统解析器验证失败: getent 返回空结果")
	}
	return nil
}

func (m *SystemDNSManager) restartResolved() error {
	if _, err := m.Runner.Run("systemctl", "restart", "systemd-resolved"); err != nil {
		return err
	}
	out, err := m.Runner.Run("systemctl", "is-active", "systemd-resolved")
	if err != nil || strings.TrimSpace(out) != "active" {
		return fmt.Errorf("systemd-resolved 重启后未处于 active")
	}
	return nil
}

// SetEnabled 执行接管/回滚。enabled=true 时 preflight 必须先通过；任何写入后的
// 验证失败都会恢复原配置。manager 互斥，避免两个请求交错改写 resolv.conf。
func (m *SystemDNSManager) SetEnabled(ctx context.Context, enabled bool, preflight func(context.Context) error) (SystemDNSStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	mode, err := m.detectMode()
	if err != nil {
		statusMode := mode
		if statusMode == "" {
			statusMode = resolverModeUnsupported
		}
		return SystemDNSStatus{Mode: statusMode, Message: err.Error()}, err
	}
	if mode == resolverModeUnsupported {
		return SystemDNSStatus{Mode: mode, Message: "不支持的解析器软链"}, fmt.Errorf("不支持当前 resolv.conf 软链模式")
	}
	if mode == resolverModeSystemdResolved {
		return m.setResolved(ctx, enabled, preflight)
	}
	return m.setFileResolver(ctx, enabled, preflight)
}

func (m *SystemDNSManager) restoreOriginal(original []byte) error {
	if err := atomicWrite(m.ResolvConfPath, original, 0o644); err != nil {
		return err
	}
	got, err := os.ReadFile(m.ResolvConfPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, original) {
		return fmt.Errorf("回滚后回读 resolv.conf 不一致")
	}
	return nil
}

func (m *SystemDNSManager) setFileResolver(ctx context.Context, enabled bool, preflight func(context.Context) error) (SystemDNSStatus, error) {
	if enabled {
		if preflight != nil {
			if err := preflight(ctx); err != nil {
				return SystemDNSStatus{Mode: resolverModeFile}, &PreflightError{Err: err}
			}
		}
		original, err := m.loadOriginal()
		if err != nil {
			return SystemDNSStatus{Mode: resolverModeFile}, err
		}
		// 每次都刷新备份：当前若已是非接管配置，保存的是最新原值；当前若仍是
		// 接管配置，loadOriginal 来自旧备份/安装脚本备份，重写保持幂等。
		if err := atomicWrite(m.originalPath(), original, 0o600); err != nil {
			return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("备份原解析器失败: %w", err)
		}
		desired := RenderTakeover(original)
		if err := atomicWrite(m.ResolvConfPath, desired, 0o644); err != nil {
			return SystemDNSStatus{Mode: resolverModeFile}, err
		}
		if got, err := os.ReadFile(m.ResolvConfPath); err != nil || !bytes.Equal(got, desired) {
			if rbErr := m.restoreOriginal(original); rbErr != nil {
				return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("接管后回读不一致；回滚也失败: %w", rbErr)
			}
			return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("接管后回读 resolv.conf 不一致，已恢复原配置")
		}
		if err := m.probeSystem(ctx); err != nil {
			if rbErr := m.restoreOriginal(original); rbErr != nil {
				return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("接管验证失败: %v；回滚也失败: %w", err, rbErr)
			}
			return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("接管验证失败，已恢复原系统 DNS: %w", err)
		}
		return m.statusFile()
	}

	original, err := m.loadOriginal()
	if err != nil {
		return SystemDNSStatus{Mode: resolverModeFile}, err
	}
	current, err := os.ReadFile(m.ResolvConfPath)
	if err != nil {
		return SystemDNSStatus{Mode: resolverModeFile}, err
	}
	if !bytes.Equal(current, original) {
		if err := m.restoreOriginal(original); err != nil {
			return SystemDNSStatus{Mode: resolverModeFile}, err
		}
	}
	got, err := os.ReadFile(m.ResolvConfPath)
	if err != nil || !bytes.Equal(got, original) {
		return SystemDNSStatus{Mode: resolverModeFile}, fmt.Errorf("回滚后回读 resolv.conf 不一致")
	}
	return m.statusFile()
}

func (m *SystemDNSManager) rollbackResolved() error {
	var errs []string
	if err := os.Remove(m.ResolvedDropInPath); err != nil && !os.IsNotExist(err) {
		errs = append(errs, "删除 drop-in: "+err.Error())
	}
	if err := m.restartResolved(); err != nil {
		errs = append(errs, "重启 systemd-resolved: "+err.Error())
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "；"))
	}
	return nil
}

func (m *SystemDNSManager) setResolved(ctx context.Context, enabled bool, preflight func(context.Context) error) (SystemDNSStatus, error) {
	if enabled {
		if !m.resolvedActive() {
			return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("systemd-resolved 未运行，无法安全接管")
		}
		if preflight != nil {
			if err := preflight(ctx); err != nil {
				return SystemDNSStatus{Mode: resolverModeSystemdResolved}, &PreflightError{Err: err}
			}
		}
		if err := atomicWrite(m.ResolvedDropInPath, RenderResolvedDropIn(), 0o644); err != nil {
			return SystemDNSStatus{Mode: resolverModeSystemdResolved}, err
		}
		if err := m.restartResolved(); err != nil {
			if rbErr := m.rollbackResolved(); rbErr != nil {
				return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("应用 systemd-resolved 配置失败: %v；回滚也失败: %w", err, rbErr)
			}
			return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("应用 systemd-resolved 配置失败，已恢复: %w", err)
		}
		if err := m.probeSystem(ctx); err != nil {
			if rbErr := m.rollbackResolved(); rbErr != nil {
				return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("接管验证失败: %v；回滚也失败: %w", err, rbErr)
			}
			return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("接管验证失败，已恢复 systemd-resolved: %w", err)
		}
		return m.statusResolved()
	}

	if err := os.Remove(m.ResolvedDropInPath); err != nil && !os.IsNotExist(err) {
		return SystemDNSStatus{Mode: resolverModeSystemdResolved}, err
	}
	if m.resolvedActive() {
		if err := m.restartResolved(); err != nil {
			return SystemDNSStatus{Mode: resolverModeSystemdResolved}, err
		}
	}
	if _, err := os.Stat(m.ResolvedDropInPath); err == nil {
		return SystemDNSStatus{Mode: resolverModeSystemdResolved}, fmt.Errorf("回滚后 drop-in 仍存在")
	} else if !os.IsNotExist(err) {
		return SystemDNSStatus{Mode: resolverModeSystemdResolved}, err
	}
	return m.statusResolved()
}

func (m *SystemDNSManager) originalAvailable() bool {
	if data, err := os.ReadFile(m.originalPath()); err == nil && validateOriginal(data) == nil {
		return true
	}
	if data, err := os.ReadFile(m.ResolvConfPath); err == nil && !isFullTakeover(data) && validateOriginal(data) == nil {
		return true
	}
	if m.InstallerBackupPath != "" {
		if data, err := os.ReadFile(m.InstallerBackupPath); err == nil && validateOriginal(data) == nil {
			return true
		}
	}
	return false
}

func (m *SystemDNSManager) statusFile() (SystemDNSStatus, error) {
	data, err := os.ReadFile(m.ResolvConfPath)
	if err != nil {
		return SystemDNSStatus{Mode: resolverModeFile}, err
	}
	return SystemDNSStatus{
		Active:            isFullTakeover(data),
		Mode:              resolverModeFile,
		Nameservers:       parseNameservers(data),
		OriginalAvailable: m.originalAvailable(),
	}, nil
}

func (m *SystemDNSManager) statusResolved() (SystemDNSStatus, error) {
	_, err := os.Stat(m.ResolvedDropInPath)
	dropInExists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return SystemDNSStatus{Mode: resolverModeSystemdResolved}, err
	}
	active := dropInExists && m.resolvedActive()
	ns := []string{}
	if active {
		ns = []string{SystemDNSNameserver}
	}
	return SystemDNSStatus{Active: active, Mode: resolverModeSystemdResolved, Nameservers: ns, OriginalAvailable: m.originalAvailable()}, nil
}

// Status 返回真实系统状态，不修改任何文件。
func (m *SystemDNSManager) Status() (SystemDNSStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mode, err := m.detectMode()
	if err != nil {
		statusMode := mode
		if statusMode == "" {
			statusMode = resolverModeUnsupported
		}
		return SystemDNSStatus{Mode: statusMode, Message: err.Error()}, err
	}
	if mode == resolverModeSystemdResolved {
		return m.statusResolved()
	}
	return m.statusFile()
}

// ProbeLocalDNS 直接查询 127.0.0.1:53，不经过系统解析器，用于接管前证明
// Technitium 的 DNS 数据面真的可用（HTTP API 200 不代表 53 端口能解析）。
func (c *Client) ProbeLocalDNS(ctx context.Context, name string) error {
	if name == "" {
		name = "example.com"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, SystemDNSNameserver+":53")
		},
	}
	if _, err := resolver.LookupHost(ctx, name); err != nil {
		return fmt.Errorf("本机 Technitium DNS 解析失败: %w", err)
	}
	return nil
}
