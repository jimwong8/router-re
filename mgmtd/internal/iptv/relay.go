package iptv

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// clientBuffer is how many packets a viewer may fall behind before we drop
// packets for them. A live TV stream is worthless if it is late, so dropping
// is the right failure mode: buffering instead would push every other viewer
// behind the slowest one.
const clientBuffer = 64

// maxPacket bounds a single datagram. One RTP payload carries seven MPEG-TS
// packets (1316 bytes); anything far beyond that is either jumbo or garbage.
const maxPacket = 65536

// ErrChannelDisabled is returned when a relay is asked for a channel that is
// configured but turned off.
var ErrChannelDisabled = errors.New("channel disabled")

// Stats is a point-in-time view of one relay.
type Stats struct {
	Channel   string    `json:"channel"`
	Group     string    `json:"group"`
	Running   bool      `json:"running"`
	Clients   int       `json:"clients"`
	Packets   uint64    `json:"packets"`
	Bytes     uint64    `json:"bytes"`
	Dropped   uint64    `json:"dropped"`
	StartedAt time.Time `json:"started_at,omitempty"`
	LastError string    `json:"last_error,omitempty"`
}

// Relay is the runtime state of one channel: a multicast subscription fanning
// out to any number of HTTP readers.
type Relay struct {
	ch   Channel
	idle time.Duration

	mu       sync.Mutex
	subs     map[chan []byte]struct{}
	stop     chan struct{}
	running  bool
	started  time.Time
	lastErr  string
	idleChan chan struct{}

	packets atomic.Uint64
	bytes   atomic.Uint64
	dropped atomic.Uint64
}

// NewRelay builds a relay for one channel. It subscribes to nothing until the
// first viewer arrives.
func NewRelay(ch Channel, idle time.Duration) *Relay {
	if idle <= 0 {
		idle = DefaultIdleTimeoutSec * time.Second
	}
	return &Relay{ch: ch, idle: idle, subs: make(map[chan []byte]struct{})}
}

// Subscribe registers a viewer and starts the multicast receiver if it is the
// first one. The returned channel is closed when the relay stops.
func (r *Relay) Subscribe() (<-chan []byte, error) {
	if !r.ch.Enabled {
		return nil, ErrChannelDisabled
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make(chan []byte, clientBuffer)
	r.subs[out] = struct{}{}

	// A pending idle shutdown must be cancelled, otherwise a viewer who joins
	// during the grace period gets a stream that dies moments later.
	if r.idleChan != nil {
		close(r.idleChan)
		r.idleChan = nil
	}
	if !r.running {
		if err := r.startLocked(); err != nil {
			delete(r.subs, out)
			close(out)
			return nil, err
		}
	}
	return out, nil
}

// Unsubscribe removes a viewer. When the last one leaves, the relay waits out
// the idle timeout before dropping its multicast subscription.
func (r *Relay) Unsubscribe(c <-chan []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for ch := range r.subs {
		if (<-chan []byte)(ch) == c {
			delete(r.subs, ch)
			close(ch)
			break
		}
	}
	if len(r.subs) == 0 && r.running && r.idleChan == nil {
		grace := make(chan struct{})
		r.idleChan = grace
		timeout := r.idle
		go func() {
			select {
			case <-grace:
				return
			case <-time.After(timeout):
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			// Still nobody watching? Then actually stop.
			if len(r.subs) == 0 && r.idleChan == grace {
				r.stopLocked()
			}
		}()
	}
}

func (r *Relay) startLocked() error {
	addr, err := net.ResolveUDPAddr("udp", r.ch.Group)
	if err != nil {
		r.lastErr = err.Error()
		return fmt.Errorf("resolve %s: %w", r.ch.Group, err)
	}
	var iface *net.Interface
	if r.ch.Iface != "" {
		iface, err = net.InterfaceByName(r.ch.Iface)
		if err != nil {
			r.lastErr = err.Error()
			return fmt.Errorf("interface %s: %w", r.ch.Iface, err)
		}
	}
	conn, err := net.ListenMulticastUDP("udp", iface, addr)
	if err != nil {
		r.lastErr = err.Error()
		return fmt.Errorf("join %s: %w", r.ch.Group, err)
	}
	// A generous kernel buffer absorbs bursts while the fan-out loop is busy.
	_ = conn.SetReadBuffer(4 << 20)

	stop := make(chan struct{})
	r.stop = stop
	r.running = true
	r.started = time.Now()
	r.lastErr = ""

	go r.pump(conn, stop)
	return nil
}

// pump reads datagrams and fans them out until stop is closed.
func (r *Relay) pump(conn *net.UDPConn, stop chan struct{}) {
	defer func() {
		_ = conn.Close()
		r.mu.Lock()
		if r.stop == stop {
			r.running = false
			r.started = time.Time{}
		}
		r.mu.Unlock()
	}()

	buf := make([]byte, maxPacket)
	for {
		select {
		case <-stop:
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue // idle channel, check stop again
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			r.mu.Lock()
			r.lastErr = err.Error()
			r.mu.Unlock()
			return
		}
		payload := stripRTP(buf[:n])
		if len(payload) == 0 {
			continue
		}
		r.packets.Add(1)
		r.bytes.Add(uint64(len(payload)))

		// Copy: the read buffer is reused on the next iteration.
		pkt := make([]byte, len(payload))
		copy(pkt, payload)

		r.mu.Lock()
		for ch := range r.subs {
			select {
			case ch <- pkt:
			default:
				// Viewer is behind. Dropping keeps everyone else live; note it
				// so "the picture stutters" has an answer other than a guess.
				r.dropped.Add(1)
			}
		}
		r.mu.Unlock()
	}
}

func (r *Relay) stopLocked() {
	if r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
	r.running = false
	r.idleChan = nil
}

// Stop tears the relay down regardless of viewers (config change, shutdown).
func (r *Relay) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.idleChan != nil {
		close(r.idleChan)
		r.idleChan = nil
	}
	for ch := range r.subs {
		delete(r.subs, ch)
		close(ch)
	}
	r.stopLocked()
}

// Stats snapshots the relay.
func (r *Relay) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Stats{
		Channel:   r.ch.Name,
		Group:     r.ch.Group,
		Running:   r.running,
		Clients:   len(r.subs),
		Packets:   r.packets.Load(),
		Bytes:     r.bytes.Load(),
		Dropped:   r.dropped.Load(),
		StartedAt: r.started,
		LastError: r.lastErr,
	}
}
