package ipsec

import (
	"strings"
	"testing"
)

func TestBuildRolePresetHub(t *testing.T) {
	p, err := BuildRolePreset(RoleHub, "", "203.0.113.10", false)
	if err != nil {
		t.Fatal(err)
	}
	if p.StartAction != "trap" {
		t.Fatalf("hub start_action = %q, want trap", p.StartAction)
	}
	if p.LocalAddr != "%any" || p.Unique != "replace" || p.DPDDelay != "30s" {
		t.Fatalf("preset = %+v", p)
	}
	if len(p.LocalTS) != 1 || p.LocalTS[0] != "0.0.0.0/0" || len(p.RemoteTS) != 1 || p.RemoteTS[0] != "0.0.0.0/0" {
		t.Fatalf("ts = %v / %v", p.LocalTS, p.RemoteTS)
	}
}

func TestBuildRolePresetRemoteRequired(t *testing.T) {
	if _, err := BuildRolePreset(RoleHub, "", "", false); err == nil {
		t.Fatal("empty remote must fail")
	}
	if _, err := BuildRolePreset(RoleSpoke, "", "%any", false); err == nil {
		t.Fatal("remote %%any must fail")
	}
}

func TestBuildRolePresetSpokeBehindNAT(t *testing.T) {
	if _, err := BuildRolePreset(RoleSpoke, "198.51.100.5", "203.0.113.10", true); err == nil {
		t.Fatal("concrete local IP behind NAT must fail")
	}
	p, err := BuildRolePreset(RoleSpoke, "", "hub.example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if p.LocalAddr != "%any" || p.StartAction != "start" {
		t.Fatalf("spoke preset = %+v", p)
	}
}

func TestBuildRolePresetRejectsInjection(t *testing.T) {
	if _, err := BuildRolePreset(RoleHub, "", "evil.com; rm -rf /", false); err == nil {
		t.Fatal("remote with semicolon/space must fail")
	}
	if _, err := BuildRolePreset(RoleHub, "eth0\nfoo", "203.0.113.10", false); err == nil {
		t.Fatal("local with newline must fail")
	}
}

func TestRenderRolePreset(t *testing.T) {
	p, err := BuildRolePreset(RoleHub, "", "203.0.113.10", false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderRolePreset(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"connections {",
		"hub-tunnel {",
		"local_addrs = %any",
		"remote_addrs = 203.0.113.10",
		"children {",
		"hub-child {",
		"local_ts = 0.0.0.0/0",
		"remote_ts = 0.0.0.0/0",
		"start_action = trap",
		"dpd_action = trap",
		"version = 2",
		"unique = replace",
		"dpd_delay = 30s",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestRenderRolePresetRejectsBadRemote(t *testing.T) {
	if _, err := RenderRolePreset(RolePreset{Role: RoleHub, LocalAddr: "%any", RemoteAddr: "%any"}); err == nil {
		t.Fatal("render with remote %%any must fail")
	}
}

func TestExplainRole(t *testing.T) {
	if ExplainRole(RoleHub) == "" {
		t.Fatal("hub explanation must be non-empty")
	}
	if ExplainRole(RoleSpoke) == "" {
		t.Fatal("spoke explanation must be non-empty")
	}
	if ExplainRole("hub") != "中心节点：固定公网地址，接受所有分支连接" {
		t.Fatalf("hub text = %q", ExplainRole("hub"))
	}
}
