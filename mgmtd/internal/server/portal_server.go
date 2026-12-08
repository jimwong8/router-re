package server

// portalService 是给「终端用户」看的认证页服务，和管理 API 是两个独立的东西。
//
// 为什么必须独立监听而不是挂在 9090 上：
//
//   9090 是管理口，/api/v1/* 全部要管理员鉴权。如果为了放行认证页
//   而在 9090 上开匿名路由，就得在 nft 里放行整个 9090——那等于把
//   管理 API 暴露给未认证的终端，任何人扫到端口就能打登录接口。
//
//   所以分开：认证页在自己端口上，nft 只放行那个端口，
//   管理 API 依旧只对已授权来源可见。
//
// 之前的状态是：nft 规则放行了 portalPort，authportal.RenderHTML 也能
// 渲染页面，但**没有任何人监听那个端口**，表单 action="/portal/auth"
// 指向的端点也不存在。终端用户看到的是连接被拒。页面渲染、模板管理、
// 预览都做了，唯一缺的就是把这三段接起来。

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/authportal"
	"github.com/jimwong/router-re/mgmtd/internal/client"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
	portalpkg "github.com/jimwong/router-re/mgmtd/internal/portal"
	"github.com/jimwong/router-re/mgmtd/internal/portalauth"
	"github.com/jimwong/router-re/mgmtd/internal/voucher"
)

// portalAuthWindow 是单个 IP 的认证尝试窗口。
//
// onepress 是"点一下就过"，本身没有暴力破解面，但 password/voucher
// 有。统一限流，免得按 kind 分支时漏掉一个。
const (
	portalAuthMaxPerWindow = 10
	portalAuthWindow       = time.Minute
)

// portalService 持有监听器，便于配置变更时重启。
type portalService struct {
	srv      *http.Server
	limiter  *loginLimiter
	port     int
	password string // password 认证方式的口令，空表示未配置

	// 短信/微信网关客户端（portalauth）。服务启动时按当前配置构建；
	// 改配置需重启 portal 服务才生效（短信验证码的 pending 状态也在 SMS 实例内）。
	sms *portalauth.SMS
	wx  *portalauth.WeChat

	// mgmt 是所属管理端 Server 的背引：voucher 认证要经它访问卡密库
	//（store 的 voucher/list + 核销锁）。测试可留 nil，此时如实报未配置。
	mgmt *Server

	// macLookup 是邻居表反查的注入点。nil 时走真实的 `ip neigh` (macOfIP)；
	// 单测里注入固定 MAC，才能在不依赖宿主邻居表的情况下覆盖整条认证链路。
	macLookup func(ip string) string

	wxMu    sync.Mutex
	wxState string // 最近一次微信授权的 state，回调时校验并清除
}

