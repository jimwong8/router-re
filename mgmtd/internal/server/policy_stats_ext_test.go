package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
)

// statsRunner：`ip -j rule show` 返回 live，`ip -j -s rule` 返回 counted。
type statsRunner struct{ counted string }

func (r *statsRunner) Run(name string, args ...string) (string, error) {
	// 注意参数个数：ReadIPRuleStats 内部是 Run("ip", "-j", "-s", "rule")，
	// 也就是 args = ["-j","-s","rule"] 共 3 个。这里写成 4 会让所有调用
	// 落到默认分支返回 "[]"，于是每条规则 Present 恒为 false，测试看起来
	// 是「实现不读计数」，实际是替身没喂数据。
	if name == "ip" && len(args) == 3 && args[0] == "-j" && args[1] == "-s" && args[2] == "rule" {
		return r.counted, nil
	}
	return "[]", nil
}

func (r *statsRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

// 落盘形态与 policyroute.Rule 一致（from/to/table）——统一后的真实结构。
const statsRulesJSON = `[
 {"id":1,"priority":100,"from":"192.168.10.0/24","table":100,"enabled":true},
 {"id":2,"priority":200,"from":"192.168.10.128/25","table":200,"enabled":true},
 {"id":3,"priority":300,"to":"8.8.8.8","table":103,"enabled":true}
]`

func newStatsServer(t *testing.T, counted string) *Server {
	t.Helper()
	st := config.NewMockStore()
	if err := st.Set("policyroute", "rules", statsRulesJSON); err != nil {
		t.Fatalf("seed store: %v", err)
	}
	return &Server{store: st, aclApplier: &statsRunner{counted: counted}}
}

func TestPolicyStatsReportsNoCounterAsUnreadable(t *testing.T) {
	// 真机形态：规则存在，但没带 counter → -j -s 里没有 packets/bytes。
	// 注意 priority 200 必须出现在 live 里、但不带 packets/bytes：
	// 这条用例测的是「规则已下发但没有计数器」，若 live 里干脆没有 200，
	// 实现会如实报「内核里没有这条规则」，理由就不对了。
	live := `[{"priority":0,"src":"all","table":"local"},
{"priority":100,"src":"192.168.10.0/24","table":100},
{"priority":200,"src":"192.168.10.128/25","table":200},
{"priority":300,"src":"all","dst":"8.8.8.8","table":103}]`
	s := newStatsServer(t, live)
	rr := httptest.NewRecorder()
	s.handlePolicyStats(rr, httptest.NewRequest("GET", "/api/v1/policyroute/stats", nil))
	if rr.Code != 200 {
		t.Fatalf("code %d: %s", rr.Code, rr.Body.String())
	}
	var body struct {
		StatsReadable bool `json:"stats_readable"`
		Hits          []struct {
			Priority int    `json:"priority"`
			Present  bool   `json:"present"`
			Evidence string `json:"evidence"`
		} `json:"hits"`
		Overlaps []map[string]interface{} `json:"overlaps"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v\n%s", err, rr.Body.String())
	}
	if body.StatsReadable {
		t.Fatal("没 counter 时 stats_readable 必须为 false")
	}
	if len(body.Hits) != 3 {
		t.Fatalf("want 3 hits, got %d", len(body.Hits))
	}
	for _, h := range body.Hits {
		if h.Present {
			t.Fatalf("规则 %d 不该 present", h.Priority)
		}
		if !strings.Contains(h.Evidence, "counter") {
			t.Fatalf("规则 %d 缺原因：%q", h.Priority, h.Evidence)
		}
	}
	// 规则 #1 (/24) 与 #2 (/25) 重叠且 table 不同 → 必须报。
	// 但总数不止 1：规则 #3（from 任意、to 8.8.8.8）与前两条在 from/to
	// 两个维度各重叠一次，DetectOverlaps 会如实各报一条。
	// 断言锁「必须包含 #0↔#1 的 from 冲突」，不锁总数。
	if len(body.Overlaps) == 0 {
		t.Fatalf("有重叠的规则集必须报出警告")
	}
	foundCore := false
	for _, w := range body.Overlaps {
		if w["rule"] == float64(0) && w["peer"] == float64(1) && w["field"] == "from" {
			foundCore = true
		}
	}
	if !foundCore {
		t.Fatalf("必须报出规则 #1 与 #2 的 from 冲突，实际：%v", body.Overlaps)
	}
}

func TestPolicyStatsReportsRealCounters(t *testing.T) {
	live := `[{"priority":0,"src":"all","table":"local"},
{"priority":100,"src":"192.168.10.0/24","table":100,"packets":900,"bytes":90000},
{"priority":200,"src":"192.168.10.128/25","table":200,"packets":12,"bytes":1200},
{"priority":300,"src":"all","dst":"8.8.8.8","table":103,"packets":3,"bytes":300}]`
	s := newStatsServer(t, live)
	rr := httptest.NewRecorder()
	s.handlePolicyStats(rr, httptest.NewRequest("GET", "/api/v1/policyroute/stats", nil))
	var body struct {
		StatsReadable bool `json:"stats_readable"`
		Hits          []struct {
			Priority int    `json:"priority"`
			Present  bool   `json:"present"`
			Packets  uint64 `json:"packets"`
			Bytes    uint64 `json:"bytes"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.StatsReadable {
		t.Fatal("有 counter 时 stats_readable 必须为 true")
	}
	want := map[int]uint64{100: 900, 200: 12, 300: 3}
	for _, h := range body.Hits {
		if !h.Present || h.Packets != want[h.Priority] {
			t.Fatalf("规则 %d 计数不对：%+v", h.Priority, h)
		}
	}
}

func TestPolicyOverlapsEndpoint(t *testing.T) {
	s := newStatsServer(t, "[]")
	rr := httptest.NewRecorder()
	s.handlePolicyRuleWarnings(rr, httptest.NewRequest("GET", "/api/v1/policyroute/overlaps", nil))
	var body struct {
		Warnings []struct {
			Rule    int    `json:"rule"`
			Peer    int    `json:"peer"`
			Message string `json:"message"`
		} `json:"warnings"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// 规则集是 100(192.168.10.0/24→100) / 200(192.168.10.128/25→200) / 300(any→8.8.8.8→103)。
	// 实际会报多条：前两条 from 重叠（/24 ⊃ /25）是核心冲突；规则 300 的
	// from=any 与两条都重叠、to 又被前两条覆盖，所以还会各报一条。
	// 断言只锁「必须包含 #0 与 #1 的 from 冲突」，不锁总数——总数由
	// DetectOverlaps 的语义决定，写死 1 会在实现如实报出 300 相关冲突时假失败
	// （sa-1 最初就写了 `Count==1`，跑起来是 5 条）。
	if body.Count == 0 {
		t.Fatalf("有重叠的规则集必须报出警告，得到 %+v", body)
	}
	foundCore := false
	for _, w := range body.Warnings {
		if w.Rule == 0 && w.Peer == 1 {
			foundCore = true
		}
	}
	if !foundCore {
		t.Fatalf("必须报出规则 #1 与 #2 的冲突，实际：%+v", body.Warnings)
	}
}
