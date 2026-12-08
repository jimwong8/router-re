package server

// AC（无线接入控制器）最小实现：AP 注册表 + 配置模板 + AP 拉取配置 + 心跳。
// 这是本路由网关的「轻量 AC」语义：AP 通过 HTTP 拉取 hostapd 配置片段、心跳上报状态；
// 不实现厂商私有 AC 协议。契约由主控冻结，lane 只填实现、禁改本函数签名与注册行。

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/wireless"
)

const (
	errACBadRequest = 13961
	errACNotFound   = 13962
	errACStore      = 13963

	// w12-ac-token：设备 token 管理端点的错误码。接在项目现有最大错误码
	// （mgmtd/internal/server 内已用到 11910）之后顺序使用。
	errACTokenBadRequest = 11911 // JSON 体无法解析
	errACTokenInvalid    = 11912 // token 形态非法（长度/字符集）
	errACTokenStore      = 11913 // store 读写失败
)

// acOnlineWindow 在线判定窗口：心跳 last_seen 距今不超过 5 分钟视为在线。
const acOnlineWindow = 5 * time.Minute

// acAP 注册表条目（store 键 ac/ap/<mac>，JSON）。
type acAP struct {
	MAC      string `json:"mac"`
	Name     string `json:"name,omitempty"`
	IP       string `json:"ip,omitempty"`
	Model    string `json:"model,omitempty"`
	Online   bool   `json:"online"`
	LastSeen int64  `json:"last_seen,omitempty"`
}

// acTemplate 下发给 AP 的统一 SSID 模板（store 键 ac/template，JSON）。
type acTemplate struct {
	SSID          string `json:"ssid"`
	Band          string `json:"band,omitempty"` // 2.4g/5g/6g
	Channel       int    `json:"channel,omitempty"`
	WpaPassphrase string `json:"wpa_passphrase,omitempty"`
	Hidden        bool   `json:"hidden,omitempty"`
}

const (
	acStoreSection   = "ac"
	acTemplateOption = "template"
	// w12-ac-token：AP 侧设备 token 存在 ac/ap_token（单值，整台 AC 共用一个
	// 设备 token）。空串等价于未设置：此时 AP 侧端点只认管理员 Bearer token。
	acTokenOption = "ap_token"
)

// acGetDeviceToken 读取设备 token；未设置返回空串。
func (s *Server) acGetDeviceToken() (string, error) {
	raw, err := s.store.Get(acStoreSection, acTokenOption)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(raw), nil
}

// acSetDeviceToken 写入设备 token；空串表示清除（Unset，让"未设置"与"设成空串"
// 在存储层不可区分的情形不存在）。
func (s *Server) acSetDeviceToken(tok string) error {
	if tok == "" {
		return s.store.Unset(acStoreSection, acTokenOption)
	}
	return s.store.Set(acStoreSection, acTokenOption, tok)
}

// acValidDeviceToken：8-128 字符，可打印 ASCII 且不含空白。
// 设备 token 会出现在 AP 的请求头里，含空白/控制字符既不好配置也可能被中间件
// 截断，所以直接拒绝而不是悄悄 trim。
func acValidDeviceToken(tok string) bool {
	if n := len(tok); n < 8 || n > 128 {
		return false
	}
	for _, r := range tok {
		if r <= 0x20 || r >= 0x7f {
			return false
		}
	}
	return true
}

