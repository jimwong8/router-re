package iptv

import (
	"bytes"
	"testing"
)

func TestStripRTP(t *testing.T) {
	ts := bytes.Repeat([]byte{0x47}, 188)

	t.Run("bare mpegts passes through", func(t *testing.T) {
		if got := stripRTP(ts); !bytes.Equal(got, ts) {
			t.Fatalf("bare TS was modified: %d bytes", len(got))
		}
	})

	t.Run("rtp header removed", func(t *testing.T) {
		pkt := append([]byte{0x80, 0x21, 0x00, 0x01, 0, 0, 0, 0, 0, 0, 0, 1}, ts...)
		got := stripRTP(pkt)
		if !bytes.Equal(got, ts) {
			t.Fatalf("payload mismatch: got %d bytes want %d", len(got), len(ts))
		}
	})

	t.Run("rtp with csrc removed", func(t *testing.T) {
		// CC=2 means two extra 4-byte contributions after the fixed header.
		hdr := []byte{0x82, 0x21, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3}
		got := stripRTP(append(hdr, ts...))
		if !bytes.Equal(got, ts) {
			t.Fatalf("csrc payload mismatch: got %d bytes", len(got))
		}
	})

	t.Run("rtp with header extension removed", func(t *testing.T) {
		// X bit set, one extension word (4 bytes) declared in the length field.
		hdr := []byte{0x90, 0x21, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0xbe, 0xde, 0x00, 0x01, 0, 0, 0, 0}
		got := stripRTP(append(hdr, ts...))
		if !bytes.Equal(got, ts) {
			t.Fatalf("extension payload mismatch: got %d bytes", len(got))
		}
	})

	t.Run("garbage rejected", func(t *testing.T) {
		if got := stripRTP([]byte{0x00, 0x01, 0x02}); got != nil {
			t.Fatalf("garbage accepted: %v", got)
		}
		if got := stripRTP(nil); got != nil {
			t.Fatalf("nil accepted")
		}
	})

	t.Run("header only produces nothing", func(t *testing.T) {
		if got := stripRTP([]byte{0x80, 0x21, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1}); got != nil {
			t.Fatalf("empty payload accepted: %v", got)
		}
	})
}

func TestChannelValidate(t *testing.T) {
	ok := Channel{Name: "cctv1", Group: "239.1.1.1:5000", Enabled: true}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid channel rejected: %v", err)
	}
	bad := []Channel{
		{Name: "", Group: "239.1.1.1:5000"},
		{Name: "a/b", Group: "239.1.1.1:5000"},
		{Name: "ok", Group: "10.0.0.1:5000"},   // not multicast
		{Name: "ok", Group: "239.1.1.1"},       // no port
		{Name: "ok", Group: "notanip:5000"},
		{Name: "ok", Group: "239.1.1.1:5000", Iface: "eth0/x"},
	}
	for i, ch := range bad {
		if err := ch.Validate(); err == nil {
			t.Fatalf("case %d accepted invalid channel %+v", i, ch)
		}
	}
}

func TestConfigValidate(t *testing.T) {
	good := Config{Listen: "0.0.0.0:7088", Channels: []Channel{
		{Name: "a", Group: "239.1.1.1:5000", Enabled: true},
	}}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	dup := Config{Channels: []Channel{
		{Name: "a", Group: "239.1.1.1:5000"},
		{Name: "a", Group: "239.1.1.2:5000"},
	}}
	if err := dup.Validate(); err == nil {
		t.Fatal("duplicate names accepted")
	}

	badListen := Config{Listen: "nope"}
	if err := badListen.Validate(); err == nil {
		t.Fatal("bad listen accepted")
	}
}

func TestManagerReloadAndStats(t *testing.T) {
	m := NewManager()
	cfg := Config{Listen: "127.0.0.1:0", Channels: []Channel{
		{Name: "a", Group: "239.1.1.1:5000", Enabled: true},
		{Name: "b", Group: "239.1.1.2:5000", Enabled: false},
	}}
	if err := m.Reload(cfg); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := len(m.Stats()); got != 2 {
		t.Fatalf("stats count = %d, want 2", got)
	}
	// A disabled channel must refuse viewers instead of joining a group.
	relay, ok := m.Relay("b")
	if !ok {
		t.Fatal("channel b missing")
	}
	if _, err := relay.Subscribe(); err == nil {
		t.Fatal("disabled channel accepted a viewer")
	}
	if err := m.Reload(Config{Listen: "nope"}); err == nil {
		t.Fatal("invalid reload accepted")
	}
	// The previous config must survive a rejected reload.
	if _, ok := m.Relay("a"); !ok {
		t.Fatal("relay lost after rejected reload")
	}
	m.Stop()
	if _, ok := m.Relay("a"); ok {
		t.Fatal("relay survived Stop")
	}
}
