package server

import (
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/wanaccess"
)

// WAN 接入的「详情」类附加接口。
//
// 单独成一个文件（而不是往 wan_access.go 里加）：列表页每行要展示
// 非 PPPoE 线路的地址 / 网关 / DNS / 在线时长，而这些数据的取法和 pppd
// 那条路完全不同（读默认路由和 resolv.conf，而不是 pidfile），混在
// 一起会让原本"只判断 pppd"的函数悄悄长出第二套语义。
//
// 路由由 registerWANDetailRoutes 注册。和 dhcp_lease_ext.go / policy_stats_ext.go
// 一样，本文件只提供注册函数，由 server.go 的路由装配处调用一次
// （s.registerWANDetailRoutes(s.mux)）；这样既不用动 wan_access.go，
// 也不会和别的任务在同一段代码上打架。
//
// 路径挂在 /api/v1/wan/access 下、和 /list 同级：
//   - GET /api/v1/wan/access/detail?iface=net1   单条
//   - GET /api/v1/wan/access/details?ifaces=a,b  批量（列表页用）

// registerWANDetailRoutes 注册详情路由。
func (s *Server) registerWANDetailRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/wan/access/detail", s.auth(s.handleWANAccessDetail))
	mux.HandleFunc("GET /api/v1/wan/access/details", s.auth(s.handleWANAccessDetails))
}

// wanDetail 是列表页每一行需要的补充信息。字段命名刻意和
// wanaccess.Status 对齐（ip / peer / dns / uptime_sec / default_route），
// 前端一套渲染逻辑就能同时吃 PPPoE 和 DHCP/静态。
type wanDetail struct {
	Iface string `json:"iface"`
	Type  string `json:"type"`
	// Online：PPPoE 是 pppd 在跑且拿到地址；DHCP/静态是有非链路本地
	// IPv4。停用的线路一律 false——配置留着但没在拨，不能画绿点。
	Online bool `json:"online"`
	// IP 本端地址；Gateway 是"对端"：PPPoE 是 BRAS，DHCP 是默认网关，
	// 静态是配置里的网关。前端把它填进「对端地址」列，不再恒为 —。
	IP           string   `json:"ip,omitempty"`
	Gateway      string   `json:"gateway,omitempty"`
	DNS          []string `json:"dns,omitempty"`
	UptimeSec    int      `json:"uptime_sec,omitempty"`
	DefaultRoute bool     `json:"default_route"`
	// Source 说明这几个值是从哪读的，排查"界面显示不对"时先看它。
	Source string `json:"source,omitempty"`
	Note   string `json:"note,omitempty"`
}

// handleWANAccessDetail 返回单条线路的补充状态。
//
// 为什么不复用 /api/v1/wan/access：那个接口返回完整 spec（定时重拨、
// 错误网段等大字段），列表刷新时 N 条线各拉一次是浪费；而且它的 status
// 对非 PPPoE 类型只能报"pppd 未在运行"，这正是状态列恒为「—」的原因。
func (s *Server) handleWANAccessDetail(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "net1"
	}
	if !wanaccess.IfaceOK(iface) {
		writeJSON(w, 422, errBody(10560, "invalid iface", iface))
		return
	}
	writeJSON(w, 200, map[string]interface{}{"detail": s.wanDetailFor(iface)})
}

// handleWANAccessDetails 批量版本，前端刷新列表只打一次。
func (s *Server) handleWANAccessDetails(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("ifaces")
	if q == "" {
		writeJSON(w, 422, errBody(10561, "ifaces required", "用 ifaces=net1,net2 指定"))
		return
	}
	ifaces := strings.Split(q, ",")
	if len(ifaces) > 64 {
		writeJSON(w, 422, errBody(10562, "too many ifaces", "一次最多 64 个"))
		return
	}
	out := make([]wanDetail, 0, len(ifaces))
	seen := map[string]bool{}
	for _, iface := range ifaces {
		iface = strings.TrimSpace(iface)
		// 非法名字静默跳过而不是整批 422：列表页里混进一个脏参数
		// 不该让所有行都失去详情。
		if iface == "" || !wanaccess.IfaceOK(iface) || seen[iface] {
			continue
		}
		seen[iface] = true
		out = append(out, s.wanDetailFor(iface))
	}
	writeJSON(w, 200, map[string]interface{}{"details": out, "count": len(out)})
}

// wanDetailFor 按 spec 类型分派。Spec 走 s.wanAccessSpec，和保存/列表
// 用的是同一份归一化逻辑（enabled 缺省补 true、老配置单位换算）。
func (s *Server) wanDetailFor(iface string) wanDetail {
	spec := s.wanAccessSpec(iface)
	var d wanDetail
	switch spec.Type {
	case wanaccess.TypePPPoE:
		d = pppoeDetail(iface)
	case wanaccess.TypeStatic:
		d = nonPPPoEDetail(iface, spec.Static)
	default:
		d = nonPPPoEDetail(iface, nil)
	}
	d.Iface = iface
	d.Type = string(spec.Type)
	// 停用线路即使 pppd 还残留也不显示在线：它不是这条线路被期望的状态。
	d.Online = d.Online && spec.IsEnabled()
	return d
}

// pppoeDetail 把 wanaccess.Status 映射成同一个形状。
func pppoeDetail(iface string) wanDetail {
	st := wanaccess.StatusOf(iface)
	src := "pppd"
	if st.PPPIFace != "" {
		src += " " + st.PPPIFace
	}
	return wanDetail{
		Online:       st.Running && st.IP != "",
		IP:           st.IP,
		Gateway:      st.Peer,
		DNS:          st.DNS,
		UptimeSec:    st.UptimeSec,
		DefaultRoute: st.DefaultRoute,
		Source:       src,
		Note:         st.Note,
	}
}