// acTokenEqual 对两个 token 做常量时间比较。先各自 SHA-256 再比定长摘要，
// 这样比较耗时与 token 长度无关（subtle.ConstantTimeCompare 对不等长输入会
// 立即返回，长度本身会被计时侧信道泄漏）。
func acTokenEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// acAuth 是 AP 侧端点（config 拉取 / heartbeat）的鉴权中间件：
//   - 请求头 X-AC-Token 非空且与 store 中 ac/ap_token 常量时间相等 → 放行；
//   - 其余情况回落到管理员 Bearer token（s.auth 全逻辑：会话代数、RBAC、
//     空请求体守卫都在里面，不重复实现）。
//
// store 里没设 token 时设备路径恒不成立，等于只认管理员 token——这是刻意的
// 失败关闭：漏配 token 不会意外把含明文 passphrase 的配置接口开放给任何人。
func (s *Server) acAuth(next http.HandlerFunc) http.HandlerFunc {
	admin := s.auth(next)
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-AC-Token")
		if got != "" {
			want, err := s.acGetDeviceToken()
			if err != nil {
				log.Printf("ac: device token store read failed: %v", err)
				writeJSON(w, http.StatusInternalServerError,
					errBody(errACStore, "ac store read failed", "存储暂不可用"))
				return
			}
			if want != "" && acTokenEqual(got, want) {
				next(w, r)
				return
			}
			// 带了 X-AC-Token 但不对：明确回 401，而不是落到 s.auth 报
			// "missing token"——那会让现场排障以为 AP 没发头。
			if got != "" && (want == "" || !acTokenEqual(got, want)) {
				writeJSON(w, http.StatusUnauthorized,
					errBody(10003, "unauthorized", "X-AC-Token 与设备 token 不匹配（或管理员未设置设备 token）"))
				return
			}
		}
		admin(w, r)
	}
}

// acAPOption 返回 AP 在 store 里的 option 名（section=ac）。
func acAPOption(mac string) string { return "ap/" + mac }

func (s *Server) acGetAP(mac string) (*acAP, error) {
	raw, err := s.store.Get(acStoreSection, acAPOption(mac))
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, nil
	}
	var ap acAP
	if err := json.Unmarshal([]byte(raw), &ap); err != nil {
		return nil, err
	}
	return &ap, nil
}

func (s *Server) acPutAP(ap acAP) error {
	b, err := json.Marshal(ap)
	if err != nil {
		return err
	}
	return s.store.Set(acStoreSection, acAPOption(ap.MAC), string(b))
}

// acListMACs 枚举注册表里的 MAC。config.Store 接口没有枚举能力，但两个实现
// （FileStore/MockStore）都提供 Export()（键形如 "section.option"），按前缀扫描即可；
// 未实现 Export 的 Store 返回空列表而不是报错，列表语义降级不炸接口。
func (s *Server) acListMACs() []string {
	exp, ok := s.store.(interface{ Export() map[string]string })
	if !ok {
		return nil
	}
	prefix := acStoreSection + "." + "ap/"
	var out []string
	for k := range exp.Export() {
		if strings.HasPrefix(k, prefix) {
			if mac := strings.TrimPrefix(k, prefix); mac != "" {
				out = append(out, mac)
			}
		}
	}
	sort.Strings(out)
	return out
}

// acListAPs 读出全部注册条目并按当前时间重算 online（存储里的 online 字段可能过期）。
func (s *Server) acListAPs() ([]acAP, error) {
	macs := s.acListMACs()
	now := time.Now().Unix()
	out := make([]acAP, 0, len(macs))
	for _, mac := range macs {
		ap, err := s.acGetAP(mac)
		if err != nil {
			return nil, err
		}
		if ap == nil {
			continue
		}
		ap.Online = acIsOnline(ap.LastSeen, now)
		out = append(out, *ap)
	}
	return out, nil
}

func acIsOnline(lastSeen, now int64) bool {
	return lastSeen > 0 && now-lastSeen <= int64(acOnlineWindow/time.Second)
}

func (s *Server) acGetTemplate() (*acTemplate, error) {
	raw, err := s.store.Get(acStoreSection, acTemplateOption)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, nil
	}
	var tpl acTemplate
	if err := json.Unmarshal([]byte(raw), &tpl); err != nil {
		return nil, err
	}
	return &tpl, nil
}

func (s *Server) acPutTemplate(t acTemplate) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return s.store.Set(acStoreSection, acTemplateOption, string(b))
}

// acNormalizeMAC 校验并归一化 MAC：接受冒号或连字符分隔的 6 组十六进制，
// 统一输出小写冒号形式（与 store 键 ac/ap/<mac> 保持一致）。
func acNormalizeMAC(mac string) (string, bool) {
	m := strings.ToLower(strings.TrimSpace(mac))
	if m == "" {
		return "", false
	}
	m = strings.ReplaceAll(m, "-", ":")
	parts := strings.Split(m, ":")
	if len(parts) != 6 {
		return "", false
	}
	for _, p := range parts {
		if len(p) != 2 {
			return "", false
		}
		for _, ch := range p {
			isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')
			if !isHex {
				return "", false
			}
		}
	}
	return m, true
}

