package alerting

// Compare 按 op 比较 value 与 threshold，支持 > >= < <=；未知 op 恒 false。
// 供告警引擎（server/alertengine.go）逐条比对指标用，与日志规则的
// Pattern 匹配（rule.go）是两条独立路径，不要混用。
func Compare(op string, value, threshold float64) bool {
	switch op {
	case ">":
		return value > threshold
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	}
	return false
}
