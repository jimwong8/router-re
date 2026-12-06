// Package dpiengine 是 NFQUEUE 用户态数据面：把内核转发链上的包送给 nDPI 识别，
// 再按识别出的应用给包打 fwmark（供 tc/HTB 限速）。
//
// 安全铁律：
//   - 默认 accept。任何解析/识别/回写失败都必须放行，宁可漏检也不能断网。
//   - 内核不支持 NFQUEUE 时明确报错，绝不下发 queue 规则。
//   - 队列规则必须带 bypass，用户态进程挂掉时内核直接放行。
package dpiengine

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/florianl/go-nfqueue/v2"
	"github.com/jimwong/router-re/mgmtd/internal/dpi"
	"github.com/jimwong/router-re/mgmtd/internal/dpiflow"
)

// ErrKernelUnavailable 表示当前内核/容器不支持 nfnetlink_queue，或没有权限打开队列。
var ErrKernelUnavailable = fmt.Errorf("nfqueue unavailable (need nfnetlink_queue module and CAP_NET_ADMIN)")

// Config 是队列运行参数。
type Config struct {
	Enabled     bool `json:"enabled"`
	QueueNum    int  `json:"queue_num"`
	MaxQueueLen int  `json:"max_queue_len"`
}

// DefaultConfig 返回安全默认值：关闭、队列 200、队列长度 1024。
func DefaultConfig() Config {
	return Config{Enabled: false, QueueNum: 200, MaxQueueLen: 1024}
}

// Validate 校验队列参数。
func (c Config) Validate() error {
	if c.QueueNum < 1 || c.QueueNum > 65535 {
		return fmt.Errorf("queue_num must be 1-65535")
	}
	if c.MaxQueueLen < 1 || c.MaxQueueLen > 65535 {
		return fmt.Errorf("max_queue_len must be 1-65535")
	}
	return nil
}

// Queue 是 nfqueue 的最小抽象，测试用假实现替换。
type Queue interface {
	Register(ctx context.Context, fn nfqueue.HookFunc) error
	SetVerdict(id uint32, verdict int) error
	SetVerdictWithMark(id uint32, verdict, mark int) error
	Close() error
}

// Opener 打开一个队列。测试可注入假实现。
type Opener func(Config) (Queue, error)

// OpenNFQueue 打开真实内核队列。
func OpenNFQueue(cfg Config) (Queue, error) {
	q, err := nfqueue.Open(&nfqueue.Config{
		NfQueue:      uint16(cfg.QueueNum),
		MaxQueueLen:  uint32(cfg.MaxQueueLen),
		Copymode:     nfqueue.NfQnlCopyPacket,
		MaxPacketLen: 0xffff,
		ReadTimeout:  100 * time.Millisecond,
		WriteTimeout: 100 * time.Millisecond,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrKernelUnavailable, err)
	}
	return q, nil
}

// Stats 是数据面运行统计。
type Stats struct {
	Running   bool           `json:"running"`
	QueueNum  int            `json:"queue_num"`
	StartedAt int64          `json:"started_at,omitempty"`
	Packets   uint64         `json:"packets"`
	Marked    uint64         `json:"marked"`
	Dropped   uint64         `json:"dropped"`
	Errors    uint64         `json:"errors"`
	LastError string         `json:"last_error,omitempty"`
	Marks     map[string]int `json:"marks"`
}

type appMark struct {
	Mark int
	Drop bool
}

// Engine 管理一条 NFQUEUE 消费循环。
type Engine struct {
	mu      sync.Mutex
	cfg     Config
	q       Queue
	cancel  context.CancelFunc
	running bool
	marks   map[string]appMark

	opener    Opener
	classify  func([]byte) (string, string, error)
	tracker   *dpiflow.Tracker
	startedAt int64

	packets uint64
	marked  uint64
	dropped uint64
	errs    uint64
	lastErr atomic.Value // string
}

func classifyFlow(pkt []byte) (string, string, error) {
	protocol, category, _, err := dpi.ClassifyFlow(pkt)
	return protocol, category, err
}

// New 返回一个未启动的 Engine。
func New(tracker *dpiflow.Tracker) *Engine {
	if tracker == nil {
		tracker = dpiflow.NewTracker(10000)
	}
	return &Engine{
		opener:   OpenNFQueue,
		classify: classifyFlow,
		tracker:  tracker,
		marks:    map[string]appMark{},
	}
}