// acBandModes 与 internal/wireless.BandModes 同一白名单（2.4g/5g/6g），
// 空值经 acNormalizeBand 归一为 2.4g，和 SSID band 字段语义一致。
var acBandModes = map[string]bool{"2.4g": true, "5g": true, "6g": true}

func acNormalizeBand(b string) string {
	if b == "" {
		return "2.4g"
	}
	return b
}

// acValidChannel 校验信道与频段匹配；channel==0 表示未指定（渲染时用频段默认信道）。
//   - 2.4g：1-14（14 仅部分地区可用，由部署方自行斟酌，这里不二次收紧）
//   - 5g：  5GHz 标准 20MHz 控制信道集合（36-64 / 100-144 / 149-165）
//   - 6g：  hostapd 6GHz 信道编号 1/5/9/.../233（1=5955MHz，步进 5，与 bandFrequency 注释一致）
func acValidChannel(band string, ch int) bool {
	if ch == 0 {
		return true
	}
	switch band {
	case "2.4g":
		return ch >= 1 && ch <= 14
	case "6g":
		return ch >= 1 && ch <= 233 && (ch-1)%5 == 0
	default: // 5g
		switch ch {
		case 36, 40, 44, 48, 52, 56, 60, 64,
			100, 104, 108, 112, 116, 120, 124, 128, 132, 136, 140, 144,
			149, 153, 157, 161, 165:
			return true
		}
		return false
	}
}

// acValidPassphrase WPA2-PSK 口令要求：8-63 字符且不含控制字符。
func acValidPassphrase(p string) bool {
	if n := len(p); n < 8 || n > 63 {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// acValidSSIDName 与 wireless.Validate 的名称规则一致：非空、≤32 字节、无控制字符。
func acValidSSIDName(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// acRenderHostapd 生成下发片段：复用 internal/wireless.RenderHostapd（ssid/hw_mode/wpa），
// 模板显式给出 channel 时覆盖渲染结果里的信道行，hidden 追加 ignore_broadcast_ssid。
// 口令为空且模板要求加密时保持 wpa=2 不带 passphrase —— hostapd 会启动失败（显性故障），
// 不静默降级成开放网络（那是 wireless 包修过的真实事故，不能在 AC 里复活）。
func acRenderHostapd(t acTemplate) string {
	ssid := wireless.SSID{
		Name:     t.SSID,
		Security: "wpa2",
		Password: t.WpaPassphrase,
		Band:     acNormalizeBand(t.Band),
	}
	out := wireless.RenderHostapd(ssid)
	if t.Channel > 0 {
		out = acRewriteChannel(out, t.Channel)
	}
	if t.Hidden {
		out += "ignore_broadcast_ssid=1\n"
	}
	return out
}

func acRewriteChannel(conf string, ch int) string {
	lines := strings.Split(conf, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "channel=") {
			lines[i] = "channel=" + strconv.Itoa(ch)
		}
	}
	return strings.Join(lines, "\n")
}

// acAPView 是列表/upsert/心跳的响应体：online 永远按响应时刻计算。
type acAPView struct {
	MAC      string `json:"mac"`
	Name     string `json:"name,omitempty"`
	IP       string `json:"ip,omitempty"`
	Model    string `json:"model,omitempty"`
	Online   bool   `json:"online"`
	LastSeen int64  `json:"last_seen,omitempty"`
}

func acViewOf(ap *acAP) acAPView {
	return acAPView{
		MAC:      ap.MAC,
		Name:     ap.Name,
		IP:       ap.IP,
		Model:    ap.Model,
		Online:   acIsOnline(ap.LastSeen, time.Now().Unix()),
		LastSeen: ap.LastSeen,
	}
}

func acStoreErr(w http.ResponseWriter, err error, what string) {
	writeJSON(w, http.StatusInternalServerError, errBody(errACStore, "ac store "+what, sanitizeErrDetail(err)))
}

// handleACAPDelete DELETE /api/v1/ac/aps/{mac} — 从注册表移除一台 AP。
// 不存在返回 404/13962；store 故障返回 500/13963（与 mesh 删除同一语义）。
func (s *Server) handleACAPDelete(w http.ResponseWriter, r *http.Request) {
	mac, ok := acNormalizeMAC(r.PathValue("mac"))
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid mac",
			"mac 必须是 6 组十六进制（aa:bb:cc:dd:ee:ff 或连字符形式）"))
		return
	}
	existing, err := s.acGetAP(mac)
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if existing == nil {
		writeJSON(w, http.StatusNotFound, errBody(errACNotFound, "ap not registered",
			"AP "+mac+" 未注册，无需删除"))
		return
	}
	if err := s.store.Unset(acStoreSection, acAPOption(mac)); err != nil {
		acStoreErr(w, err, "delete failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"deleted": true, "mac": mac})
}

// handleACAPList GET /api/v1/ac/aps — 注册表列表，online 按 last_seen 5 分钟内计算。
func (s *Server) handleACAPList(w http.ResponseWriter, r *http.Request) {
	aps, err := s.acListAPs()
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"aps": aps, "count": len(aps)})
}

