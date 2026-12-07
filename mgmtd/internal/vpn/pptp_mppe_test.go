package vpn

import (
	"strings"
	"testing"
)

// w9-vpn-verify: open_mppe=0 is a real user choice ("no encryption"), not an
// omitted field. The old renderer guessed from MTU/MRU/ServerPort and silently
// upgraded an explicit 0 to require-mppe-128. MPPESet is the explicit marker.
func TestPPTPExplicitNoMPPE(t *testing.T) {
	c := validPPTP()
	c.OpenMPPE = 0
	c.MPPESet = true
	opt := RenderPptpdOptions(c)
	if strings.Contains(opt, "require-mppe") {
		t.Fatalf("explicit open_mppe=0 must not emit require-mppe:\n%s", opt)
	}
	if !strings.Contains(opt, "MPPE disabled by config (open_mppe=0)") {
		t.Fatalf("explicit open_mppe=0 needs a visible marker line:\n%s", opt)
	}
}

func TestPPTPUnsetMPPEStillDefaultsTo128(t *testing.T) {
	c := validPPTP()
	c.OpenMPPE = 0
	c.MPPESet = false
	opt := RenderPptpdOptions(c)
	if !strings.Contains(opt, "require-mppe-128") {
		t.Fatalf("omitted open_mppe must keep the secure 128-bit default:\n%s", opt)
	}
}

func TestPPTPExplicit128MPPE(t *testing.T) {
	c := validPPTP()
	c.OpenMPPE = 1
	c.MPPESet = true
	opt := RenderPptpdOptions(c)
	if !strings.Contains(opt, "require-mppe\n") || strings.Contains(opt, "require-mppe-128") {
		t.Fatalf("open_mppe=1 must render 40-bit require-mppe only:\n%s", opt)
	}
}
