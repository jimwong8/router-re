package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// An IPTV channel with no "enabled" must store as enabled.
//
// Channel.Enabled is a plain bool, so a POST naming a group and omitting the
// flag decodes to false. A disabled channel is never subscribed, so the
// symptom is a stream that returns nothing — no error anywhere.
func TestIptvConfigDefaultsChannelsToEnabled(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	body := `{"listen":"127.0.0.1:17088","idle_timeout_sec":30,
	          "channels":[{"name":"cctv1","group":"239.1.1.1:5000"}]}`
	req := httptest.NewRequest("POST", "/api/v1/iptv/config", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)

	if rr.Code != 200 {
		t.Fatalf("POST 失败: %d %s", rr.Code, rr.Body.String())
	}

	// Read it back through the API rather than trusting the POST response shape.
	req2 := httptest.NewRequest("GET", "/api/v1/iptv/config", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rr2 := httptest.NewRecorder()
	s.ServeHTTP(rr2, req2)

	var resp struct {
		Config struct {
			Channels []struct {
				Name    string `json:"name"`
				Enabled bool   `json:"enabled"`
			} `json:"channels"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rr2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(resp.Config.Channels) != 1 {
		t.Fatalf("期望 1 个频道，得到 %d", len(resp.Config.Channels))
	}
	if !resp.Config.Channels[0].Enabled {
		t.Error("省略 enabled 时应存为启用，否则该频道永远不会被订阅")
	}
}

// An explicit false still disables — that is how a channel is taken off air
// without deleting its definition.
func TestIptvConfigHonoursExplicitDisabled(t *testing.T) {
	s := New(Config{Addr: ":8080", SecretKey: []byte("0123456789abcdef0123456789abcdef")})
	tok := loginTokenAs(t, s, "admin", "admin123")

	body := `{"listen":"127.0.0.1:17089","idle_timeout_sec":30,
	          "channels":[{"name":"cctv2","group":"239.1.1.2:5000","enabled":false}]}`
	req := httptest.NewRequest("POST", "/api/v1/iptv/config", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("POST 失败: %d %s", rr.Code, rr.Body.String())
	}

	req2 := httptest.NewRequest("GET", "/api/v1/iptv/config", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rr2 := httptest.NewRecorder()
	s.ServeHTTP(rr2, req2)

	var resp struct {
		Config struct {
			Channels []struct {
				Enabled bool `json:"enabled"`
			} `json:"channels"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rr2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(resp.Config.Channels) != 1 || resp.Config.Channels[0].Enabled {
		t.Error("显式 enabled:false 必须保留")
	}
}
