package timesched

import (
	"strings"
	"testing"
	"time"
)

func monFri8to18() Schedule {
	return Schedule{
		Days:    []int{1, 2, 3, 4, 5},
		Windows: []Window{{Start: "08:00", End: "18:00"}},
	}
}

func TestMatchScheduleWeekday(t *testing.T) {
	s := monFri8to18()
	// 2026-12-09 是周三
	wed := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	if wed.Weekday() != time.Wednesday {
		t.Fatalf("fixture weekday = %v", wed.Weekday())
	}
	if !MatchSchedule(s, wed) {
		t.Fatalf("周三 10:00 应命中")
	}
	sat := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)
	if MatchSchedule(s, sat) {
		t.Fatalf("周六 10:00 不应命中")
	}
}

func TestMatchScheduleCrossMidnight(t *testing.T) {
	s := Schedule{
		Days:    []int{1, 2, 3, 4, 5, 6, 0},
		Windows: []Window{{Start: "22:00", End: "06:00"}},
	}
	if !MatchSchedule(s, time.Date(2026, 12, 9, 23, 30, 0, 0, time.Local)) {
		t.Fatalf("23:30 应命中跨零点区间")
	}
	if !MatchSchedule(s, time.Date(2026, 12, 10, 5, 59, 0, 0, time.Local)) {
		t.Fatalf("05:59 应命中跨零点区间尾部")
	}
	if MatchSchedule(s, time.Date(2026, 12, 10, 6, 0, 0, 0, time.Local)) {
		t.Fatalf("06:00 不应命中（区间右开）")
	}
}

func TestNextTransitionMorning(t *testing.T) {
	s := monFri8to18()
	from := time.Date(2026, 12, 9, 7, 59, 0, 0, time.Local)
	got, ok := NextTransition(s, from)
	if !ok {
		t.Fatalf("expected a transition")
	}
	want := time.Date(2026, 12, 9, 8, 0, 0, 0, time.Local)
	if !got.Equal(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestDescribeScheduleContainsMonday(t *testing.T) {
	out := DescribeSchedule(monFri8to18())
	if !strings.Contains(out, "周一") {
		t.Fatalf("describe missing 周一: %q", out)
	}
	if !strings.Contains(out, "08:00-18:00") {
		t.Fatalf("describe missing window: %q", out)
	}
}

func TestScheduleFromRuleAdapter(t *testing.T) {
	r := Rule{Days: []int{1, 2, 3, 4, 5}, StartMin: 480, EndMin: 1080, Enabled: true}
	s := ScheduleFromRule(r)
	if !MatchSchedule(s, time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)) {
		t.Fatalf("Rule 适配后周三 10:00 应命中")
	}
	r.Enabled = false
	if MatchSchedule(ScheduleFromRule(r), time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)) {
		t.Fatalf("禁用 Rule 适配后不应命中")
	}
}
