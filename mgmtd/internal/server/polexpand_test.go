package server

import (
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
)

func TestExpandPolicyPatterns(t *testing.T) {
	s := &Server{}
	// 直接测 expandPolicySide 的模式分支需要 resolveAddrs 桩注入：
	// 这里用真实 resolveAddrs 空候选行为替代——模式解析为空应剔除整条。
	rules := []policyroute.Rule{
		{ID: 1, Priority: 100, From: "@device:aa:bb", Table: 200},
		{ID: 2, Priority: 110, From: "192.168.1.0/24", To: "2409:8a5c:*", Table: 200},
		{ID: 3, Priority: 120, From: "10.0.0.0/8", Table: 100},
	}
	out, warnings := s.expandPolicyPatterns(rules)
	// @device 在无候选环境解析为空 → #1 剔除；2409:8a5c:* 在本机可能命中也可能不命中，
	// 不对它断言条数，只断言：纯字面规则 #3 保留且原样。
	found3 := false
	for _, r := range out {
		if r.ID == 3 && r.From == "10.0.0.0/8" {
			found3 = true
		}
	}
	if !found3 {
		t.Fatalf("纯字面规则应原样保留，got %+v", out)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "表达式") && len(out) < 3 {
		t.Logf("warnings=%q out=%d 条（模式在本机环境未命中属正常）", joined, len(out))
	}
}

func TestExpandPolicySideGroupRefPassthrough(t *testing.T) {
	s := &Server{}
	v, w, ok := s.expandPolicySide("@group:办公网段")
	if !ok || v != "@group:办公网段" || len(w) != 0 {
		t.Fatalf("@group: 应原样透传，got v=%q w=%v ok=%v", v, w, ok)
	}
	v, _, ok = s.expandPolicySide("192.168.1.0/24, 10.0.0.0/8")
	if !ok || v != "192.168.1.0/24,10.0.0.0/8" {
		t.Fatalf("字面列表应原样，got %q ok=%v", v, ok)
	}
}
