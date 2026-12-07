package qos

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

const (
	liveMiB = 1 << 20
)

func TestComputeLiveRates(t *testing.T) {
	prev := []htb.ClassStat{
		{ClassID: "1:10", SentBytes: 3 * liveMiB},
		{ClassID: "1:11", SentBytes: 900},
	}
	cur := []htb.ClassStat{
		{ClassID: "1:10", SentBytes: 5 * liveMiB}, // 2MiB / 1s = 2 MiB/s
		{ClassID: "1:11", SentBytes: 100},         // 回绕 -> 0
		{ClassID: "1:99", SentBytes: 700},         // prev 没有 -> 0
	}
	got := ComputeLiveRates(prev, cur, 1)
	if len(got) != 3 {
		t.Fatalf("want 3, got %d: %+v", len(got), got)
	}
	if got[0].BytesPS != 2*liveMiB {
		t.Fatalf("1:10 BytesPS=%v, want %v", got[0].BytesPS, float64(2*liveMiB))
	}
	if got[0].RateMBPS != 2.0 {
		t.Fatalf("1:10 RateMBPS=%v, want 2.0", got[0].RateMBPS)
	}
	if got[0].Level != "中" {
		t.Fatalf("1:10 Level=%q, want 中", got[0].Level)
	}
	if got[1].BytesPS != 0 || got[1].Level != "空闲" {
		t.Fatalf("回绕应为 0/空闲: %+v", got[1])
	}
	if got[2].ClassID != "1:99" || got[2].BytesPS != 0 {
		t.Fatalf("新规则应为 0: %+v", got[2])
	}
}

func TestComputeLiveRatesNegativeElapsed(t *testing.T) {
	got := ComputeLiveRates(
		[]htb.ClassStat{{ClassID: "1:10", SentBytes: 1}},
		[]htb.ClassStat{{ClassID: "1:10", SentBytes: 2}},
		-1,
	)
	if len(got) != 0 {
		t.Fatalf("负 elapsed 应返回空切片, got %+v", got)
	}
}

func TestClassifyLiveRate(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{-1, "异常"},
		{0, "空闲"},
		{100, "低"},
		{(1 << 20) - 1, "低"},
		{1 << 20, "中"},
		{10 << 20, "中"},
		{50 << 20, "高"},
		{100 << 20, "高"},
	}
	for _, c := range cases {
		if got := ClassifyLiveRate(c.in); got != c.want {
			t.Errorf("ClassifyLiveRate(%v)=%q, want %q", c.in, got, c.want)
		}
	}
}

func TestHandleLiveRates(t *testing.T) {
	body, _ := json.Marshal(map[string]interface{}{
		"prev":        []map[string]interface{}{{"class_id": "1:10", "sent_bytes": 3 * liveMiB}},
		"cur":         []map[string]interface{}{{"class_id": "1:10", "sent_bytes": 5 * liveMiB}},
		"elapsed_sec": 1,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/qos/live-rates", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleLiveRates(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Classes []LiveRate `json:"classes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Classes) != 1 || resp.Classes[0].RateMBPS != 2.0 {
		t.Fatalf("bad resp: %+v", resp.Classes)
	}

	// elapsed<=0 -> 422
	body2, _ := json.Marshal(map[string]interface{}{"prev": []interface{}{}, "cur": []interface{}{}, "elapsed_sec": 0})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/qos/live-rates", bytes.NewReader(body2))
	rec2 := httptest.NewRecorder()
	HandleLiveRates(rec2, req2)
	if rec2.Code != http.StatusUnprocessableEntity {
		t.Fatalf("elapsed=0 status=%d, want 422", rec2.Code)
	}
}
