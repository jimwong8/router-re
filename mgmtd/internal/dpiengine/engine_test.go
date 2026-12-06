package dpiengine

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"sync"
	"testing"

	"github.com/florianl/go-nfqueue/v2"
	"github.com/jimwong/router-re/mgmtd/internal/dpi"
)

type fakeQueue struct {
	mu      sync.Mutex
	hook    nfqueue.HookFunc
	verdict map[uint32]int
	mark    map[uint32]int
	closed  bool
}

func (f *fakeQueue) Register(ctx context.Context, fn nfqueue.HookFunc) error {
	f.mu.Lock()
	f.hook = fn
	f.mu.Unlock()
	return nil
}
func (f *fakeQueue) SetVerdict(id uint32, verdict int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verdict[id] = verdict
	return nil
}
func (f *fakeQueue) SetVerdictWithMark(id uint32, verdict, mark int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verdict[id] = verdict
	f.mark[id] = mark
	return nil
}
func (f *fakeQueue) Close() error { f.mu.Lock(); f.closed = true; f.mu.Unlock(); return nil }

func (f *fakeQueue) deliver(t *testing.T, id uint32, pkt []byte) {
	t.Helper()
	f.mu.Lock()
	h := f.hook
	f.mu.Unlock()
	if h == nil {
		t.Fatal("hook not registered")
	}
	h(nfqueue.Attribute{PacketID: &id, Payload: &pkt})
}

func testPacket(dport uint16) []byte {
	pkt := make([]byte, 40)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], 40)
	pkt[8] = 64
	pkt[9] = 6
	copy(pkt[12:16], net.ParseIP("10.0.0.2").To4())
	copy(pkt[16:20], net.ParseIP("1.1.1.1").To4())
	binary.BigEndian.PutUint16(pkt[20:22], 12345)
	binary.BigEndian.PutUint16(pkt[22:24], dport)
	pkt[32] = 0x50
	return pkt
}

func newFakeEngine(t *testing.T, classify func([]byte) (string, string, error)) (*Engine, *fakeQueue) {
	t.Helper()
	fq := &fakeQueue{verdict: map[uint32]int{}, mark: map[uint32]int{}}
	e := New(nil)
	e.SetOpener(func(Config) (Queue, error) { return fq, nil })
	e.SetClassifier(classify)
	return e, fq
}

func TestUnknownAlwaysAccepted(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { return "Unknown", "", nil })
	cfg := DefaultConfig()
	cfg.Enabled = true
	if err := e.Start(context.Background(), cfg, nil); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	fq.deliver(t, 1, testPacket(443))
	if fq.verdict[1] != nfqueue.NfAccept {
		t.Fatalf("unknown app must be accepted, got %v", fq.verdict[1])
	}
}

func TestDetectedAppGetsMark(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { return "Netflix", "Streaming", nil })
	cfg := DefaultConfig()
	cfg.Enabled = true
	rules := []dpi.MarkRule{{App: "netflix", Action: "limit", Mark: 0x42, RateMbit: 10}}
	if err := e.Start(context.Background(), cfg, rules); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	fq.deliver(t, 7, testPacket(443))
	// 显式编号 0x42 会被组合进本位域：0x20000|0x42 = 0x20042 = 131138。
	// 打标必须带 base 位，否则 tc 侧 `skb->mark & MarkMask` 命中不了。
	const wantMark = dpi.MarkBase | 0x42
	if fq.verdict[7] != nfqueue.NfAccept || fq.mark[7] != wantMark {
		t.Fatalf("want accept+mark %#x, got verdict=%v mark=%#x", wantMark, fq.verdict[7], fq.mark[7])
	}
	st := e.Status()
	if st.Marked != 1 || st.Packets != 1 {
		t.Fatalf("stats mismatch: %+v", st)
	}
}

func TestExplicitDropHonored(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { return "BitTorrent", "", nil })
	cfg := DefaultConfig()
	cfg.Enabled = true
	rules := []dpi.MarkRule{{App: "bittorrent", Action: "drop", Mark: 0x55}}
	if err := e.Start(context.Background(), cfg, rules); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	fq.deliver(t, 9, testPacket(6881))
	if fq.verdict[9] != nfqueue.NfDrop {
		t.Fatalf("want drop, got %v", fq.verdict[9])
	}
	if e.Status().Dropped != 1 {
		t.Fatal("drop counter not incremented")
	}
}

func TestClassifyErrorAccepts(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { return "", "", errors.New("ndpi down") })
	cfg := DefaultConfig()
	cfg.Enabled = true
	if err := e.Start(context.Background(), cfg, nil); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	fq.deliver(t, 3, testPacket(80))
	if fq.verdict[3] != nfqueue.NfAccept {
		t.Fatalf("classify error must accept, got %v", fq.verdict[3])
	}
	if e.Status().Errors == 0 {
		t.Fatal("error counter not incremented")
	}
}

func TestPanicAccepts(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { panic("boom") })
	cfg := DefaultConfig()
	cfg.Enabled = true
	if err := e.Start(context.Background(), cfg, nil); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	fq.deliver(t, 4, testPacket(80))
	if fq.verdict[4] != nfqueue.NfAccept {
		t.Fatalf("panic must still accept, got %v", fq.verdict[4])
	}
}

func TestOpenFailureIsKernelUnavailable(t *testing.T) {
	e := New(nil)
	e.SetOpener(func(Config) (Queue, error) { return nil, errors.New("no module") })
	cfg := DefaultConfig()
	cfg.Enabled = true
	err := e.Start(context.Background(), cfg, nil)
	if !errors.Is(err, ErrKernelUnavailable) {
		t.Fatalf("want ErrKernelUnavailable, got %v", err)
	}
	if e.Status().Running {
		t.Fatal("engine must not be running after open failure")
	}
}

func TestProbeUsesOpenerAndCloses(t *testing.T) {
	e, fq := newFakeEngine(t, func([]byte) (string, string, error) { return "Unknown", "", nil })
	if !e.Probe() {
		t.Fatal("probe should report available with working opener")
	}
	if !fq.closed {
		t.Fatal("probe must close the temporary queue")
	}
}

func TestProbeFailure(t *testing.T) {
	e := New(nil)
	e.SetOpener(func(Config) (Queue, error) { return nil, errors.New("no module") })
	if e.Probe() {
		t.Fatal("probe must report unavailable when opener fails")
	}
}

func TestOpenRealQueue(t *testing.T) {
	if os.Getenv("MGM_TEST_NFQUEUE") != "1" {
		t.Skip("set MGM_TEST_NFQUEUE=1 and run as root to open a real queue")
	}
	e := New(nil)
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.QueueNum = 230
	if err := e.Start(context.Background(), cfg, nil); err != nil {
		t.Fatalf("open real nfqueue: %v", err)
	}
	defer e.Stop()
	if !e.Status().Running {
		t.Fatal("engine not running after real queue open")
	}
}

func TestValidateQueue(t *testing.T) {
	for _, c := range []Config{{QueueNum: 0, MaxQueueLen: 10}, {QueueNum: 70000, MaxQueueLen: 10}, {QueueNum: 10, MaxQueueLen: 0}} {
		if err := c.Validate(); err == nil {
			t.Fatalf("should reject %+v", c)
		}
	}
}
