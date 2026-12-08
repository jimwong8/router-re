package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/system"
	"github.com/jimwong/router-re/mgmtd/internal/wanaccess"
)

// WAN 口接入方式：PPPoE 拨号、DHCP、静态。
//
// 和 /api/v1/pppoe/* 不是一回事：那组是"本机当 AC 给下游拨入"用的，
// 这里管的是"本机怎么上联到运营商"。
//
// 界面保存会顺带把「启用且未在拨号」的 PPPoE 线路拉起来（对齐 iKuai
// __set_poppe 的保存即启动）。已经在拨的线路一律不动，避免保存把正在
// 承载连接的 pppd 踢掉；拨号失败只写进响应的 dial 字段，不让保存失败——
// 配置已经落盘是事实，用 500 掩盖它会让用户以为什么都没写。

const wanAccessSection = "wanaccess"

// boolPtr / isLineEnabled 是「线路启用开关」的公共判断点。巡检和重拨路径
// **必须**走 isLineEnabled，不许直接看 spec.Type 或解引用 Enabled：
// 停用的线路配置还在，按类型判断会让它被当成正常线路继续重拨。
func boolPtr(b bool) *bool { return &b }

func isLineEnabled(sp wanaccess.Spec) bool { return sp.IsEnabled() }

func (s *Server) wanAccessSpec(iface string) wanaccess.Spec {
	var spec wanaccess.Spec
	if raw, _ := s.store.Get(wanAccessSection, iface); raw != "" {
		_ = json.Unmarshal([]byte(raw), &spec)

		// 旧版本把周期存成 cycle_hours（单位小时）。现在改成 cycle_minutes
		// 对齐 iKuai（它的 cycle_rst_time 是分钟）。老配置要按原意换算，
		// 否则用户之前设的"24 小时"会变成 0 = 不周期重拨。
		if spec.TimingReset != nil && spec.TimingReset.CycleMinutes == 0 {
			var legacy struct {
				TimingReset *struct {
					CycleHours int `json:"cycle_hours"`
				} `json:"timing_reset"`
			}
			if json.Unmarshal([]byte(raw), &legacy) == nil &&
				legacy.TimingReset != nil && legacy.TimingReset.CycleHours > 0 {
				spec.TimingReset.CycleMinutes = legacy.TimingReset.CycleHours * 60
			}
		}
	}
	if spec.Iface == "" {
		spec.Iface = iface
	}
	if spec.Type == "" {
		spec.Type = wanaccess.TypeDHCP
	}
	// 存量配置没有 enabled 字段，解析后是 nil。这里显式补成 true，而不是
	// 留给调用方各自判断：任何漏判都会把老线路当停用，而且是"静默停拨"
	// ——没有报错，只是不拨号了。补过之后输出里也带着 enabled:true，
	// 前端不用再猜"没这个字段"是什么意思。
	if spec.Enabled == nil {
		spec.Enabled = boolPtr(true)
	}
	return spec
}

// redactSpec 把密码换掉。响应里绝不能出现明文，即使调用者刚提交过。
func redactSpec(sp wanaccess.Spec) wanaccess.Spec {
	out := sp
	if out.PPPoE != nil {
		p := *out.PPPoE
		p.Password = "***"
		out.PPPoE = &p
	}
	return out
}

// handleGetWANAccess 返回配置 + 实时状态。
func (s *Server) handleGetWANAccess(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "net1"
	}
	if !wanaccess.IfaceOK(iface) {
		writeJSON(w, 422, errBody(10540, "invalid iface", iface))
		return
	}
	spec := s.wanAccessSpec(iface)
	st := wanaccess.StatusOf(iface)

	// peers 文件是否存在，用来区分"界面配过"和"有人在命令行手工配过"
	_, peersErr := os.Stat(wanaccess.PeersPath(iface))
	resp := map[string]interface{}{
		"spec":          redactSpec(spec),
		"status":        st,
		"peers_path":    wanaccess.PeersPath(iface),
		"peers_on_disk": peersErr == nil,
	}
	if peersErr == nil && spec.Type != wanaccess.TypePPPoE {
		resp["note"] = "磁盘上有 " + wanaccess.PeersPath(iface) +
			" 但界面记录不是 pppoe 类型：该文件可能是手工创建的，界面保存会覆盖它"
	}
	writeJSON(w, 200, resp)
}

