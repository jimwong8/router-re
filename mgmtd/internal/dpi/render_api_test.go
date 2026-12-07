package dpi

import (
	"strings"
	"testing"
)

func TestRenderPlanEmpty(t *testing.T) {
	m, err := RenderPlan(nil)
	if err != nil {
		t.Fatal(err)
	}
	if m["rules_total"].(int) != 0 {
		t.Fatalf("rules_total=%v", m["rules_total"])
	}
	if m["nft"].(string) != "" {
		t.Fatalf("nft should be empty: %q", m["nft"])
	}
	if _, ok := m["applied"]; ok {
		t.Fatal("must not contain applied key")
	}
}

func TestRenderPlanNoRenderable(t *testing.T) {
	rules := []Rule{{Name: "bad", MatchType: "host", MatchValue: "", Action: "drop"}}
	m, err := RenderPlan(rules)
	if err == nil {
		t.Fatalf("expected error, got %v", m)
	}
}
func TestRenderPlanSingle(t *testing.T) {
	rules := []Rule{{Name: "x", MatchType: "dport", MatchValue: "80", Action: "drop", Priority: 1}}
	m, err := RenderPlan(rules)
	if err != nil {
		t.Fatal(err)
	}
	if m["rules_total"].(int) != 1 {
		t.Fatalf("rules_total=%v", m["rules_total"])
	}
	if !strings.Contains(m["nft"].(string), "drop") {
		t.Fatalf("nft missing drop: %q", m["nft"])
	}
}

func TestValidateRulesMissing(t *testing.T) {
	rules := []Rule{{Name: "bad", MatchType: "dport", MatchValue: "", Action: "drop"}}
	issues := ValidateRules(rules)
	if len(issues) == 0 {
		t.Fatal("expected issues")
	}
	joined := strings.Join(issues, " ")
	if !strings.Contains(joined, "缺少") && !strings.Contains(joined, "条件") {
		t.Fatalf("issue not chinese-ish: %s", joined)
	}
}

func TestSummarizeCount(t *testing.T) {
	rules := []Rule{
		{MatchType: "dport", MatchValue: "80", Action: "drop"},
		{MatchType: "dport", MatchValue: "tcp/443", Action: "accept"},
	}
	m := Summarize(rules)
	if len(m) == 0 {
		t.Fatal("empty summarize")
	}
	total := 0
	for _, v := range m {
		total += v
	}
	if total != len(rules) {
		t.Fatalf("total=%d want %d: %v", total, len(rules), m)
	}
}