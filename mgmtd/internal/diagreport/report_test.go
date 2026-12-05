package diagreport

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// syncRunner 是并发安全的 stub：记录每条命令的调用次数、同时在跑的最大条数，
// 并可让指定命令阻塞到 release 关闭（用来测超时）。
type syncRunner struct {
	outs    map[string]string
	errs    map[string]error
	blockOn string
	release chan struct{}
	// delay 让每次 Run 占用一小段时间。不加延迟时 50 条命令在 8 个 goroutine
	// 里瞬间跑完，调度上可能一个都没重叠，"并发峰值 >= 2" 的断言就会随机失败。
	delay time.Duration

	mu       sync.Mutex
	calls    map[string]int
	inFlight int
	maxIn    int
}

func (s *syncRunner) Run(name string, args ...string) (string, error) {
	k := name + " " + strings.Join(args, " ")
	s.mu.Lock()
	if s.calls == nil {
		s.calls = map[string]int{}
	}
	s.calls[k]++
	s.inFlight++
	if s.inFlight > s.maxIn {
		s.maxIn = s.inFlight
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inFlight--
		s.mu.Unlock()
	}()
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	if s.blockOn == k {
		<-s.release
	}
	if e, ok := s.errs[k]; ok {
		return "", e
	}
	return s.outs[k], nil
}

func (s *syncRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return s.Run(name, args...)
}

var _ execx.Runner = (*syncRunner)(nil)

func (s *syncRunner) peak() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxIn
}

func manyCommands(n int) map[string][]string {
	cmds := map[string][]string{}
	for i := 0; i < n; i++ {
		cmds[fmt.Sprintf("cmd%02d", i)] = []string{"echo", fmt.Sprintf("c%d", i)}
	}
	return cmds
}

// 并发化之后 Section 顺序必须仍按 Name 升序，且 Items 正确归属。
func TestCollectConcurrentPreservesOrder(t *testing.T) {
	cmds := manyCommands(20)
	r := &syncRunner{outs: map[string]string{}, errs: map[string]error{}}
	for k, args := range cmds {
		r.outs["echo "+args[1]] = "out-" + k
	}
	for round := 0; round < 20; round++ { // 多轮以暴露任何调度相关的不稳定性
		rep := Collect("h", 1, r, cmds)
		if len(rep.Sections) != 20 {
			t.Fatalf("sections=%d", len(rep.Sections))
		}
		for i, sec := range rep.Sections {
			want := fmt.Sprintf("cmd%02d", i)
			if sec.Name != want {
				t.Fatalf("round %d pos %d: name=%s want %s", round, i, sec.Name, want)
			}
			if len(sec.Items) != 1 || sec.Items[0] != "out-"+want {
				t.Fatalf("round %d pos %d: items=%v", round, i, sec.Items)
			}
			if !sec.OK {
				t.Fatalf("round %d pos %d: unexpectedly failed", round, i)
			}
		}
	}
}

// 并发度上限：同时执行的外部命令数不得超过 defaultMaxConcurrency（8）。
func TestCollectConcurrencyCapped(t *testing.T) {
	cmds := manyCommands(50)
	r := &syncRunner{outs: map[string]string{}, errs: map[string]error{}, release: make(chan struct{}), delay: 2 * time.Millisecond}
	// 让每条命令都短暂占用，以便观察并发峰值。
	rep := Collect("h", 1, r, cmds)
	if rep.Summary.Total != 50 {
		t.Fatalf("total=%d", rep.Summary.Total)
	}
	if p := r.peak(); p > defaultMaxConcurrency {
		t.Fatalf("concurrency peak %d exceeds cap %d", p, defaultMaxConcurrency)
	}
	if p := r.peak(); p < 2 {
		t.Fatalf("peak concurrency %d: expected actual parallelism", p)
	}
}

