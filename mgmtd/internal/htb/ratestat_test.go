package htb

import (
	"strings"
	"testing"
)

// tcSample 是任务给出的真实 tc 输出格式：两段 class，第二段即 1:10。
const tcSample = `class htb 1:1 root prio 0 rate 100Mbit ceil 100Mbit
 Sent 100 bytes 1 pkt (dropped 0, overlimits 0 requeues 0)
class htb 1:10 parent 1:1 prio 5 rate 10Mbit ceil 10Mbit
 Sent 1234567 bytes 8901 pkt (dropped 0, overlimits 0 requeues 0)
`

func TestParseTCClassStatsRealFormat(t *testing.T) {
	got, err := ParseTCClassStats(tcSample)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d classes, want 2: %+v", len(got), got)
	}
	if got[0].ClassID != "1:1" || got[0].SentBytes != 100 {
		t.Fatalf("root class parsed wrong: %+v", got[0])
	}
	if got[1].ClassID != "1:10" || got[1].RateMbit != 10 || got[1].SentBytes != 1234567 || got[1].SentPackets != 8901 {
		t.Fatalf("leaf class parsed wrong: %+v", got[1])
	}
}

// 回归：Sent 行不总是独占一行、也不总以 Sent 开头；计数词可能是 pkts。
func TestParseTCClassStatsSentVariants(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		wantB uint64
		wantP uint64
	}{
		{"no_indent", "class htb 1:10 root rate 10Mbit\nSent 1234567 bytes 8901 pkt (dropped 0)\n", 1234567, 8901},
		{"crlf", "class htb 1:10 root rate 10Mbit\r\n Sent 1234567 bytes 8901 pkt (dropped 0)\r\n", 1234567, 8901},
		{"tab_indent", "class htb 1:10 root rate 10Mbit\n\tSent 1234567 bytes 8901 pkt (dropped 0)\n", 1234567, 8901},
		{"ellipsis", "class htb 1:10 root rate 10Mbit ceil 10Mbit ...\n Sent 1234567 bytes 8901 pkt (dropped 0)\n", 1234567, 8901},
		{"one_line", "class htb 1:10 root rate 10Mbit Sent 1234567 bytes 8901 pkt (dropped 0)", 1234567, 8901},
		{"pkts_word", "class htb 1:10 root rate 10Mbit\n Sent 1234567 bytes 8901 pkts (dropped 0)\n", 1234567, 8901},
		{"literal_backslash_n", `class htb 1:10 root rate 10Mbit\n Sent 1234567 bytes 8901 pkt (dropped 0)`, 1234567, 8901},
		{"sent_first", " Sent 1234567 bytes 8901 pkt (dropped 0)\nclass htb 1:10 root rate 10Mbit\n", 1234567, 8901},
		{"comma_label", "class htb 1:10 root rate 10Mbit\n Sent 1234567 bytes, 8901 pkt (dropped 0)\n", 1234567, 8901},
	}
	for _, c := range cases {
		got, err := ParseTCClassStats(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if len(got) != 1 {
			t.Errorf("%s: got %d classes: %+v", c.name, len(got), got)
			continue
		}
		if got[0].SentBytes != c.wantB || got[0].SentPackets != c.wantP {
			t.Errorf("%s: got bytes=%d pkts=%d, want %d/%d", c.name, got[0].SentBytes, got[0].SentPackets, c.wantB, c.wantP)
		}
	}
}

func TestParseTCClassStatsKbitAndGbit(t *testing.T) {
	text := `class htb 1:2 parent 1:1 rate 512Kbit ceil 512Kbit
 Sent 100 bytes 2 pkt (dropped 0, overlimits 0 requeues 0)
class htb 1:200 parent 1:1 rate 1Gbit ceil 1Gbit
 Sent 200 bytes 3 pkt (dropped 0, overlimits 0 requeues 0)
`
	got, err := ParseTCClassStats(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d classes: %+v", len(got), got)
	}
	if got[0].RateMbit != 0.512 {
		t.Fatalf("Kbit conversion = %g, want 0.512", got[0].RateMbit)
	}
	if got[1].RateMbit != 1000 {
		t.Fatalf("Gbit conversion = %g, want 1000", got[1].RateMbit)
	}
}