// startPortalService 在 portalPort 上起认证页服务。
//
// 返回的 cleanup 用于停止旧实例（改端口或关闭 portal 时）。
// 失败只记日志不阻断启动：portal 起不来不应该让整个路由守护进程退出。
func (s *Server) startPortalService() *portalService {
	cfg := s.portalConfigFromStore()
	if enabled, _ := cfg["enabled"].(bool); !enabled {
		return nil
	}
	port := s.portalPort()

	ps := &portalService{
		limiter:  newLoginLimiter(portalAuthMaxPerWindow, portalAuthWindow),
		port:     port,
		password: s.portalAuthPassword(),
		mgmt:     s,
	}
	// 短信/微信网关配置：store(portal 段) 优先，env 回退。
	gwCfg := portalauth.LoadConfig(s.store, os.Getenv)
	ps.sms = portalauth.NewSMS(gwCfg)
	ps.wx = portalauth.NewWeChat(gwCfg)

	mux := http.NewServeMux()
	mux.HandleFunc("/", ps.handlePage(s))
	// 表单 action 就是这两个路径；RenderHTML 里写死的，改这里要同步改模板。
	mux.HandleFunc("/portal/auth", ps.handleAuth(s))
	// 短信验证码下发 + 微信网页授权（模板 sms/wechat 分别指向这里）。
	mux.HandleFunc("/portal/sms/send", ps.handleSMSSend(s))
	mux.HandleFunc("/portal/wechat/authorize", ps.handleWXAuthorize(s))
	mux.HandleFunc("/portal/wechat/callback", ps.handleWXCallback(s))

	ps.srv = &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: mux,
		// 终端设备可能很慢，但也不需要无限等。5/10/15 对一张静态页足够。
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
	}

	// 先 Listen 再 Serve，这样端口占用能在启动时立刻发现，
	// 而不是在 goroutine 里静默失败。
	ln, err := net.Listen("tcp", ps.srv.Addr)
	if err != nil {
		log.Printf("portal: 认证页监听 :%d 失败: %v（认证页不可用，管理功能不受影响）", port, err)
		return nil
	}

	go func() {
		if err := ps.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("portal: 认证页服务异常退出: %v", err)
		}
	}()
	log.Printf("portal: 认证页已监听 :%d（未认证设备访问 http://<网关>:%d/）", port, port)
	return ps
}

func (ps *portalService) stop() {
	if ps != nil && ps.srv != nil {
		_ = ps.srv.Close()
	}
}

// handlePage 渲染认证页。
func (ps *portalService) handlePage(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 只服务根路径。别的路径都当 404，不给探测者额外信息。
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		t := s.loadPortalTemplate()
		html := authportal.RenderHTML(t)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// 页面只有内联样式，不需要任何外部资源——CSP 收紧到 none，
		// 顺带把 logo_url 指向外部域时的影响也限制住。
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src *")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(html))
	}
}

// handleAuth 处理表单提交。
func (ps *portalService) handleAuth(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "只接受 POST", http.StatusMethodNotAllowed)
			return
		}
		// 限制请求体大小：这里最多两个短字段，1MB 已经非常宽松。
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := r.ParseForm(); err != nil {
			ps.fail(w, r, http.StatusBadRequest, "提交内容无法解析")
			ps.auditAuth(s, r, "", clientIP(r.RemoteAddr), "fail", reasonBadRequest)
			return
		}

		ip := clientIP(r.RemoteAddr)
		if !ps.limiter.allow(ip) {
			ps.fail(w, r, http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
			ps.auditAuth(s, r, "", ip, "fail", reasonRateLimited)
			return
		}

		// 从邻居表反查 MAC。这是整条链路上最容易出错的一步：
		// 拿不到 MAC 就没法授权，绝不能猜一个。
		mac := ps.macOfIP(ip)
		if mac == "" {
			// 也要记一次失败，否则这条路径完全不受限流约束：
			// 攻击者可以无限刷这个端点，每次都触发一次 `ip neigh show`，
			// 既拖慢守护进程又没成本。实测不改之前连打 11 次全是 503，一次 429 都没有。
			ps.limiter.recordFailure(ip)
			ps.fail(w, r, http.StatusServiceUnavailable,
				"无法识别你的设备（未在邻居表中找到 IP "+ip+"）。请确认已连接本网关的 Wi-Fi/网线后重试。")
			ps.auditAuth(s, r, "", ip, "fail", reasonDeviceUnknown)
			return
		}

		t := s.loadPortalTemplate()
		// checkCredential 返回被核销卡密自带的分钟数（0 = 没有卡面时长，
		// 交由 portal 的 default_minutes 决定）——见 F3。
		cardMinutes, err := ps.checkCredential(t, r)
		if err != nil {
			ps.limiter.recordFailure(ip)
			ps.fail(w, r, http.StatusUnauthorized, publicErrOr(err, "认证失败，请重试"))
			ps.auditAuth(s, r, mac, ip, "fail", portalAuthReason(err))
			return
		}

		d := portalAuthDuration(s.portalDefaultDuration(), cardMinutes)
		if _, err := s.portalMgr.Authorize(mac, ip, d); err != nil {
			log.Printf("portal: 授权失败 ip=%s mac=%s: %v", ip, mac, err)
			ps.fail(w, r, http.StatusInternalServerError, "授权失败，请稍后重试")
			ps.auditAuth(s, r, mac, ip, "fail", reasonAuthorizeFailed)
			return
		}

		// 授权只改了内存，必须重新应用 nft 才真正放行。
		// 这里失败要如实告诉用户——不能回"认证成功"然后让人干等。
		if err := s.reapplyPortalRules(); err != nil {
			log.Printf("portal: 认证 %s(%s) 后应用 nft 失败: %v", mac, ip, err)
			ps.fail(w, r, http.StatusInternalServerError,
				"已记录认证但防火墙规则未生效，请联系管理员")
			ps.auditAuth(s, r, mac, ip, "fail", reasonNftApplyFailed)
			return
		}

		log.Printf("portal: %s(%s) 认证通过，有效期 %s", mac, ip, d)
		// F4：认证成功与失败都进审计（voucher 核销是计费动作，事后要能追到谁用掉）。
		ps.auditAuth(s, r, mac, ip, "ok", reasonAccepted)
		redirect := strings.TrimSpace(r.FormValue("redirect"))
		// 模板里的 redirect_url 已经有校验，但表单字段是用户可提交的，
		// 必须再验一次——否则一个 ?redirect=javascript:... 就能把它变成 XSS 出口。
		if authportal.ValidateRedirect(redirect) != nil {
			// 不阻断认证（用户可能是被畸形链接带过来的），但记下来，
			// 频繁出现说明有人在试 XSS 载荷。
			log.Printf("portal: 拒绝非法跳转 %q（来源 %s）", redirect, ip)
			redirect = ""
		}
		if redirect == "" {
			redirect = "/"
		}
		http.Redirect(w, r, redirect, http.StatusSeeOther)
	}
}

