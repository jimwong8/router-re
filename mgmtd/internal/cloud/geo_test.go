package cloud

import "testing"

// 内网/回环地址不该被送出去查——127.0.0.1 会返回一个假城市，
// 显示在界面上比空着更糟。
func TestPrivateIPNotLookedUp(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.5", "192.168.1.1", "172.16.0.1", "::1", "fd00::1", "not-an-ip", ""} {
		if !privateIP(ip) {
			t.Errorf("%q 应判为内网/无效", ip)
		}
	}
	for _, ip := range []string{"110.73.2.206", "8.8.8.8", "223.5.5.5"} {
		if privateIP(ip) {
			t.Errorf("%q 应判为公网", ip)
		}
	}
}

func TestShortenISP(t *testing.T) {
	cases := map[string]string{
		"China Unicom Guangxi Province Network": "联通",
		"China Telecom":                         "电信",
		"China Mobile Communications":           "移动",
		"China Education and Research Network":  "教育网",
		"":                                      "",
	}
	for in, want := range cases {
		if got := shortenISP(in); got != want {
			t.Errorf("shortenISP(%q)=%q，期望 %q", in, got, want)
		}
	}
}

// 缓存要落盘并能读回：进程重启后不该为了同一批 IP 再打一遍免费接口。
func TestGeoCachePersist(t *testing.T) {
	dir := t.TempDir()
	g := newGeoStore(dir)
	g.put(GeoInfo{IP: "110.73.2.206", Country: "中国", Region: "广西", City: "防城港", Text: "中国 广西 防城港 · 联通", Updated: 1 << 40})
	got, ok := g.get("110.73.2.206")
	if !ok || got.City != "防城港" || got.Text != "中国 广西 防城港 · 联通" {
		t.Fatalf("读回失败: %+v ok=%v", got, ok)
	}
	// 新实例（模拟重启）应能从文件恢复
	g2 := newGeoStore(dir)
	if v, ok := g2.get("110.73.2.206"); !ok || v.Region != "广西" {
		t.Fatalf("重启后未恢复: %+v ok=%v", v, ok)
	}
	// 过期的不该被当成有效
	g.put(GeoInfo{IP: "1.2.3.4", Text: "旧", Updated: 1})
	if _, ok := g.get("1.2.3.4"); ok {
		t.Error("过期缓存应判为未命中")
	}
}

// 回归：SNI 分流下 RemoteIP 恒为 127.0.0.1，回填判断必须看 ExitIP。
// 之前拿 d.RemoteIP 比传入的 exit_ip，永远不相等，geo 查到了也不显示。
func TestGeoFillMatchesExitIP(t *testing.T) {
	svc := newTestService(t)
	reg, _ := svc.store.RegisterDevice(Device{Name: "router-132", Model: "router-re"})
	svc.store.Touch(reg.ID, func(d *Device) {
		d.RemoteIP = "127.0.0.1" // SNI 分流下云端看到的永远是本机
		d.ExitIP = "110.73.2.7"  // 真出口由设备自报
	})
	// 预置缓存，走同步分支
	svc.geo.put(GeoInfo{IP: "110.73.2.7", Text: "中国 广西 柳州 · 联通", Updated: 1 << 40})
	svc.resolveGeoAsync(reg.ID, "110.73.2.7")
	d, ok := svc.store.GetDevice(reg.ID)
	if !ok {
		t.Fatal("设备不存在")
	}
	if d.RemoteGeo != "中国 广西 柳州 · 联通" {
		t.Errorf("回填失败：remote_geo=%q（RemoteIP=%s, ExitIP=%s）", d.RemoteGeo, d.RemoteIP, d.ExitIP)
	}
}
