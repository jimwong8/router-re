package exitpool

import (
	"encoding/json"
	"testing"
)

func mkExit(name, ip string, port int) Exit {
	return Exit{Name: name, ExitIP: ip, Family: FamilyIPv4, Kind: KindHTTP, Address: ip, Port: port, Enabled: true, Health: HealthUnknown}
}

func TestExportTextRoundTrip(t *testing.T) {
	exits := []Exit{mkExit("a", "1.2.3.4", 1080), mkExit("b", "5.6.7.8", 1081)}
	txt, err := ExportText(exits)
	if err != nil {
		t.Fatal(err)
	}
	if txt == "" {
		t.Fatal("empty text")
	}
	// contains key fields
	if !contains(txt, "1.2.3.4") || !contains(txt, "5.6.7.8") {
		t.Fatalf("text missing ips: %q", txt)
	}
	// empty list
	txt2, err2 := ExportText(nil)
	if err2 != nil || txt2 != "" {
		t.Fatalf("empty: %q %v", txt2, err2)
	}
	// invalid ip
	_, err3 := ExportText([]Exit{mkExit("x", "not-ip", 80)})
	if err3 == nil {
		t.Fatal("expected error for invalid ip")
	}
}

func TestExportJSONRoundTrip(t *testing.T) {
	exits := []Exit{mkExit("a", "1.2.3.4", 1080), mkExit("b", "5.6.7.8", 1081)}
	b, err := ExportJSON(exits)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Exits) != 2 {
		t.Fatalf("count=%d", len(cfg.Exits))
	}
	// empty
	b2, _ := ExportJSON(nil)
	var cfg2 Config
	json.Unmarshal(b2, &cfg2)
	if len(cfg2.Exits) != 0 {
		t.Fatalf("empty count=%d", len(cfg2.Exits))
	}
}

func TestValidateExits(t *testing.T) {
	exits := []Exit{
		mkExit("", "1.2.3.4", 80),          // empty name
		mkExit("dup", "1.2.3.4", 80),        // dup
		mkExit("dup", "1.2.3.4", 80),        // dup
		mkExit("p0", "1.2.3.4", 0),          // port 0
		mkExit("pbig", "1.2.3.4", 70000),    // port 70000
		mkExit("badip", "999.999", 80),      // bad ip
		mkExit("badkind", "1.2.3.4", 80),    // bad kind
	}
	exits[6].Kind = Kind("foo")
	probs := ValidateExits(exits)
	if len(probs) == 0 {
		t.Fatal("expected problems")
	}
	// ensure port 0 and 70000 caught
	joined := join(probs)
	if !contains(joined, "0") || !contains(joined, "70000") {
		t.Fatalf("port problems missing: %v", probs)
	}
	// valid exits -> no problems
	valid := []Exit{mkExit("x", "1.2.3.4", 80), mkExit("y", "5.6.7.8", 443)}
	if ps := ValidateExits(valid); len(ps) != 0 {
		t.Fatalf("unexpected problems: %v", ps)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func join(ss []string) string {
	out := ""
	for _, s := range ss {
		out += s + " "
	}
	return out
}