// portalAuthDuration 把「卡面分钟数」与「portal 默认时长」合成最终授权时长。
// 卡面 minutes>0 时以卡为准（日卡就该给一整天，不该被默认 60 分钟截断）；
// ==0（不限时卡/非卡密认证方式）回落到 portal 的 default_minutes。
func portalAuthDuration(defaultDur time.Duration, cardMinutes int) time.Duration {
	if cardMinutes > 0 {
		return time.Duration(cardMinutes) * time.Minute
	}
	return defaultDur
}

// portalAuthError 是带稳定短码的认证失败错误。
//
// 页面文案（msg）给人看，短码（reason）给审计看：审计里落一整段中文错误
// 既难聚合也会随文案改动而漂移，所以失败原因统一归到这几个分类词。
type portalAuthError struct {
	reason string
	msg    string
}

func (e *portalAuthError) Error() string { return e.msg }

// 审计用的稳定失败原因码。
const (
	reasonAccepted         = "accepted"
	reasonBadRequest       = "bad_request"
	reasonRateLimited      = "rate_limited"
	reasonDeviceUnknown    = "device_unknown"
	reasonBadFormat        = "credential_format"
	reasonNotConfigured    = "not_configured"
	reasonNotSupported     = "method_unsupported"
	reasonPasswordMismatch = "password_mismatch"
	reasonVoucherNotFound  = "voucher_not_found"
	reasonVoucherPassword  = "voucher_password_mismatch"
	reasonVoucherUsed      = "voucher_already_used"
	reasonVoucherExpired   = "voucher_expired"
	reasonAuthorizeFailed  = "authorize_failed"
	reasonNftApplyFailed   = "nft_apply_failed"
	reasonUpstream         = "upstream_error"
	reasonUnknown          = "credential_rejected"
)