// handlePreviewWANAccess 干跑：只渲染要写的内容，不落盘。
func (s *Server) handlePreviewWANAccess(w http.ResponseWriter, r *http.Request) {
	var req walAccessBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10541, "invalid body", sanitizeErrDetail(err)))
		return
	}
	sp := req.Spec
	if sp.Iface == "" {
		sp.Iface = req.Iface
	}
	if err := wanaccess.Validate(sp); err != nil {
		writeJSON(w, 422, errBody(10542, "invalid spec", sanitizeErrDetail(err)))
		return
	}
	resp := map[string]interface{}{"iface": sp.Iface, "type": sp.Type}
	if sp.Type == wanaccess.TypePPPoE {
		peers, err := wanaccess.RenderPeers(sp)
		if err != nil {
			writeJSON(w, 422, errBody(10543, "render peers failed", sanitizeErrDetail(err)))
			return
		}
		chap, _ := wanaccess.ChapLine(sp)
		resp["peers_content"] = peers
		// 密码在预览里也要打码：预览常被截图贴到群里
		resp["chap_line"] = strings.Replace(chap, sp.PPPoE.Password, "***", 1)
		resp["peers_path"] = wanaccess.PeersPath(sp.Iface)
		resp["chap_path"] = wanaccess.ChapPath()
	}
	if sp.Type == wanaccess.TypeStatic && sp.Static != nil {
		resp["interfaces_stanza"] = renderIfaceStanza(sp)
	}
	writeJSON(w, 200, resp)
}

// walAccessBody 是保存请求体。Spec 内嵌后 JSON 字段平铺，
// 所以 iface 两者都接受。
type walAccessBody struct {
	wanaccess.Spec
}

