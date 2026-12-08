package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/config"
)

// 认证页的「密码」认证方式之前整条链是断的：
//
//   - handleSetPortalConfig 的请求体里没有 auth_password 字段，
//     全仓也没有任何 store.Set("portal","auth_password",...) —— 设不了密码
//   - portalAuthPassword() 永远读空串
//   - handleAuth 的 password 分支见到空串就报「本网关未配置认证密码」
//
// 于是用户把认证方式选成「密码」、点启用、页面说已启用，每个客户端都被拒。
// 管理员没有任何入口能修。
//
// 这几条用例锁住三件事：能设进去、不会回显明文、没传等于不改。

func newPortalTestServer(t *testing.T) *Server {
	t.Helper()
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	s.store = config.NewMockStore()
	return s
}

func postPortalConfig(t *testing.T, s *Server, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/portal/config", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	s.handleSetPortalConfig(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func getPortalConfig(t *testing.T, s *Server) map[string]interface{} {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/portal/config", nil)
	w := httptest.NewRecorder()
	s.handleGetPortalConfig(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

// 设了密码之后，portalAuthPassword 必须读到它 —— 这整条链之前是断的。
func TestPortalConfigPasswordIsPersisted(t *testing.T) {
	s := newPortalTestServer(t)
	code, out := postPortalConfig(t, s, `{"enabled":true,"portal_port":8080,"default_minutes":60,"auth_password":"hunter2"}`)
	if code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	if got := s.portalAuthPassword(); got != "hunter2" {
		t.Fatalf("密码没存进去，portalAuthPassword()=%q——password 认证方式仍然用不了", got)
	}
	if out["auth_password_set"] != true {
		t.Fatalf("响应里 auth_password_set 应为 true，得到 %v", out["auth_password_set"])
	}
}

// 明文绝不能出现在 GET 响应里：这个接口对只读角色也开放。
func TestPortalConfigNeverEchoesPassword(t *testing.T) {
	s := newPortalTestServer(t)
	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_password":"hunter2"}`); code != 200 {
		t.Fatalf("setup got %d %v", code, out)
	}
	cfg := getPortalConfig(t, s)
	for k, v := range cfg {
		if str, ok := v.(string); ok && str == "hunter2" {
			t.Fatalf("GET /portal/config 把明文密码回显在字段 %q 里了", k)
		}
	}
	if cfg["auth_password_set"] != true {
		t.Fatalf("应只回 auth_password_set=true，得到 %v", cfg["auth_password_set"])
	}
	if _, exists := cfg["auth_password"]; exists {
		t.Fatal("响应里不该出现 auth_password 字段")
	}
}

// 没传 auth_password（比如只改端口）= 不改密码。
//
// 这正是 *string 而不是 string 的理由：用 string 时「没传」和「传空」
// 都是 ""，用户保存一次端口就把密码静默抹掉了。
func TestPortalConfigOmittingPasswordKeepsIt(t *testing.T) {
	s := newPortalTestServer(t)
	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_password":"hunter2"}`); code != 200 {
		t.Fatalf("setup got %d %v", code, out)
	}
	// 只改端口，不带 auth_password
	if code, out := postPortalConfig(t, s, `{"enabled":false,"portal_port":9091}`); code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	if got := s.portalAuthPassword(); got != "hunter2" {
		t.Fatalf("只改端口就把密码冲掉了（现在是 %q）——这正是「静默清除」类 bug", got)
	}
}

// 显式传空串 = 清除密码（用户的明确意图）。
func TestPortalConfigEmptyPasswordClearsIt(t *testing.T) {
	s := newPortalTestServer(t)
	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_password":"hunter2"}`); code != 200 {
		t.Fatalf("setup got %d %v", code, out)
	}
	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_password":""}`); code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	if got := s.portalAuthPassword(); got != "" {
		t.Fatalf("显式传空应当清除密码，现在是 %q", got)
	}
}

// 启用 + 密码方式 + 没设过密码 = 存了一份用不了的配置，必须挡。
func TestPortalConfigEnabledWithoutPasswordIsRejected(t *testing.T) {
	s := newPortalTestServer(t)
	code, out := postPortalConfig(t, s, `{"enabled":true,"auth_method":"password"}`)
	if code != 400 {
		t.Fatalf("启用密码认证却没密码必须 400，得到 %d %v", code, out)
	}
}

// 密码太短要挡：4 位以下基本等于没设。
func TestPortalConfigShortPasswordIsRejected(t *testing.T) {
	s := newPortalTestServer(t)
	code, out := postPortalConfig(t, s, `{"enabled":false,"auth_password":"abc"}`)
	if code != 400 {
		t.Fatalf("3 位密码必须 400，得到 %d %v", code, out)
	}
}

