package server

// w12-voucher-auth：Portal 终端卡密认证（voucher）的真实校验测试。
// w16-portal-fix：卡密在 portal 路径改为**一次性**（F2），并回传卡面分钟数（F3）。
//
// 套路沿用 portal_server_test.go：直接构造 portalService + httptest 表单调
// checkCredential；voucher 分支额外需要卡密库，用 MockStore 裸 Server——
// 核销只依赖 s.store 与 s.voucherMu，不碰网络与邻居表。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/authportal"
	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/voucher"
)

func voucherTestService(t *testing.T, vs ...voucher.Voucher) (*portalService, *Server) {
	t.Helper()
	s := &Server{store: config.NewMockStore()}
	if len(vs) > 0 {
		if err := s.saveVouchers(vs); err != nil {
			t.Fatalf("写入卡密库失败: %v", err)
		}
	}
	return &portalService{password: "x", mgmt: s}, s
}

func voucherAuth(t *testing.T, ps *portalService, credential string) (int, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/portal/auth", nil)
	req.PostForm = map[string][]string{"credential": {credential}}
	return ps.checkCredential(authportal.Template{Kind: "voucher"}, req)
}

// 正确卡密通过（小写卡号走大写归一命中），核销结果写回并持久化，
// 且把卡面 minutes 回传给授权环节（F3）。
func TestPortalVoucherAuthAccepts(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	mins, err := voucherAuth(t, ps, "abcd1234:PW123456")
	if err != nil {
		t.Fatalf("正确卡密应通过: %v", err)
	}
	if mins != 30 {
		t.Fatalf("应回传卡面分钟数 30，实际 %d——F3：卡面时长必须参与授权", mins)
	}
	list := s.loadVouchers()
	if len(list) != 1 {
		t.Fatalf("卡密库应有 1 条，实际 %d", len(list))
	}
	if !list[0].Used || list[0].UsedAt == 0 {
		t.Fatalf("核销后应写回 Used/UsedAt: %+v", list[0])
	}
	// 持久化确认：重新从 store 读出的条目同样带核销标记。
	again := s.loadVouchers()
	if !again[0].Used {
		t.Fatalf("写回未持久化: %+v", again[0])
	}
}

// F2 核心：同一张卡第二次提交必须被拒（一次性），且 UsedAt 不被改写。
func TestPortalVoucherAuthOneTimeOnly(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	if _, err := voucherAuth(t, ps, "ABCD1234:PW123456"); err != nil {
		t.Fatalf("首次核销应通过: %v", err)
	}
	first := s.loadVouchers()[0].UsedAt
	if first == 0 {
		t.Fatal("首次核销应写入 UsedAt")
	}
	_, err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "已被使用") {
		t.Fatalf("同卡二次提交应拒绝并提示「已被使用」: %v", err)
	}
	if got := portalAuthReason(err); got != reasonVoucherUsed {
		t.Fatalf("审计短码应为 %q，实际 %q", reasonVoucherUsed, got)
	}
	if again := s.loadVouchers()[0].UsedAt; again != first {
		t.Fatalf("被拒的复用不该改写 UsedAt（%d → %d）", first, again)
	}
}

// 密码错误：与"卡不存在"同句拒绝（防枚举），且不得核销。
func TestPortalVoucherAuthWrongPasswordRejected(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	_, err := voucherAuth(t, ps, "ABCD1234:WRONGPW1")
	if err == nil || !strings.Contains(err.Error(), "卡号或卡密错误") {
		t.Fatalf("密码错误应拒绝且提示「卡号或卡密错误」: %v", err)
	}
	if got := portalAuthReason(err); got != reasonVoucherPassword {
		t.Fatalf("审计短码应为 %q，实际 %q", reasonVoucherPassword, got)
	}
	if list := s.loadVouchers(); list[0].Used {
		t.Fatalf("密码错误不应核销: %+v", list[0])
	}
}

