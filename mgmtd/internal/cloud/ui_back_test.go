package cloud

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// 设备页代理注入的 HTML 必须带返回入口，且不能直接跳 "/" ——
// proxy_device cookie 还在时服务端会把 "/" 再代理回同一台设备，
// 按钮就变成在两个页面之间来回弹。
func TestDeviceUIBackLinkInjected(t *testing.T) {
	page := `<html><body><div id="app"></div></body></html>`
	out := injectUIBackLink(page, "/cloud/v1/devices/dev1/ui")
	if !strings.Contains(out, "rr-cloud-back") {
		t.Fatal("没有注入返回按钮节点")
	}
	if !strings.Contains(out, "返回管理中心") {
		t.Fatal("按钮缺文字")
	}
	if !strings.Contains(out, "/cloud/v1/exit-proxy") {
		t.Error("按钮没走服务端退出代理端点——HttpOnly cookie 前端删不掉，会表现为点了没反应")
	}
	// 代理前缀必须写进来，否则 /api/ 拦截没法拼对地址
	if !strings.Contains(out, "/cloud/v1/devices/dev1/ui") {
		t.Error("未包含代理前缀")
	}
}

// 令牌进 URL 会留在浏览器历史、Referer 和访问日志里，而它等于整台设备的
// 控制权。带 token 的请求认证后必须 302 到不带 token 的地址。
func TestDeviceUITokenStrippedFromURL(t *testing.T) {
	svc := newTestService(t)
	reg, _ := svc.store.RegisterDevice(Device{Name: "d", Model: "router-re"})
	tok, err := svc.tm.Issue(reg.ID + "|" + strconv.FormatInt(svc.store.GetSessionEpoch(), 10))
	if err != nil {
		t.Fatal(err)
	}
	// 在线检查挡在认证之前，先让这台设备"上线"，否则拿到的是 409
	hc := svc.hub.Attach(reg.ID, func() {})
	defer hc.close()
	req := httptest.NewRequest("GET", "/cloud/v1/devices/"+reg.ID+"/ui/?token="+url.QueryEscape(tok)+"&x=1", nil)
	rec := httptest.NewRecorder()
	svc.handleDeviceUI(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("期望 302，得到 %d（说明 token 还留在地址栏）", rec.Code)
	}
	if loc := rec.Header().Get("Location"); strings.Contains(loc, "token=") {
		t.Errorf("重定向地址仍含 token: %s", loc)
	} else if !strings.Contains(loc, "x=1") {
		t.Errorf("其它查询参数被误删: %s", loc)
	}
}
