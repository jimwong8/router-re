package ipsec

import (
	"strings"
	"testing"
)

const sample = `hub-tunnel: #12, ESTABLISHED, IKEv2, 3f2a..._i* 9c1b..._r
  local  '1.2.3.4' @ 1.2.3.4[500]
  remote '5.6.7.8' @ 5.6.7.8[500]
  established 1234s ago, rekeying in 987s
  hub-child: #11, reqid 1, INSTALLED, TUNNEL, ESP:...
    local  0.0.0.0/0
    remote 10.0.0.0/24
    in  1.2 MiB, 3456 packets
    out 7.8 KiB, 90 packets
`

func TestParseSwanctlSAs(t *testing.T) {
	sas, err := ParseSwanctlSAs(sample)
	if err != nil { t.Fatal(err) }
	if len(sas) != 1 { t.Fatalf("len=%d", len(sas)) }
	if sas[0].LocalAddr != "1.2.3.4" { t.Fatalf("local=%s", sas[0].LocalAddr) }
	if sas[0].RemoteAddr != "5.6.7.8" { t.Fatalf("remote=%s", sas[0].RemoteAddr) }
	if len(sas[0].ChildSAs) != 1 { t.Fatalf("children=%d", len(sas[0].ChildSAs)) }
	c := sas[0].ChildSAs[0]
	if c.BytesIn != 1258291 { t.Fatalf("bytesin=%d", c.BytesIn) }
	if len(c.LocalTS) == 0 || c.LocalTS[0] != "0.0.0.0/0" { t.Fatalf("localts=%v", c.LocalTS) }
	if len(c.RemoteTS) == 0 || c.RemoteTS[0] != "10.0.0.0/24" { t.Fatalf("remotets=%v", c.RemoteTS) }
}

func TestEmpty(t *testing.T) {
	sas, err := ParseSwanctlSAs("")
	if err != nil { t.Fatal(err) }
	if len(sas) != 0 { t.Fatalf("len=%d", len(sas)) }
}

func TestGarbage(t *testing.T) {
	_, err := ParseSwanctlSAs("foo bar baz")
	if err == nil { t.Fatal("expected error") }
}

func TestExplainSA(t *testing.T) {
	sas, _ := ParseSwanctlSAs(sample)
	s := ExplainSA(sas[0])
	if !strings.Contains(s, "已建立") { t.Fatalf("no 已建立: %s", s) }
}

func TestSummarize(t *testing.T) {
	sas, _ := ParseSwanctlSAs(sample)
	// make 2 SAs by duplicating
	sas2 := append([]SA{}, sas...)
	sas2 = append(sas2, sas[0])
	sum := Summarize(sas2)
	if !strings.Contains(sum, "2 条 IKE SA") { t.Fatalf("sum=%s", sum) }
}