// SetOpener 测试用：替换队列打开函数。
func (e *Engine) SetOpener(o Opener) {
	if o != nil {
		e.opener = o
	}
}

// SetClassifier 测试用：替换包分类函数。
func (e *Engine) SetClassifier(fn func([]byte) (string, string, error)) {
	if fn != nil {
		e.classify = fn
	}
}

// Probe 用一个临时队列探测内核能力。不能只看 /proc/net/netfilter：
// nfnetlink_queue 可由 netlink 请求自动加载，进程启动时该文件可能还不存在。
// 临时队列不下发任何 nft 规则，打开后立即关闭，安全无副作用。
func (e *Engine) Probe() bool {
	q, err := e.opener(Config{QueueNum: 65533, MaxQueueLen: 1})
	if err != nil || q == nil {
		return false
	}
	_ = q.Close()
	return true
}

// Tracker 返回共享的流跟踪器。
func (e *Engine) Tracker() *dpiflow.Tracker { return e.tracker }

// UpdateMarks 热更新应用→mark 映射（不重启队列）。
func (e *Engine) UpdateMarks(rules []dpi.MarkRule) {
	e.mu.Lock()
	e.marks = markTable(rules)
	e.mu.Unlock()
}

func markTable(rules []dpi.MarkRule) map[string]appMark {
	out := map[string]appMark{}
	for i, r := range rules {
		app := strings.ToLower(strings.TrimSpace(r.App))
		if app == "" {
			continue
		}
		// 必须与 RenderMarkNft / HTB 用同一套位域：DPI 按 MarkMask 打标，
		// HTB 按 `handle N/0x200ff` 匹配，缺一环就是"配了不限速"。
		// 超范围的显式 mark 由 RenderMarkNft 的 validate 拦下；这里跳过，
		// 绝不静默打一个 HTB 匹配不上的值。
		if _, err := dpi.MarkForApp(r.Mark, i); err != nil {
			continue
		}
		mark := dpi.MustMarkForApp(r.Mark, i)
		out[app] = appMark{Mark: mark, Drop: r.Action == "drop"}
	}
	return out
}

// Start 打开队列并启动消费循环。失败时不会留下半启动状态。
func (e *Engine) Start(parent context.Context, cfg Config, rules []dpi.MarkRule) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return fmt.Errorf("dpi engine already running")
	}
	q, err := e.opener(cfg)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrKernelUnavailable, err)
	}
	ctx, cancel := context.WithCancel(parent)
	e.q = q
	e.cancel = cancel
	e.cfg = cfg
	e.marks = markTable(rules)
	e.startedAt = time.Now().Unix()
	e.lastErr.Store("")
	e.running = true
	if err := q.Register(ctx, e.handle); err != nil {
		e.running = false
		e.q = nil
		cancel()
		_ = q.Close()
		return fmt.Errorf("register nfqueue hook: %w", err)
	}
	return nil
}

// Stop 停止消费循环并关闭队列。可重复调用。
func (e *Engine) Stop() error {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return nil
	}
	q := e.q
	cancel := e.cancel
	e.running = false
	e.q = nil
	e.cancel = nil
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if q != nil {
		return q.Close()
	}
	return nil
}

// Status 返回当前状态与计数。
func (e *Engine) Status() Stats {
	e.mu.Lock()
	st := Stats{
		Running:   e.running,
		QueueNum:  e.cfg.QueueNum,
		StartedAt: e.startedAt,
		Marks:     make(map[string]int, len(e.marks)),
	}
	for app, m := range e.marks {
		st.Marks[app] = m.Mark
	}
	e.mu.Unlock()
	st.Packets = atomic.LoadUint64(&e.packets)
	st.Marked = atomic.LoadUint64(&e.marked)
	st.Dropped = atomic.LoadUint64(&e.dropped)
	st.Errors = atomic.LoadUint64(&e.errs)
	if v, ok := e.lastErr.Load().(string); ok {
		st.LastError = v
	}
	return st
}

func (e *Engine) noteErr(err error) {
	if err == nil {
		return
	}
	atomic.AddUint64(&e.errs, 1)
	e.lastErr.Store(err.Error())
}

