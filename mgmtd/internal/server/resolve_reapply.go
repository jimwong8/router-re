package server

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/firewall"
	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
	"github.com/jimwong/router-re/mgmtd/internal/qos"
)

// 动态前缀变化时的自动重下发（看守器回调）。
//
// 背景：识别层看守器只负责「发现候选地址变了」；本文件负责「变了之后把含模式的
// 策略按当前真实地址重新展开下发」。只处理真正含模式表达式的规则——纯字面规则
// 在内核里本来就对，不动它们（避免每次地址变化都全量重下发造成路由抖动）。

var (
	resolveReapplyCount   atomic.Int64
	resolveReapplyLastAt  atomic.Int64
	resolveReapplyLastErr atomic.Value // string，可能为空
)

// reapplyResolvedPolicies 候选指纹变化时调用：分别尝试重下发防火墙、终端限速、
// 策略路由中含模式的规则。任一子系统失败只记录 last_error，不影响其他子系统
// （前缀变化谁都不该被连坐）。panic 兜底：看守 goroutine 不能死。
func (s *Server) reapplyResolvedPolicies() {
	defer func() {
		if r := recover(); r != nil {
			resolveReapplyLastErr.Store(fmt.Sprintf("重下发 panic: %v", r))
		}
	}()
	var errs []string
	if err := s.reapplyFirewallPatterns(); err != nil {
		errs = append(errs, "防火墙: "+err.Error())
	}
	if err := s.reapplyQoSPatterns(); err != nil {
		errs = append(errs, "终端限速: "+err.Error())
	}
	if err := s.reapplyPolicyPatterns(); err != nil {
		errs = append(errs, "策略路由: "+err.Error())
	}
	resolveReapplyCount.Add(1)
	resolveReapplyLastAt.Store(time.Now().Unix())
	resolveReapplyLastErr.Store(strings.Join(errs, "; "))
}

// reapplyFirewallPatterns 前缀变化时按当前真实地址重新展开含模式的防火墙规则并下发。
// 读规则走 defaultFirewallRulesForApply（系统既有的下发源，与各体检/应用路径同口径），不在这里另写一份读法。
func (s *Server) reapplyFirewallPatterns() error {
	rules := s.defaultFirewallRulesForApply()
	hasPattern := false
	for _, r := range rules {
		if IsPatternExpr(r.Src) || IsPatternExpr(r.Dst) {
			hasPattern = true
			break
		}
	}
	if !hasPattern {
		return nil
	}
	expanded, _ := expandFirewallPatterns(rules, s.resolveAddrs)
	return firewall.ApplyGroups(expanded, s.loadGroups())
}

func (s *Server) reapplyQoSPatterns() error {
	// device 在 SET 时落盘（client_limits.device）；老存量没有这个键 → 跳过，
	// 绝不猜设备（猜错会在错误接口上建 HTB 树）。
	dev, _ := s.store.Get("qos", "client_limits.device")
	dev = strings.TrimSpace(dev)
	if dev == "" {
		return nil
	}
	limits := s.clientLimitsFromStore()
	if len(limits) == 0 {
		return nil
	}
	hasPattern := false
	for _, l := range limits {
		v := l.Selector
		if _, rest, ok := strings.Cut(v, ":"); ok {
			v = rest
		}
		if IsPatternExpr(v) {
			hasPattern = true
			break
		}
	}
	if !hasPattern {
		return nil
	}
	s.htbMu.Lock()
	defer s.htbMu.Unlock()
	expandedGroups, err := qos.ExpandLimits(limits, s.loadGroups())
	if err != nil {
		return err
	}
	expanded, _ := expandClientLimitPatterns(expandedGroups, s.resolveAddrs)
	r := execx.DefaultRunner{}
	if len(expanded) == 0 {
		// 模式全部解析为空：旧的具体规则必须撤掉，而不是留着旧前缀继续限速。
		if _, err := r.Run("nft", "delete", "table", "inet", "router_client_qos"); err != nil {
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, "no such") && !strings.Contains(msg, "does not exist") && !strings.Contains(msg, "no such table") {
				return fmt.Errorf("nft delete table: %w", err)
			}
		}
		_, err := qos.RemoveClientClassesAndMaybeRoot(r, dev)
		return err
	}
	return qos.ApplyClientLimits(r, expanded, dev)
}

func (s *Server) reapplyPolicyPatterns() error {
	stored, err := s.loadPolicyRules()
	if err != nil {
		return err
	}
	hasPattern := false
	for _, r := range stored {
		for _, side := range []string{r.From, r.To} {
			for _, lit := range strings.Split(side, ",") {
				lit = strings.TrimSpace(lit)
				if lit != "" && IsPatternExpr(lit) && !strings.HasPrefix(lit, policyroute.RefPrefix) {
					hasPattern = true
				}
			}
		}
	}
	if !hasPattern {
		return nil
	}
	_, resolved, _, err := s.stagePolicyRules(stored)
	if err != nil {
		return err
	}
	ifaces, err := s.mergePolicyTableIfaces(nil)
	if err != nil {
		return err
	}
	_, err = s.applyPolicyRules(resolved, storedPolicyScope(stored), ifaces)
	return err
}
