package ipv6

import (
	"math"
	"testing"
)

const procNetDevV6Sample = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0
      lo: 50 1 0 0 0 0 0 0 60 2 0 0 0 0 0 0
`

func TestParseProcNetDevV6(t *testing.T) {
	m, err := ParseProcNetDevV6(procNetDevV6Sample)
	if err != nil {
		t.Fatalf("ParseProcNetDevV6: %v", err)
	}
	if len(m) != 2 {
		t.Fatalf("got %d interfaces, want 2: %+v", len(m), m)
	}
	eth0, ok := m["eth0"]
	if !ok {
		t.Fatalf("eth0 missing: %+v", m)
	}
	if eth0.RXBytes != 1000 || eth0.RXPackets != 10 || eth0.TXBytes != 2000 || eth0.TXPackets != 20 {
		t.Errorf("eth0 = %+v, want rx=1000/10 tx=2000/20", eth0)
	}
	lo, ok := m["lo"]
	if !ok {
		t.Fatalf("lo missing: %+v", m)
	}
	if lo.RXBytes != 50 || lo.TXBytes != 60 {
		t.Errorf("lo = %+v, want rx_bytes=50 tx_bytes=60", lo)
	}
}

func TestParseProcNetDevV6Empty(t *testing.T) {
	if _, err := ParseProcNetDevV6(""); err == nil {
		t.Fatal("empty text must return error")
	}
	if _, err := ParseProcNetDevV6("Inter-| Receive | Transmit\n face |bytes packets|\n"); err == nil {
		t.Fatal("headers-only text must return error")
	}
}

func TestParseProcNetDevV6SkipsInvalidLines(t *testing.T) {
	m, err := ParseProcNetDevV6(procNetDevV6Sample + "  broken: not numbers here\n")
	if err != nil {
		t.Fatalf("invalid lines must be skipped, got error: %v", err)
	}
	if len(m) != 2 {
		t.Errorf("got %d interfaces, want 2: %+v", len(m), m)
	}
}

func TestParseIp6tablesCounters(t *testing.T) {
	text := `Chain FORWARD (policy ACCEPT 0 packets, 0 bytes)
 pkts bytes target     prot opt in     out     source               destination
  1234  98765 ACCEPT     all      eth0   *       ::/0                 ::/0
    10    500 DROP       all      *      eth1    ::/0                 ::/0
`
	m, err := ParseIp6tablesCounters(text)
	if err != nil {
		t.Fatalf("ParseIp6tablesCounters: %v", err)
	}
	eth0, ok := m["eth0"]
	if !ok {
		t.Fatalf("eth0 missing: %+v", m)
	}
	if eth0.RXPackets != 1234 || eth0.RXBytes != 98765 {
		t.Errorf("eth0 = %+v, want pkts=1234 bytes=98765", eth0)
	}
	eth1, ok := m["eth1"]
	if !ok {
		t.Fatalf("eth1 (out iface) missing: %+v", m)
	}
	if eth1.RXPackets != 10 || eth1.RXBytes != 500 {
		t.Errorf("eth1 = %+v, want pkts=10 bytes=500", eth1)
	}
}

func TestParseIp6tablesCountersNoMatch(t *testing.T) {
	m, err := ParseIp6tablesCounters("Chain FORWARD (policy ACCEPT 0 packets, 0 bytes)\n")
	if err != nil {
		t.Fatalf("no-match must be nil error, got: %v", err)
	}
	if m == nil || len(m) != 0 {
		t.Errorf("no-match must be empty map, got: %+v", m)
	}
}

func TestDiffTraffic(t *testing.T) {
	prev := map[string]IFTraffic{
		"eth0": {Iface: "eth0", RXBytes: 1000, TXBytes: 500},
	}
	cur := map[string]IFTraffic{
		"eth0": {Iface: "eth0", RXBytes: 3000, TXBytes: 900},
	}
	rates := DiffTraffic(prev, cur, 2)
	r, ok := rates["eth0"]
	if !ok {
		t.Fatalf("eth0 missing: %+v", rates)
	}
	if r.Iface != "eth0" {
		t.Errorf("Iface = %q, want eth0", r.Iface)
	}
	if r.RXBps != 1000 || r.TXBps != 200 {
		t.Errorf("rates = %+v, want rx=1000 tx=200 (bytes/sec)", r)
	}
}

func TestDiffTrafficWrapAround(t *testing.T) {
	prev := map[string]IFTraffic{
		"eth0": {Iface: "eth0", RXBytes: 5000, TXBytes: 5000},
	}
	cur := map[string]IFTraffic{
		"eth0": {Iface: "eth0", RXBytes: 100, TXBytes: 100},
	}
	rates := DiffTraffic(prev, cur, 1)
	r, ok := rates["eth0"]
	if !ok {
		t.Fatalf("eth0 missing: %+v", rates)
	}
	if r.RXBps != 0 || r.TXBps != 0 {
		t.Errorf("wrap-around rates = %+v, want 0/0 (never negative)", r)
	}
}

func TestDiffTrafficZeroElapsed(t *testing.T) {
	prev := map[string]IFTraffic{"eth0": {RXBytes: 1000}}
	cur := map[string]IFTraffic{"eth0": {RXBytes: 3000}}
	if m := DiffTraffic(prev, cur, 0); m == nil || len(m) != 0 {
		t.Errorf("elapsed=0 must return empty map, got: %+v", m)
	}
	if m := DiffTraffic(prev, cur, -1); m == nil || len(m) != 0 {
		t.Errorf("negative elapsed must return empty map, got: %+v", m)
	}
	if m := DiffTraffic(prev, cur, math.NaN()); m == nil || len(m) != 0 {
		t.Errorf("NaN elapsed must return empty map, got: %+v", m)
	}
}