// handleSetWANAccess 落盘配置，并把启用且未在拨号的 PPPoE 线路拉起来。
//
// 拨号只针对「本次提交的这条线路」，且只在 启用 && 未在运行 时发生：
// 保存一条正在跑的线路不该重连（会断几秒，还可能丢掉拿到的好地址），
// 停用的线路不该拨。拨号结果逐条写进响应 dial 字段，失败不改变状态码。
func (s *Server) handleSetWANAccess(w http.ResponseWriter, r *http.Request) {
	var req walAccessBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10544, "invalid body", sanitizeErrDetail(err)))
		return
	}
	sp := req.Spec
	if err := wanaccess.Validate(sp); err != nil {
		writeJSON(w, 422, errBody(10545, "invalid spec", sanitizeErrDetail(err)))
		return
	}
	// Enabled 省略（null）按启用处理，和 wanaccess.Spec 的升级兼容规则一致。
	if sp.Enabled == nil {
		sp.Enabled = boolPtr(true)
	}
	// 转换前的状态要拿来判断"true→false"该不该挂断。
	prev := s.wanAccessSpec(sp.Iface)

	// 密码是 *** 说明前端把读到的掩码原样提交回来了。
	// 这时要沿用已存的密码，否则一保存就把真密码冲掉。
	if sp.Type == wanaccess.TypePPPoE && sp.PPPoE != nil && sp.PPPoE.Password == "***" {
		old := s.wanAccessSpec(sp.Iface)
		if old.PPPoE == nil || old.PPPoE.Password == "" {
			writeJSON(w, 422, errBody(10546,
				"password required",
				"没有可沿用的旧密码，请重新输入 PPPoE 密码"))
			return
		}
		sp.PPPoE.Password = old.PPPoE.Password
	}

	written := []string{}
	if sp.Type == wanaccess.TypePPPoE {
		peers, err := wanaccess.RenderPeers(sp)
		if err != nil {
			writeJSON(w, 422, errBody(10547, "render peers failed", sanitizeErrDetail(err)))
			return
		}
		if err := writeFileAtomic(wanaccess.PeersPath(sp.Iface), peers, 0o644); err != nil {
			writeJSON(w, 500, errBody(10548, "write peers failed", sanitizeErrDetail(err)))
			return
		}
		written = append(written, wanaccess.PeersPath(sp.Iface))

		if err := upsertChapSecret(sp.PPPoE.Username, sp.PPPoE.Password); err != nil {
			writeJSON(w, 500, errBody(10549, "write chap-secrets failed", sanitizeErrDetail(err)))
			return
		}
		written = append(written, wanaccess.ChapPath())

		// 拨号走 systemd 单元，所以保存时顺带把单元装上，
		// 否则用户点"拨号"会拿到 "Unit not found"。
		if _, err := wanaccess.EnsureUnit(); err != nil {
			writeJSON(w, 500, errBody(10557, "install pppoe unit failed", sanitizeErrDetail(err)))
			return
		}
		written = append(written, wanaccess.UnitPath)
	}

	if b, err := json.Marshal(sp); err == nil {
		_ = s.store.Set(wanAccessSection, sp.Iface, string(b))
		_ = s.store.Commit()
	}

	// 保存配置不会停拨：pppd 带 persist，peers 文件变成注释也照样重连。
	// 所以 启用→停用 这一步必须在这里显式挂断，否则用户看到"已停用"
	// 而线路还在跑——这正是"界面显示成功、内核里什么也没发生"的老毛病。
	//
	// 反方向（保存一条启用的线路）同样要对齐：保存即拨号。只在几种
	// 情况下动手，其余一律不碰正在跑的连接：
	//   - 停用 → 不拨（用户刚关掉它）；
	//   - 启用→停用已挂断 → 不拨（和上面的判断互斥）；
	//   - 已在拨号 → 不拨，不踢掉承载连接的 pppd；
	//   - 非 PPPoE → 不拨，类型本身没有 pppd。
	dialResult := ""
	var dialErr error
	if sp.Type == wanaccess.TypePPPoE && sp.IsEnabled() && !(prev.IsEnabled() && !sp.IsEnabled()) {
		if st := wanaccess.StatusOf(sp.Iface); st.Running {
			dialResult = "skip: already running"
		} else {
			if err := wanaccess.Dial(sp.Iface); err != nil {
				// 只记录，不返回 500：peers/chap-secrets/配置都已经落盘，
				// 用 500 会让用户以为保存失败，回头重填一遍。
				dialErr = err
				dialResult = "fail: " + err.Error()
			} else {
				dialResult = "ok"
			}
		}
	}

	detail := "已保存到 " + strings.Join(written, "、")
	if sp.Type == wanaccess.TypePPPoE {
		if !sp.IsEnabled() {
			detail += "。线路处于停用状态，不会拨号"
		} else if dialResult == "ok" {
			detail += "。已下发拨号，pppd 会自动重连，状态以列表为准"
		} else if strings.HasPrefix(dialResult, "skip:") {
			detail += "。线路在拨号中，未重启连接"
		} else if dialErr != nil {
			detail += "。配置已保存，但拨号失败：" + dialErr.Error()
		}
	} else {
		detail += "。非 PPPoE 类型的生效依赖系统网络管理，界面只记录选择"
	}
	resp := map[string]interface{}{
		"iface": sp.Iface, "type": sp.Type, "written": written, "detail": detail,
		"enabled": sp.IsEnabled(),
	}
	if dialResult != "" {
		// 每条线路一行，前端直接展示：{"iface":"net1","dial":"ok"|"fail: 原因"}
		resp["dial_results"] = []map[string]string{{"iface": sp.Iface, "dial": dialResult}}
	}
	if dialErr != nil {
		resp["dial_error"] = dialErr.Error()
	}
	if sp.Type == wanaccess.TypePPPoE && prev.IsEnabled() && !sp.IsEnabled() {
		if err := wanaccess.Hangup(sp.Iface); err != nil {
			// 配置已经落盘（disabled），这里如实报错：让用户知道线路
			// 现在可能还在拨，而不是悄悄吞掉。
			resp["hangup_error"] = err.Error()
			resp["detail"] = detail + "。已停用，但挂断失败：" + err.Error() + "；请点\"断开\"重试"
			writeJSON(w, 200, resp)
			return
		}
		resp["hangup"] = true
		resp["detail"] = detail + "。线路已停用，拨号进程已停止；配置保留，重新启用后保存即会自动拨号"
	} else if sp.Type == wanaccess.TypePPPoE && !sp.IsEnabled() {
		resp["detail"] = detail + "；配置已保留"
	}
	writeJSON(w, 200, resp)
}