// 单条命令卡死：超时只让该节失败，其它节照常返回，整份报告不挂。
func TestCollectCommandTimeoutIsolated(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := &syncRunner{
		outs:    map[string]string{"ip route": "r1"},
		errs:    map[string]error{},
		blockOn: "ip -br addr",
		release: release,
	}
	cmds := map[string][]string{
		"interfaces": {"ip", "-br", "addr"},
		"routes":     {"ip", "route"},
	}
	start := time.Now()
	rep := Collect("h", 1, r, cmds)
	elapsed := time.Since(start)
	if elapsed < defaultCmdTimeout {
		t.Fatalf("returned in %s, expected wait for timeout %s", elapsed, defaultCmdTimeout)
	}
	// 保存默认超时不被意外改动（防止测试本身退化成秒级）。
	if defaultCmdTimeout > 5*time.Second {
		t.Fatalf("defaultCmdTimeout=%s too long for a diag report", defaultCmdTimeout)
	}
	var iface, routes *Section
	for i := range rep.Sections {
		switch rep.Sections[i].Name {
		case "interfaces":
			iface = &rep.Sections[i]
		case "routes":
			routes = &rep.Sections[i]
		}
	}
	if iface == nil || iface.OK || len(iface.Errors) != 1 || !strings.Contains(iface.Errors[0], "timed out") {
		t.Fatalf("interfaces should fail with timeout, got %+v", iface)
	}
	if routes == nil || !routes.OK || len(routes.Items) != 1 || routes.Items[0] != "r1" {
		t.Fatalf("routes should succeed, got %+v", routes)
	}
	if rep.Summary.Failed != 1 {
		t.Fatalf("failed=%d want 1", rep.Summary.Failed)
	}
}

// 并发后错误文本与串行版本逐字一致。
func TestCollectErrorTextParity(t *testing.T) {
	r := &syncRunner{
		outs: map[string]string{"ip route": "r1"},
		errs: map[string]error{"ip -br addr": fmt.Errorf("permission denied")},
	}
	cmds := map[string][]string{
		"interfaces": {"ip", "-br", "addr"},
		"routes":     {"ip", "route"},
		"empty":      {},
	}
	rep := Collect("h", 1, r, cmds)
	got := map[string][]string{}
	for _, s := range rep.Sections {
		got[s.Name] = s.Errors
	}
	if len(got["interfaces"]) != 1 || got["interfaces"][0] != "permission denied" {
		t.Fatalf("interfaces errors=%v", got["interfaces"])
	}
	if len(got["empty"]) != 1 || got["empty"][0] != "empty command" {
		t.Fatalf("empty errors=%v", got["empty"])
	}
	if len(got["routes"]) != 0 {
		t.Fatalf("routes errors=%v", got["routes"])
	}
	if rep.Summary.Failed != 2 || rep.Summary.Total != 3 {
		t.Fatalf("summary=%+v", rep.Summary)
	}
}

// 并发后错误文本与串行版本逐字一致。
type stubRunner struct {
	outs  map[string]string
	errs  map[string]error
	calls int64 // atomic：Collect 现在并发调用 Run
}

func (s *stubRunner) Run(name string, args ...string) (string, error) {
	atomic.AddInt64(&s.calls, 1)
	k := name + " " + strings.Join(args, " ")
	if e, ok := s.errs[k]; ok {
		return "", e
	}
	return s.outs[k], nil
}

func (s *stubRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return s.Run(name, args...)
}

var _ execx.Runner = (*stubRunner)(nil)

func baseCommands() map[string][]string {
	return map[string][]string{
		"interfaces": {"ip", "-br", "addr"},
		"routes":     {"ip", "route"},
	}
}

func TestCollectSurvivesFailure(t *testing.T) {
	r := &stubRunner{
		outs: map[string]string{
			"ip -br addr": "eth0 UP 10.0.0.1/24",
		},
		errs: map[string]error{
			"ip route": fmt.Errorf("permission denied"),
		},
	}
	cmds := baseCommands()
	rep := Collect("host1", 1000, r, cmds)
	// interfaces 有内容
	var ifaceSec, routeSec *Section
	for i := range rep.Sections {
		if rep.Sections[i].Name == "interfaces" {
			ifaceSec = &rep.Sections[i]
		}
		if rep.Sections[i].Name == "routes" {
			routeSec = &rep.Sections[i]
		}
	}
	if ifaceSec == nil || len(ifaceSec.Items) == 0 {
		t.Fatal("interfaces section should have content")
	}
	if routeSec == nil || len(routeSec.Errors) == 0 {
		t.Fatal("routes section should have errors")
	}
	if rep.Summary.Failed != 1 {
		t.Fatalf("Summary.Failed=%d, want 1", rep.Summary.Failed)
	}
}