// handle 是 nfqueue 回调。必须永远给内核一个 verdict，否则流量会被挂住。
func (e *Engine) handle(a nfqueue.Attribute) int {
	if a.PacketID == nil {
		return 0
	}
	id := *a.PacketID
	defer func() {
		if rec := recover(); rec != nil {
			e.noteErr(fmt.Errorf("panic in nfqueue hook: %v", rec))
			_ = e.accept(id)
		}
	}()
	atomic.AddUint64(&e.packets, 1)
	if a.Payload == nil || len(*a.Payload) == 0 {
		_ = e.accept(id)
		return 0
	}
	pkt := *a.Payload
	flowPkt, ok := parsePacket(pkt)
	if !ok {
		_ = e.accept(id)
		return 0
	}
	flow := e.tracker.Observe(flowPkt)
	app, category, err := e.classify(pkt)
	if err != nil {
		e.noteErr(err)
		_ = e.accept(id)
		return 0
	}
	if app == "" || app == "Unknown" {
		_ = e.accept(id)
		return 0
	}
	e.tracker.MarkDetected(e.tracker.KeyString(flowPkt), app, category)

	e.mu.Lock()
	m, has := e.marks[strings.ToLower(app)]
	e.mu.Unlock()
	if !has {
		_ = e.accept(id)
		return 0
	}
	if m.Drop {
		if err := e.drop(id); err != nil {
			e.noteErr(err)
			_ = e.accept(id)
			return 0
		}
		atomic.AddUint64(&e.dropped, 1)
		return 0
	}
	if err := e.mark(id, m.Mark); err != nil {
		e.noteErr(err)
		_ = e.accept(id)
		return 0
	}
	atomic.AddUint64(&e.marked, 1)
	_ = flow
	return 0
}

func (e *Engine) queue() Queue {
	e.mu.Lock()
	q := e.q
	e.mu.Unlock()
	return q
}

func (e *Engine) accept(id uint32) error {
	q := e.queue()
	if q == nil {
		return nil
	}
	return q.SetVerdict(id, nfqueue.NfAccept)
}

func (e *Engine) drop(id uint32) error {
	q := e.queue()
	if q == nil {
		return nil
	}
	return q.SetVerdict(id, nfqueue.NfDrop)
}

func (e *Engine) mark(id uint32, mark int) error {
	q := e.queue()
	if q == nil {
		return nil
	}
	return q.SetVerdictWithMark(id, nfqueue.NfAccept, mark)
}

// parsePacket 从原始 IP 包提取 5 元组与载荷长度，用于流表展示。
func parsePacket(pkt []byte) (dpiflow.Packet, bool) {
	if len(pkt) < 20 {
		return dpiflow.Packet{}, false
	}
	var src, dst net.IP
	var proto string
	var l4 int
	switch pkt[0] >> 4 {
	case 4:
		ihl := int(pkt[0]&0x0f) * 4
		if ihl < 20 || len(pkt) < ihl+4 {
			return dpiflow.Packet{}, false
		}
		if binary.BigEndian.Uint16(pkt[6:8])&0x3fff != 0 {
			return dpiflow.Packet{}, false
		}
		src = net.IP(append([]byte(nil), pkt[12:16]...))
		dst = net.IP(append([]byte(nil), pkt[16:20]...))
		switch pkt[9] {
		case 6:
			proto = "tcp"
		case 17:
			proto = "udp"
		default:
			return dpiflow.Packet{}, false
		}
		l4 = ihl
	case 6:
		if len(pkt) < 44 {
			return dpiflow.Packet{}, false
		}
		src = net.IP(append([]byte(nil), pkt[8:24]...))
		dst = net.IP(append([]byte(nil), pkt[24:40]...))
		switch pkt[6] {
		case 6:
			proto = "tcp"
		case 17:
			proto = "udp"
		default:
			return dpiflow.Packet{}, false
		}
		l4 = 40
	default:
		return dpiflow.Packet{}, false
	}
	sport := int(binary.BigEndian.Uint16(pkt[l4 : l4+2]))
	dport := int(binary.BigEndian.Uint16(pkt[l4+2 : l4+4]))
	payloadOff := l4 + 4
	if proto == "tcp" {
		if len(pkt) < l4+20 {
			return dpiflow.Packet{}, false
		}
		off := int(pkt[l4+12]>>4) * 4
		if off < 20 || len(pkt) < l4+off {
			return dpiflow.Packet{}, false
		}
		payloadOff = l4 + off
	}
	return dpiflow.Packet{
		SrcIP: src.String(), DstIP: dst.String(),
		SrcPort: sport, DstPort: dport, Proto: proto,
		Payload: pkt[payloadOff:], Ts: time.Now().UnixMilli(),
	}, true
}
