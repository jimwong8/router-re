package firewall

import (
	"strings"
	"testing"
)

func TestCommentForRuleBasic(t *testing.T) {
	got := CommentForRule("r-1001", []string{"web", "office"})
	if got != "r-1001 groups: web,office" {
		t.Fatalf("got %q", got)
	}
}

func TestCommentForRuleEmptyGroups(t *testing.T) {
	got := CommentForRule("r-1001", nil)
	if got != "r-1001 groups: -" {
		t.Fatalf("got %q", got)
	}
}

func TestCommentForRuleInjection(t *testing.T) {
	for _, id := range []string{"r 1", "r\n1", "r\t1"} {
		if got := CommentForRule(id, []string{"web"}); got != "" {
			t.Fatalf("injection not blocked for %q: %q", id, got)
		}
	}
	// groups with newline/semicolon must not leak newline/semicolon
	got := CommentForRule("r-1", []string{"a\nb", "c;d"})
	if strings.Contains(got, "\n") || strings.Contains(got, ";") {
		t.Fatalf("unsafe output: %q", got)
	}
}

func TestExpandComments(t *testing.T) {
	rules := []CommentedRule{
		{RuleID: "r1", Groups: []string{"web"}},
		{RuleID: "r1", Groups: []string{"office"}},
		{RuleID: "", Groups: []string{"web"}},
	}
	comments, problems := ExpandComments(rules)
	if len(comments) != 1 {
		t.Fatalf("comments=%v", comments)
	}
	if len(problems) != 2 {
		t.Fatalf("problems=%v", problems)
	}
}
