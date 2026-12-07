package firewall

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestExpandPortGroupsBasic(t *testing.T) {
	groups := map[string][]string{"web": {"8080", "8443", "443"}}
	out, err := ExpandPortGroups("80,443,@web", groups)
	if err != nil {
		t.Fatalf("expand failed: %v", err)
	}
	for _, want := range []string{"80", "443", "8080", "8443"} {
		found := false
		for _, p := range strings.Split(out, ",") {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing port %s in %q", want, out)
		}
	}
	cnt443 := 0
	for _, p := range strings.Split(out, ",") {
		if p == "443" {
			cnt443++
		}
	}
	if cnt443 != 1 {
		t.Fatalf("443 should appear once (dedup): %q", out)
	}
	parts := strings.Split(out, ",")
	prev := -1
	for _, p := range parts {
		n, _ := strconv.Atoi(p)
		if n < prev {
			t.Fatalf("result not sorted numerically: %q", out)
		}
		prev = n
	}
}

func TestExpandPortGroupsUnknown(t *testing.T) {
	if _, err := ExpandPortGroups("80,@nope", map[string][]string{}); err == nil {
		t.Fatalf("expected error for unknown group")
	}
}

func TestExpandPortGroupsSelfRef(t *testing.T) {
	groups := map[string][]string{"a": {"@a"}}
	if _, err := ExpandPortGroups("@a", groups); err == nil {
		t.Fatalf("expected error for self-referential group")
	}
}

func TestExpandAddrGroupsOffice(t *testing.T) {
	groups := map[string][]string{"office": {"10.0.0.0/8", "192.168.0.0/16"}}
	out, err := ExpandAddrGroups("@office", groups)
	if err != nil {
		t.Fatalf("expand failed: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 cidrs, got %v", out)
	}
}

func TestExpandAddrGroupsInvalidCIDR(t *testing.T) {
	if _, err := ExpandAddrGroups("10.0.0.1", map[string][]string{}); err == nil {
		t.Fatalf("expected error for non-CIDR")
	}
	if _, err := ExpandAddrGroups("10.0.0.0/8,bogus", map[string][]string{}); err == nil {
		t.Fatalf("expected error for bogus cidr")
	}
}

func TestExpandAddrGroupsTooMany(t *testing.T) {
	var members []string
	for i := 0; i < 300; i++ {
		members = append(members, fmt.Sprintf("10.%d.0.0/16", i%256))
	}
	// 300 entries but i%256 makes duplicates; use distinct /32s instead
	members = members[:0]
	for i := 0; i < 300; i++ {
		members = append(members, fmt.Sprintf("10.0.%d.0/24", i))
	}
	groups := map[string][]string{"big": members}
	if _, err := ExpandAddrGroups("@big", groups); err == nil {
		t.Fatalf("expected error for >256 expanded addrs")
	}
}

func TestValidateGroupNamesDupAndIllegal(t *testing.T) {
	if err := ValidateGroupNames([]string{"web", "web"}); err == nil {
		t.Fatalf("expected dup error")
	}
	if err := ValidateGroupNames([]string{"bad name!"}); err == nil {
		t.Fatalf("expected illegal name error")
	}
	if err := ValidateGroupNames([]string{"web-group", "office_1"}); err != nil {
		t.Fatalf("valid names rejected: %v", err)
	}
}

func TestRenderGroupCommentSingleLine(t *testing.T) {
	out := RenderGroupComment("web-group", []string{"8080\nreboot", "8443"})
	if strings.Contains(out, "\n") {
		t.Fatalf("comment must be single line: %q", out)
	}
	if !strings.Contains(out, "# group web-group") {
		t.Fatalf("unexpected comment: %q", out)
	}
}
