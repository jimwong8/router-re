package alerting

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func mkAlerts(n int) []Alert {
	out := make([]Alert, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, Alert{
			RuleID:   "r",
			RuleName: "name",
			Severity: "warning",
			Unit:     "unit",
			Message:  "msg",
			Ts:       int64(1000 + i),
		})
	}
	return out
}

func TestRenderCSVHeaderAndColumns(t *testing.T) {
	b, err := RenderCSV(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(string(b)))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0]) != 4 {
		t.Fatalf("expected header only, got %v", rows)
	}
	if strings.Join(rows[0], ",") != "time,level,source,message" {
		t.Fatalf("bad header: %v", rows[0])
	}
}

func TestRenderCSVCommaNewlineRoundtrip(t *testing.T) {
	alerts := []Alert{{Severity: "info", Unit: "u", Message: "a,b\nc", Ts: 1}}
	b, err := RenderCSV(alerts)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(string(b)))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][3] != "a,b\nc" {
		t.Fatalf("roundtrip mismatch: %v", rows)
	}
}

func TestRenderJSONLCountAndParse(t *testing.T) {
	alerts := mkAlerts(3)
	b, err := RenderJSONL(alerts)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d", len(lines))
	}
	for _, ln := range lines {
		var a Alert
		if err := json.Unmarshal([]byte(ln), &a); err != nil {
			t.Fatalf("bad json: %v", err)
		}
	}
	// empty
	b2, err := RenderJSONL(nil)
	if err != nil || len(b2) != 0 {
		t.Fatalf("empty should be empty: %q %v", b2, err)
	}
}

func TestFilterAlertsLevelAndSince(t *testing.T) {
	now := time.Now()
	alerts := []Alert{
		{Severity: "warning", Ts: now.Add(-2 * time.Hour).Unix()},
		{Severity: "info", Ts: now.Add(-30 * time.Minute).Unix()},
		{Severity: "WARNING", Ts: now.Unix()},
	}
	got := FilterAlerts(alerts, "warning", now.Add(-1*time.Hour))
	if len(got) != 1 {
		t.Fatalf("want 1, got %d", len(got))
	}
	got2 := FilterAlerts(alerts, "", time.Time{})
	if len(got2) != 3 {
		t.Fatalf("want 3, got %d", len(got2))
	}
}

func TestRenderLimit(t *testing.T) {
	big := mkAlerts(maxExportAlerts + 1)
	if _, err := RenderCSV(big); err == nil {
		t.Fatal("expected csv limit error")
	}
	if _, err := RenderJSONL(big); err == nil {
		t.Fatal("expected jsonl limit error")
	}
}
