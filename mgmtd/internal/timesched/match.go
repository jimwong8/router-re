package timesched

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Window 是一天内的一个时间段，Start/End 为 "HH:MM"（End 可为 "24:00"）。
// End <= Start 表示跨零点区间（如 22:00-06:00），归属于 Start 所在的日子。
type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Schedule 描述按星期启用的多时间段计划。
//
// 复用既有 Rule 的字段语义：Days（0=周日..6=周六）、区间起止分钟。
// 既有 Rule 只能表达单个不跨零点区间（Validate 明确禁止 EndMin<=StartMin），
// 故本文件新增 Window/Schedule 表达多区间与跨零点，并通过 ScheduleFromRule
// 从 Rule 适配（复用其 Days、StartMin、EndMin、Enabled 字段）。
type Schedule struct {
	Days    []int    `json:"days"`
	Windows []Window `json:"windows"`
}

// ScheduleFromRule 把既有 Rule 转为 Schedule，复用 Days/StartMin/EndMin/Enabled。
func ScheduleFromRule(r Rule) Schedule {
	s := Schedule{Days: append([]int(nil), r.Days...)}
	if !r.Enabled {
		return s
	}
	s.Windows = []Window{
		{Start: fmt.Sprintf("%02d:%02d", r.StartMin/60, r.StartMin%60),
			End: fmt.Sprintf("%02d:%02d", r.EndMin/60, r.EndMin%60)},
	}
	return s
}

func parseHHMM(s string) (int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	if h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m != 0) {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	return h*60 + m, nil
}

func dayEnabled(days []int, wd time.Weekday) bool {
	for _, d := range days {
		if d == int(wd) {
			return true
		}
	}
	return false
}

// MatchWindows 判断 at 是否命中 windows（支持跨零点与全天 00:00-24:00）。
func MatchWindows(windows []Window, weekday time.Weekday, enabledDays []int, at time.Time) bool {
	minOfDay := at.Hour()*60 + at.Minute()
	today := dayEnabled(enabledDays, weekday)
	yesterday := dayEnabled(enabledDays, (weekday+6)%7)
	for _, w := range windows {
		start, err1 := parseHHMM(w.Start)
		end, err2 := parseHHMM(w.End)
		if err1 != nil || err2 != nil {
			continue
		}
		if start <= end {
			if today && minOfDay >= start && minOfDay < end {
				return true
			}
		} else {
			// 跨零点：start..24:00 归起始日，00:00..end 归次日（起始日需启用）
			if today && minOfDay >= start {
				return true
			}
			if yesterday && minOfDay < end {
				return true
			}
		}
	}
	return false
}

// MatchSchedule 判断 at 是否落在 s 覆盖的时间段内。
func MatchSchedule(s Schedule, at time.Time) bool {
	return MatchWindows(s.Windows, at.Weekday(), s.Days, at)
}

// NextTransition 返回下一次生效状态翻转的时间点（未来 8 天内的区间端点）。
func NextTransition(s Schedule, from time.Time) (time.Time, bool) {
	var candidates []time.Time
	base := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	for offset := -1; offset <= 8; offset++ {
		day := base.AddDate(0, 0, offset)
		if !dayEnabled(s.Days, day.Weekday()) {
			continue
		}
		for _, w := range s.Windows {
			start, err1 := parseHHMM(w.Start)
			end, err2 := parseHHMM(w.End)
			if err1 != nil || err2 != nil {
				continue
			}
			candidates = append(candidates, day.Add(time.Duration(start)*time.Minute))
			endDay := day
			if start > end {
				endDay = day.AddDate(0, 0, 1)
			}
			candidates = append(candidates, endDay.Add(time.Duration(end)*time.Minute))
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Before(candidates[j]) })
	cur := MatchSchedule(s, from)
	for _, c := range candidates {
		if !c.After(from) {
			continue
		}
		if MatchSchedule(s, c) != cur {
			return c, true
		}
	}
	return time.Time{}, false
}

var weekdayNames = map[int]string{
	0: "周日", 1: "周一", 2: "周二", 3: "周三", 4: "周四", 5: "周五", 6: "周六",
}

// DescribeSchedule 生成中文描述，如「周一至周五 08:00-12:00, 14:00-18:00」。
func DescribeSchedule(s Schedule) string {
	if len(s.Days) == 0 || len(s.Windows) == 0 {
		return "无计划"
	}
	// 按周一..周六、周日顺序压缩连续日为区间
	order := []int{1, 2, 3, 4, 5, 6, 0}
	present := map[int]bool{}
	for _, d := range s.Days {
		if d >= 0 && d <= 6 {
			present[d] = true
		}
	}
	var runs []string
	for i := 0; i < len(order); {
		if !present[order[i]] {
			i++
			continue
		}
		j := i
		for j+1 < len(order) && present[order[j+1]] &&
			(order[j+1] == order[j]+1 || (order[j] == 6 && order[j+1] == 0)) {
			j++
		}
		if i == j {
			runs = append(runs, weekdayNames[order[i]])
		} else {
			runs = append(runs, weekdayNames[order[i]]+"至"+weekdayNames[order[j]])
		}
		i = j + 1
	}
	var wins []string
	for _, w := range s.Windows {
		wins = append(wins, w.Start+"-"+w.End)
	}
	return strings.Join(runs, "、") + " " + strings.Join(wins, ", ")
}
