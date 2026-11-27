package exitpool

import (
	"encoding/json"
	"testing"
)

func TestParseAPIResponse(t *testing.T) {
	body := []byte(`{"count":2,"ipv4":1,"ipv6":1,"exits":[
		{"name":"r1","exit_ip":"1.2.3.4","family":"ipv4","type":"residential","proxy":"10.250.1.2:19100","proxy_type":"socks5","country":"KR","isp":"SK","score":71.5,"latency_ms":120,"source":"vgpool.live"},
		{"name":"hk87-v6","exit_ip":"2001:db8::1","family":"ipv6","type":"ipv6","proxy":"100.84.81.101:10800","proxy_type":"socks5","country":"HK","isp":"hk87","source":"static.extra"}
	]}`)
	exits, err := ParseAPIResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(exits) != 2 {
		t.Fatalf("want 2 exits, got %d", len(exits))
	}
	if exits[0].Family != FamilyIPv4 || exits[0].ExitIP != "1.2.3.4" {
		t.Errorf("exit0 wrong: %+v", exits[0])
	}
	if exits[1].Family != FamilyIPv6 {
		t.Errorf("exit1 family wrong: %s", exits[1].Family)
	}
	if exits[0].Health != HealthUnknown {
		t.Errorf("health should be unknown before probe, got %s", exits[0].Health)
	}
}

func TestValidateExit(t *testing.T) {
	e := Exit{Name: "x", Family: FamilyIPv4, Kind: KindSocks5, Address: "1.2.3.4:1080", ExitIP: "1.2.3.4", Enabled: true}
	if err := e.Validate(); err != nil {
		t.Fatalf("valid exit rejected: %v", err)
	}
	bad := Exit{Name: "", Family: FamilyIPv4, Kind: KindSocks5, Address: "a", ExitIP: "notip"}
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid exit accepted")
	}
}

func TestConfigValidate(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cfg.SourceURL = "ftp://x"
	if err := cfg.Validate(); err == nil {
		t.Fatal("bad source_url accepted")
	}
	cfg.SourceURL = "http://10.100.1.18:18082"
	cfg.RefreshSec = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("bad refresh accepted")
	}
}

func TestFamilyCount(t *testing.T) {
	exits := []Exit{{Family: FamilyIPv4}, {Family: FamilyIPv4}, {Family: FamilyIPv6}}
	v4, v6 := FamilyCount(exits)
	if v4 != 2 || v6 != 1 {
		t.Fatalf("got %d/%d", v4, v6)
	}
}

func TestParseConfig(t *testing.T) {
	cfg := ParseConfig(`{"enabled":false,"source_url":"http://x","refresh_sec":30,"ipv6_enabled":false}`)
	if cfg.Enabled || cfg.SourceURL != "http://x" || cfg.RefreshSec != 30 || cfg.IPv6Enabled {
		t.Fatalf("parse wrong: %+v", cfg)
	}
	if ParseConfig("").Enabled != true {
		t.Fatal("empty should default enabled")
	}
	_ = json.Marshal
}
