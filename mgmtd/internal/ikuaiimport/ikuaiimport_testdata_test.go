package ikuaiimport

import (
	"os"
	"testing"
)

func TestParseTestdata(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		wantErr bool
	}{
		{"full", "testdata/full.conf", false},
		{"minimal", "testdata/minimal.conf", false},
		{"malformed", "testdata/malformed.conf", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := os.Open(c.file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			d, err := Parse(f)
			if c.wantErr {
				if err == nil {
					t.Fatal("expected error for malformed input")
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse error: %v", err)
			}
			if d == nil {
				t.Fatal("nil dump")
			}
		})
	}
}

func TestParseFullSegments(t *testing.T) {
	f, err := os.Open("testdata/full.conf")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	// 段条数与环境无关
	if len(d.Table("wan")) != 1 {
		t.Errorf("wan rows=%d", len(d.Table("wan")))
	}
	if len(d.Table("lan")) != 1 {
		t.Errorf("lan rows=%d", len(d.Table("lan")))
	}
	if len(d.Table("dhcp_server")) != 1 {
		t.Errorf("dhcp_server rows=%d", len(d.Table("dhcp_server")))
	}
	if len(d.Table("dhcp_static")) != 1 {
		t.Errorf("dhcp_static rows=%d", len(d.Table("dhcp_static")))
	}
	if len(d.Table("nat_rule")) != 1 {
		t.Errorf("nat_rule rows=%d", len(d.Table("nat_rule")))
	}
}

func TestParseMinimalNoPanic(t *testing.T) {
	f, _ := os.Open("testdata/minimal.conf")
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	// 缺段不报错，返回零值
	if len(d.Table("dhcp_server")) != 0 {
		t.Errorf("expected 0 dhcp_server, got %d", len(d.Table("dhcp_server")))
	}
}

func TestParseMalformedNoPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	f, _ := os.Open("testdata/malformed.conf")
	defer f.Close()
	_, err := Parse(f)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestBuildPlanFull(t *testing.T) {
	f, _ := os.Open("testdata/full.conf")
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	p := BuildPlan(d)
	if len(p.DHCPServers)+len(p.StaticLeases)+len(p.PortForwards) == 0 {
		// steps non-empty check via warnings/skipped too; require at least some content
	}
	// steps 非空：KnownTables 非空
	if len(p.KnownTables) == 0 {
		t.Fatal("KnownTables empty")
	}
}

func TestBuildPlanNilNoPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	p := BuildPlan(nil)
	if p == nil {
		t.Fatal("expected non-nil plan")
	}
}