func TestCollectSplitsLines(t *testing.T) {
	r := &stubRunner{
		outs: map[string]string{
			"ip -br addr": "line1\nline2\nline3",
			"ip route":    "r1",
		},
		errs: map[string]error{},
	}
	rep := Collect("h", 1, r, baseCommands())
	var sec *Section
	for i := range rep.Sections {
		if rep.Sections[i].Name == "interfaces" {
			sec = &rep.Sections[i]
		}
	}
	if sec == nil {
		t.Fatal("interfaces section missing")
	}
	if len(sec.Items) != 3 {
		t.Fatalf("expected 3 items, got %d: %v", len(sec.Items), sec.Items)
	}
	if sec.Items[0] != "line1" || sec.Items[1] != "line2" || sec.Items[2] != "line3" {
		t.Fatalf("items wrong: %v", sec.Items)
	}
}

func TestRenderTextHasMarkers(t *testing.T) {
	r := &stubRunner{
		outs: map[string]string{"ip -br addr": "ok line"},
		errs: map[string]error{"ip route": fmt.Errorf("boom")},
	}
	rep := Collect("h", 1, r, baseCommands())
	txt := RenderText(rep)
	if !strings.Contains(txt, "[OK]") {
		t.Fatal("RenderText must contain [OK]")
	}
	if !strings.Contains(txt, "[FAIL]") {
		t.Fatal("RenderText must contain [FAIL]")
	}
}

func TestRenderTextFailureShowsError(t *testing.T) {
	r := &stubRunner{
		outs: map[string]string{"ip -br addr": "ok line"},
		errs: map[string]error{"ip route": fmt.Errorf("permission denied")},
	}
	rep := Collect("h", 1, r, baseCommands())
	txt := RenderText(rep)
	if !strings.Contains(txt, "错误: permission denied") {
		t.Fatalf("RenderText must show error line, got:\n%s", txt)
	}
}

func TestSummaryTotalEqualsSections(t *testing.T) {
	r := &stubRunner{outs: map[string]string{}, errs: map[string]error{}}
	cmds := map[string][]string{
		"a": {"echo", "a"},
		"b": {"echo", "b"},
		"c": {"echo", "c"},
	}
	rep := Collect("h", 1, r, cmds)
	if rep.Summary.Total != len(rep.Sections) {
		t.Fatalf("Total=%d, sections=%d", rep.Summary.Total, len(rep.Sections))
	}
	if rep.Summary.Total != 3 {
		t.Fatalf("Total=%d, want 3", rep.Summary.Total)
	}
}

func TestEmptyOutputNoEmptyItems(t *testing.T) {
	r := &stubRunner{
		outs: map[string]string{"ip -br addr": ""},
		errs: map[string]error{},
	}
	cmds := map[string][]string{"interfaces": {"ip", "-br", "addr"}}
	rep := Collect("h", 1, r, cmds)
	if len(rep.Sections) != 1 {
		t.Fatal("expected 1 section")
	}
	if rep.Sections[0].Items == nil {
		// nil is acceptable? spec says empty slice; check not [""]
	}
	if len(rep.Sections[0].Items) != 0 {
		t.Fatalf("empty output must produce 0 items, got %d: %v", len(rep.Sections[0].Items), rep.Sections[0].Items)
	}
	// ensure not [""]
	for _, it := range rep.Sections[0].Items {
		if it == "" {
			t.Fatal("items must not contain empty string")
		}
	}
}

func TestDefaultCommands(t *testing.T) {
	secs := DefaultCommands()
	if len(secs) == 0 {
		t.Fatal("DefaultCommands must not be empty")
	}
	for _, s := range secs {
		if s.Name == "" || s.Title == "" {
			t.Fatalf("section missing name/title: %+v", s)
		}
	}
}
