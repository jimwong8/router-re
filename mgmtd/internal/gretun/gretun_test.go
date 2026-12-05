package gretun

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// stubRunner records commands and replays canned responses.
type stubRunner struct {
	calls     [][]string
	responses map[string]string
	errs      map[string]error
}

func newStub() *stubRunner {
	return &stubRunner{responses: map[string]string{}, errs: map[string]error{}}
}

func (s *stubRunner) Run(name string, args ...string) (string, error) {
	call := append([]string{name}, args...)
	s.calls = append(s.calls, call)
	key := strings.Join(call, " ")
	if err, ok := s.errs[key]; ok {
		return "", err
	}
	return s.responses[key], nil
}

func (s *stubRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return s.Run(name, args...)
}

func (s *stubRunner) joined() []string {
	out := make([]string, 0, len(s.calls))
	for _, c := range s.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

func TestValidate(t *testing.T) {
	good := Tunnel{Name: "gre1", Remote: "203.0.113.2", Address: "10.10.0.1/30", Enabled: true}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid tunnel rejected: %v", err)
	}
	bad := []Tunnel{
		{Name: "", Remote: "203.0.113.2"},
		{Name: "-flag", Remote: "203.0.113.2"},
		{Name: "gre1", Remote: ""},
		{Name: "gre1", Remote: "not-an-ip"},
		{Name: "gre1", Remote: "203.0.113.2", Local: "nope"},
		{Name: "gre1", Remote: "203.0.113.2", Address: "10.10.0.1"}, // not CIDR
		{Name: "gre1", Remote: "203.0.113.2", TTL: 300},
		{Name: "averylonginterfacename", Remote: "203.0.113.2"},
		{Name: "gre 1", Remote: "203.0.113.2"},
	}
	for i, tt := range bad {
		if err := tt.Validate(); err == nil {
			t.Fatalf("case %d accepted %+v", i, tt)
		}
	}
}

func TestCommandsOrder(t *testing.T) {
	got := Commands(Tunnel{
		Name: "gre1", Local: "198.51.100.1", Remote: "203.0.113.2",
		Key: 42, TTL: 64, MTU: 1400, Address: "10.10.0.1/30", Enabled: true,
	})
	want := [][]string{
		{"link", "del", "gre1"},
		{"link", "add", "gre1", "type", "gre", "local", "198.51.100.1", "remote", "203.0.113.2",
			"key", "42", "ttl", "64", "mtu", "1400"},
		{"addr", "add", "10.10.0.1/30", "dev", "gre1"},
		{"link", "set", "gre1", "up"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands mismatch:\n got %v\nwant %v", got, want)
	}
}

func TestCommandsDisabled(t *testing.T) {
	got := Commands(Tunnel{Name: "gre1", Remote: "203.0.113.2", Enabled: false})
	want := [][]string{{"link", "del", "gre1"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled tunnel commands = %v, want %v", got, want)
	}
}

func TestApplyToleratesMissingLinkOnFirstRun(t *testing.T) {
	st := newStub()
	// First-run delete fails: there is nothing to delete.
	st.errs["ip link del gre1"] = errors.New("Cannot find device \"gre1\"")
	if err := Apply(st, Tunnel{Name: "gre1", Remote: "203.0.113.2", Enabled: true}); err != nil {
		t.Fatalf("first-run apply failed: %v", err)
	}
	want := []string{
		"ip link del gre1",
		"ip link add gre1 type gre remote 203.0.113.2",
		"ip link set gre1 up",
	}
	if !reflect.DeepEqual(st.joined(), want) {
		t.Fatalf("calls = %v, want %v", st.joined(), want)
	}
}

func TestApplyStopsOnRealError(t *testing.T) {
	st := newStub()
	st.errs["ip link add gre1 type gre remote 203.0.113.2"] = errors.New("RTNETLINK answers: Operation not permitted")
	err := Apply(st, Tunnel{Name: "gre1", Remote: "203.0.113.2", Enabled: true})
	if err == nil {
		t.Fatal("apply reported success after a real failure")
	}
	want := []string{
		"ip link del gre1",
		"ip link add gre1 type gre remote 203.0.113.2",
	}
	if !reflect.DeepEqual(st.joined(), want) {
		t.Fatalf("calls = %v, want %v (should stop after failure)", st.joined(), want)
	}
}

func TestApplyRejectsInvalidBeforeRunning(t *testing.T) {
	st := newStub()
	if err := Apply(st, Tunnel{Name: "gre1", Remote: "nope"}); err == nil {
		t.Fatal("invalid tunnel accepted")
	}
	if len(st.calls) != 0 {
		t.Fatalf("commands ran for an invalid tunnel: %v", st.joined())
	}
}

func TestQuery(t *testing.T) {
	st := newStub()
	st.responses["ip -o link show dev gre1"] = "5: gre1@NONE: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1476 qdisc noqueue state UNKNOWN"
	got := Query(st, "gre1")
	if !got.Exists || !got.Up {
		t.Fatalf("query = %+v, want exists+up", got)
	}

	st2 := newStub()
	st2.errs["ip -o link show dev gre9"] = errors.New("Device \"gre9\" does not exist.")
	if got := Query(st2, "gre9"); got.Exists {
		t.Fatalf("missing link reported as existing: %+v", got)
	}

	// A down tunnel omits UP from the flag list.
	st3 := newStub()
	st3.responses["ip -o link show dev gre2"] = "6: gre2@NONE: <POINTOPOINT,NOARP> mtu 1476 qdisc noqueue state DOWN"
	if got := Query(st3, "gre2"); !got.Exists || got.Up {
		t.Fatalf("down link = %+v, want exists+down", got)
	}
}
