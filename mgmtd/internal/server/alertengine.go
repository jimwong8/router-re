package server

// 告警引擎核心：周期取样 → 逐条比对规则 → 持续超阈值且过冷却后 firing 落盘。
//
// 指标来源（均为本机真实数据源，取不到就进 skipped，绝不当 0 值通过）：
//   - cpu：stats.Collect() 的 CPUPercent（/proc/stat 两次采样差值）
//   - mem：stats.Collect() 的 MemUsedMB/MemTotalMB → 已用百分比
//   - disk：syscall.Statfs("/") 的根文件系统已用百分比
//   - if_down：/sys/class/net 下非 lo 接口 operstate != up 的个数
//   - cert_expiry / wan_loss：无采集源 → skipped 并注明原因

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/alerting"
	"github.com/jimwong/router-re/mgmtd/internal/stats"
)

var alertEngineRunning atomic.Bool

const (
	alertFiredSection = "alerting"
	alertFiredKey     = "alerting_fired"
	alertCooldownSec  = 600 // 同规则两次 firing 最小间隔（10 分钟）
	alertTickInterval = 30 * time.Second
	alertMaxFired     = 200
)

// firedEvent 是一条已触发（落盘）的告警事件。
type firedEvent struct {
	RuleID   string  `json:"rule_id"`
	Metric   string  `json:"metric"`
	Value    float64 `json:"value"`
	At       int64   `json:"at"`
	Severity string  `json:"severity"`
}

// skippedEntry 是一条本轮被跳过的规则及原因（指标取不到等）。
type skippedEntry struct {
	RuleID string `json:"rule_id"`
	Reason string `json:"reason"`
}

// engineStatusResp 是 status/eval 的返回结构。
type engineStatusResp struct {
	Running    bool           `json:"running"`
	RulesTotal int            `json:"rules_total"`
	LastEvalAt int64          `json:"last_eval_at"`
	Fired      []firedEvent   `json:"fired"`
	Skipped    []skippedEntry `json:"skipped"`
}

// metricReading 是一次取样的某个指标读数；OK=false 时 Reason 说明取不到的原因。
type metricReading struct {
	Value  float64
	OK     bool
	Reason string
}

// collectEngineMetrics 拉一次本机指标。cpu/mem 来自同一次 stats.Collect。
func collectEngineMetrics() map[string]metricReading {
	out := map[string]metricReading{}
	if smp, err := stats.Collect(); err != nil {
		out["cpu"] = metricReading{OK: false, Reason: "cpu 指标采集失败: " + sanitizeErrText(err.Error())}
		out["mem"] = metricReading{OK: false, Reason: "mem 指标采集失败: " + sanitizeErrText(err.Error())}
	} else {
		out["cpu"] = metricReading{Value: smp.CPUPercent, OK: true}
		if smp.MemTotalMB > 0 {
			out["mem"] = metricReading{Value: float64(smp.MemUsedMB) / float64(smp.MemTotalMB) * 100, OK: true}
		} else {
			out["mem"] = metricReading{OK: false, Reason: "mem 总量为 0，无法计算已用百分比"}
		}
	}
	out["disk"] = readDiskPercent("/")
	out["if_down"] = readIfDownCount()
	out["cert_expiry"] = metricReading{OK: false, Reason: "cert_expiry 暂无采集源（证书到期未接入）"}
	out["wan_loss"] = metricReading{OK: false, Reason: "wan_loss 暂无采集源（出口丢包未接入）"}
	return out
}

func readDiskPercent(path string) metricReading {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return metricReading{OK: false, Reason: "disk 指标采集失败: " + sanitizeErrText(err.Error())}
	}
	total := st.Blocks * uint64(st.Bsize)
	avail := st.Bavail * uint64(st.Bsize)
	if total == 0 {
		return metricReading{OK: false, Reason: "disk 总量为 0"}
	}
	return metricReading{Value: float64(total-avail) / float64(total) * 100, OK: true}
}

func readIfDownCount() metricReading {
	ents, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return metricReading{OK: false, Reason: "if_down 指标采集失败: " + sanitizeErrText(err.Error())}
	}
	down := 0
	for _, e := range ents {
		name := e.Name()
		if name == "lo" {
			continue
		}
		b, err := os.ReadFile("/sys/class/net/" + name + "/operstate")
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(b)) != "up" {
			down++
		}
	}
	return metricReading{Value: float64(down), OK: true}
}

// alertEngineState 是引擎进程内状态：持续时间计时、冷却计时、最近一轮结果。
type alertEngineState struct {
	mu          sync.Mutex
	started     bool
	pending     map[string]int64 // ruleID -> 首次持续命中时间（unix 秒）
	lastFired   map[string]int64 // ruleID -> 上次 firing 时间（unix 秒）
	lastEvalAt  int64
	lastSkipped []skippedEntry
}

var alertEvalEngine = &alertEngineState{
	pending:   map[string]int64{},
	lastFired: map[string]int64{},
}

// ensureAlertEngineStarted 进程内只起一个 30s ticker（绑第一个注册的 Server）。
func (s *Server) ensureAlertEngineStarted() {
	alertEvalEngine.mu.Lock()
	if alertEvalEngine.started {
		alertEvalEngine.mu.Unlock()
		return
	}
	alertEvalEngine.started = true
	alertEvalEngine.mu.Unlock()
	alertEngineRunning.Store(true)
	go func(srv *Server) {
		t := time.NewTicker(alertTickInterval)
		defer t.Stop()
		for range t.C {
			_, _ = srv.engineTick(time.Now())
		}
	}(s)
}

