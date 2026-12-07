package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type ipv6LinkCheckTestResp struct {
	OK        bool `json:"ok"`
	Conflicts []struct {
		Severity string `json:"severity"`
		Check    string `json:"check"`
		Detail   string `json:"detail"`
		Fix      string `json:"fix"`
	} `json:"conflicts"`
	CheckedAt string `json:"checked_at"`
}

func ipv6LinkTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	s := New(Config{
		Addr:               ":18080",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	return s, loginTokenAs(t, s, "admin", "admin123")
}

func ipv6LinkSeedRA(t *testing.T, s *Server, raw string) {
	t.Helper()
	if err := s.store.Set("ipv6", "ra", raw); err != nil {
		t.Fatalf("seed ra: %v", err)
	}
}

func ipv6LinkSeedDHCPv6(t *testing.T, s *Server, enabled bool) {
	t.Helper()
	raw := fmt.Sprintf(`{"enabled":%t,"iface":"lan"}`, enabled)
	if err := s.store.Set("dhcpv6", "server", raw); err != nil {
		t.Fatalf("seed dhcpv6: %v", err)
	}
}

// ipv6LinkSeedFwRule 按 loadIPv6FwRules 的读取形态种一条防火墙规则（firewall/<i>.*）。
// dst 默认 ::/0，使该规则被判为 IPv6 条目。
func ipv6LinkSeedFwRule(t *testing.T, s *Server, idx int, proto, dport, action string) {
	t.Helper()
	prefix := fmt.Sprintf("%d", idx)
	for k, v := range map[string]string{
		"chain":  "forward",
		"proto":  proto,
		"dport":  dport,
		"action": action,
		"src":    "",
		"dst":    "::/0",
	} {
		if err := s.store.Set("firewall", prefix+"."+k, v); err != nil {
			t.Fatalf("seed fw %s.%s: %v", prefix, k, err)
		}
	}
}

func ipv6LinkDo(t *testing.T, s *Server, tok string) ipv6LinkCheckTestResp {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ipv6/link-check", nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if tok == "" {
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("未鉴权应 401，got %d", rr.Code)
		}
		return ipv6LinkCheckTestResp{}
	}
	if rr.Code != http.StatusOK {
		t.Fatalf("link-check: got %d body=%s", rr.Code, rr.Body.String())
	}
	var resp ipv6LinkCheckTestResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rr.Body.String())
	}
	if resp.CheckedAt == "" {
		t.Fatal("checked_at 为空")
	}
	// 每条冲突都必须给出严重级别、检查项、可读详情与可操作修法。
	for _, c := range resp.Conflicts {
		if c.Severity != "error" && c.Severity != "warn" {
			t.Fatalf("severity 非法 %q: %+v", c.Severity, c)
		}
		if c.Check == "" || c.Detail == "" || c.Fix == "" {
			t.Fatalf("冲突缺字段: %+v", c)
		}
	}
	return resp
}

func hasCheck(resp ipv6LinkCheckTestResp, check string) bool {
	for _, c := range resp.Conflicts {
		if c.Check == check {
			return true
		}
	}
	return false
}

// 空 store：RA/DHCPv6/防火墙都读不到 → 全部标 unknown（warn），ok 必须为 false。
func TestIPv6LinkCheckUnknownWhenNoConfig(t *testing.T) {
	s, tok := ipv6LinkTestServer(t)

	ipv6LinkDo(t, s, "") // 未鉴权 401

	resp := ipv6LinkDo(t, s, tok)
	if resp.OK {
		t.Fatalf("无配置时 ok 不能为 true, body=%+v", resp)
	}
	if !hasCheck(resp, "ra") {
		t.Fatalf("应有 ra 的 unknown 冲突, %+v", resp.Conflicts)
	}
	if !hasCheck(resp, "dhcpv6") {
		t.Fatalf("应有 dhcpv6 的 unknown 冲突, %+v", resp.Conflicts)
	}
	if !hasCheck(resp, "firewall") {
		t.Fatalf("应有 firewall 的 unknown 冲突, %+v", resp.Conflicts)
	}
	for _, c := range resp.Conflicts {
		if !strings.Contains(c.Detail, "unknown") && !strings.Contains(c.Detail, "无法确认") && !strings.Contains(c.Detail, "无法读取") {
			t.Fatalf("unknown 冲突 detail 应说明无法确认: %+v", c)
		}
	}
}

