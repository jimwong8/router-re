package server

import (
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/linkcheck"
	"github.com/jimwong/router-re/mgmtd/internal/wanaccess"
)

// healthBook 是定时重拨的排期，和链路检测的联动计数。
//
// 链路探测本身不在这里——那套（target 管理 + 迟滞状态机）已经由
// internal/linkcheck 和 p18.go 提供了，这里只补两件它没有的事：
//  1. 一个后台循环，按 target 的 interval 自动探测（原来只能手动点）
//  2. target 判定 Down 之后可选地重拨对应接口
type healthBook struct {
	mu      sync.RWMutex
	nextDue map[string]time.Time // target id -> 下次探测时间
	// downRedial 记录因链路 Down 触发的重拨次数，配合冷却防止把线路打抖
	downRedial map[string]int
	lastRedial map[string]time.Time
	// lastCycle 是周期重拨的基准时间
	lastCycle map[string]time.Time
	// firedAt 防同一分钟的定点重拨被重复触发
	firedAt map[string]bool
}

func newHealthBook() *healthBook {
	return &healthBook{
		nextDue:    map[string]time.Time{},
		downRedial: map[string]int{},
		lastRedial: map[string]time.Time{},
		lastCycle:  map[string]time.Time{},
		firedAt:    map[string]bool{},
	}
}

const (
	healthTick     = 10 * time.Second
	linkRedialCool = 180 * time.Second
	linkRedialMax  = 3
)

func (s *Server) wanHealthLoop() {
	if s.health == nil {
		s.health = newHealthBook()
	}
	ticker := time.NewTicker(healthTick)
	defer ticker.Stop()
	for range ticker.C {
		s.tickLinkScheduler()
		s.tickTimingReset()
	}
}

// tickLinkScheduler 让既有的链路检测目标自己转起来。
//
// 原来只有 POST /api/v1/linkcheck/probe 会探一次，状态页上的"在线/离线"
// 只在用户点刷新时才更新——一个监控系统不主动探就没有意义。
func (s *Server) tickLinkScheduler() {
	now := time.Now()
	targets := s.loadLinkCheckTargets()
	if len(targets) == 0 {
		return
	}
	states := s.loadLinkCheckStates()

	for _, tgt := range targets {
		if !tgt.Enabled || tgt.Interval <= 0 {
			continue
		}
		s.health.mu.RLock()
		due := s.health.nextDue[tgt.ID]
		s.health.mu.RUnlock()
		if !due.IsZero() && now.Before(due) {
			continue
		}

		// 把探测绑定到这条 WAN 自己的地址。
		//
		// 不绑的话，多 WAN 时所有探测都走默认路由，其它线路断了也测不出来
		// ——探测打到默认线上当然通。单 WAN 时靠默认路由碰巧是对的，
		// 这正是这个 bug 一直没暴露的原因。
		//
		// 源地址必须用拨号拿到的 IP，不能用配置里的接口名：PPPoE 场景
		// `ping -I net1` 不通，包要从 ppp0 出去（实测 net1 3/3 失败）。
		var ok bool
		var reason string

		st := wanaccess.StatusOf(tgt.Iface)
		if !st.Running {
			// 没拨上号就没有源地址，直接判失败。
			// 不能退回默认路由——那会拿别的线的好结果给这条线背书。
			ok, reason = false, "接口 "+tgt.Iface+" 未运行"
		} else {
			args, err := linkcheck.ProbeArgsOn(tgt, st.IP)
			cmdName := probeCommand(tgt.Kind)
			if err != nil || cmdName == "" {
				log.Printf("linkcheck: 目标 %s(%s) 参数不合法: %v", tgt.Name, tgt.ID, err)
				ok, reason = false, "参数不合法"
			} else {
				out, runErr := (execx.DefaultRunner{}).Run(cmdName, args...)
				ok, reason = linkcheck.ParseProbeOK(tgt, out, runErr)
			}
		}

		prev := states[tgt.ID]
		newState, _ := s.applyLinkCheckProbe(tgt.ID, ok, now.Unix(), tgt)

		s.health.mu.Lock()
		s.health.nextDue[tgt.ID] = now.Add(time.Duration(tgt.Interval) * time.Second)
		if newState.Up {
			// 探测恢复说明线路好了，重拨计数归零，否则下次出问题会接着旧账算
			s.health.downRedial[tgt.ID] = 0
		}
		s.health.mu.Unlock()

		// 只在"刚掉下线"这一刻动作。持续 Down 期间不重复重拨——
		// 上游真断了的话，反复重拨只会让线路振荡。
		if prev.Up && !newState.Up {
			log.Printf("linkcheck: 目标 %s(%s) 判定 DOWN，原因 %s", tgt.Name, tgt.ID, reason)
			if s.linkDownAction() == "redial" && s.isPPPoEIface(tgt.Iface) {
				s.tryLinkRedial(tgt, now)
			}
		} else if !prev.Up && newState.Up {
			log.Printf("linkcheck: 目标 %s(%s) 恢复 UP", tgt.Name, tgt.ID)
		}
	}
}