// handleWANDial 拨号或断开。
func (s *Server) handleWANDial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Iface  string `json:"iface"`
		Action string `json:"action"` // up / down
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 422, errBody(10550, "invalid body", sanitizeErrDetail(err)))
		return
	}
	if req.Iface == "" {
		writeJSON(w, 422, errBody(10551, "iface required", "必须指定接口，避免误拨其它线路"))
		return
	}
	if !wanaccess.IfaceOK(req.Iface) {
		writeJSON(w, 422, errBody(10552, "invalid iface", req.Iface))
		return
	}
	spec := s.wanAccessSpec(req.Iface)
	if spec.Type != wanaccess.TypePPPoE {
		writeJSON(w, 422, errBody(10553,
			"not pppoe",
			"该接口当前类型是 "+string(spec.Type)+"，没有可拨号的 PPPoE 配置"))
		return
	}
	if req.Action != "up" && req.Action != "down" {
		writeJSON(w, 422, errBody(10554, "invalid action", "action 只能是 up 或 down"))
		return
	}
	// 停用的线路不让手动拨号，否则用户点了"拨号"看起来成功，下一次
	// 巡检/重拨又会把它当停用处理，行为和状态对不上。要拨先启用。
	if req.Action == "up" && !spec.IsEnabled() {
		writeJSON(w, 409, errBody(10558,
			"line disabled",
			"线路已停用，不会拨号；请先在界面启用（保存）再拨"))
		return
	}

	var err error
	if req.Action == "up" {
		err = wanaccess.Dial(req.Iface)
	} else {
		err = wanaccess.Hangup(req.Iface)
	}
	if err != nil {
		writeJSON(w, 500, errBody(10555, "dial control failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, map[string]interface{}{
		"iface": req.Iface, "action": req.Action,
		"status": wanaccess.StatusOf(req.Iface),
		"detail": "已下发 " + req.Action + "；pppd 会 persist 重连，状态以 status 为准",
	})
}

// handleWANAccessLog 返回最近的 pppd 日志，用于排查拨不上的原因。
func (s *Server) handleWANAccessLog(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "net1"
	}
	if !wanaccess.IfaceOK(iface) {
		writeJSON(w, 422, errBody(10556, "invalid iface", iface))
		return
	}
	lines := 80
	if v := r.URL.Query().Get("lines"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			lines = n
		}
	}
	text, src := wanaccess.RecentLog(wanaccess.PeerName(iface), lines)
	writeJSON(w, 200, map[string]interface{}{"source": src, "log": text, "lines": lines})
}