// portalAuthReason 把错误归到稳定短码；没有短码的错误（上游/网关类）
// 归为 upstream_error，绝不把整段错误文本写进审计。
func portalAuthReason(err error) string {
	var pe *portalAuthError
	if errors.As(err, &pe) && pe.reason != "" {
		return pe.reason
	}
	if err == nil {
		return reasonAccepted
	}
	return reasonUpstream
}

func portalAuthFail(reason, msg string) error { return &portalAuthError{reason: reason, msg: msg} }

// checkCredential 按模板的认证方式校验提交内容。
//
// 返回值第一项是本次认证自带的授权分钟数：卡密核销时取被核销那张卡的
// Minutes（0 表示没有卡面时长，由调用方回落到 portal 的 default_minutes）。
// 其它认证方式没有卡面时长，恒为 0。
//
// 没有实现的方式**明确报"未配置"**而不是假装通过——一个能用的假认证
// 比一个不能用的真认证危险得多。
func (ps *portalService) checkCredential(t authportal.Template, r *http.Request) (int, error) {
	switch t.Kind {
	case "onepress":
		// 一键认证：不需要凭证。安全性由"必须连上本网关"保证。
		return 0, nil
	case "wechat":
		// 微信：表单带 code（授权回调后前端回填或直接走 /portal/wechat/callback）。
		// 换取失败如实拒绝，绝不凭空放行。
		if ps == nil || ps.wx == nil {
			return 0, portalAuthFail(reasonNotConfigured, "本网关未配置微信授权，请联系管理员")
		}
		code := strings.TrimSpace(r.FormValue("code"))
		if code == "" {
			return 0, portalAuthFail(reasonBadFormat, "请通过微信授权登录（未收到授权码）")
		}
		openid, err := ps.wx.ExchangeCode(r.Context(), code)
		if err != nil {
			return 0, err
		}
		if openid == "" {
			return 0, portalAuthFail(reasonUpstream, "微信授权未返回身份，请重试")
		}
		return 0, nil
	case "password":
		want := ps.portalPassword()
		if want == "" {
			return 0, portalAuthFail(reasonNotConfigured, "本网关未配置认证密码，请联系管理员设置")
		}
		// 常量时间比较：逐字节短路比较会把「前几位是否正确」通过耗时泄露出去。
		got := r.FormValue("credential")
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			return 0, portalAuthFail(reasonPasswordMismatch, "密码不正确")
		}
		return 0, nil
	case "voucher":
		// 卡密认证（w12-voucher-auth / w16 F2/F3）：credential 格式 CODE:PASSWORD，
		// 按首个冒号切分（密码段可含冒号，只按第一个切）。缺冒号直接拒绝并提示格式。
		//
		// portal 路径是**一次性**语义：核销成功即标记 Used/UsedAt 并写回，
		// 同一张卡第二次提交一律拒绝。管理端 /voucher/redeem 的时长耗尽语义
		// 不受影响——那是另一个函数（redeemVoucherLocked）。
		// mgmt 为 nil（旧单测/降级路径）时无法访问卡密库，如实报未配置而不是放行。
		if ps == nil || ps.mgmt == nil {
			return 0, portalAuthFail(reasonNotConfigured, "卡密认证尚未配置，请联系管理员")
		}
		code, password, ok := strings.Cut(strings.TrimSpace(r.FormValue("credential")), ":")
		if !ok {
			return 0, portalAuthFail(reasonBadFormat, "卡密格式不正确：请输入「卡号:密码」，中间用英文冒号分隔")
		}
		code = strings.TrimSpace(code)
		if code == "" {
			return 0, portalAuthFail(reasonBadFormat, "卡密格式不正确：卡号部分为空，请输入「卡号:密码」")
		}
		v, err := ps.mgmt.redeemPortalVoucherLocked(code, password, time.Now().Unix())
		if err != nil {
			return 0, err
		}
		return v.Minutes, nil
	case "sms":
		if ps == nil || ps.sms == nil {
			return 0, portalAuthFail(reasonNotConfigured, "本网关未配置短信服务，请联系管理员")
		}
		if err := ps.sms.Verify(r.FormValue("phone"), r.FormValue("code")); err != nil {
			return 0, err
		}
		return 0, nil
	default:
		return 0, portalAuthFail(reasonNotSupported, fmt.Sprintf("不支持的认证方式 %q", t.Kind))
	}
}