// 关于 iKuai 的"流量兜底"（monitor_link.sh：全部探测失败后下行 ≥ 50K
// 仍判正常）——这里**故意没有实现**。
//
// 实测过，在 15 秒的探测间隔上不成立：
//
//	net1 完全空闲 15 秒        +10215 字节   ← PPPoE 帧开销 + 广播
//	ppp0 完全空闲 15 秒        +2930 字节
//	一次普通网页请求(ppp0)     +3631 字节    ← 信号比噪声还小
//
// 阈值定 50K 永远达不到（兜底等于没写），定 8K 空闲就满足（等于永不 DOWN）。
// iKuai 那个 50K 是按几分钟的检测周期定的，换到秒级间隔上量级就不对了。
//
// 替代做法是让用户配多个 target 覆盖不同探测手段（icmp / dns / http 各一个），
// 比猜流量阈值可靠。

// linkDownAction 决定链路 Down 后是否自动重拨。
// 默认 log：刚接上的线路可能还在收敛，或者上游只是短暂抖动，
// 贸然重拨会把本来能自愈的连接打断。确认了再打开。
func (s *Server) linkDownAction() string {
	if v := os.Getenv("LINKCHECK_DOWN_ACTION"); v == "redial" {
		return "redial"
	}
	return "log"
}

// tryLinkRedial 在链路 Down 后重拨接口，带冷却和次数上限。
func (s *Server) tryLinkRedial(tgt linkcheck.Target, now time.Time) {
	// 停用的线路不重拨。这句放在计数之前：进不了计数，重新启用后
	// 也不会带着一个已经用掉的 linkRedialMax 名额回来。
	if !isLineEnabled(s.wanAccessSpec(tgt.Iface)) {
		return
	}
	s.health.mu.Lock()
	n := s.health.downRedial[tgt.ID]
	last := s.health.lastRedial[tgt.ID]
	if n >= linkRedialMax {
		s.health.mu.Unlock()
		return
	}
	if !last.IsZero() && now.Sub(last) < linkRedialCool {
		s.health.mu.Unlock()
		return
	}
	s.health.downRedial[tgt.ID] = n + 1
	s.health.lastRedial[tgt.ID] = now
	s.health.mu.Unlock()

	log.Printf("linkcheck: 因目标 %s DOWN，第 %d/%d 次重拨接口 %s", tgt.Name, n+1, linkRedialMax, tgt.Iface)
	if err := s.redial(tgt.Iface); err != nil {
		log.Printf("linkcheck: 重拨 %s 失败: %v", tgt.Iface, err)
	}
}

