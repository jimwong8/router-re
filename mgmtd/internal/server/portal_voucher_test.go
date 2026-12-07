package server

// w12-voucher-auth：Portal 终端卡密认证（voucher）的真实校验测试。
// 套路沿用 portal_server_test.go：直接构造 portalService + httptest 表单调
// checkCredential；voucher 分支额外需要卡密库，用 MockStore 裸 Server——
// redeemVoucherLocked 只依赖 s.store 与 s.voucherMu，不碰网络与邻居表。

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

func voucherAuth(t *testing.T, ps *portalService, credential string) error {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/portal/auth", nil)
	req.PostForm = map[string][]string{"credential": {credential}}
	return ps.checkCredential(authportal.Template{Kind: "voucher"}, req)
}

// 正确卡密通过（小写卡号走大写归一命中），且核销结果写回并持久化。
func TestPortalVoucherAuthAccepts(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	if err := voucherAuth(t, ps, "abcd1234:PW123456"); err != nil {
		t.Fatalf("正确卡密应通过: %v", err)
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

// 密码错误：与"卡不存在"同句拒绝（防枚举），且不得核销。
func TestPortalVoucherAuthWrongPasswordRejected(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	err := voucherAuth(t, ps, "ABCD1234:WRONGPW1")
	if err == nil || !strings.Contains(err.Error(), "卡号或卡密错误") {
		t.Fatalf("密码错误应拒绝且提示「卡号或卡密错误」: %v", err)
	}
	if list := s.loadVouchers(); list[0].Used {
		t.Fatalf("密码错误不应核销: %+v", list[0])
	}
}

// 复用拒绝：卡在首个 UsedAt 起的 Minutes 窗口内可重复核销（Redeem 冻结语义，
// UsedAt 不被覆盖），窗口耗尽后再用必须拒绝。
func TestPortalVoucherAuthReuseRejected(t *testing.T) {
	now := time.Now().Unix()
	exhausted := voucher.Voucher{
		Code: "ABCD1234", Password: "PW123456", Minutes: 30,
		Used: true, UsedAt: now - 31*60, // 已超过 30 分钟窗口
	}
	ps, _ := voucherTestService(t, exhausted)
	err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "卡已用完") {
		t.Fatalf("窗口耗尽后复用应拒绝且提示「卡已用完」: %v", err)
	}
}

// 格式错误：缺冒号直接拒绝并提示格式；卡号段为空同样拒绝。
func TestPortalVoucherAuthBadFormatRejected(t *testing.T) {
	ps, s := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW123456", Minutes: 30})
	for _, bad := range []string{"ABCD1234PW123456", ":PW123456", "  "} {
		err := voucherAuth(t, ps, bad)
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
	err := voucherAuth(t, ps, "ZZZZ9999:PW123456")
	if err == nil || !strings.Contains(err.Error(), "卡号或卡密错误") {
		t.Fatalf("不存在的卡应拒绝且提示「卡号或卡密错误」: %v", err)
	}
}

// 过期卡拒绝，中文提示「卡已过期」。
func TestPortalVoucherAuthExpiredRejected(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{
		Code: "ABCD1234", Password: "PW123456", Minutes: 30,
		ExpiresAt: time.Now().Add(-time.Hour).Unix(),
	})
	err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "卡已过期") {
		t.Fatalf("过期卡应拒绝且提示「卡已过期」: %v", err)
	}
}

// credential 按首个冒号切分：密码段本身可以含冒号。
func TestPortalVoucherAuthPasswordWithColon(t *testing.T) {
	ps, _ := voucherTestService(t, voucher.Voucher{Code: "ABCD1234", Password: "PW:456:78"})
	if err := voucherAuth(t, ps, "ABCD1234:PW:456:78"); err != nil {
		t.Fatalf("密码含冒号应按首个冒号切分后通过: %v", err)
	}
}

// mgmt 为 nil（未接管理端）时如实报未配置，绝不放行——旧契约保持。
func TestPortalVoucherAuthNilMgmtRejected(t *testing.T) {
	ps := &portalService{password: "x"}
	err := voucherAuth(t, ps, "ABCD1234:PW123456")
	if err == nil || !strings.Contains(err.Error(), "尚未配置") {
		t.Fatalf("nil mgmt 应拒绝且提示尚未配置: %v", err)
	}
}
