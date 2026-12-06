package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/wanaccess"
)

// 保存即拨号的判定矩阵。
//
// 真机上不能拨号（start 会改默认路由、可能切断管理连接），所以：
//   - systemctl 换成写日志的假命令（PATH 前置），命令序列可逐条断言；
//   - /etc/ppp 用 ROUTERRE_PPP_DIR 指到临时目录，凭据和 peers 都落那边；
//   - 真 /etc/systemd/system 仍会被 EnsureUnit 触碰，不可写就 Skip（Skip
//     会打印原因，不会伪装成通过）。

func fakeSystemctl(t *testing.T, script string) (dir, logPath string) {
	t.Helper()
	dir = t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	body := "#!/bin/sh\n" +
		`printf '%s\n' "$*" >> "` + logPath + `"` + "\n" +
		script + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir, logPath
}

func readCalls(t *testing.T, logPath string) []string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func newWanAccessTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("MGM_CONFIG_FILE", "") // 内存 Store，不写 /var/lib
	return New(Config{
		Addr:          ":0",
		SecretKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUser:     "admin",
		AdminPassword: "admin123",
	})
}

func postWanAccess(t *testing.T, s *Server, token, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/wan/access", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]interface{}
	if b := rec.Body.Bytes(); len(b) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	return rec.Code, out
}

// dialResults 把响应里的 dial_results 拍平成 iface→dial；没有该字段返回 nil。
func dialResults(t *testing.T, resp map[string]interface{}) map[string]string {
	t.Helper()
	raw, ok := resp["dial_results"]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		t.Fatalf("dial_results 不是数组: %v", raw)
	}
	out := map[string]string{}
	for _, it := range list {
		m, ok := it.(map[string]interface{})
		if !ok {
			t.Fatalf("dial_results 元素不是对象: %v", it)
		}
		out[fmt.Sprint(m["iface"])] = fmt.Sprint(m["dial"])
	}
	return out
}

