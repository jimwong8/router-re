package ipsec

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type ChildSA struct {
	Name       string   `json:"name"`
	State      string   `json:"state"`
	LocalTS    []string `json:"local_ts"`
	RemoteTS   []string `json:"remote_ts"`
	BytesIn    uint64   `json:"bytes_in"`
	BytesOut   uint64   `json:"bytes_out"`
	PacketsIn  uint64   `json:"packets_in"`
	PacketsOut uint64   `json:"packets_out"`
}

type SA struct {
	Name          string    `json:"name"`
	UniqueID      string    `json:"unique_id"`
	State         string    `json:"state"`
	LocalAddr     string    `json:"local_addr"`
	RemoteAddr    string    `json:"remote_addr"`
	ChildSAs      []ChildSA `json:"child_sas"`
	EstablishedAt string    `json:"established_at,omitempty"`
}

var ikeSARe = regexp.MustCompile(`^(\S+):\s*#(\d+),\s*(\w+),`)

func unitToBytes(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	parts := strings.Fields(s)
	if len(parts) < 2 {
		return 0, fmt.Errorf("bad unit %q", s)
	}
	val, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0, err
	}
	mult := map[string]float64{"B": 1, "KiB": 1024, "MiB": 1024 * 1024, "GiB": 1024 * 1024 * 1024, "TiB": 1024 * 1024 * 1024 * 1024}
	m, ok := mult[parts[1]]
	if !ok {
		return 0, fmt.Errorf("unknown unit %s", parts[1])
	}
	return uint64(val * m), nil
}

func ParseSwanctlSAs(text string) ([]SA, error) {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	var sas []SA
	var cur *SA
	var curChild *ChildSA
	flushChild := func() {
		if cur != nil && curChild != nil {
			cur.ChildSAs = append(cur.ChildSAs, *curChild)
			curChild = nil
		}
	}
	flushSA := func() {
		flushChild()
		if cur != nil {
			sas = append(sas, *cur)
			cur = nil
		}
	}
	for _, raw := range lines {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " 	"))
		_ = indent
		trimmed := strings.TrimSpace(raw)
		if m := ikeSARe.FindStringSubmatch(trimmed); m != nil {
			// top-level SA (indent 0 typically)
			if cur != nil {
				flushSA()
			}
			cur = &SA{Name: m[1], UniqueID: m[2], State: m[3], ChildSAs: []ChildSA{}}
			continue
		}
		if cur == nil {
			continue
		}
		// child SA line: contains reqid
		if strings.Contains(trimmed, "reqid") {
			flushChild()
			// name: #id, ... 
			cname := strings.SplitN(trimmed, ":", 2)[0]
			cstate := ""
			if mm := regexp.MustCompile(`,\s*(\w+),`).FindStringSubmatch(trimmed); len(mm) > 1 {
				cstate = mm[1]
			}
			curChild = &ChildSA{Name: strings.TrimSpace(cname), State: cstate, LocalTS: []string{}, RemoteTS: []string{}}
			continue
		}
		// established seconds
		if strings.HasPrefix(trimmed, "established ") {
			// established 1234s ago
			f := strings.Fields(trimmed)
			if len(f) >= 2 {
				cur.EstablishedAt = strings.TrimSuffix(f[1], "s")
			}
			continue
		}
		// local/remote
		if strings.HasPrefix(trimmed, "local ") || strings.HasPrefix(trimmed, "local\t") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "local"))
			rest = strings.TrimPrefix(rest, " ")
			if curChild == nil {
				// IKE local '1.2.3.4' @ 1.2.3.4[500]
				if strings.Contains(rest, "@") {
					addr := rest
					// extract after @
					at := strings.Index(addr, "@")
					addr = strings.TrimSpace(addr[at+1:])
					addr = strings.TrimSuffix(addr, "[500]")
					// remove port bracket
					if idx := strings.Index(addr, "["); idx >= 0 {
						addr = addr[:idx]
					}
					cur.LocalAddr = addr
				} else {
					// child-ish but no child? ignore
				}
			} else {
				// child local TS line: "local  0.0.0.0/0"
				ts := strings.TrimSpace(rest)
				if ts != "" {
					curChild.LocalTS = append(curChild.LocalTS, ts)
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "remote ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "remote"))
			if curChild == nil {
				if strings.Contains(rest, "@") {
					addr := rest
					at := strings.Index(addr, "@")
					addr = strings.TrimSpace(addr[at+1:])
					if idx := strings.Index(addr, "["); idx >= 0 {
						addr = addr[:idx]
					}
					cur.RemoteAddr = addr
				}
			} else {
				ts := strings.TrimSpace(rest)
				if ts != "" {
					curChild.RemoteTS = append(curChild.RemoteTS, ts)
				}
			}
			continue
		}
		// in/out lines
		if curChild != nil && (strings.HasPrefix(trimmed, "in ") || strings.HasPrefix(trimmed, "in\t")) {
			// in  1.2 MiB, 3456 packets
			parts := strings.SplitN(trimmed, ",", 2)
			b, _ := unitToBytes(strings.TrimSpace(parts[0][len("in"):]))
			curChild.BytesIn = b
			if len(parts) > 1 {
				pf := strings.Fields(parts[1])
				if len(pf) > 0 {
					n, _ := strconv.ParseUint(pf[0], 10, 64)
					curChild.PacketsIn = n
				}
			}
			continue
		}
		if curChild != nil && (strings.HasPrefix(trimmed, "out ") || strings.HasPrefix(trimmed, "out\t")) {
			parts := strings.SplitN(trimmed, ",", 2)
			b, _ := unitToBytes(strings.TrimSpace(parts[0][len("out"):]))
			curChild.BytesOut = b
			if len(parts) > 1 {
				pf := strings.Fields(parts[1])
				if len(pf) > 0 {
					n, _ := strconv.ParseUint(pf[0], 10, 64)
					curChild.PacketsOut = n
				}
			}
			continue
		}
	}
	flushSA()
	// filter empty
	var out []SA
	for _, s := range sas {
		out = append(out, s)
	}
	if len(out) == 0 {
		if strings.TrimSpace(text) == "" {
			return []SA{}, nil
		}
		return nil, fmt.Errorf("未找到 SA 行")
	}
	if strings.TrimSpace(text) == "" {
		return []SA{}, nil
	}
	return out, nil
}

func ExplainSA(s SA) string {
	nchild := len(s.ChildSAs)
	established := s.EstablishedAt
	if established == "" {
		established = "0"
	}
	return fmt.Sprintf("%s 已建立（%s），对端 %s，已运行 %s 秒，子隧道 %d 条", s.Name, s.State, s.RemoteAddr, established, nchild)
}

func Summarize(sas []SA) string {
	established := 0
	abnormal := 0
	for _, s := range sas {
		if s.State == "ESTABLISHED" {
			established++
		} else {
			abnormal++
		}
	}
	return fmt.Sprintf("共 %d 条 IKE SA，其中 %d 条已建立、%d 条异常", len(sas), established, abnormal)
}
// adjust ExplainSA wording if not established
func init() {}
