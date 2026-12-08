package server

import (
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

func TestExpandClientLimitPatterns(t *testing.T) {
	mkLimit := func(sel string) qos.ClientLimit {
		return qos.ClientLimit{Selector: sel, DownloadKbps: 1000}
	}
	cases := []struct {
		name     string
		limits   []qos.ClientLimit
		resolve  func(...string) ([]string, []string)
		wantSel  []string
		wantWarn bool
	}{
		{
			name:    "non-pattern passthrough",
			limits:  []qos.ClientLimit{mkLimit("ip:192.168.1.10"), mkLimit("mac:aa:bb:cc:dd:ee:ff")},
			resolve: func(...string) ([]string, []string) { return nil, nil },
			wantSel: []string{"ip:192.168.1.10", "mac:aa:bb:cc:dd:ee:ff"},
		},
		{
			name:    "empty selector passthrough",
			limits:  []qos.ClientLimit{{DownloadKbps: 1000}},
			resolve: func(...string) ([]string, []string) { return nil, nil },
			wantSel: []string{""},
		},
		{
			name:   "pattern expands to v4 and v6",
			limits: []qos.ClientLimit{mkLimit("ip:fd00:*")},
			resolve: func(exprs ...string) ([]string, []string) {
				return []string{"192.168.1.5", "2001:db8::5"}, nil
			},
			wantSel: []string{"ip:192.168.1.5", "ip6:2001:db8::5"},
		},
		{
			name:   "cidr pattern keeps cidr",
			limits: []qos.ClientLimit{mkLimit("ip6:2001:db8:*::/48")},
			resolve: func(exprs ...string) ([]string, []string) {
				return []string{"2001:db8:abcd::/48"}, nil
			},
			wantSel: []string{"ip6:2001:db8:abcd::/48"},
		},
		{
			name:   "unresolvable dropped with warning",
			limits: []qos.ClientLimit{mkLimit("ip:@device:aa:bb:cc:dd:ee:ff")},
			resolve: func(exprs ...string) ([]string, []string) {
				return nil, []string{"no candidate"}
			},
			wantSel:  []string{},
			wantWarn: true,
		},
		{
			name:    "invalid selector passthrough",
			limits:  []qos.ClientLimit{mkLimit("bad:nope")},
			resolve: func(...string) ([]string, []string) { return nil, nil },
			wantSel: []string{"bad:nope"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warns := expandClientLimitPatterns(c.limits, c.resolve)
			if len(got) != len(c.wantSel) {
				t.Fatalf("len got %d want %d: %+v", len(got), len(c.wantSel), got)
			}
			for i, g := range got {
				if g.Selector != c.wantSel[i] {
					t.Errorf("idx %d selector got %q want %q", i, g.Selector, c.wantSel[i])
				}
			}
			if c.wantWarn && len(warns) == 0 {
				t.Errorf("expected warnings, got none")
			}
			if !c.wantWarn && len(warns) > 0 {
				t.Errorf("unexpected warnings: %v", warns)
			}
		})
	}
}