func TestSetWANAccessDialMatrix(t *testing.T) {
	t.Setenv("ROUTERRE_PPP_DIR", t.TempDir())
	probe, err := os.CreateTemp(filepath.Dir(wanaccess.UnitPath), ".wan-unit-probe-*")
	if err != nil {
		t.Skipf("%s 不可写，跳过（需 root）：%v", filepath.Dir(wanaccess.UnitPath), err)
	}
	probe.Close()
	os.Remove(probe.Name())

	cases := []struct {
		name     string
		script   string
		seedOn   string // 非空：先存一条该接口的启用配置（测启用→停用）
		body     string
		wantCode int
		wantDial string // "" = 不该出现 dial_results
		noStart  bool
		wantStop bool
	}{
		{
			name: "启用新线路自动拨号", script: "exit 0",
			body:     `{"iface":"wxt1","type":"pppoe","enabled":true,"pppoe":{"username":"u1","password":"p1"}}`,
			wantCode: 200, wantDial: "ok",
		},
		{
			name: "停用线路不拨", script: "exit 0",
			body:     `{"iface":"wxt2","type":"pppoe","enabled":false,"pppoe":{"username":"u1","password":"p1"}}`,
			wantCode: 200, wantDial: "", noStart: true,
		},
		{
			name:     "拨号失败仍 200 且带原因",
			script:   `if [ "$1" = "start" ]; then echo "Job for pppoe-wan@x.service failed"; exit 1; fi`,
			body:     `{"iface":"wxt3","type":"pppoe","enabled":true,"pppoe":{"username":"u1","password":"p1"}}`,
			wantCode: 200, wantDial: "fail: ",
		},
		{
			name: "启用→停用只 stop", script: "exit 0", seedOn: "wxt4",
			body:     `{"iface":"wxt4","type":"pppoe","enabled":false,"pppoe":{"username":"u1","password":"p1"}}`,
			wantCode: 200, wantDial: "", noStart: true, wantStop: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, logPath := fakeSystemctl(t, c.script)
			s := newWanAccessTestServer(t)
			token := loginToken(t, s)
			if c.seedOn != "" {
				sp := wanaccess.Spec{
					Iface: c.seedOn, Type: wanaccess.TypePPPoE,
					PPPoE: &wanaccess.PPPoE{Username: "u1", Password: "p1"}, Enabled: boolPtr(true),
				}
				b, _ := json.Marshal(sp)
				if err := s.store.Set(wanAccessSection, c.seedOn, string(b)); err != nil {
					t.Fatal(err)
				}
				_ = s.store.Commit()
			}

			code, resp := postWanAccess(t, s, token, c.body)
			if code != c.wantCode {
				t.Fatalf("状态码 want %d got %d: %v", c.wantCode, code, resp)
			}
			calls := readCalls(t, logPath)
			t.Logf("systemctl 调用: %q", calls)

			got := dialResults(t, resp)
			if c.wantDial == "" {
				if got != nil {
					t.Fatalf("不该有 dial_results: %v", resp)
				}
			} else {
				if len(got) != 1 {
					t.Fatalf("dial_results 应只有一条: %v", resp["dial_results"])
				}
				for iface, v := range got {
					if !strings.HasPrefix(v, c.wantDial) {
						t.Fatalf("%s 的 dial 应前缀 %q，得 %q", iface, c.wantDial, v)
					}
					if c.wantDial == "fail: " {
						if !strings.Contains(v, "failed") {
							t.Fatalf("失败原因里应带 systemctl 输出: %q", v)
						}
						if _, ok := resp["dial_error"]; !ok {
							t.Fatalf("失败时应同时给 dial_error: %v", resp)
						}
					}
					if raw, _ := s.store.Get(wanAccessSection, iface); raw == "" {
						t.Fatal("拨号失败时配置也必须已落盘")
					}
				}
			}

			var starts, stops int
			for _, x := range calls {
				switch {
				case strings.HasPrefix(x, "start "):
					starts++
				case strings.HasPrefix(x, "stop "):
					stops++
				}
			}
			if c.noStart && starts > 0 {
				t.Fatalf("不该 start：%q", calls)
			}
			if c.wantStop && stops == 0 {
				t.Fatalf("应 stop：%q", calls)
			}
			if c.wantDial == "ok" {
				// reset-failed 必须在前、start 在后，目标是这条线自己的单元
				var iface string
				_ = json.Unmarshal([]byte(c.body), &struct {
					Iface *string `json:"iface"`
				}{&iface})
				unit := wanaccess.UnitName(iface)
				want := []string{"reset-failed " + unit, "start " + unit}
				var seq []string
				for _, x := range calls {
					if x != "daemon-reload" {
						seq = append(seq, x)
					}
				}
				if strings.Join(seq, "|") != strings.Join(want, "|") {
					t.Fatalf("命令序列不对\n want: %q\n got : %q", want, seq)
				}
			}
		})
	}
}

// 已在拨号的线路保存后不能重启，也不能 stop——会断掉正在承载连接的 pppd。
// pidfile 在 /run（root 才能造），不可写就 Skip。
func TestSetWANAccessSkipsAlreadyRunningLine(t *testing.T) {
	t.Setenv("ROUTERRE_PPP_DIR", t.TempDir())
	s := newWanAccessTestServer(t)
	token := loginToken(t, s)

	pidPath := "/run/ppp-" + wanaccess.PeerName("wxt5") + ".pid"
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\nppp0\n", os.Getpid())), 0o644); err != nil {
		t.Skipf("无法写 %s（需要 root 写 /run）: %v", pidPath, err)
	}
	defer os.Remove(pidPath)
	if st := wanaccess.StatusOf("wxt5"); !st.Running {
		t.Skipf("StatusOf 未识别测试 pidfile：%+v", st)
	}

	_, logPath := fakeSystemctl(t, "exit 0")
	code, resp := postWanAccess(t, s, token,
		`{"iface":"wxt5","type":"pppoe","enabled":true,"pppoe":{"username":"u1","password":"p1"}}`)
	calls := readCalls(t, logPath)
	t.Logf("systemctl 调用: %q；dial_results=%v", calls, resp["dial_results"])
	if code != 200 {
		t.Fatalf("在线线路保存应 200，得 %d: %v", code, resp)
	}
	dr := dialResults(t, resp)
	if !strings.HasPrefix(dr["wxt5"], "skip:") {
		t.Fatalf("在线线路应 skip，得 %v", dr)
	}
	for _, x := range calls {
		if strings.HasPrefix(x, "start ") || strings.HasPrefix(x, "stop ") {
			t.Fatalf("在线线路被动了：%q", calls)
		}
	}
}
