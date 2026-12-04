package cloud

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 标签校验是这道接口唯一的防线：值会进表格、审计和日志。
func TestValidLabelValue(t *testing.T) {
	ok := []string{"", "prod", "站点A", "a-b_c.d", strings.Repeat("x", 64)}
	for _, v := range ok {
		if !validLabelValue(v) {
			t.Errorf("应接受 %q", v)
		}
	}
	bad := []string{
		strings.Repeat("x", 65), // 超长
		"a\nb",                  // 换行会把审计日志切碎
		"a\x00b",                // NUL
		"a\rb",
		"a\x7fb", // DEL
	}
	for _, v := range bad {
		if validLabelValue(v) {
			t.Errorf("应拒绝 %q", v)
		}
	}
}

func TestLabelKeyRe(t *testing.T) {
	for _, k := range []string{"site", "env", "a1", "a-b_c.d", strings.Repeat("k", 32)} {
		if !labelKeyRe.MatchString(k) {
			t.Errorf("应接受 key %q", k)
		}
	}
	for _, k := range []string{"", "a b", "中文", "a=b", strings.Repeat("k", 33), "a/b"} {
		if labelKeyRe.MatchString(k) {
			t.Errorf("应拒绝 key %q", k)
		}
	}
}

// SetLabels 不能污染 LastSeen：那是判断设备是否失联的依据，
// 管理员改个标签不该让离线设备看起来刚心跳过。
func TestSetLabelsKeepsLastSeen(t *testing.T) {
	st := newTestService(t).store
	dev, _ := st.RegisterDevice(Device{Name: "d1", Model: "router-re"})
	before, ok := st.GetDevice(dev.ID)
	if !ok {
		t.Fatal("设备没注册上")
	}

	if err := st.SetLabels(dev.ID, map[string]string{"site": "fangchenggang"}); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}

	after, _ := st.GetDevice(dev.ID)
	if after.Labels["site"] != "fangchenggang" {
		t.Errorf("标签没写进去: %v", after.Labels)
	}
	if after.LastSeen != before.LastSeen {
		t.Errorf("LastSeen 被改动: %d -> %d", before.LastSeen, after.LastSeen)
	}

	// 空 map 应当清空标签，而不是留下一个空 map
	if err := st.SetLabels(dev.ID, nil); err != nil {
		t.Fatalf("清空标签: %v", err)
	}
	final, _ := st.GetDevice(dev.ID)
	if len(final.Labels) != 0 {
		t.Errorf("标签应被清空，实际 %v", final.Labels)
	}
}

func TestSetLabelsUnknownDevice(t *testing.T) {
	st := newTestService(t).store
	if err := st.SetLabels("nope", map[string]string{"a": "b"}); err == nil {
		t.Error("未知设备应当报错")
	}
}

// 接口层：非法 key 必须 400，且不能落盘。
func TestHandleSetLabelsRejectsBadKey(t *testing.T) {
	s := newTestService(t)
	dev, _ := s.store.RegisterDevice(Device{Name: "d1", Model: "router-re"})

	body := `{"labels":{"bad key":"v"}}`
	req := httptest.NewRequest(http.MethodPatch, "/cloud/v1/devices/"+dev.ID+"/labels", strings.NewReader(body))
	req.SetPathValue("id", dev.ID)
	w := httptest.NewRecorder()
	s.handleSetLabels(w, req)

	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d: %s", w.Code, w.Body.String())
	}
	got, _ := s.store.GetDevice(dev.ID)
	if len(got.Labels) != 0 {
		t.Errorf("非法请求不应写入标签: %v", got.Labels)
	}
}

func TestHandleSetLabelsUnknownDevice404(t *testing.T) {
	s := newTestService(t)
	req := httptest.NewRequest(http.MethodPatch, "/cloud/v1/devices/nope/labels", strings.NewReader(`{"labels":{"a":"b"}}`))
	req.SetPathValue("id", "nope")
	w := httptest.NewRecorder()
	s.handleSetLabels(w, req)
	if w.Code != 404 {
		t.Errorf("期望 404，实际 %d", w.Code)
	}
}

// 成功路径：合法标签应当 200 并真的落盘，同时写一条审计。
func TestHandleSetLabelsOK(t *testing.T) {
	s := newTestService(t)
	dev, _ := s.store.RegisterDevice(Device{Name: "d-ok", Model: "router-re"})

	body := `{"labels":{"site":"fangchenggang","env":"prod"}}`
	req := httptest.NewRequest(http.MethodPatch, "/cloud/v1/devices/"+dev.ID+"/labels", strings.NewReader(body))
	req.SetPathValue("id", dev.ID)
	w := httptest.NewRecorder()
	s.handleSetLabels(w, req)

	if w.Code != 200 {
		t.Fatalf("期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	got, ok := s.store.GetDevice(dev.ID)
	if !ok {
		t.Fatal("设备不见了")
	}
	if got.Labels["site"] != "fangchenggang" || got.Labels["env"] != "prod" {
		t.Errorf("标签未落盘: %v", got.Labels)
	}

	// 审计要有记录，否则分不清谁改的
	found := false
	for _, e := range s.store.ListAudit(50) {
		if e.Action == "device.labels" && e.Device == "d-ok" {
			found = true
		}
	}
	if !found {
		t.Error("没有写入 device.labels 审计")
	}
}

// 超过 16 个标签应当拒绝，而不是悄悄截断。
func TestHandleSetLabelsTooMany(t *testing.T) {
	s := newTestService(t)
	dev, _ := s.store.RegisterDevice(Device{Name: "d-many", Model: "router-re"})
	parts := make([]string, 0, 17)
	for i := 0; i < 17; i++ {
		parts = append(parts, `"k`+string(rune('a'+i))+`":"v"`)
	}
	body := `{"labels":{` + strings.Join(parts, ",") + `}}`
	req := httptest.NewRequest(http.MethodPatch, "/cloud/v1/devices/"+dev.ID+"/labels", strings.NewReader(body))
	req.SetPathValue("id", dev.ID)
	w := httptest.NewRecorder()
	s.handleSetLabels(w, req)
	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d", w.Code)
	}
}
