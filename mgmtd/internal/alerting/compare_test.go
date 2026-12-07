package alerting

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		op                       string
		value, threshold         float64
		want                     bool
	}{
		{">", 91, 90, true},
		{">", 90, 90, false},
		{">=", 90, 90, true},
		{"<", 1, 2, true},
		{"<=", 2, 2, true},
		{"==", 2, 2, false},
		{"", 2, 2, false},
	}
	for _, c := range cases {
		if got := Compare(c.op, c.value, c.threshold); got != c.want {
			t.Errorf("Compare(%q,%v,%v)=%v want %v", c.op, c.value, c.threshold, got, c.want)
		}
	}
}