// RA 开启且 ManagedFlag=true，但 DHCPv6 关闭 → consistency warn。
func TestIPv6LinkCheckManagedRAWithoutDHCPv6(t *testing.T) {
	s, tok := ipv6LinkTestServer(t)
	ipv6LinkSeedRA(t, s, `{"enabled":true,"managed_flag":true,"other_flag":false}`)
	ipv6LinkSeedDHCPv6(t, s, false)
	// 有一条 IPv6 accept 规则，避免 firewall unknown 干扰本用例的断言焦点。
	ipv6LinkSeedFwRule(t, s, 0, "icmpv6", "134,135,136", "accept")

	resp := ipv6LinkDo(t, s, tok)
	if resp.OK {
		t.Fatalf("ManagedFlag 与 DHCPv6 关闭并存时 ok 不能为 true: %+v", resp)
	}
	found := false
	for _, c := range resp.Conflicts {
		if c.Check == "consistency" && strings.Contains(c.Detail, "ManagedFlag") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应有一致性冲突指出 ManagedFlag 无 DHCPv6 后端, %+v", resp.Conflicts)
	}
}

// 防火墙 drop 了 ICMPv6 type 134（RA）→ firewall error，修法要给出可执行的放行写法。
func TestIPv6LinkCheckFirewallBlocksRA(t *testing.T) {
	s, tok := ipv6LinkTestServer(t)
	ipv6LinkSeedRA(t, s, `{"enabled":true,"managed_flag":false}`)
	ipv6LinkSeedDHCPv6(t, s, true)
	ipv6LinkSeedFwRule(t, s, 0, "icmpv6", "134", "drop")

	resp := ipv6LinkDo(t, s, tok)
	if resp.OK {
		t.Fatalf("RA 被防火墙拦下时 ok 不能为 true: %+v", resp)
	}
	found := false
	for _, c := range resp.Conflicts {
		if c.Check == "firewall" && c.Severity == "error" && strings.Contains(c.Detail, "134") {
			found = true
			if !strings.Contains(c.Fix, "accept") {
				t.Fatalf("fix 应给出 accept 放行写法: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("应有拦截 ICMPv6 type 134 的 error 冲突, %+v", resp.Conflicts)
	}
}

// accept 在 drop-all 之前：排在前面的放行先生效，不能误报阻断（顺序感知）。
func TestIPv6LinkCheckAcceptBeforeDropOK(t *testing.T) {
	s, tok := ipv6LinkTestServer(t)
	ipv6LinkSeedRA(t, s, `{"enabled":true,"managed_flag":false}`)
	ipv6LinkSeedDHCPv6(t, s, true)
	ipv6LinkSeedFwRule(t, s, 0, "icmpv6", "134,135,136", "accept")
	ipv6LinkSeedFwRule(t, s, 1, "udp", "546,547", "accept")
	ipv6LinkSeedFwRule(t, s, 2, "", "", "drop")

	resp := ipv6LinkDo(t, s, tok)
	if !resp.OK || len(resp.Conflicts) != 0 {
		t.Fatalf("accept 在前时应全部通过, got ok=%v conflicts=%+v", resp.OK, resp.Conflicts)
	}
}

// 端口精确匹配：drop udp 1546 不应误报成拦了 DHCPv6 的 546；
// 而 drop udp 547（区间写法）必须被识别为阻断。
func TestIPv6LinkCheckDHCPv6PortExactMatch(t *testing.T) {
	t.Run("1546 不误配546", func(t *testing.T) {
		s, tok := ipv6LinkTestServer(t)
		ipv6LinkSeedRA(t, s, `{"enabled":true,"managed_flag":false}`)
		ipv6LinkSeedDHCPv6(t, s, true)
		ipv6LinkSeedFwRule(t, s, 0, "icmpv6", "134,135,136", "accept")
		ipv6LinkSeedFwRule(t, s, 1, "udp", "1546", "drop")

		resp := ipv6LinkDo(t, s, tok)
		for _, c := range resp.Conflicts {
			if c.Check == "firewall" && c.Severity == "error" {
				t.Fatalf("drop 1546 不应误报 DHCPv6 546 被拦: %+v", c)
			}
		}
	})

	t.Run("drop 547 被识别", func(t *testing.T) {
		s, tok := ipv6LinkTestServer(t)
		ipv6LinkSeedRA(t, s, `{"enabled":true,"managed_flag":false}`)
		ipv6LinkSeedDHCPv6(t, s, true)
		ipv6LinkSeedFwRule(t, s, 0, "icmpv6", "{ 134, 135, 136 }", "accept")
		ipv6LinkSeedFwRule(t, s, 1, "udp", "540-550", "drop")

		resp := ipv6LinkDo(t, s, tok)
		found546, found547 := false, false
		for _, c := range resp.Conflicts {
			if c.Check == "firewall" && c.Severity == "error" {
				if strings.Contains(c.Detail, "546") {
					found546 = true
				}
				if strings.Contains(c.Detail, "547") {
					found547 = true
				}
			}
		}
		if !found546 || !found547 {
			t.Fatalf("区间 drop 540-550 应同时拦下 546 与 547, conflicts=%+v", resp.Conflicts)
		}
	})
}