// redeemPortalVoucherLocked 是 portal 路径的一次性卡密核销。
//
// 与管理端的 redeemVoucherLocked 有意不同：
//   - 查不到卡 / 密码不符 → 同一句话「卡号或卡密错误」（防枚举卡号），
//     但密码用常量时间比较；
//   - 已使用（UsedAt != 0 或 Used）→ 明确拒绝「该卡已被使用」，
//     不再按「时长耗尽才算用完」放行（w15 实测同卡在有效期内可反复认证）；
//   - 成功即写 Used=true、UsedAt=now 并持久化，之后任何复用都会被上面那条拒掉。
//
// 锁与持久化沿用 redeemVoucherLocked 的同一套设施（voucherMu + voucher/list），
// 保证两条路径不会互相踩踏。
func (s *Server) redeemPortalVoucherLocked(code, password string, now int64) (voucher.Voucher, error) {
	s.voucherMu.Lock()
	defer s.voucherMu.Unlock()

	list := s.loadVouchers()
	for i := range list {
		if list[i].Code != code && list[i].Code != upper(code) {
			continue
		}
		v := list[i]
		if subtle.ConstantTimeCompare([]byte(v.Password), []byte(password)) != 1 {
			return voucher.Voucher{}, portalAuthFail(reasonVoucherPassword, "卡号或卡密错误")
		}
		if v.ExpiresAt != 0 && now > v.ExpiresAt {
			return v, portalAuthFail(reasonVoucherExpired, "卡已过期")
		}
		if v.UsedAt != 0 || v.Used {
			return v, portalAuthFail(reasonVoucherUsed, "该卡已被使用，不能重复认证")
		}
		v.Used = true
		v.UsedAt = now
		list[i] = v
		if err := s.saveVouchers(list); err != nil {
			return v, err
		}
		return v, nil
	}
	// 卡不存在与密码错误对外同句，避免枚举卡号。
	return voucher.Voucher{}, portalAuthFail(reasonVoucherNotFound, "卡号或卡密错误")
}

// auditAuth 写一条 action=portal.auth 的审计。
//
// 字段沿用 audit.Event 现有结构，不新造：target 记 MAC（拿不到时记 IP），
// detail 里带齐 mac/ip/method/result/reason，失败原因只写稳定短码。
func (ps *portalService) auditAuth(s *Server, r *http.Request, mac, ip, result, reason string) {
	if s == nil {
		return
	}
	method := r.Method
	if method == "" {
		method = http.MethodPost
	}
	target := mac
	if target == "" {
		target = ip
	}
	detail := fmt.Sprintf("mac=%s ip=%s method=%s result=%s reason=%s", dashIfEmpty(mac), dashIfEmpty(ip), method, result, reason)
	s.logAudit(r, "portal.auth", target, result, detail)
}

