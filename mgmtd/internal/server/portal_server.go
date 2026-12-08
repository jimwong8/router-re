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
	"encoding/hex"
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
			return
		}

		ip := clientIP(r.RemoteAddr)
		if !ps.limiter.allow(ip) {
			ps.fail(w, r, http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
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
			return
		}

		t := s.loadPortalTemplate()
		if err := ps.checkCredential(t, r); err != nil {
			ps.limiter.recordFailure(ip)
			ps.fail(w, r, http.StatusUnauthorized, publicErrOr(err, "认证失败，请重试"))
			return
		}

		d := s.portalDefaultDuration()
		if _, err := s.portalMgr.Authorize(mac, ip, d); err != nil {
			log.Printf("portal: 授权失败 ip=%s mac=%s: %v", ip, mac, err)
			ps.fail(w, r, http.StatusInternalServerError, "授权失败，请稍后重试")
			return
		}

		// 授权只改了内存，必须重新应用 nft 才真正放行。
		// 这里失败要如实告诉用户——不能回"认证成功"然后让人干等。
		if err := s.reapplyPortalRules(); err != nil {
			log.Printf("portal: 认证 %s(%s) 后应用 nft 失败: %v", mac, ip, err)
			ps.fail(w, r, http.StatusInternalServerError,
				"已记录认证但防火墙规则未生效，请联系管理员")
			return
		}

		log.Printf("portal: %s(%s) 认证通过，有效期 %s", mac, ip, d)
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

// checkCredential 按模板的认证方式校验提交内容。
//
// 没有实现的方式**明确报"未配置"**而不是假装通过——一个能用的假认证
// 比一个不能用的真认证危险得多。
func (ps *portalService) checkCredential(t authportal.Template, r *http.Request) error {
	switch t.Kind {
	case "onepress":
		// 一键认证：不需要凭证。安全性由"必须连上本网关"保证。
		return nil
	case "wechat":
		// 微信：表单带 code（授权回调后前端回填或直接走 /portal/wechat/callback）。
		// 换取失败如实拒绝，绝不凭空放行。
		if ps == nil || ps.wx == nil {
			return fmt.Errorf("本网关未配置微信授权，请联系管理员")
		}
		code := strings.TrimSpace(r.FormValue("code"))
		if code == "" {
			return fmt.Errorf("请通过微信授权登录（未收到授权码）")
		}
		openid, err := ps.wx.ExchangeCode(r.Context(), code)
		if err != nil {
			return err
		}
		if openid == "" {
			return fmt.Errorf("微信授权未返回身份，请重试")
		}
		return nil
	case "password":
		want := ps.portalPassword()
		if want == "" {
			return fmt.Errorf("本网关未配置认证密码，请联系管理员设置")
		}
		if r.FormValue("credential") != want {
			return fmt.Errorf("密码不正确")
		}
		return nil
	case "voucher":
		// 卡密认证（w12-voucher-auth）：credential 格式为 CODE:PASSWORD，
		// 按首个冒号切分（密码段可含冒号，只按第一个切）。缺冒号直接拒绝并提示格式。
		// 查 store 的 voucher/list，经 voucher.Redeem 校验密码/过期/已用；
		// redeemVoucherLocked 在核销锁内完成「读整份 → 找到这张 → 核销 → 写回持久化」，
		// 卡不存在与密码错误同句报错（防枚举卡号），过期/用完如实中文报错。
		// mgmt 为 nil（旧单测/降级路径）时无法访问卡密库，如实报未配置而不是放行。
		if ps == nil || ps.mgmt == nil {
			return fmt.Errorf("卡密认证尚未配置，请联系管理员")
		}
		code, password, ok := strings.Cut(strings.TrimSpace(r.FormValue("credential")), ":")
		if !ok {
			return fmt.Errorf("卡密格式不正确：请输入「卡号:密码」，中间用英文冒号分隔")
		}
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("卡密格式不正确：卡号部分为空，请输入「卡号:密码」")
		}
		// 查找时大小写不敏感（redeemVoucherLocked 会同时比对原样与大写），
		// 密码保持原样逐字节比对。核销成功即已写回并持久化。
		if _, _, _, err := ps.mgmt.redeemVoucherLocked(code, password, time.Now().Unix()); err != nil {
			return err
		}
		return nil
	case "sms":
		if ps == nil || ps.sms == nil {
			return fmt.Errorf("本网关未配置短信服务，请联系管理员")
		}
		return ps.sms.Verify(r.FormValue("phone"), r.FormValue("code"))
	default:
		return fmt.Errorf("不支持的认证方式 %q", t.Kind)
	}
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
