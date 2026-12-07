package ikuaiimport

import (
	"os"
	"testing"
)

func readTestdata(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatalf("打开 testdata/%s: %v", name, err)
	}
	return f
}

func TestParseTestdataComplete(t *testing.T) {
	f := readTestdata(t, "complete.conf")
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse complete: %v", err)
	}
	if len(d.Table("dhcp_server")) != 2 {
		t.Errorf("dhcp_server 行数 = %d, want 2", len(d.Table("dhcp_server")))
	}
	if len(d.Table("dhcp_static")) != 2 {
		t.Errorf("dhcp_static 行数 = %d, want 2", len(d.Table("dhcp_static")))
	}
	if len(d.Table("nat_rule")) != 2 {
		t.Errorf("nat_rule 行数 = %d, want 2", len(d.Table("nat_rule")))
	}
	plan := BuildPlan(d)
	if len(plan.DHCPServers) == 0 && len(plan.StaticLeases) == 0 && len(plan.PortForwards) == 0 {
		t.Fatal("BuildPlan 未产生任何条目")
	}
	for _, p := range plan.DHCPServers {
		if p.Interface == "" {
			t.Errorf("DHCPPlan.Interface 为空: %+v", p)
		}
	}
	for _, p := range plan.PortForwards {
		if p.Protocol == "" || p.External == 0 {
			t.Errorf("PortForwardPlan 字段不完整: %+v", p)
		}
	}
}

func TestParseTestdataMinimal(t *testing.T) {
	f := readTestdata(t, "minimal.conf")
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse minimal: %v", err)
	}
	if d == nil {
		t.Fatal("Parse 返回 nil")
	}
	// 缺段不报错
	plan := BuildPlan(d)
	if plan == nil {
		t.Fatal("BuildPlan 返回 nil")
	}
}

func TestParseTestdataMalformedNoPanic(t *testing.T) {
	cases := []string{"malformed_truncated.conf", "malformed_nonutf8.conf", "malformed.conf"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Parse panic: %v", r)
				}
			}()
			f, err := os.Open("testdata/" + name)
			if err != nil {
				t.Fatalf("打开: %v", err)
			}
			defer f.Close()
			_, err = Parse(f)
			// 畸形输入允许返回 error，但不得 panic
			_ = err
		})
	}
}

func TestBuildPlanNil(t *testing.T) {
	// nil Dump 返回空 Plan 而非 panic（见 plan.go BuildPlan 开头的 nil 检查）
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("BuildPlan(nil) panic: %v", r)
		}
	}()
	p := BuildPlan(nil)
	if p == nil {
		t.Fatal("BuildPlan(nil) 返回 nil")
	}
}