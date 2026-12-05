package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
)

// natOKRunner 模拟 nft 下发成功并按渲染出来的规则返回 list 输出，
// 让 nat.Apply 的回读校验也能通过。
type natOKRunner struct {
	lastInput string
	runs      []string
}

func (r *natOKRunner) Run(name string, args ...string) (string, error) {
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	// 这句断言防止有人把回读改成别的表却让测试静默通过。
	if strings.Join(args, " ") != "list table ip router_nat" {
		return "", errors.New("unexpected list args: " + strings.Join(args, " "))
	}
	var b strings.Builder
	b.WriteString("table ip router_nat {\n")
	if strings.Contains(r.lastInput, "masquerade") {
		b.WriteString("\toifname \"wan\" masquerade\n")
	}
	for _, line := range strings.Split(r.lastInput, "\n") {
		if strings.Contains(line, "dnat to ") {
			b.WriteString("\t" + strings.TrimSpace(line) + "\n")
		}
	}
	b.WriteString("}\n")
	return b.String(), nil
}

func (r *natOKRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.lastInput = input
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	return "", nil
}

const natTwoRules = `{"rules":[
 {"type":"masquerade","interface":"wan"},
 {"type":"portforward","proto":"tcp","src_port":"8080","dst_addr":"10.0.0.5","to_port":"80"}]}`

// 下发失败必须 500 且不落 store：修复前这个端点只渲染文本、永远 200。
func TestSetNATRulesApplyFailureIs500(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	s.store = config.NewMockStore()
	s.aclApplier = natFailRunner{}
	token := loginToken(t, s)

	req := httptest.NewRequest("POST", "/api/v1/nat/rules", strings.NewReader(natTwoRules))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("nft 失败应 500，得 %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "原规则仍然生效") {
		t.Fatalf("500 响应应说明原规则仍在生效: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "applied") {
		t.Fatalf("失败响应不应带 applied 字段: %s", rr.Body.String())
	}
	if v, _ := s.store.Get("nat", "0.type"); v != "" {
		t.Fatalf("下发失败后不应写 store，实际 nat.0.type=%q", v)
	}
}

// 成功时：一次 nft -f -，store 落盘，响应 applied:true 且 nft 是回读文本。
func TestSetNATRulesApplySuccessWritesStore(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	s.store = config.NewMockStore()
	r := &natOKRunner{}
	s.aclApplier = r
	token := loginToken(t, s)

	req := httptest.NewRequest("POST", "/api/v1/nat/rules", strings.NewReader(natTwoRules))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("应 200，得 %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"applied":true`) {
		t.Fatalf("成功响应应带 applied:true: %s", rr.Body.String())
	}
	if strings.Count(r.lastInput, "delete table ip router_nat") != 1 {
		t.Fatalf("delete 必须在下发脚本里恰好一次:\n%s", r.lastInput)
	}
	if !strings.Contains(r.lastInput, "table ip router_nat {") {
		t.Fatalf("创建块必须在下发脚本里:\n%s", r.lastInput)
	}
	if v, _ := s.store.Get("nat", "0.type"); v != "masquerade" {
		t.Fatalf("store 应已写入，实际 nat.0.type=%q", v)
	}
	if v, _ := s.store.Get("nat", "1.dstaddr"); v != "10.0.0.5" {
		t.Fatalf("store 应已写入 dnat，实际 nat.1.dstaddr=%q", v)
	}
}

type natFailRunner struct{}

func (natFailRunner) Run(name string, args ...string) (string, error) {
	return "", errors.New("should not be called")
}
func (natFailRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return "", errors.New("netlink: cache initialization failed: Operation not permitted")
}
