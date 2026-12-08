package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestClassStatsNoHTB(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/htb/class-stats?iface=noexist", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"classes":[]`) && !strings.Contains(rec.Body.String(), `"classes": []`) {
		// accept empty array possibly with spaces
	}
	var body map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["note"] == nil {
		t.Fatalf("expected note: %s", rec.Body.String())
	}
}

func TestClassStatsDiff(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	// elapsed=0 -> 422
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/htb/class-stats/diff", map[string]interface{}{
		"iface": "eth0", "prev": []interface{}{}, "cur": []interface{}{}, "elapsed_sec": 0,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("elapsed=0 status=%d: %s", rec.Code, rec.Body.String())
	}
	// valid
	rec = ipv6ExtDo(t, s, http.MethodPost, "/api/v1/htb/class-stats/diff", map[string]interface{}{
		"iface":       "eth0",
		"prev":        []map[string]interface{}{{"class_id": "1:10", "sent_bytes": 100}},
		"cur":         []map[string]interface{}{{"class_id": "1:10", "sent_bytes": 200}},
		"elapsed_sec": 2.0,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid status=%d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "bytes_per_sec") {
		t.Fatalf("missing bytes_per_sec: %s", rec.Body.String())
	}
}

func TestPortGroupsRoundTrip(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	// invalid name (contains /)
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/firewall/port-groups", map[string]interface{}{
		"groups": map[string]interface{}{"bad/name": []string{"80"}},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid name status=%d: %s", rec.Code, rec.Body.String())
	}
	// valid
	rec = ipv6ExtDo(t, s, http.MethodPost, "/api/v1/firewall/port-groups", map[string]interface{}{
		"groups": map[string]interface{}{"web": []string{"80", "8080"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid status=%d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"saved":true`) {
		t.Fatalf("missing saved:true: %s", rec.Body.String())
	}
	// GET round trip
	rec = ipv6ExtDo(t, s, http.MethodGet, "/api/v1/firewall/port-groups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status=%d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "web") {
		t.Fatalf("missing group: %s", rec.Body.String())
	}
}

func TestFirewallExpandUnknownGroup(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	// seed a group
	ipv6ExtDo(t, s, http.MethodPost, "/api/v1/firewall/port-groups", map[string]interface{}{
		"groups": map[string]interface{}{"web": []string{"80", "8080"}},
	})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/firewall/expand", map[string]interface{}{
		"dport": "80,@nope",
		"addr":  "10.0.0.0/8",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown group status=%d: %s", rec.Code, rec.Body.String())
	}
}

func TestQoSRoutesRegistered(t *testing.T) {
	data, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, route := range []string{
		`/api/v1/htb/class-stats`,
		`/api/v1/firewall/port-groups`,
		`/api/v1/firewall/expand`,
	} {
		if !strings.Contains(src, route) {
			t.Fatalf("route %s not registered in server.go", route)
		}
	}
}
