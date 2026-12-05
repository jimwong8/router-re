package acl

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// ARP/IP-MAC 绑定：把邻居表里看到的在线终端一键固化成 permanent 条目
// （等价 iKuai 的「在线终端 - 绑定 MAC」）。
//
// 安全边界（所有字段都会拼进 `ip neigh` 的参数，且报文来自 HTTP 请求体）：
//   - ip   : net.ParseIP + 拒绝 0.0.0.0 / 组播 / 回环 / 链路本地 / 未指定 / v6
//   - mac  : net.ParseMAC，渲染时统一用 aa:bb:cc:dd:ee:ff 形式
//   - iface: 严格白名单正则（IFNAMSIZ=16 → 1..15 字符），不允许空格 / 斜杠 / 冒号
//
// 命令一律通过 execx.Runner 分参数直传，不经过 shell。

// arpIfaceRe 是绑定接口的白名单：字母数字与 _ . @ -，1..15 字符。
// 比 ValidateIface 更严 —— 绑定场景里 `:`（别名）与 `all` 都不是合法接口。
var arpIfaceRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,15}$`)

// ValidateBindIface 校验绑定接口名。空串被拒绝（ip neigh 的 dev 必填）。
func ValidateBindIface(iface string) error {
	if strings.TrimSpace(iface) == "" {
		return fmt.Errorf("接口名不能为空")
	}
	if !arpIfaceRe.MatchString(iface) {
		return fmt.Errorf("接口名 %q 非法：只允许字母数字和 _ . @ - 且不超过 15 字符", iface)
	}
	return nil
}

// reservedIPNetworks 是 ARP 绑定无意义或不安全的网段：
// 0/8（未指定源）、组播 224/4、保留 240/4（含 255.255.255.255 广播）。
// 回环 127/8 由 ip.IsLoopback 覆盖；链路本地 169.254/16 按现有约定放过
// （IPv4LL 设备在路由/打印场景里常见）。
var reservedIPNetworks = mustCIDRs("0.0.0.0/8", "224.0.0.0/4", "240.0.0.0/4")

func mustCIDRs(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic("acl: bad reserved CIDR " + c) // 常量写死在源码里，解析失败只可能是笔误
		}
		out = append(out, n)
	}
	return out
}

// ValidateBindIP 校验绑定用的主键 IP。只接受 IPv4 全局单播地址。
func ValidateBindIP(ipStr string) (net.IP, error) {
	s := strings.TrimSpace(ipStr)
	ip := net.ParseIP(s)
	if ip == nil {
		return nil, fmt.Errorf("IP %q 格式非法", ipStr)
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return nil, fmt.Errorf("IP %q 不是 IPv4 地址（ARP 绑定仅支持 IPv4）", ipStr)
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return nil, fmt.Errorf("IP %q 是保留/特殊地址，不能绑定", ipStr)
	}
	for _, n := range reservedIPNetworks {
		if n != nil && n.Contains(ip4) {
			return nil, fmt.Errorf("IP %q 落在保留网段 %s，不能绑定", ipStr, n.String())
		}
	}
	return ip4, nil
}

// ValidateBindMAC 校验 MAC，返回归一化的小写冒号形式。
func ValidateBindMAC(macStr string) (string, error) {
	m, err := net.ParseMAC(strings.TrimSpace(macStr))
	if err != nil {
		return "", fmt.Errorf("MAC %q 格式非法", macStr)
	}
	if len(m) != 6 {
		return "", fmt.Errorf("MAC %q 不是 48 位以太网地址", macStr)
	}
	// 组播位（第 1 字节最低位）为 1 的地址不可能是单播终端。
	if m[0]&0x01 != 0 {
		return "", fmt.Errorf("MAC %q 是组播/广播地址，不能绑定", macStr)
	}
	if m.String() == "00:00:00:00:00:00" {
		return "", fmt.Errorf("MAC %q 是全零地址，不能绑定", macStr)
	}
	return m.String(), nil
}

// Binding 是一行待绑定/待解绑的记录（来自请求体）。
type Binding struct {
	Iface string `json:"iface"`
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
}

// BindingRow 是 ListBindings 返回的一行：在线终端 ∪ 已永久绑定。
type BindingRow struct {
	Iface string `json:"iface"`
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	State string `json:"state"` // REACHABLE / STALE / DELAY / PROBE / PERMANENT ...
	Bound bool   `json:"bound"` // 是否已是 permanent（已绑定）
}

// BindResult 是批量绑定/解绑里单条的结果。
type BindResult struct {
	Iface   string `json:"iface"`
	IP      string `json:"ip"`
	MAC     string `json:"mac,omitempty"`
	OK      bool   `json:"ok"`
	Already bool   `json:"already,omitempty"` // 解绑时目标本来就是未绑定
	Error   string `json:"error,omitempty"`
}

// ipNeighRaw 对应 `ip -j neigh show` 的一条。
type ipNeighRaw struct {
	Dev    string   `json:"dev"`
	Dst    string   `json:"dst"`
	LLAddr string   `json:"lladdr"`
	State  []string `json:"state"`
}

func looksLikeIP(s string) bool { return net.ParseIP(s) != nil }

// ListBindings 合并 `ip -j neigh show` 与 permanent 条目。
//
// `ip neigh show` 本身就同时返回动态与 NUD_PERMANENT 条目，所以二者天然在一张表里；
// 这里显式以 (iface, ip) 去重：同一 IP 出现过 permanent 与 stale 两条时，
// 以 permanent 为准（Less 先把 permanent 排前面），bound=true、state=PERMANENT。
func ListBindings(r execx.Runner) ([]BindingRow, error) {
	if r == nil {
		return nil, fmt.Errorf("no runner")
	}
	out, err := r.Run("ip", "-j", "neigh", "show")
	if err != nil {
		return nil, fmt.Errorf("ip neigh show: %w", err)
	}
	return ParseNeighBindings(out)
}

// ParseNeighBindings 解析 `ip -j neigh show` 的 JSON（单独导出便于测试）。
// 无 lladdr 的失败/不完整条目（FAILED/INCOMPLETE）不返回：它们点不了一键绑定。
func ParseNeighBindings(jsonOut string) ([]BindingRow, error) {
	var raw []ipNeighRaw
	if err := json.Unmarshal([]byte(jsonOut), &raw); err != nil {
		return nil, fmt.Errorf("parse neighbor json: %w", err)
	}
	seen := make(map[string]int, len(raw)) // "iface|ip" -> index in rows
	rows := make([]BindingRow, 0, len(raw))
	for _, e := range raw {
		if !looksLikeIP(e.Dst) || strings.TrimSpace(e.Dev) == "" {
			continue
		}
		local := false
		for _, s := range e.State {
			if strings.EqualFold(s, "NOARP") && e.LLAddr == "" {
				local = true // 本机地址，不是终端
			}
		}
		if local {
			continue
		}
		state := ""
		bound := false
		for _, s := range e.State {
			up := strings.ToUpper(s)
			if up == "PERMANENT" {
				bound = true
				state = "PERMANENT"
				break
			}
			if state == "" {
				state = up
			}
		}
		if state == "" {
			state = "UNKNOWN"
		}
		mac := strings.TrimSpace(e.LLAddr)
		if mac == "" {
			if !bound {
				continue // 尚未解析出 MAC 的条目无意义
			}
			state = "PERMANENT"
		}
		key := e.Dev + "|" + e.Dst
		if idx, ok := seen[key]; ok {
			if bound && !rows[idx].Bound {
				rows[idx] = BindingRow{Iface: e.Dev, IP: e.Dst, MAC: mac, State: "PERMANENT", Bound: true}
			}
			continue
		}
		seen[key] = len(rows)
		rows = append(rows, BindingRow{Iface: e.Dev, IP: e.Dst, MAC: mac, State: state, Bound: bound})
	}
	return rows, nil
}

// Bind 把一条邻居固化成永久条目：
//
//	ip neigh replace <ip> lladdr <mac> nud permanent dev <iface>
//
// 用 replace 而不是 add：目标已存在（动态或已绑定）时替换而不报 File exists，
// 重复提交因此是幂等的。
func Bind(r execx.Runner, iface, ip, mac string) error {
	if r == nil {
		return fmt.Errorf("no runner")
	}
	if err := ValidateBindIface(iface); err != nil {
		return err
	}
	ipv4, err := ValidateBindIP(ip)
	if err != nil {
		return err
	}
	normMAC, err := ValidateBindMAC(mac)
	if err != nil {
		return err
	}
	if _, err := r.Run("ip", "neigh", "replace", ipv4.String(),
		"lladdr", normMAC, "nud", "permanent", "dev", iface); err != nil {
		return fmt.Errorf("ip neigh replace: %w", err)
	}
	return nil
}

// Unbind 删除一条永久绑定：
//
//	ip neigh del <ip> dev <iface>
//
// 目标是动态条目时 `ip neigh del` 同样会删掉它（内核会重新学习），
// 这对“取消绑定”是合理语义。条目本就不存在（RTNETLINK answers: No such file
// or address）视为成功，便于批量操作幂等。
func Unbind(r execx.Runner, iface, ip string) (already bool, err error) {
	if r == nil {
		return false, fmt.Errorf("no runner")
	}
	if err := ValidateBindIface(iface); err != nil {
		return false, err
	}
	ipv4, err := ValidateBindIP(ip)
	if err != nil {
		return false, err
	}
	if _, err := r.Run("ip", "neigh", "del", ipv4.String(), "dev", iface); err != nil {
		// `ip neigh del` 对不存在的条目报 "RTNETLINK answers: No such file or address"。
		// 接口不存在是另一类错误（Cannot find device）—— 那个必须如实上报。
		if strings.Contains(err.Error(), "No such file or address") {
			return true, nil // 本来就没绑定
		}
		return false, fmt.Errorf("ip neigh del: %w", err)
	}
	// del 成功。不回读：批量场景每条再跑一次 `ip neigh show` 太贵，
	// 调用方拿到 ok 后由前端整表刷新。
	return false, nil
}

// BindMany 批量绑定。逐条校验，校验失败的不会执行任何命令，
// 也不影响其余条目（每条独立成败，返回与输入同序）。
func BindMany(r execx.Runner, items []Binding, max int) []BindResult {
	res := make([]BindResult, 0, len(items))
	for i, it := range items {
		if max > 0 && i >= max {
			res = append(res, BindResult{Iface: it.Iface, IP: it.IP, MAC: it.MAC, OK: false,
				Error: fmt.Sprintf("超出单次批量上限 %d 条", max)})
			continue
		}
		r0 := BindResult{Iface: it.Iface, IP: it.IP, MAC: it.MAC}
		if err := Bind(r, it.Iface, it.IP, it.MAC); err != nil {
			r0.Error = err.Error()
		} else {
			r0.OK = true
		}
		res = append(res, r0)
	}
	return res
}

// UnbindMany 批量解绑（items 的 MAC 字段被忽略）。
func UnbindMany(r execx.Runner, items []Binding, max int) []BindResult {
	res := make([]BindResult, 0, len(items))
	for i, it := range items {
		if max > 0 && i >= max {
			res = append(res, BindResult{Iface: it.Iface, IP: it.IP, OK: false,
				Error: fmt.Sprintf("超出单次批量上限 %d 条", max)})
			continue
		}
		r0 := BindResult{Iface: it.Iface, IP: it.IP}
		already, err := Unbind(r, it.Iface, it.IP)
		r0.Already = already
		if err != nil {
			r0.Error = err.Error()
		} else {
			r0.OK = true
		}
		res = append(res, r0)
	}
	return res
}