// loadFiredEvents 读已落盘的 firing 历史（新在前，不超过 alertMaxFired）。
func (s *Server) loadFiredEvents() ([]firedEvent, error) {
	raw, err := s.store.Get(alertFiredSection, alertFiredKey)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return []firedEvent{}, nil
	}
	var evs []firedEvent
	if err := json.Unmarshal([]byte(raw), &evs); err != nil {
		return nil, err
	}
	if evs == nil {
		evs = []firedEvent{}
	}
	return evs, nil
}

// saveFiredEvents 落盘（回读校验条数）。
func (s *Server) saveFiredEvents(evs []firedEvent) error {
	if len(evs) > alertMaxFired {
		evs = evs[:alertMaxFired]
	}
	b, err := json.Marshal(evs)
	if err != nil {
		return err
	}
	if err := s.store.Set(alertFiredSection, alertFiredKey, string(b)); err != nil {
		return err
	}
	got, err := s.loadFiredEvents()
	if err != nil {
		return fmt.Errorf("readback failed: %w", err)
	}
	if len(got) != len(evs) {
		return fmt.Errorf("readback mismatch: want %d got %d", len(evs), len(got))
	}
	return nil
}

// evalAlertRules 对一批规则用给定读数跑一轮。返回本轮新 firing 与 skipped。
// now 为 unix 秒（便于测试注入时间）。
func (s *Server) evalAlertRules(rules []alertRule, metrics map[string]metricReading, now int64) (newFired []firedEvent, skipped []skippedEntry, err error) {
	skipped = []skippedEntry{}
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		m, ok := metrics[r.Metric]
		if !ok {
			skipped = append(skipped, skippedEntry{RuleID: r.ID, Reason: "未知指标来源: " + r.Metric})
			continue
		}
		if !m.OK {
			skipped = append(skipped, skippedEntry{RuleID: r.ID, Reason: m.Reason})
			alertEvalEngine.mu.Lock()
			delete(alertEvalEngine.pending, r.ID)
			alertEvalEngine.mu.Unlock()
			continue
		}
		if !alerting.Compare(r.Op, m.Value, r.Threshold) {
			alertEvalEngine.mu.Lock()
			delete(alertEvalEngine.pending, r.ID)
			alertEvalEngine.mu.Unlock()
			continue
		}
		// 命中：进入/继续持续计时。
		alertEvalEngine.mu.Lock()
		first, seen := alertEvalEngine.pending[r.ID]
		if !seen {
			alertEvalEngine.pending[r.ID] = now
			first = now
		}
		durOK := now-first >= int64(r.DurationSec)
		inCooldown := false
		if last, ok := alertEvalEngine.lastFired[r.ID]; ok && now-last < alertCooldownSec {
			inCooldown = true
		}
		alertEvalEngine.mu.Unlock()
		if !durOK || inCooldown {
			continue
		}
		ev := firedEvent{RuleID: r.ID, Metric: r.Metric, Value: m.Value, At: now, Severity: r.Severity}
		newFired = append(newFired, ev)
		alertEvalEngine.mu.Lock()
		alertEvalEngine.lastFired[r.ID] = now
		alertEvalEngine.mu.Unlock()
	}
	if len(newFired) > 0 {
		hist, lerr := s.loadFiredEvents()
		if lerr != nil {
			return newFired, skipped, lerr
		}
		merged := append(append([]firedEvent{}, newFired...), hist...)
		sort.SliceStable(merged, func(i, j int) bool { return merged[i].At > merged[j].At })
		if serr := s.saveFiredEvents(merged); serr != nil {
			return newFired, skipped, serr
		}
	}
	return newFired, skipped, nil
}

// engineTick 跑一轮：读规则 → 拉指标 → 比对 → 更新状态。
func (s *Server) engineTick(now time.Time) (engineStatusResp, error) {
	alertRulesMu.Lock()
	rules, err := s.loadAlertRules()
	alertRulesMu.Unlock()
	if err != nil {
		return engineStatusResp{}, err
	}
	metrics := collectEngineMetrics()
	_, skipped, err := s.evalAlertRules(rules, metrics, now.Unix())
	alertEvalEngine.mu.Lock()
	alertEvalEngine.lastEvalAt = now.Unix()
	alertEvalEngine.lastSkipped = skipped
	alertEvalEngine.mu.Unlock()
	if skipped == nil {
		skipped = []skippedEntry{}
	}
	fired, lerr := s.loadFiredEvents()
	if lerr != nil && err == nil {
		err = lerr
	}
	if fired == nil {
		fired = []firedEvent{}
	}
	resp := engineStatusResp{
		Running:    alertEngineRunning.Load(),
		RulesTotal: len(rules),
		LastEvalAt: now.Unix(),
		Fired:      fired,
		Skipped:    skipped,
	}
	return resp, err
}

// engineSnapshot 不跑 tick，直接组装当前状态（供 GET status）。
func (s *Server) engineSnapshot() (engineStatusResp, error) {
	alertRulesMu.Lock()
	rules, err := s.loadAlertRules()
	alertRulesMu.Unlock()
	if err != nil {
		return engineStatusResp{}, err
	}
	fired, err := s.loadFiredEvents()
	if err != nil {
		return engineStatusResp{}, err
	}
	if fired == nil {
		fired = []firedEvent{}
	}
	alertEvalEngine.mu.Lock()
	lastEval := alertEvalEngine.lastEvalAt
	skipped := append([]skippedEntry{}, alertEvalEngine.lastSkipped...)
	alertEvalEngine.mu.Unlock()
	if skipped == nil {
		skipped = []skippedEntry{}
	}
	return engineStatusResp{
		Running:    alertEngineRunning.Load(),
		RulesTotal: len(rules),
		LastEvalAt: lastEval,
		Fired:      fired,
		Skipped:    skipped,
	}, nil
}