func dashIfEmpty(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// syncPortalTemplateKind 让模板 kind 跟随显式设置的 auth_method（F1）。
//
// 真正决定凭据分支的是 loadPortalTemplate().Kind，而 auth_method 只是给
// 管理页回显的扁平键：只写 auth_method 的话，界面显示 voucher、认证页仍按
// password 模板跑（w15 实测四种凭据全部落到 password 分支报「未配置密码」）。
// 这里以当前模板为底只改 kind，保留标题/配色/提示等其余字段；
// 没有模板时 loadPortalTemplate 已经回退到内置默认模板，等于「以默认模板为底」。
func (s *Server) syncPortalTemplateKind(kind string) error {
	tpl := s.loadPortalTemplate()
	if tpl.Kind == kind {
		return nil
	}
	tpl.Kind = kind
	if err := authportal.Validate(tpl); err != nil {
		return err
	}
	b, err := json.Marshal(tpl)
	if err != nil {
		return err
	}
	return s.store.Set("portal", "template", string(b))
}

// handleSMSSend 处理「获取验证码」：向表单手机号经配置的 webhook 下发验证码。
// 与 handleAuth 同等门槛：限流 + 必须能从邻居表识别设备（防开放中继刷短信）。
func (ps *portalService) handleSMSSend(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "只接受 POST", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := r.ParseForm(); err != nil {
			ps.fail(w, r, http.StatusBadRequest, "提交内容无法解析")
			return
		}
		ip := clientIP(r.RemoteAddr)
		if !ps.limiter.allow(ip) {
			ps.fail(w, r, http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
			return
		}
		if ps.macOfIP(ip) == "" {
			ps.limiter.recordFailure(ip)
			ps.fail(w, r, http.StatusServiceUnavailable, "无法识别你的设备，请确认已连接本网关后重试。")
			return
		}
		if ps == nil || ps.sms == nil {
			ps.fail(w, r, http.StatusServiceUnavailable, "本网关未配置短信服务，请联系管理员")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := ps.sms.SendCodeContext(ctx, r.FormValue("phone")); err != nil {
			ps.limiter.recordFailure(ip)
			status := http.StatusBadGateway
			switch portalauth.CodeOf(err) {
			case portalauth.CodeSMSNotConfigured:
				status = http.StatusServiceUnavailable
			case portalauth.CodeSMSPhoneInvalid:
				status = http.StatusBadRequest
			}
			ps.fail(w, r, status, publicErrOr(err, "验证码发送失败，请稍后重试"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = fmt.Fprint(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><title>验证码已发送</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>body{font-family:-apple-system,"PingFang SC",sans-serif;background:#1f2430;color:#eaeef7;display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0;padding:24px}.card{background:rgba(255,255,255,.08);border-radius:12px;padding:28px;max-width:420px}a{color:#7fb3ff}</style></head>
<body><div class="card"><h3 style="margin:0 0 12px">验证码已发送</h3><p style="line-height:1.7;margin:0 0 14px">请查收短信，在认证页填入验证码登录。</p><a href="/">返回认证页</a></div></body></html>`)
	}
}

// handleWXAuthorize 跳转微信网页授权。state 随机生成并暂存，回调时校验防伪造回跳。
func (ps *portalService) handleWXAuthorize(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ps == nil || ps.wx == nil {
			ps.fail(w, r, http.StatusServiceUnavailable, "本网关未配置微信授权，请联系管理员")
			return
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			ps.fail(w, r, http.StatusInternalServerError, "授权初始化失败，请重试")
			return
		}
		state := hex.EncodeToString(b)
		ps.wxMu.Lock()
		ps.wxState = state
		ps.wxMu.Unlock()
		redirectURI := "http://" + r.Host + "/portal/wechat/callback"
		u, err := ps.wx.AuthorizeURL(redirectURI, state)
		if err != nil {
			ps.fail(w, r, http.StatusServiceUnavailable, "微信授权暂不可用，请联系管理员")
			return
		}
		http.Redirect(w, r, u, http.StatusFound)
	}
}

// handleWXCallback 微信授权回调：校验 state → code 换 openid → 邻居表识设备 → 授权放行。
func (ps *portalService) handleWXCallback(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ps.wxMu.Lock()
		expect := ps.wxState
		ps.wxState = ""
		ps.wxMu.Unlock()
		if expect == "" || q.Get("state") != expect {
			ps.fail(w, r, http.StatusBadRequest, "授权链接已失效，请从认证页重新发起")
			return
		}
		code := strings.TrimSpace(q.Get("code"))
		if code == "" || ps == nil || ps.wx == nil {
			ps.fail(w, r, http.StatusBadRequest, "未收到微信授权码，请重新发起授权")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		openid, err := ps.wx.ExchangeCode(ctx, code)
		if err != nil || openid == "" {
			ps.fail(w, r, http.StatusUnauthorized, "微信授权失败，请重试")
			return
		}
		ip := clientIP(r.RemoteAddr)
		mac := ps.macOfIP(ip)
		if mac == "" {
			ps.fail(w, r, http.StatusServiceUnavailable, "无法识别你的设备，请确认已连接本网关后重试。")
			return
		}
		d := s.portalDefaultDuration()
		if _, err := s.portalMgr.Authorize(mac, ip, d); err != nil {
			log.Printf("portal: 微信授权后授权失败 ip=%s mac=%s: %v", ip, mac, err)
			ps.fail(w, r, http.StatusInternalServerError, "授权失败，请稍后重试")
			return
		}
		if err := s.reapplyPortalRules(); err != nil {
			log.Printf("portal: 微信授权 %s(%s) 后应用 nft 失败: %v", mac, ip, err)
			ps.fail(w, r, http.StatusInternalServerError, "已记录认证但防火墙规则未生效，请联系管理员")
			return
		}
		log.Printf("portal: 微信授权 %s(%s) 通过，有效期 %s", mac, ip, d)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// portalPassword 读 portal 认证密码。空字符串表示未配置。
// 存在 store 的 portal/password；没设过就是空，password 模式下直接报"未配置"。
func (ps *portalService) portalPassword() string {
	if ps == nil {
		return ""
	}
	return ps.password
}

// macOfIP 从邻居表里按 IP 反查 MAC。找不到返回空串。
func (ps *portalService) macOfIP(ip string) string {
	if ps != nil && ps.macLookup != nil {
		return ps.macLookup(ip)
	}
	list, err := client.List(execx.DefaultRunner{})
	if err != nil {
		log.Printf("portal: 读取邻居表失败: %v", err)
		return ""
	}
	for _, c := range list {
		if c.IP == ip && c.MAC != "" {
			return c.MAC
		}
	}
	return ""
}

// fail 输出错误页。用纯文本避免把任何用户输入回显成 HTML。
func (ps *portalService) fail(w http.ResponseWriter, r *http.Request, code int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	// msg 是代码里写死的中文，但 ip 可能来自 RemoteAddr，还是转义一次。
	safe := html.EscapeString(msg)
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>认证失败</title>
<style>body{font-family:-apple-system,"PingFang SC",sans-serif;background:#1f2430;color:#eaeef7;
display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0;padding:24px}
.card{background:rgba(255,255,255,.08);border-radius:12px;padding:28px;max-width:420px}
a{color:#7fb3ff}</style></head><body><div class="card">
<h3 style="margin:0 0 12px">认证失败</h3><p style="line-height:1.7;margin:0 0 16px">%s</p>
<a href="/">返回重试</a></div></body></html>`, safe)
}

// portalAuthPassword 从配置读 password 认证方式的口令。
//
// 单独一个函数而不是塞进 portalConfigFromStore：那个 map 会直接回给
// 管理 API（GET /api/v1/portal/config），口令不能出现在里面。
func (s *Server) portalAuthPassword() string {
	v, _ := s.store.Get("portal", "auth_password")
	return strings.TrimSpace(v)
}

// portalDefaultDuration 返回授权有效期。
func (s *Server) portalDefaultDuration() time.Duration {
	cfg := s.portalConfigFromStore()
	mins := 60
	if v, ok := cfg["default_minutes"].(int); ok && v > 0 {
		mins = v
	}
	return time.Duration(mins) * time.Minute
}

// reapplyPortalRules 把当前授权集合重新写进 nftables。
func (s *Server) reapplyPortalRules() error {
	authorized := s.portalMgr.Authorized(time.Now())
	return portalpkg.Apply(execx.DefaultRunner{}, authorized, s.portalPort())
}