// nonPPPoEDetail 读 DHCP / 静态线路的真实状态。全部只读，不碰系统配置。
//
//   - 地址与在线：标准库拿接口地址；169.254/16 是 DHCP 失败时的链路本地
//     地址，不能算在线，要单独提示，否则用户会以为"有 IP 却没网"是别的问题。
//   - 网关："对端"对非拨号线路就是默认路由的下一跳（/proc/net/route）；
//     静态线路没配默认路由时退回配置里的 gateway。
//   - DNS：先看 systemd-resolved 的 upstream 文件，再看 /etc/resolv.conf；
//     都没有时静态线路用配置里的 dns。
//   - 在线时长：只能近似（见 ifaceUpSeconds），拿不到就 0，前端显示 —。
func nonPPPoEDetail(iface string, st *wanaccess.Static) wanDetail {
	d := wanDetail{Source: "ip addr / route / resolv.conf"}

	if ip, up := ifaceIPv4(iface); !up || ip == "" {
		d.Note = "接口没有 IPv4 地址（DHCP 未获取或链路未插）"
	} else if strings.HasPrefix(ip, "169.254.") {
		d.Note = "只有链路本地地址 " + ip + "，DHCP 还没拿到租约"
	} else {
		d.IP = ip
		d.Online = true
	}

	if gw := defaultGateway(iface); gw != "" {
		d.Gateway = gw
		d.DefaultRoute = true
	} else if st != nil && st.Gateway != "" {
		d.Gateway = st.Gateway
		d.Note = appendNote(d.Note, "没有走本接口的默认路由；对端取自静态配置")
	}

	d.DNS = systemDNS()
	if len(d.DNS) == 0 && st != nil {
		d.DNS = append([]string(nil), st.DNS...)
	}

	d.UptimeSec = ifaceUpSeconds(iface)
	return d
}

func appendNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "；" + b
}

// ifaceIPv4 返回接口第一个 IPv4 和 IFF_UP 是否置位。
// 地址为零值但 up=true 表示"链路起来了但没拿到租约"，调用方要区别对待。
func ifaceIPv4(iface string) (string, bool) {
	nif, err := net.InterfaceByName(iface)
	if err != nil {
		return "", false
	}
	up := nif.Flags&net.FlagUp != 0
	addrs, err := nif.Addrs()
	if err != nil {
		return "", up
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil {
				return v4.String(), up
			}
		}
	}
	return "", up
}

// defaultGateway 从 /proc/net/route 取该接口默认路由的下一跳。
//
// 网关字段是 8 位小端十六进制（C0A80101 是 192.168.1.1 的反写），
// 直接当大端解析会得到 1.1.168.192 —— 看起来像个地址，实际是错的，
// 所以必须逐字节按小端顺序还原。
func defaultGateway(iface string) string {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for i, line := range strings.Split(string(b), "\n") {
		if i == 0 {
			continue // 表头
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		if f[0] != iface || f[1] != "00000000" {
			continue
		}
		if gw := hexLEToDotted(f[2]); gw != "" {
			return gw
		}
	}
	return ""
}

// hexLEToDotted 把 /proc/net/route 的 8 位小端十六进制还原成点分地址。
func hexLEToDotted(h string) string {
	if len(h) != 8 {
		return ""
	}
	var b [4]byte
	for i := 0; i < 4; i++ {
		var v byte
		for j := 0; j < 2; j++ {
			c := h[i*2+j]
			var n byte
			switch {
			case c >= '0' && c <= '9':
				n = c - '0'
			case c >= 'A' && c <= 'F':
				n = c - 'A' + 10
			case c >= 'a' && c <= 'f':
				n = c - 'a' + 10
			default:
				return ""
			}
			v = v<<4 | n
		}
		b[i] = v
	}
	return net.IPv4(b[3], b[2], b[1], b[0]).String()
}

// systemDNS 读系统当前生效的 DNS。
//
// 顺序有讲究：systemd-resolved 运行时 /etc/resolv.conf 常常只有
// nameserver 127.0.0.53（本机 stub），那不是"运营商下发的 DNS"，
// 显示出来会误导用户。先读 resolved 自己落盘的 upstream 文件。
func systemDNS() []string {
	for _, p := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var out []string
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "nameserver ") {
				continue
			}
			v := strings.TrimSpace(strings.TrimPrefix(line, "nameserver "))
			if v == "127.0.0.53" || v == "127.0.0.1" || net.ParseIP(v) == nil {
				continue
			}
			out = append(out, v)
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// ifaceUpSeconds 近似"这条地址在线多久"。
//
// DHCP 租约里的 valid_lft 是"还能用多久"而不是"用了多久"，不能用。
// systemd-networkd 维护的租约文件 mtime 近似换发时刻，是唯一能拿到
// 的时间线索；没有就返回 0（前端显示 —），不编一个假的时长。
func ifaceUpSeconds(iface string) int {
	cands := []string{"/run/systemd/netif/leases/" + iface}
	if idx := readStringFile("/sys/class/net/" + iface + "/ifindex"); idx != "" {
		cands = append(cands, "/run/systemd/netif/leases/"+idx)
	}
	for _, p := range cands {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if sec := int(time.Since(fi.ModTime()).Seconds()); sec > 0 {
			return sec
		}
	}
	return 0
}

func readStringFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
