package qos

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

// LiveRate 是一条 HTB class 的实时速率（由相邻两次 tc 计数差值算出）。
type LiveRate struct {
	ClassID  string  `json:"class_id"`
	BytesPS  float64 `json:"bytes_ps"`
	RateMBPS float64 `json:"rate_mbps"`
	Level    string  `json:"level"`
}

// ClassifyLiveRate 把字节速率分成档位：异常/空闲/低/中/高。
func ClassifyLiveRate(bytesPS float64) string {
	switch {
	case bytesPS < 0:
		return "异常"
	case bytesPS == 0:
		return "空闲"
	case bytesPS < 1<<20:
		return "低"
	case bytesPS < 50<<20:
		return "中"
	default:
		return "高"
	}
}

// ComputeLiveRates 按 cur 顺序为每条 class 算实时速率。
// prev 里找不到（新规则）或计数回绕时速率为 0；elapsedSec<=0 返回空切片。
func ComputeLiveRates(prev, cur []htb.ClassStat, elapsedSec float64) []LiveRate {
	if elapsedSec <= 0 {
		return []LiveRate{}
	}
	prevByID := make(map[string]htb.ClassStat, len(prev))
	for _, p := range prev {
		prevByID[p.ClassID] = p
	}
	out := make([]LiveRate, 0, len(cur))
	for _, c := range cur {
		var bps float64
		if p, ok := prevByID[c.ClassID]; ok && c.SentBytes >= p.SentBytes {
			bps = float64(c.SentBytes-p.SentBytes) / elapsedSec
		}
		out = append(out, LiveRate{
			ClassID:  c.ClassID,
			BytesPS:  bps,
			RateMBPS: bps / (1 << 20),
			Level:    ClassifyLiveRate(bps),
		})
	}
	return out
}

// HandleLiveRates 处理 POST /api/v1/qos/live-rates：
// body {"prev":[...],"cur":[...],"elapsed_sec":2}，返回 {"classes":[...]}。
func HandleLiveRates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prev       []htb.ClassStat `json:"prev"`
		Cur        []htb.ClassStat `json:"cur"`
		ElapsedSec float64         `json:"elapsed_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeLiveJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"code": "13507", "message": "invalid body", "detail": err.Error(),
		})
		return
	}
	if req.ElapsedSec <= 0 {
		writeLiveJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"code": "13507", "message": "elapsed_sec must be > 0",
			"detail": fmt.Sprintf("got %g", req.ElapsedSec),
		})
		return
	}
	classes := ComputeLiveRates(req.Prev, req.Cur, req.ElapsedSec)
	writeLiveJSON(w, http.StatusOK, map[string]interface{}{"classes": classes})
}

func writeLiveJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
