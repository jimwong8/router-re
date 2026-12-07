package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestACLStrictGetDefault(t *testing.T) {
	s := &Server{store: &memStore{}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/acl/strict", nil)
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleGetACLStrict(rr, req)
	if rr.Code != 200 {
		t.Fatalf("expect 200 got %d body=%s", rr.Code, rr.Body.String())
	}
	var out map[string]interface{}
	json.Unmarshal(rr.Body.Bytes(), &out)
	if out["enabled"] != false {
		t.Fatalf("expect enabled false got %v", out["enabled"])
	}
}

func TestACLStrictSetBadMAC(t *testing.T) {
	s := &Server{store: &memStore{}}
	body := `{"enabled":true,"iface":"eth0","bindings":[{"ip":"192.168.1.2","mac":"gg:bb:cc:dd:ee:ff"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/acl/strict", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleSetACLStrict(rr, req)
	if rr.Code != 422 {
		t.Fatalf("expect 422 got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestACLStrictSetGood(t *testing.T) {
	s := &Server{store: &memStore{}}
	body := `{"enabled":true,"iface":"eth0","allow_all_unknown":false,"bindings":[{"ip":"192.168.1.2","mac":"aa:bb:cc:dd:ee:ff"},{"ip":"192.168.1.3","mac":"11:22:33:44:55:66"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/acl/strict", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleSetACLStrict(rr, req)
	if rr.Code != 200 {
		t.Fatalf("expect 200 got %d body=%s", rr.Code, rr.Body.String())
	}
	out := rr.Body.String()
	if !strings.Contains(out, "bound_ips") && !strings.Contains(out, "@") {
		t.Fatalf("plan should contain bound_ips/@: %s", out)
	}
	if !strings.Contains(out, `"applied":false`) && !strings.Contains(out, `"applied": false`) {
		t.Fatalf("applied should be false: %s", out)
	}
}

func TestHTBUsableRatePPPoE(t *testing.T) {
	s := &Server{store: &memStore{}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/htb/usable-rate?rated_mbit=100&media=pppoe", nil)
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleGetHTBUsableRate(rr, req)
	if rr.Code != 200 {
		t.Fatalf("expect 200 got %d body=%s", rr.Code, rr.Body.String())
	}
	var out map[string]interface{}
	json.Unmarshal(rr.Body.Bytes(), &out)
	if out["usable_mbit"] != 90.0 {
		t.Fatalf("expect usable_mbit 90 got %v", out["usable_mbit"])
	}
}

func TestHTBUsableRateBadMedia(t *testing.T) {
	s := &Server{store: &memStore{}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/htb/usable-rate?rated_mbit=100&media=wifi", nil)
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleGetHTBUsableRate(rr, req)
	if rr.Code != 422 {
		t.Fatalf("expect 422 got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHTBRootNoRoot(t *testing.T) {
	s := &Server{store: &memStore{}}
	body := `{"iface":"eth0","rated_mbit":100,"media":"pppoe"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/htb/root", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	rr := httptest.NewRecorder()
	s.handleSetHTBRoot(rr, req)
	if rr.Code == 200 {
		t.Fatalf("expect non-200 got %d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() == "" {
		t.Fatal("expect real error in body")
	}
	t.Logf("root no-root body=%s code=%d", rr.Body.String(), rr.Code)
}

type memStore struct{ data map[string]string }

func (m *memStore) Get(section, option string) (string, error) {
	if m.data == nil {
		return "", nil
	}
	return m.data[section+":"+option], nil
}

func (m *memStore) Set(section, option, val string) error {
	if m.data == nil {
		m.data = map[string]string{}
	}
	m.data[section+":"+option] = val
	return nil
}
func (m *memStore) Unset(section, option string) error        { return nil }
func (m *memStore) Snapshot() (string, error)                 { return "", nil }
func (m *memStore) Rollback(snap string) error                { return nil }
func (m *memStore) Commit() error                             { return nil }