// tickTimingReset 处理定时/周期重拨。
func (s *Server) tickTimingReset() {
	now := time.Now()
	for _, iface := range s.wanManagedIfaces() {
		spec := s.wanAccessSpec(iface)
		tr := spec.TimingReset
		if spec.Type != wanaccess.TypePPPoE || tr == nil || !tr.Enabled {
			continue
		}
		// 停用的线路不参与定时重拨。不回写 lastCycle/firedAt：重新启用后
		// 就当"刚配好"，从启用那一刻重新起算，而不是立刻补一次过期的重拨。
		if !isLineEnabled(spec) {
			continue
		}

		reason := ""
		if tr.CycleMinutes > 0 {
			s.health.mu.RLock()
			last := s.health.lastCycle[iface]
			s.health.mu.RUnlock()
			if last.IsZero() {
				// 刚配好只记基准，不立刻掉一次线
				s.health.mu.Lock()
				s.health.lastCycle[iface] = now
				s.health.mu.Unlock()
				continue
			}
			if now.Sub(last) >= time.Duration(tr.CycleMinutes)*time.Minute {
				reason = "周期重拨"
			}
		} else if tr.Time != "" {
			hhmm, err := time.Parse("15:04", tr.Time)
			if err != nil || !dayMatched(tr.Days, now) {
				continue
			}
			if now.Hour() != hhmm.Hour() || now.Minute() != hhmm.Minute() {
				continue
			}
			key := iface + "|" + now.Format("2006-01-02") + "|" + tr.Time
			s.health.mu.RLock()
			done := s.health.firedAt[key]
			s.health.mu.RUnlock()
			if done {
				continue
			}
			s.health.mu.Lock()
			s.health.firedAt[key] = true
			s.health.mu.Unlock()
			reason = "定点重拨 " + tr.Time
		}

		if reason == "" {
			continue
		}
		log.Printf("wan reset: %s 触发%s", iface, reason)
		if err := s.redial(iface); err != nil {
			log.Printf("wan reset: %s 重拨失败: %v", iface, err)
		}
		if tr.CycleMinutes > 0 {
			s.health.mu.Lock()
			s.health.lastCycle[iface] = now
			s.health.mu.Unlock()
		}
	}
}

func probeCommand(kind string) string {
	switch kind {
	case "icmp":
		return "ping"
	case "dns":
		return "nslookup"
	case "http":
		return "curl"
	}
	return ""
}

// isPPPoEIface 判断这个接口是不是由本机 PPPoE 拨号提供的。
// 链检目标可能挂在 eth0 这种物理口上，那种接口没有 pppd 可重拨。
func (s *Server) isPPPoEIface(iface string) bool {
	if iface == "" {
		return false
	}
	spec := s.wanAccessSpec(iface)
	return spec.Type == wanaccess.TypePPPoE
}

func dayMatched(days []int, now time.Time) bool {
	if len(days) == 0 {
		return true
	}
	wd := int(now.Weekday())
	if wd == 0 {
		wd = 7
	}
	for _, d := range days {
		if d == wd {
			return true
		}
	}
	return false
}

// redial 断开再拨号。错误 IP、链路 Down、定时重拨三处共用。
//
// 这里是所有自动重拨的唯一收口，停用判断必须放在这：三个调用方将来
// 再加一个，只要还走 redial 就不会把停用的线路拨起来。
func (s *Server) redial(iface string) error {
	if !isLineEnabled(s.wanAccessSpec(iface)) {
		return errLineDisabled
	}
	if err := wanaccess.Hangup(iface); err != nil {
		return err
	}
	time.Sleep(2 * time.Second)
	return wanaccess.Dial(iface)
}

// errLineDisabled 表示线路已停用，自动重拨被拒绝。
var errLineDisabled = errors.New("线路已停用，不重拨")

// tzName 返回设备时区名。
func tzName() string {
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	if z, _ := time.Now().Zone(); z != "" {
		return z
	}
	return "unknown"
}

func utcOffsetMinutes(t time.Time) int {
	_, off := t.Zone()
	return off / 60
}

// linkSummaryForIface 把既有链路检测里属于这个接口的目标聚合成一个结论。
//
// 任一个目标 Up 就算"链路可用"——多目标存在的意义就是某个探测点被屏蔽时
// 还能靠另一个判断。全部 Down 才算坏；一个目标都没有则返回 nil（未检测）。
func (s *Server) linkSummaryForIface(iface string) map[string]interface{} {
	targets := s.loadLinkCheckTargets()
	if len(targets) == 0 {
		return nil
	}
	states := s.loadLinkCheckStates()

	var mine []linkcheck.Target
	for _, t := range targets {
		if t.Iface == iface {
			mine = append(mine, t)
		}
	}
	if len(mine) == 0 {
		return nil
	}

	total, up := 0, 0
	var lastErr, lastChange string
	for _, t := range mine {
		if !t.Enabled {
			continue
		}
		total++
		st := states[t.ID]
		if st.Up {
			up++
		} else {
			if st.LastError != "" {
				lastErr = st.LastError
			}
			if st.Reason != "" {
				lastChange = st.Reason
			}
		}
	}
	if total == 0 {
		return nil
	}
	return map[string]interface{}{
		"ok":          up > 0,
		"up":          up,
		"total":       total,
		"err":         lastErr,
		"last_reason": lastChange,
	}
}