// handleACAPUpsert POST /api/v1/ac/aps {mac,name,ip,model} — 注册/更新 AP 条目。
// 空字段保留旧值（改名不清心跳与 IP）；last_seen 只由心跳刷新，管理端 upsert 不动它。
func (s *Server) handleACAPUpsert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MAC   string `json:"mac"`
		Name  string `json:"name"`
		IP    string `json:"ip"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(errACBadRequest, "invalid json", err.Error()))
		return
	}
	mac, ok := acNormalizeMAC(req.MAC)
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid mac",
			"mac 必须是 6 组十六进制（aa:bb:cc:dd:ee:ff 或连字符形式），收到 "+req.MAC))
		return
	}
	existing, err := s.acGetAP(mac)
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	ap := acAP{MAC: mac, Name: req.Name, IP: req.IP, Model: req.Model}
	if existing != nil {
		ap.LastSeen = existing.LastSeen
		if ap.Name == "" {
			ap.Name = existing.Name
		}
		if ap.IP == "" {
			ap.IP = existing.IP
		}
		if ap.Model == "" {
			ap.Model = existing.Model
		}
	}
	if err := s.acPutAP(ap); err != nil {
		acStoreErr(w, err, "write failed")
		return
	}
	writeJSON(w, http.StatusOK, acViewOf(&ap))
}

// handleACTemplateGet GET /api/v1/ac/template — 读模板；wpa_passphrase 不回显明文，
// 只回 wpa_passphrase_set 布尔。
func (s *Server) handleACTemplateGet(w http.ResponseWriter, r *http.Request) {
	tpl, err := s.acGetTemplate()
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if tpl == nil {
		tpl = &acTemplate{Band: "2.4g"}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ssid":               tpl.SSID,
		"band":               acNormalizeBand(tpl.Band),
		"channel":            tpl.Channel,
		"hidden":             tpl.Hidden,
		"wpa_passphrase_set": tpl.WpaPassphrase != "",
	})
}

// handleACTemplateSet POST /api/v1/ac/template — 保存模板。
// wpa_passphrase 三态：不传(nil)=保留旧值，""=清除，非空=设置（8-63、无控制字符）。
// band 空值归一 2.4g；channel=0 表示用频段默认信道，非 0 时按频段范围校验。
func (s *Server) handleACTemplateSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SSID          string  `json:"ssid"`
		Band          string  `json:"band"`
		Channel       int     `json:"channel"`
		WpaPassphrase *string `json:"wpa_passphrase"`
		Hidden        bool    `json:"hidden"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(errACBadRequest, "invalid json", err.Error()))
		return
	}
	if !acValidSSIDName(req.SSID) {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid ssid",
			"SSID 不能为空、不超过 32 字节且不含控制字符"))
		return
	}
	band := acNormalizeBand(req.Band)
	if !acBandModes[band] {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid band",
			fmt.Sprintf("band 只能是 2.4g / 5g / 6g，收到 %q（空值默认 2.4g）", req.Band)))
		return
	}
	if !acValidChannel(band, req.Channel) {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid channel",
			fmt.Sprintf("channel %d 与 band %s 不匹配（2.4g:1-14；5g:36-64/100-144/149-165；6g:1/5/9…233；0=频段默认）", req.Channel, band)))
		return
	}
	tpl, err := s.acGetTemplate()
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if tpl == nil {
		tpl = &acTemplate{}
	}
	pass := tpl.WpaPassphrase
	if req.WpaPassphrase != nil {
		p := *req.WpaPassphrase
		if p != "" && !acValidPassphrase(p) {
			writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid wpa_passphrase",
				"wpa_passphrase 长度必须 8-63 且不含控制字符，当前长度 "+strconv.Itoa(len(p))))
			return
		}
		pass = p
	}
	nt := acTemplate{
		SSID:          req.SSID,
		Band:          band,
		Channel:       req.Channel,
		WpaPassphrase: pass,
		Hidden:        req.Hidden,
	}
	if err := s.acPutTemplate(nt); err != nil {
		acStoreErr(w, err, "write failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ssid":               nt.SSID,
		"band":               nt.Band,
		"channel":            nt.Channel,
		"hidden":             nt.Hidden,
		"wpa_passphrase_set": nt.WpaPassphrase != "",
		"applied":            true,
	})
}