// 不支持的认证方式要明确拒绝，不能存进去让用户以为配好了。
func TestPortalConfigUnsupportedAuthMethodRejected(t *testing.T) {
	s := newPortalTestServer(t)
	code, out := postPortalConfig(t, s, `{"enabled":false,"auth_method":"bogus-method"}`)
	if code != 400 {
		t.Fatalf("未知认证方式必须 400，得到 %d %v", code, out)
	}
	// 五种真实对接方式均可选（password/onepress/sms/wechat/voucher）
	for _, m := range []string{"onepress", "sms", "wechat", "voucher", "password"} {
		code, out = postPortalConfig(t, s, `{"enabled":false,"auth_method":"`+m+`"}`)
		if code != 200 {
			t.Fatalf("auth_method=%s 应被接受，得到 %d %v", m, code, out)
		}
	}
}

// ---------- w16-portal-fix F1：auth_method 驱动模板 kind ----------
//
// 认证页真正看的是 loadPortalTemplate().Kind；auth_method 只是给管理页回显的
// 扁平键。只写 auth_method 时 UI 显示 voucher、认证页仍跑 password 模板，
// 所有卡密提交都回「未配置认证密码」（w15 实测）。

// 显式 auth_method 必须同步模板 kind，同时保留扁平键回显。
func TestPortalConfigAuthMethodSyncsTemplateKind(t *testing.T) {
	s := newPortalTestServer(t)
	code, out := postPortalConfig(t, s, `{"enabled":false,"auth_method":"voucher"}`)
	if code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	if got := s.loadPortalTemplate().Kind; got != "voucher" {
		t.Fatalf("模板 kind 应被同步为 voucher，实际 %q——认证页仍会走 password 分支", got)
	}
	if v, _ := s.store.Get("portal", "auth_method"); v != "voucher" {
		t.Fatalf("auth_method 回显键丢了: %q", v)
	}
}

// 同步只改 kind，模板其余字段必须原样保留。
func TestPortalConfigAuthMethodSyncPreservesTemplate(t *testing.T) {
	s := newPortalTestServer(t)
	body := `{"template":{"id":"custom","name":"自定义","kind":"password","title":"我的上网门户",` +
		`"bg_color":"#112233","text_color":"#ffffff","notice":"营业时间 8:00-22:00"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/portal/templates", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	s.handleSetPortalTemplate(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("模板写入失败: %d %s", w.Code, w.Body.String())
	}

	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_method":"sms"}`); code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	tpl := s.loadPortalTemplate()
	if tpl.Kind != "sms" {
		t.Fatalf("kind 应同步为 sms，实际 %q", tpl.Kind)
	}
	if tpl.Title != "我的上网门户" || tpl.BgColor != "#112233" || tpl.Notice != "营业时间 8:00-22:00" {
		t.Fatalf("同步 kind 时模板其余字段被改坏了: %+v", tpl)
	}
}

// 没传 auth_method（只改端口）= 不动模板 kind，否则保存一次端口就把
// 已经配好的 voucher 模板冲回 password。
func TestPortalConfigWithoutAuthMethodKeepsTemplateKind(t *testing.T) {
	s := newPortalTestServer(t)
	if code, out := postPortalConfig(t, s, `{"enabled":false,"auth_method":"voucher"}`); code != 200 {
		t.Fatalf("setup got %d %v", code, out)
	}
	if code, out := postPortalConfig(t, s, `{"enabled":false,"portal_port":9091}`); code != 200 {
		t.Fatalf("got %d %v", code, out)
	}
	if got := s.loadPortalTemplate().Kind; got != "voucher" {
		t.Fatalf("未显式指定 auth_method 时不应改模板 kind（现在是 %q）", got)
	}
}

// F3：卡面分钟数与 portal 默认时长的合成规则。
func TestPortalAuthDuration(t *testing.T) {
	def := 60 * time.Minute
	cases := []struct {
		card int
		want time.Duration
	}{
		{1440, 1440 * time.Minute}, // 日卡就该给一整天
		{30, 30 * time.Minute},
		{0, def}, // 不限时卡 / 非卡密方式 → 默认
		{-5, def},
	}
	for _, c := range cases {
		if got := portalAuthDuration(def, c.card); got != c.want {
			t.Errorf("cardMinutes=%d 期望 %s，实际 %s", c.card, c.want, got)
		}
	}
}