// writeFileAtomic 写临时文件再 rename，避免 pppd 读到半个文件。
func writeFileAtomic(path, content string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".router-re.tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// upsertChapSecret 替换该账号的行，保留文件里其它条目。
// VPN 客户端的凭据也在这个文件里，整份覆盖会把人家的连接搞断。
func upsertChapSecret(username, password string) error {
	existing, err := os.ReadFile(wanaccess.ChapPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var keep []string
	if len(existing) > 0 {
		for _, line := range strings.Split(string(existing), "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") {
				keep = append(keep, line)
				continue
			}
			fields := strings.Fields(strings.Trim(t, `"`))
			if len(fields) > 0 && fields[0] == username {
				continue // 这条是本账号的旧凭据，丢掉
			}
			keep = append(keep, line)
		}
	}
	keep = append(keep, `"`+username+`" * "`+password+`"`)
	return writeFileAtomic(wanaccess.ChapPath(), strings.Join(keep, "\n")+"\n", 0o600)
}

// renderIfaceStanza 给出静态/ DHCP 情况下 /etc/network/interfaces 该怎么写。
// 只做展示：系统网络管理方式因发行版而异，界面不擅自改系统文件。
func renderIfaceStanza(sp wanaccess.Spec) string {
	var b strings.Builder
	b.WriteString("auto " + sp.Iface + "\n")
	b.WriteString("iface " + sp.Iface + " inet ")
	if sp.Type == wanaccess.TypeDHCP {
		b.WriteString("dhcp\n")
		return b.String()
	}
	b.WriteString("static\n")
	if sp.Static != nil {
		b.WriteString("    address " + sp.Static.Address + "\n")
		b.WriteString("    netmask " + sp.Static.Netmask + "\n")
		if sp.Static.Gateway != "" {
			b.WriteString("    gateway " + sp.Static.Gateway + "\n")
		}
		if len(sp.Static.DNS) > 0 {
			b.WriteString("    dns-nameservers " + strings.Join(sp.Static.DNS, " ") + "\n")
		}
	}
	return b.String()
}

// handleListWANAccess 一次返回所有接口的接入状态，供列表页使用。
//
// 为什么不复用单接口接口：界面要"一屏看全部线路"，逐个请求会闪，
// 也让"哪条是默认出口"这种跨接口的事实无法在一个快照里成立。
func (s *Server) handleListWANAccess(w http.ResponseWriter, r *http.Request) {
	ifs := system.GetInterfaces()
	rows := make([]map[string]interface{}, 0, len(ifs))
	connected := 0
	defaultIface := ""

	for _, it := range ifs {
		if skipWANIface(it.Name) {
			continue
		}
		spec := s.wanAccessSpec(it.Name)
		st := wanaccess.StatusOf(it.Name)
		// 非拨号接口没有 pppd，StatusOf 只能报"没在拨号"。直接照搬会把
		// 一个正常工作的 DHCP/静态接口显示成"未连接"，所以这里按接口
		// 自身有没有地址来判定。
		if spec.Type != wanaccess.TypePPPoE {
			st.Running = it.IP != ""
			st.IP = it.IP
			st.Note = ""
			if st.Running && !st.DefaultRoute {
				st.DefaultRoute = isDefaultRouteIface(it.Name)
			}
		}
		hasCfg := false
		if raw, _ := s.store.Get(wanAccessSection, it.Name); raw != "" {
			hasCfg = true
		}
		if st.Running {
			connected++
		}
		if st.DefaultRoute {
			defaultIface = it.Name
		}
		row := map[string]interface{}{
			"iface":      it.Name,
			"type":       string(spec.Type),
			"has_config": hasCfg,
			"enabled":    spec.IsEnabled(),
			"spec":       redactSpec(spec),
			"status":     st,
			"address":    it.IP,
		}
		// 停用的线路可能还有残留 pppd（升级前就在跑、或者挂断失败），
		// 界面上不能把它显示成"正常在线"——它不是这条线路被期望的状态。
		if !spec.IsEnabled() {
			row["disabled_running"] = st.Running
		}
		// 链路状态取自既有的链路检测系统（监控中心 → 链路检测），
		// 按接口把该接口下所有目标的状态汇总成一个结论。
		// 不再另起一套探测——那已经是重复造轮子。
		if lk := s.linkSummaryForIface(it.Name); lk != nil {
			row["link"] = lk
		}
		if spec.PPPoE != nil {
			row["username"] = spec.PPPoE.Username
		}
		rows = append(rows, row)
	}

	writeJSON(w, 200, map[string]interface{}{
		"interfaces": rows,
		"summary": map[string]interface{}{
			"total":         len(rows),
			"connected":     connected,
			"default_iface": defaultIface,
			// 定时重拨的时间是"设备本地时间"。设备时区常常不是用户所在时区
			// （这台是 Etc/UTC），前端必须把这个差明确显示出来，否则用户
			// 填 04:00 以为凌晨重拨，实际是中午——而且不触发时毫无提示。
			"server_time":           time.Now().Format("15:04"),
			"server_tz":             tzName(),
			"server_utc_offset_min": utcOffsetMinutes(time.Now()),
		},
	})
}

// skipWANIface 过滤掉不该出现在 WAN 列表里的接口。
//
// ppp0 是 net1 拨号的产物，单独列会让"一个 WAN"看起来像两条；
// 其余是隧道/容器桥，不是上联。
func skipWANIface(name string) bool {
	if name == "lo" {
		return true
	}
	for _, p := range []string{"ppp", "tailscale", "tun", "tap", "docker", "virbr", "veth", "br-", "wg"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// isDefaultRouteIface 判断这个接口是否承载默认路由。
// wanaccess 的实现只认 PPP 接口，非拨号接口需要单独看一眼。
func isDefaultRouteIface(name string) bool {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Scan()
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == name && fields[1] == "00000000" {
			return true
		}
	}
	return false
}
