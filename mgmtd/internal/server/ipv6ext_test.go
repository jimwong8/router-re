package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ipv6ExtDo performs an authenticated request against the real mux, so the
// test also proves that server.go registered the route (not just the handler).
func ipv6ExtDo(t *testing.T, s *Server, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(b))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Authorization", "Bearer "+getAdminToken(t, s))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func ipv6ExtCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("non-JSON response %d: %s (%v)", rec.Code, rec.Body.String(), err)
	}
	code, _ := body["code"].(string)
	return code
}

// ipv6ExtRunner answers `ip -6 neighbor show` with a fixed sample and records
// argv; no other command is used by the neighbor endpoint.
type ipv6ExtRunner struct {
	out  string
	argv []string
}

func (r *ipv6ExtRunner) Run(name string, args ...string) (string, error) {
	r.argv = append([]string{name}, args...)
	if name == "ip" {
		return r.out, nil
	}
	return "", nil
}

func (r *ipv6ExtRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

const ipv6ExtNeighborSample = `fe80::1 dev eth0 lladdr 00:11:22:33:44:55 REACHABLE
fd42::5 dev eth1 FAILED
192.168.1.1 dev eth0 lladdr aa:bb:cc:dd:ee:ff STALE
`

func TestHandleGetIPv6WANDefaults(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/wan", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Config struct {
			Mode    string `json:"mode"`
			Enabled bool   `json:"enabled"`
			Metric  int    `json:"metric"`
			MTU     int    `json:"mtu"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Config.Mode != "dhcp" || body.Config.Enabled || body.Config.Metric != 1 || body.Config.MTU != 0 {
		t.Fatalf("default config = %+v, want {dhcp false 1 0}: %s", body.Config, rec.Body.String())
	}
}

func TestIPv6WANInvalidIface(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/wan", map[string]interface{}{
		"iface": "eth0\nexec evil", "mode": "dhcp",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if got := ipv6ExtCode(t, rec); got != "13031" {
		t.Fatalf("code = %q, want 13031: %s", got, rec.Body.String())
	}
}

func TestIPv6WANValidStatic(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/wan", map[string]interface{}{
		"iface": "eth0", "mode": "static", "enabled": true, "metric": 100,
		"static_addr": "2001:db8::1", "static_prefix_len": 64, "static_gateway": "2001:db8::fe",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"applied":false`) {
		t.Fatalf("applied must be false: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "ip -6 addr replace") {
		t.Fatalf("plan must contain ip -6 addr replace: %s", rec.Body.String())
	}
	// GET round-trip through the store.
	rec = ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/wan", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"static"`) {
		t.Fatalf("GET wan = %d %s", rec.Code, rec.Body.String())
	}
}

func TestIPv6RAAdvancedInvalidRAMTU(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/ra-advanced", map[string]interface{}{
		"iface": "br-lan", "enabled": true, "ra_mtu": 1200,
		"leasetime": 120, "preferred_lifetime": 120, "valid_lifetime": 120,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if got := ipv6ExtCode(t, rec); got != "13033" {
		t.Fatalf("code = %q, want 13033: %s", got, rec.Body.String())
	}
}

func TestIPv6RAAdvancedInheritMTU(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/wan", map[string]interface{}{
		"iface": "eth0", "mode": "dhcp", "enabled": true, "mtu": 1500,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("save wan = %d %s", rec.Code, rec.Body.String())
	}
	rec = ipv6ExtDo(t, s, http.MethodPost, "/api/v1/ipv6/ra-advanced", map[string]interface{}{
		"iface": "br-lan", "enabled": true, "ra_mtu": 0,
		"leasetime": 120, "preferred_lifetime": 120, "valid_lifetime": 120,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("save ra = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"applied":false`) || !strings.Contains(rec.Body.String(), "option ra_mtu '1500'") {
		t.Fatalf("inherit MTU missing: %s", rec.Body.String())
	}
	rec = ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/ra-advanced", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "option ra_mtu '0'") {
		// GET renders with inheritedMTU=0: ra_mtu=0 must not force a value.
		if strings.Contains(rec.Body.String(), "option ra_mtu '1500'") {
			t.Fatalf("GET must render with inheritedMTU=0: %s", rec.Body.String())
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ra-advanced = %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestIPv6LeasesMissingFile(t *testing.T) {
	old := dhcpV6LeaseFile
	dhcpV6LeaseFile = filepath.Join(t.TempDir(), "no-such-lease-file")
	defer func() { dhcpV6LeaseFile = old }()
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/leases", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["count"] != float64(0) {
		t.Fatalf("count = %v, want 0: %s", body["count"], rec.Body.String())
	}
	if leases, ok := body["leases"].([]interface{}); !ok || len(leases) != 0 {
		t.Fatalf("leases must be empty array: %s", rec.Body.String())
	}
	_ = os.ErrNotExist // keep os import meaningful on all platforms
}

func TestIPv6NeighborsInjectedRunner(t *testing.T) {
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	runner := &ipv6ExtRunner{out: ipv6ExtNeighborSample}
	s.aclApplier = runner
	rec := ipv6ExtDo(t, s, http.MethodGet, "/api/v1/ipv6/neighbors", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["count"] != float64(2) {
		t.Fatalf("count = %v, want 2: %s", body["count"], rec.Body.String())
	}
	neighbors, ok := body["neighbors"].([]interface{})
	if !ok || len(neighbors) != 2 {
		t.Fatalf("neighbors = %v, want 2 entries", body["neighbors"])
	}
	got := strings.Join(runner.argv, " ")
	if got != "ip -6 neighbor show" {
		t.Fatalf("runner argv = %q, want %q", got, "ip -6 neighbor show")
	}
}

func TestIPv6ExtRoutesRegisteredInServerGo(t *testing.T) {
	b, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, line := range []string{
		"GET /api/v1/ipv6/wan",
		"POST /api/v1/ipv6/wan",
		"GET /api/v1/ipv6/ra-advanced",
		"POST /api/v1/ipv6/ra-advanced",
		"GET /api/v1/ipv6/leases",
		"GET /api/v1/ipv6/neighbors",
	} {
		if !strings.Contains(src, line) {
			t.Fatalf("server.go missing route string %q", line)
		}
	}
}