// 已用过的卡（UsedAt != 0）即便在原「剩余时长」窗口内也必须拒绝——
// 旧行为是窗口内可反复认证（w15 实测案例 D），本用例钉死一次性语义。
func TestPortalVoucherAuthReuseRejected(t *testing.T) {
	now := time.Now().Unix()
	used := voucher.Voucher{
		Code: "ABCD1234", Password: "PW123456", Minutes: 30,
		Used: true, UsedAt: now - 60, // 仅过去 1 分钟，30 分钟窗口远未耗尽
	}
	ps, _ := voucherTestService(t, used)
	_, err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "已被使用") {
		t.Fatalf("已用过的卡重复提交应拒绝且提示「已被使用」: %v", err)
	}
}

// 格式错误：缺冒号直接拒绝并提示格式；卡号段为空同样拒绝。
func TestPortalVoucherAuthBadFormatRejected(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	for _, bad := range []string{"ABCD1234PW123456", ":PW123456", "  "} {
		_, err := voucherAuth(t, ps, bad)
		if err == nil || !strings.Contains(err.Error(), "卡密格式不正确") {
			t.Fatalf("credential %q 应拒绝并提示格式: %v", bad, err)
		}
	}
	if list := s.loadVouchers(); list[0].Used {
		t.Fatalf("格式错误不应核销: %+v", list[0])
	}
}

// 不存在的卡：与密码错误同一句话，防枚举。
func TestPortalVoucherAuthUnknownCodeRejected(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	_, err := voucherAuth(t, ps, "ZZZZ9999:PW123456")
	if err == nil || !strings.Contains(err.Error(), "卡号或卡密错误") {
		t.Fatalf("不存在的卡应拒绝且提示「卡号或卡密错误」: %v", err)
	}
	if got := portalAuthReason(err); got != reasonVoucherNotFound {
		t.Fatalf("审计短码应为 %q，实际 %q", reasonVoucherNotFound, got)
	}
}

// 过期卡拒绝，中文提示「卡已过期」。
func TestPortalVoucherAuthExpiredRejected(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{
		Code: "ABCD1234", Password: "PW123456", Minutes: 30,
		ExpiresAt: time.Now().Add(-time.Hour).Unix(),
	})
	_, err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "卡已过期") {
		t.Fatalf("过期卡应拒绝且提示「卡已过期」: %v", err)
	}
}

// credential 按首个冒号切分：密码段本身可以含冒号。
func TestPortalVoucherAuthPasswordWithColon(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW:456:78"})
	if _, err := voucherAuth(t, ps, "ABCD1234:PW:456:78"); err != nil {
		t.Fatalf("密码含冒号应按首个冒号切分后通过: %v", err)
	}
}

// minutes=0（不限时卡）回传 0，授权时长由 portal 的 default_minutes 决定（F3）。
func TestPortalVoucherAuthZeroMinutesReturnsZero(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 0})
	mins, err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err != nil {
		t.Fatalf("minutes=0 的卡应能核销: %v", err)
	}
	if mins != 0 {
		t.Fatalf("minutes=0 应回传 0（交给 default_minutes），实际 %d", mins)
	}
}

// mgmt 为 nil（未接管理端）时如实报未配置，绝不放行——旧契约保持。
func TestPortalVoucherAuthNilMgmtRejected(t *testing.T) {
	ps := &portalService{password: "x"}
	_, err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "尚未配置") {
		t.Fatalf("nil mgmt 应拒绝且提示尚未配置: %v", err)
	}
}

// 管理端 /voucher/redeem 的语义不受 portal 一次性改动影响：
// 同一张卡在 redeem 路径里仍按「时长耗尽才算用完」判定。
func TestManagementRedeemKeepsWindowSemantics(t *testing.T) {
	s := &Server{store: config.NewMockStore()}
	if err := s.saveVouchers([]voucher.Voucher{{Code: "ABCD1234", Password: "PW123456", Minutes: 30}}); err != nil {
		t.Fatalf("写入卡密库失败: %v", err)
	}
	now := time.Now().Unix()
	if _, _, _, err := s.redeemVoucherLocked("ABCD1234", "PW123456", now); err != nil {
		t.Fatalf("管理端首次核销应通过: %v", err)
	}
	// 复用时间从 UsedAt 重置 20 分钟后仍属窗口内，管理端语义照旧放行。
	if _, _, _, err := s.redeemVoucherLocked("ABCD1234", "PW123456", now); err != nil {
		t.Fatalf("管理端窗口内复用应保持原有语义（不因 portal 一次性改动而拒绝）: %v", err)
	}
}
