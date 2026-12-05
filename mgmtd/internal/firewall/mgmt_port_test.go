package firewall

import (
	"strings"
	"testing"
)

// acceptCoversMgmtPort 决定"管理端口是否被放行"，是防自锁的最后一道判断。
// 判错的代价是管理员再也打不开网页界面。
func TestAcceptCoversMgmtPort(t *testing.T) {
	old := MgmtPort
	defer func() { MgmtPort = old }()
	MgmtPort = 9090

	cases := []struct {
		name string
		rule Rule
		want bool
	}{
		{"精确匹配", Rule{Action: "accept", Proto: "tcp", DPort: "9090"}, true},
		{"范围包含", Rule{Action: "accept", Proto: "tcp", DPort: "8000-9100"}, true},
		{"范围不含", Rule{Action: "accept", Proto: "tcp", DPort: "8000-9000"}, false},
		{"列表包含", Rule{Action: "accept", Proto: "tcp", DPort: "22,9090,443"}, true},
		{"列表不含", Rule{Action: "accept", Proto: "tcp", DPort: "22,443"}, false},
		{"只放行 22 不够", Rule{Action: "accept", Proto: "tcp", DPort: "22"}, false},
		{"没写 dport 视为全放行", Rule{Action: "accept", Proto: "tcp"}, true},
		{"非 accept 不算", Rule{Action: "drop", Proto: "tcp", DPort: "9090"}, false},
	}
	for _, c := range cases {
		if got := acceptCoversMgmtPort(c.rule); got != c.want {
			t.Errorf("%s: acceptCoversMgmtPort(%+v) = %v，期望 %v", c.name, c.rule, got, c.want)
		}
	}
}

// 真实事故的回归：`tcp dport 22 accept` + 裸 drop 曾经被放行，
// 结果 SSH 通了但 9090 被挡，网页管理界面失联。
func TestBareDropRequiresMgmtPortNotJustAnyAccept(t *testing.T) {
	old := MgmtPort
	defer func() { MgmtPort = old }()
	MgmtPort = 9090

	// 只放行 SSH → 必须拒绝
	err := validateFields([]Rule{
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Action: "drop"},
	})
	if err == nil {
		t.Fatal("只放行 22 就裸 drop，应该被拒绝（这会把 9090 管理口挡掉）")
	}
	if !strings.Contains(err.Error(), "9090") {
		t.Errorf("错误信息应明确指出被挡的端口: %v", err)
	}

	// 放行了管理端口 → 通过
	err = validateFields([]Rule{
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Proto: "tcp", DPort: "9090", Action: "accept"},
		{Chain: "input", Action: "drop"},
	})
	if err != nil {
		t.Fatalf("放行了管理端口仍被拒绝: %v", err)
	}
}

// MgmtPort 未设置时（测试环境、单元测试）不做这项检查，避免误伤。
func TestBareDropSkipsWhenMgmtPortUnset(t *testing.T) {
	old := MgmtPort
	defer func() { MgmtPort = old }()
	MgmtPort = 0

	err := validateFields([]Rule{
		{Chain: "input", Proto: "tcp", DPort: "22", Action: "accept"},
		{Chain: "input", Action: "drop"},
	})
	if err != nil {
		t.Errorf("MgmtPort=0 时不该做端口覆盖检查: %v", err)
	}
}