func TestParseTCClassStatsEmptyTextErrors(t *testing.T) {
	if _, err := ParseTCClassStats(""); err == nil {
		t.Fatal("empty text must return error")
	}
	if _, err := ParseTCClassStats("  \n\t "); err == nil {
		t.Fatal("whitespace text must return error")
	}
}

func TestParseTCClassStatsNoClassReturnsEmpty(t *testing.T) {
	got, err := ParseTCClassStats("qdisc fq_codel 0: root refcnt 2\n Sent 12 bytes 1 pkt (dropped 0)\n")
	if err != nil {
		t.Fatalf("non-class text must not error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want empty slice, got %+v", got)
	}
}

func TestDiffClassStatsNormalAndWrap(t *testing.T) {
	prev := []ClassStat{
		{ClassID: "1:10", SentBytes: 1000, SentPackets: 10},
		{ClassID: "1:11", SentBytes: 900, SentPackets: 9},
		{ClassID: "1:12", SentBytes: 500, SentPackets: 5},
	}
	cur := []ClassStat{
		{ClassID: "1:10", SentBytes: 3000, SentPackets: 30},
		{ClassID: "1:11", SentBytes: 100, SentPackets: 1}, // 回绕
		{ClassID: "1:99", SentBytes: 700, SentPackets: 7}, // 新规则，prev 没有
	}
	got := DiffClassStats(prev, cur, 2)
	if len(got) != 3 {
		t.Fatalf("got %d, want 3: %+v", len(got), got)
	}
	if got[0].BytesPerSec != 1000 {
		t.Fatalf("delta rate = %g, want 1000", got[0].BytesPerSec)
	}
	if got[1].BytesPerSec != 0 {
		t.Fatalf("wrap rate = %g, want 0", got[1].BytesPerSec)
	}
	if got[2].BytesPerSec != 0 || got[2].ClassID != "1:99" {
		t.Fatalf("new class = %+v, want 1:99 with 0 rate", got[2])
	}
	// 新规则/回绕必须把入参里残留的 BytesPerSec 清零，不能原样带出。
	stale := DiffClassStats(nil, []ClassStat{
		{ClassID: "1:50", SentBytes: 10, BytesPerSec: 999},
		{ClassID: "1:51", SentBytes: 10, BytesPerSec: 888},
	}, 2)
	// 上面两条都是新规则；回绕用同一 prev 另测一条。
	wrap := DiffClassStats([]ClassStat{{ClassID: "1:51", SentBytes: 100}}, []ClassStat{{ClassID: "1:51", SentBytes: 10, BytesPerSec: 888}}, 2)
	if stale[0].BytesPerSec != 0 || wrap[0].BytesPerSec != 0 {
		t.Fatalf("stale rates not zeroed: new=%+v wrap=%+v", stale, wrap)
	}
	if prev[0].BytesPerSec != 0 || cur[0].BytesPerSec != 0 {
		t.Fatal("Diff must not mutate inputs")
	}
}

func TestDiffClassStatsZeroElapsedReturnsEmpty(t *testing.T) {
	got := DiffClassStats([]ClassStat{{ClassID: "1:10", SentBytes: 100}}, []ClassStat{{ClassID: "1:10", SentBytes: 300}}, 0)
	if len(got) != 0 {
		t.Fatalf("elapsed=0 want empty, got %+v", got)
	}
	got = DiffClassStats(nil, nil, -1)
	if len(got) != 0 {
		t.Fatalf("negative elapsed want empty, got %+v", got)
	}
}

func TestFormatRateThreeMagnitudes(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{1234567, "1.23 Mbit/s"},
		{512000, "512.00 Kbit/s"},
		{12, "12 B/s"},
	}
	for _, c := range cases {
		if got := FormatRate(c.in); got != c.want {
			t.Errorf("FormatRate(%g) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatRateFractionalRounding(t *testing.T) {
	if got := FormatRate(1234567); !strings.HasSuffix(got, "Mbit/s") {
		t.Fatalf("FormatRate = %q", got)
	}
}