// handleACTemplateDelete DELETE /api/v1/ac/template — 清空模板（删 store 键 ac/template）。
//
// 幂等：模板本来就不存在时同样回 200 + cleared:true。理由是"清空"这个后置
// 条件已经成立，重复调用/现场重试没必要报错；且两个 Store 实现的 Unset 对
// 缺失键都是 no-op，语义天然对齐。清空后：
//   - GET /api/v1/ac/template 回默认视图（ssid 为空、band=2.4g）；
//   - GET /api/v1/ac/config/{mac} 回 422 template not configured（不给 AP 半截配置）。
//
// 无新增错误码：本端点只可能因 store 写失败报错，沿用 13963（与其他 AC
// store 故障同一语义）；13961-13963 是 w11-ac-core 冻结的 AC 段。
func (s *Server) handleACTemplateDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Unset(acStoreSection, acTemplateOption); err != nil {
		acStoreErr(w, err, "delete failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"cleared": true})
}

// handleACConfig GET /api/v1/ac/config/{mac} — AP 拉取配置。
// 未注册 AP → 404/13962；已注册但模板未配置 → 422/13961（显性失败，不给 AP 半截配置）。
// 响应含模板 JSON（此处含明文 passphrase，AP 起 hostapd 必需）+ hostapd 配置片段文本。
// 整条链路在 s.auth 之后；AP 侧独立 token 鉴权为后续项（见 docs/wave11-ac-core.md）。
func (s *Server) handleACConfig(w http.ResponseWriter, r *http.Request) {
	mac, ok := acNormalizeMAC(r.PathValue("mac"))
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid mac",
			"URL 中的 mac 非法：须为 6 组十六进制（冒号或连字符分隔）"))
		return
	}
	ap, err := s.acGetAP(mac)
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if ap == nil {
		writeJSON(w, http.StatusNotFound, errBody(errACNotFound, "ap not registered",
			"AP "+mac+" 未注册：先在管理端注册，或由 AP 发起一次心跳自动注册"))
		return
	}
	tpl, err := s.acGetTemplate()
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if tpl == nil || tpl.SSID == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "template not configured",
			"AC 模板尚未配置（无 SSID），无法向 AP 下发配置"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"mac":      mac,
		"template": *tpl,
		"hostapd":  acRenderHostapd(*tpl),
	})
}

