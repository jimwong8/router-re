package acl

import "testing"

func TestStrictModeValidate(t *testing.T) {
	m := StrictMode{Enabled: true, Iface: "eth0", Bindings: []StrictBinding{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff"}}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := StrictMode{Enabled: true, Iface: "eth0", Bindings: []StrictBinding{{IP: "192.168.1.2", MAC: "gg:bb:cc:dd:ee:ff"}}}
	if err := bad.Validate(); err == nil {
		t.Fatal("bad mac should error")
	}
	dup := StrictMode{Enabled: true, Iface: "eth0", Bindings: []StrictBinding{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff"}, {IP: "192.168.1.2", MAC: "11:22:33:44:55:66"}}}
	if err := dup.Validate(); err == nil {
		t.Fatal("dup ip should error")
	}
}

func TestStrictModeRenderNft(t *testing.T) {
	m := StrictMode{Enabled: true, Iface: "eth0", Bindings: []StrictBinding{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff"}, {IP: "192.168.1.3", MAC: "11:22:33:44:55:66"}}}
	rules, err := m.RenderNft()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) == 0 {
		t.Fatal("expected rules")
	}
	hasAccept, hasDrop, hasSet := false, false, false
	for _, r := range rules {
		if stringsContains(r.Expr, "accept") {
			hasAccept = true
		}
		if stringsContains(r.Expr, "drop") {
			hasDrop = true
		}
		if r.Kind == "set" {
			hasSet = true
			if !stringsContains(r.Expr, "192.168.1.2") || !stringsContains(r.Expr, "192.168.1.3") {
				t.Fatalf("set missing ips: %s", r.Expr)
			}
		}
	}
	if !hasAccept || !hasDrop || !hasSet {
		t.Fatalf("missing accept/drop/set: accept=%v drop=%v set=%v", hasAccept, hasDrop, hasSet)
	}
	// AllowAllUnknown=true → no drop 兜底
	m2 := StrictMode{Enabled: true, Iface: "eth0", AllowAllUnknown: true, Bindings: []StrictBinding{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff"}}}
	r2, _ := m2.RenderNft()
	hasDrop2 := false
	for _, r := range r2 {
		if stringsContains(r.Expr, "ip saddr != @bound_ips drop") || r.Expr == "drop" {
			hasDrop2 = true
		}
	}
	if hasDrop2 {
		t.Fatal("AllowAllUnknown=true should have no drop fallback")
	}
	disabled := StrictMode{Enabled: false}
	r3, err := disabled.RenderNft()
	if err != nil || len(r3) != 0 {
		t.Fatalf("disabled should return empty: %v %d", err, len(r3))
	}
}

func TestStrictModeWarnings(t *testing.T) {
	m := StrictMode{Enabled: true, Bindings: []StrictBinding{}}
	if len(m.Warnings()) == 0 {
		t.Fatal("empty bindings should warn")
	}
}

func stringsContains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
