package server

import (
	"log"
	"sync"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/system"
	"github.com/jimwong/router-re/mgmtd/internal/wanaccess"
)

// wanErrorIPSupervisor 盯着 PPPoE 拨到的地址，落在用户配置的"错误网段"里
// 就断开重拨。
//
// 为什么需要它：pppd 带 persist，链路层断了会自己重连，但它认为"拿到地址
// 就是成功"。有些地区运营商会分配内网段（100.64/10、10/8 之类），pppd 显示
// connected、路由也装上了，实际出不去——或者端口映射全废。这种状态 pppd
// 自己永远发现不了，只能由上层按地址判定。
//
// 反过来的风险同样要防：中国移动的 CGN 常常给 10.248.x.x，运营商 NAT 之后
// 出口是正常公网，这时重拨只会让线路反复掉线。所以网段完全由用户配置，
// 默认为空 = 不检测，且在达到重拨上限后停下来而不是一直跳。
type erripState struct {
	mu       sync.Mutex
	attempts map[string]int       // iface -> 连续重拨次数
	lastAt   map[string]time.Time // iface -> 上次重拨时间
	// lastBadIP 记录触发重拨的地址，用于"同一个坏地址只重拨 maxRetry 次"。
	lastBadIP map[string]string
}

func newErrIPState() *erripState {
	return &erripState{
		attempts:  map[string]int{},
		lastAt:    map[string]time.Time{},
		lastBadIP: map[string]string{},
	}
}

const (
	errIPCheckInterval = 20 * time.Second
	// 两次重拨之间至少隔这么久。pppd 重拨本身要几秒，太密会把线路
	// 打成振荡，也让运营商侧看成异常行为。
	errIPCooldown = 45 * time.Second
)

func (s *Server) wanErrorIPLoop() {
	if s.errip == nil {
		s.errip = newErrIPState()
	}
	ticker := time.NewTicker(errIPCheckInterval)
	defer ticker.Stop()
	for range ticker.C {
		s.checkErrorIPs()
	}
}

func (s *Server) checkErrorIPs() {
	for _, iface := range s.wanManagedIfaces() {
		spec := s.wanAccessSpec(iface)
		if spec.Type != wanaccess.TypePPPoE || len(spec.ErrorIPRanges) == 0 {
			// 该接口没开启错误 IP 检测，顺手清掉残留计数，
			// 免得用户关掉再打开时继承了旧的重拨次数。
			s.clearErrIPState(iface)
			continue
		}
		// 停用的线路跳过：没拨号就不该有"拨到错误 IP"，而且这条线
		// 下面还会 Dial，对停用线路重拨等于用户点了停用却还在拨。
		if !isLineEnabled(spec) {
			s.clearErrIPState(iface)
			continue
		}
		st := wanaccess.StatusOf(iface)
		if !st.Running || st.IP == "" {
			continue
		}
		rng, bad := wanaccess.MatchErrorIP(st.IP, spec.ErrorIPRanges)
		if !bad {
			s.clearErrIPState(iface)
			continue
		}

		maxRetry := spec.ErrorIPMaxRetry
		if maxRetry <= 0 {
			// 0 = 不限次数，和 iKuai 的行为对齐。
			// 早先这里是默认 5 次，等于我们比原厂更早放弃重拨——
			// 用户从 iKuai 迁过来会觉得"怎么不重拨了"。
			maxRetry = 0
		}

		s.errip.mu.Lock()
		// 计数只在"拨到好地址"时清零（见上面的 !bad 分支）。
		//
		// 一度写成"IP 变了就重新计数"，实测立刻暴露问题：运营商在同一网段
		// 里换地址（10.248.130.77 → 10.248.172.33），每次都是新一轮，
		// maxRetry 形同虚设，线路会一直重拨下去。判断依据必须是"是否还在
		// 错误网段"，不是"地址有没有变"。
		s.errip.lastBadIP[iface] = st.IP
		attempts := s.errip.attempts[iface]
		last := s.errip.lastAt[iface]
		// maxRetry == 0 表示不限次数。注意不能直接写 `attempts >= maxRetry`——
		// 那样 0 会变成"一次都不允许"，比设上限还糟。
		if maxRetry > 0 && attempts >= maxRetry {
			s.errip.mu.Unlock()
			// 只在到达上限的那一刻说一次，不然每 20 秒刷一条
			if attempts == maxRetry {
				log.Printf("wan errip: %s 连续 %d 次拨到 %s（命中 %s），已达上限，停止自动重拨",
					iface, attempts, st.IP, rng)
				s.errip.mu.Lock()
				s.errip.attempts[iface] = maxRetry + 1 // 只报一次
				s.errip.mu.Unlock()
			}
			continue
		}
		if time.Since(last) < errIPCooldown {
			s.errip.mu.Unlock()
			continue
		}
		s.errip.attempts[iface] = attempts + 1
		s.errip.lastAt[iface] = time.Now()
		s.errip.mu.Unlock()

		log.Printf("wan errip: %s 拨到 %s 命中错误网段 %s，第 %d/%d 次重拨",
			iface, st.IP, rng, attempts+1, maxRetry)
		if err := wanaccess.Hangup(iface); err != nil {
			log.Printf("wan errip: %s 断开失败: %v", iface, err)
			continue
		}
		// 等一下让 pppd 把接口真正收掉，再拉起
		time.Sleep(2 * time.Second)
		if err := wanaccess.Dial(iface); err != nil {
			log.Printf("wan errip: %s 重拨失败: %v", iface, err)
		}
	}
}

func (s *Server) clearErrIPState(iface string) {
	s.errip.mu.Lock()
	defer s.errip.mu.Unlock()
	delete(s.errip.attempts, iface)
	delete(s.errip.lastAt, iface)
	delete(s.errip.lastBadIP, iface)
}

// wanManagedIfaces 返回需要巡检的接口：物理上存在、且确实存过接入配置的那些。
//
// config.Store 只能按 (section, option) 单点读写，没有枚举能力，所以走
// 接口列表再逐个查配置——和 handleListWANAccess 同一套口径，避免两处
// 对"哪些接口归 WAN 管"的判断分叉。
func (s *Server) wanManagedIfaces() []string {
	var out []string
	for _, it := range system.GetInterfaces() {
		if skipWANIface(it.Name) {
			continue
		}
		if raw, _ := s.store.Get(wanAccessSection, it.Name); raw != "" {
			out = append(out, it.Name)
		}
	}
	return out
}