// handleACHeartbeat POST /api/v1/ac/heartbeat {mac,ip,model} — 心跳：upsert 并刷新
// last_seen；未注册的 AP 自动注册（name 留空，由管理端补）。响应含按当前时刻算的 online。
func (s *Server) handleACHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MAC   string `json:"mac"`
		IP    string `json:"ip"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(errACBadRequest, "invalid json", err.Error()))
		return
	}
	mac, ok := acNormalizeMAC(req.MAC)
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errACBadRequest, "invalid mac",
			"mac 必须是 6 组十六进制（aa:bb:cc:dd:ee:ff 或连字符形式），收到 "+req.MAC))
		return
	}
	ap, err := s.acGetAP(mac)
	if err != nil {
		acStoreErr(w, err, "read failed")
		return
	}
	if ap == nil {
		ap = &acAP{MAC: mac}
	}
	if req.IP != "" {
		ap.IP = req.IP
	}
	if req.Model != "" {
		ap.Model = req.Model
	}
	ap.LastSeen = time.Now().Unix()
	if err := s.acPutAP(*ap); err != nil {
		acStoreErr(w, err, "write failed")
		return
	}
	writeJSON(w, http.StatusOK, acViewOf(ap))
}

// handleACTokenGet GET /api/v1/ac/token — 只回 token_set 布尔，绝不回显明文。
// 连"token 已设置但值是多少"都不给管理员读：需要轮换就重新 POST 一个。
func (s *Server) handleACTokenGet(w http.ResponseWriter, r *http.Request) {
	tok, err := s.acGetDeviceToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError,
			errBody(errACTokenStore, "ac token read failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"token_set": tok != ""})
}

// handleACTokenSet POST /api/v1/ac/token {token} — 设置/清除 AP 设备 token。
// token 为空串 = 清除（此后 AP 侧端点只认管理员 token）；非空须 8-128 个
// 可打印非空白 ASCII。响应只回 token_set，不回明文。
func (s *Server) handleACTokenSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest,
			errBody(errACTokenBadRequest, "invalid json", err.Error()))
		return
	}
	tok := req.Token
	if tok != "" && !acValidDeviceToken(tok) {
		writeJSON(w, http.StatusUnprocessableEntity,
			errBody(errACTokenInvalid, "invalid token",
				"token 必须为 8-128 个可打印且不含空白的 ASCII 字符；空串表示清除"))
		return
	}
	if err := s.acSetDeviceToken(tok); err != nil {
		writeJSON(w, http.StatusInternalServerError,
			errBody(errACTokenStore, "ac token write failed", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"token_set": tok != ""})
}

func (s *Server) registerACRoutes(mux *http.ServeMux) {
	// w11-ac-core: 注册行（方法+路径）由主控冻结，仅把 501 桩体替换为真实 handler。
	// 全部 s.auth；写操作（注册/模板/心跳）加 s.auditWrap。
	// w12-ac-token: config/heartbeat 改用 acAuth（管理员 token 或 X-AC-Token），
	// 新增 token 的 GET/POST 管理端点（仅管理员）。
	mux.HandleFunc("GET /api/v1/ac/aps", s.auth(s.handleACAPList))
	mux.HandleFunc("POST /api/v1/ac/aps", s.auth(s.auditWrap("ac.aps.set", s.handleACAPUpsert)))
	// 注册了却删不掉会把探针/退役 AP 永久留在列表里（upsert 只增不减）。
	mux.HandleFunc("DELETE /api/v1/ac/aps/{mac}", s.auth(s.auditWrap("ac.aps.delete", s.handleACAPDelete)))
	mux.HandleFunc("GET /api/v1/ac/template", s.auth(s.handleACTemplateGet))
	mux.HandleFunc("POST /api/v1/ac/template", s.auth(s.auditWrap("ac.template.set", s.handleACTemplateSet)))
	// w13-ac-delete：清空模板。POST 的 SSID 非空校验使模板一旦设上就无法通过
	// 写接口回到"未配置"，探针/临时 SSID 会残留；DELETE 提供显式撤销路径。
	mux.HandleFunc("DELETE /api/v1/ac/template", s.auth(s.auditWrap("ac.template.delete", s.handleACTemplateDelete)))
	mux.HandleFunc("GET /api/v1/ac/token", s.auth(s.handleACTokenGet))
	mux.HandleFunc("POST /api/v1/ac/token", s.auth(s.auditWrap("ac.token.set", s.handleACTokenSet)))
	mux.HandleFunc("GET /api/v1/ac/config/{mac}", s.acAuth(s.handleACConfig))
	mux.HandleFunc("POST /api/v1/ac/heartbeat", s.acAuth(s.auditWrap("ac.heartbeat", s.handleACHeartbeat)))
}
