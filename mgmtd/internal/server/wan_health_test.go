package server

import (
	"testing"
	"time"

)

// Days 用 1=周一…7=周日，而 time.Weekday 是 0=周日。
// 这个换算最容易错成"周日匹配不上"或"周一变成周日"。
func TestDayMatched(t *testing.T) {
	// 2026-12-07 是周一
	mon := time.Date(2026, 12, 7, 4, 0, 0, 0, time.Local)
	sun := time.Date(2026, 12, 6, 4, 0, 0, 0, time.Local)
	if mon.Weekday() != time.Monday {
		t.Fatalf("测试基准日期不对: %v", mon.Weekday())
	}
	if sun.Weekday() != time.Sunday {
		t.Fatalf("测试基准日期不对: %v", sun.Weekday())
	}

	cases := []struct {
		days []int
		at   time.Time
		want bool
		desc string
	}{
		{nil, mon, true, "空=每天"},
		{[]int{}, sun, true, "空切片=每天"},
		{[]int{1}, mon, true, "周一匹配1"},
		{[]int{1}, sun, false, "周日不该匹配1"},
		{[]int{7}, sun, true, "周日匹配7"},
		{[]int{7}, mon, false, "周一不该匹配7"},
		{[]int{1, 3, 5}, mon, true, "列表里含1"},
		{[]int{2, 4}, mon, false, "列表里没有1"},
	}
	for _, c := range cases {
		if got := dayMatched(c.days, c.at); got != c.want {
			t.Errorf("%s: dayMatched(%v, %v) = %v，期望 %v", c.desc, c.days, c.at.Weekday(), got, c.want)
		}
	}
}

