package iptv

import (
	"bytes"
	"net"
	"testing"
	"time"
)

// TestRelayPumpFansOutDatagrams 直接驱动 pump（组播接收循环），验证
// 「UDP 数据报 → stripRTP → 扇出给每个订阅者 → 统计计数」这条真实数据路径。
//
// 为什么用 127.0.0.1 的单播 UDPConn 当输入，而不是真的加入组播组：
// pump 只依赖 `*net.UDPConn` 的 ReadFromUDP，组播加入属于 startLocked 的事。
// CI/容器里未必有多播可用接口（lo 没有 MULTICAST 标志，加入会失败），
// 用单播喂同一个接收循环既能真实走 IO 路径，又不会因环境差异变成 flaky 测试。
// 端到端的组播收发另用 scripts/ 下的实际发送端验证过（见 docs/wave15-iptv-relay-real.md）。
func TestRelayPumpFansOutDatagrams(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	r := NewRelay(Channel{Name: "t", Group: "239.1.1.1:5000", Enabled: true}, time.Second)

	// 绕过 Subscribe 的组播加入，直接挂两个订阅者：pump 的扇出是本次要验的对象。
	slow := make(chan []byte, clientBuffer)
	fast := make(chan []byte, clientBuffer)
	r.mu.Lock()
	r.subs[slow] = struct{}{}
	r.subs[fast] = struct{}{}
	r.running = true
	r.mu.Unlock()

	stop := make(chan struct{})
	go r.pump(conn, stop)
	defer func() {
		close(stop)
		_ = conn.Close()
	}()

	sender, err := net.DialUDP("udp", nil, conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer sender.Close()
	// 发送端不要被内核 buffer 卡住：默认 SNDBUF 在高速写入时会让 Write 阻塞。
	_ = conn.SetReadBuffer(1 << 20)

	ts := make([]byte, 0, 188*7)
	for seq := byte(0); seq < 7; seq++ {
		pkt := make([]byte, 188)
		pkt[0] = 0x47
		pkt[1] = seq
		ts = append(ts, pkt...)
	}
	// 第二个数据报带 12 字节 RTP 头，验证 pump 走的是 stripRTP 后的 payload。
	rtp := append([]byte{0x80, 0x21, 0x00, 0x02, 0, 0, 0, 0, 0xde, 0xad, 0xbe, 0xef}, ts...)
	// 第三个是垃圾（既不是 0x47 也不是 RTP），必须被丢弃且不计入统计。
	junk := []byte{0x00, 0x01, 0x02, 0x03}

	for _, p := range [][]byte{ts, rtp, junk} {
		if _, err := sender.Write(p); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	read := func(name string, ch chan []byte) []byte {
		select {
		case got := <-ch:
			return got
		case <-time.After(3 * time.Second):
			t.Fatalf("%s 订阅者 3s 内没收到数据报", name)
			return nil
		}
	}

	for _, name := range []string{"slow", "fast"} {
		var ch chan []byte
		if name == "slow" {
			ch = slow
		} else {
			ch = fast
		}
		if got := read(name+" 第 1 包", ch); !bytes.Equal(got, ts) {
			t.Fatalf("%s 第 1 包内容不一致: got %d bytes", name, len(got))
		}
		if got := read(name+" 第 2 包", ch); !bytes.Equal(got, ts) {
			t.Fatalf("%s 第 2 包未剥离 RTP 头: got %d bytes head=% x", name, len(got), firstBytes(got, 4))
		}
	}

	// 垃圾包不该到达订阅者：再等一小会儿，通道应为空。
	select {
	case got := <-slow:
		t.Fatalf("垃圾数据报被转发给订阅者: %d bytes", len(got))
	case <-time.After(200 * time.Millisecond):
	}

	st := r.Stats()
	if st.Packets != 2 {
		t.Fatalf("stats packets = %d, want 2（垃圾包必须不计入）", st.Packets)
	}
	if want := uint64(len(ts) * 2); st.Bytes != want {
		t.Fatalf("stats bytes = %d, want %d", st.Bytes, want)
	}
	if st.Dropped != 0 {
		t.Fatalf("stats dropped = %d, want 0（订阅者缓冲足够）", st.Dropped)
	}
	if st.Clients != 2 {
		t.Fatalf("stats clients = %d, want 2", st.Clients)
	}
}

// TestRelayStopClosesSubscribers 确保 Stop 之后每个订阅者的通道都被关闭。
// 播放端依赖这一点：收到关闭就结束 HTTP 响应，而不是等到超时。
func TestRelayStopClosesSubscribers(t *testing.T) {
	r := NewRelay(Channel{Name: "t", Group: "239.1.1.1:5000", Enabled: true}, time.Second)
	ch := make(chan []byte, clientBuffer)
	r.mu.Lock()
	r.subs[ch] = struct{}{}
	r.mu.Unlock()

	r.Stop()
	if _, ok := <-ch; ok {
		t.Fatal("Stop 之后订阅者通道仍然有数据 / 未关闭")
	}
	if st := r.Stats(); st.Running || st.Clients != 0 {
		t.Fatalf("Stop 之后仍认为在运行: %+v", st)
	}
}

// TestRelayUnsubscribeDropsViewer 验证退订把订阅者从集合里摘掉，
// 且不会误关其他订阅者的通道。
func TestRelayUnsubscribeDropsViewer(t *testing.T) {
	r := NewRelay(Channel{Name: "t", Group: "239.1.1.1:5000", Enabled: true}, time.Second)
	a := make(chan []byte, clientBuffer)
	b := make(chan []byte, clientBuffer)
	r.mu.Lock()
	r.subs[a] = struct{}{}
	r.subs[b] = struct{}{}
	r.mu.Unlock()

	r.Unsubscribe(a)
	if _, ok := <-a; ok {
		t.Fatal("退订的通道未关闭")
	}
	// b 必须仍然开着：发一个包应能收到，而不是读到已关闭的零值。
	r.mu.Lock()
	for ch := range r.subs {
		ch <- []byte{0x47}
	}
	r.mu.Unlock()
	select {
	case got := <-b:
		if len(got) != 1 || got[0] != 0x47 {
			t.Fatalf("b 收到意外数据: %v", got)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("b 通道被误关（或数据未送达）")
	}
	if st := r.Stats(); st.Clients != 1 {
		t.Fatalf("clients = %d, want 1", st.Clients)
	}
}

func firstBytes(b []byte, n int) []byte {
	if len(b) < n {
		return b
	}
	return b[:n]
}
