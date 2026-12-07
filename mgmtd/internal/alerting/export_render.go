package alerting

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const maxExportAlerts = 100000

// RenderCSV 将 alerts 导出为 RFC4180 CSV（表头 time,level,source,message）。
func RenderCSV(alerts []Alert) ([]byte, error) {
	if len(alerts) > maxExportAlerts {
		return nil, fmt.Errorf("export exceeds limit of %d alerts", maxExportAlerts)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"time", "level", "source", "message"}); err != nil {
		return nil, err
	}
	for _, a := range alerts {
		if err := w.Write([]string{
			fmt.Sprintf("%d", a.Ts),
			a.Severity,
			a.Unit,
			a.Message,
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderJSONL 将 alerts 导出为 JSONL（每行一个 JSON 对象）。
func RenderJSONL(alerts []Alert) ([]byte, error) {
	if len(alerts) > maxExportAlerts {
		return nil, fmt.Errorf("export exceeds limit of %d alerts", maxExportAlerts)
	}
	var buf bytes.Buffer
	for _, a := range alerts {
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// FilterAlerts 按 level 与 since 过滤 alerts。
func FilterAlerts(alerts []Alert, level string, since time.Time) []Alert {
	out := make([]Alert, 0, len(alerts))
	lvl := strings.ToLower(strings.TrimSpace(level))
	for _, a := range alerts {
		if lvl != "" && strings.ToLower(a.Severity) != lvl {
			continue
		}
		if !since.IsZero() {
			if time.Unix(a.Ts, 0).Before(since) {
				continue
			}
		}
		out = append(out, a)
	}
	return out
}
