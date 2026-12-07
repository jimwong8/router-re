package wireless

import (
	"encoding/json"
	"strings"
	"testing"
)

// 三频渲染：hostapd 用 hw_mode/channel，wpa_supplicant 用 frequency(MHz)。
// 2.4g/空值兼容 g+1；5g=a+36；6g=a+5（hostapd 6GHz 信道编号 1/5/9...）。
func TestBandRenderThreeBands(t *testing.T) {
	cases := []struct {
		band, hwMode, channel, freq string
	}{
		{"", "g", "1", "2412"}, // 空值兼容旧数据
		{"2.4g", "g", "1", "2412"},
		{"5g", "a", "36", "5180"},
		{"6g", "a", "5", "5975"},
	}
	for _, c := range cases {
		s := SSID{Name: "test-" + c.band, Security: "wpa2", Password: "secret123", Band: c.band}
		ha := RenderHostapd(s)
		if !strings.Contains(ha, "hw_mode="+c.hwMode+"\n") || !strings.Contains(ha, "channel="+c.channel+"\n") {
			t.Errorf("band=%q hostapd 频段错误:\n%s", c.band, ha)
		}
		wp := RenderWpaSupplicant(s)
		if !strings.Contains(wp, "\tfrequency="+c.freq+"\n") {
			t.Errorf("band=%q wpa_supplicant 频段错误:\n%s", c.band, wp)
		}
		// 开放网络分支也必须带 frequency
		s.Security = "open"
		wp = RenderWpaSupplicant(s)
		if !strings.Contains(wp, "\tfrequency="+c.freq+"\n") {
			t.Errorf("band=%q open wpa_supplicant 缺 frequency:\n%s", c.band, wp)
		}
	}
}

func TestValidateBandWhitelist(t *testing.T) {
	for _, b := range []string{"", "2.4g", "5g", "6g"} {
		s := SSID{Name: "Corp", Security: "wpa2", Password: "secret123", Band: b}
		if err := Validate(s); err != nil {
			t.Errorf("band=%q 被误拒: %v", b, err)
		}
	}
	for _, b := range []string{"2.4G", "5G", "6G", "60g", "g", "2.4", "5ghz", "7g"} {
		s := SSID{Name: "Corp", Security: "wpa2", Password: "secret123", Band: b}
		err := Validate(s)
		if err == nil {
			t.Errorf("band=%q 未被拒绝", b)
			continue
		}
		if !strings.Contains(err.Error(), "band") {
			t.Errorf("band=%q 错误未点名 band: %v", b, err)
		}
	}
}

// JSON 字段必须是 band，且旧数据（无 band）反序列化后为空串。
func TestSSIDBandJSONTag(t *testing.T) {
	var s SSID
	if err := json.Unmarshal([]byte(`{"name":"old","band":"5g"}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Band != "5g" {
		t.Fatalf("band 反序列化失败: %q", s.Band)
	}
	var old SSID
	if err := json.Unmarshal([]byte(`{"name":"old"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Band != "" {
		t.Fatalf("旧数据 band 应为空串: %q", old.Band)
	}
}
