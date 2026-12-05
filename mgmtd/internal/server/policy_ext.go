package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/behavior"
	"github.com/jimwong/router-re/mgmtd/internal/dnsproxy"
	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/policyroute"
)

const multiLineConfPath = "/etc/dnsmasq.d/rr-multiline.conf"

// ---------- 多线路 DNS ----------

func (s *Server) handleGetMultiLineDNS(w http.ResponseWriter, r *http.Request) {
	var cfg dnsproxy.MultiLineConfig
	if raw, _ := s.store.Get("dns", "multiline"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	rendered, err := dnsproxy.RenderMultiLine(cfg)
	resp := map[string]interface{}{"config": cfg, "rendered": rendered}
	if err != nil {
		resp["render_error"] = err.Error()
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleSetMultiLineDNS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		dnsproxy.MultiLineConfig
		Apply bool `json:"apply"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11120, "json decode fail", err.Error()))
		return
	}
	if err := dnsproxy.ValidateMultiLine(req.MultiLineConfig); err != nil {
		writeJSON(w, 422, errBody(11121, "multiline dns invalid", err.Error()))
		return
	}
	rendered, err := dnsproxy.RenderMultiLine(req.MultiLineConfig)
	if err != nil {
		writeJSON(w, 422, errBody(11122, "render fail", err.Error()))
		return
	}
	b, _ := json.Marshal(req.MultiLineConfig)
	if err := s.store.Set("dns", "multiline", string(b)); err != nil {
		writeJSON(w, 500, errBody(11123, "store fail", err.Error()))
		return
	}
	resp := map[string]interface{}{"config": req.MultiLineConfig, "rendered": rendered, "applied": false}
	if req.Apply {
		ok, detail := s.applyMultiLine(rendered, multiLineConfPath, s.aclApplier)
		resp["applied"] = ok
		resp["status"] = detail
	}
	writeJSON(w, 200, resp)
}

// applyMultiLine 写入 dnsmasq 片段并校验配置。校验或 restart 失败时恢复
// 此前可用的配置，而不是把它删掉导致整个 DNS 分流丢失。
// runner 可注入伪执行器用于单元测试（nil 时使用真实执行器）；path 是
// 要写入的片段路径（生产传 multiLineConfPath，测试可传临时目录）。
func (s *Server) applyMultiLine(conf, path string, runner execx.Runner) (bool, string) {
	if runner == nil {
		runner = execx.DefaultRunner{}
	}
	// 先把当前磁盘上的内容读出来，作为回滚基准。hadOld 为 false 表示此前
	// 没有可用的多线路 DNS 配置，回滚时应该删除文件而不是写回旧内容。
	old, oldErr := os.ReadFile(path)
	hadOld := oldErr == nil

	// restore 把磁盘恢复到 applyMultiLine 被调用前的状态：hadOld 时写回
	// 旧内容，没有旧内容时删除文件（如果还存在的话）。
	restore := func() error {
		if hadOld {
			return os.WriteFile(path, old, 0o600)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}

	if strings.TrimSpace(conf) == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			if rerr := restore(); rerr != nil {
				return false, "删除新配置失败：" + err.Error() + "；恢复旧配置也失败：" + rerr.Error()
			}
			return false, "删除新配置失败：" + err.Error()
		}
	} else {
		if err := writeFileSafe(path, conf); err != nil {
			if rerr := restore(); rerr != nil {
				return false, "写入新配置失败：" + err.Error() + "；恢复旧配置也失败：" + rerr.Error()
			}
			return false, "写入新配置失败：" + err.Error()
		}
	}
	if out, err := runner.Run("dnsmasq", "--test", "--conf-file=/etc/dnsmasq.conf"); err != nil {
		if rerr := restore(); rerr != nil {
			return false, "dnsmasq --test 失败，回滚失败：" + rerr.Error() + "（原始错误：" + strings.TrimSpace(out) + "）"
		}
		return false, "dnsmasq --test 失败，已恢复上一版：" + strings.TrimSpace(out)
	}
	ok, detail := runCommands(runner, [][]string{{"systemctl", "restart", "dnsmasq"}})
	if !ok {
		if rerr := restore(); rerr != nil {
			return false, "dnsmasq restart 失败，回滚失败：" + rerr.Error() + "（原始错误：" + detail + "）"
		}
		return false, "dnsmasq restart 失败，已恢复上一版：" + detail
	}
	return ok, detail
}

// ---------- 域名分流 ----------

func (s *Server) loadDomainRules() []policyroute.DomainRule {
	out := make([]policyroute.DomainRule, 0)
	raw, _ := s.store.Get("policy", "domain_rules")
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Server) handleGetDomainRules(w http.ResponseWriter, r *http.Request) {
	rules := s.loadDomainRules()
	writeJSON(w, 200, map[string]interface{}{"rules": rules, "count": len(rules)})
}

func (s *Server) handleSetDomainRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rules []policyroute.DomainRule `json:"rules"`
		Apply bool                     `json:"apply"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11130, "json decode fail", err.Error()))
		return
	}
	if err := policyroute.ValidateDomainRules(req.Rules); err != nil {
		writeJSON(w, 422, errBody(11131, "domain rules invalid", err.Error()))
		return
	}
	assigned := policyroute.AssignMarks(req.Rules)
	nft, err := policyroute.RenderNft(assigned, nil)
	if err != nil {
		writeJSON(w, 422, errBody(11132, "render nft fail", err.Error()))
		return
	}
	resp := map[string]interface{}{
		"rules":    assigned,
		"dnsmasq":  policyroute.RenderDnsmasqIpset(assigned),
		"nft":      nft,
		"ip_rules": policyroute.RenderIpRules(assigned),
		"applied":  false,
	}
	b, _ := json.Marshal(assigned)

	// "只保存不下发" 是一条真实存在的路径（前端「保存」按钮），必须真的落盘，
	// 否则界面提示"已保存，未下发"、重启后规则消失。
	if !req.Apply {
		if err := s.store.Set("policy", "domain_rules", string(b)); err != nil {
			writeJSON(w, 500, errBody(11133, "store fail", err.Error()))
			return
		}
		resp["saved"] = true
		writeJSON(w, 200, resp)
		return
	}

	runner := s.aclApplier
	if runner == nil {
		runner = execx.DefaultRunner{}
	}
	// failedStep/failedDetail 把每一步的失败原因（含 stderr）汇集起来，
	// 避免 nft 错误只写 stdout 导致 "error": ""，以及 ipset 写入、
	// dnsmasq 重启失败被层层 err == nil 吞掉只剩 applied:false。
	var failedStep, failedDetail string

	script := "table inet rr_dom\n" + strings.ReplaceAll(nft, "table inet rr_dom\n", "")
	if err := writeFileSafe("/etc/nftables.d/rr-domain.nft", script); err != nil {
		failedStep = "写入 nft 片段"
		failedDetail = err.Error()
	} else if out, err := runner.Run("nft", "-f", "/etc/nftables.d/rr-domain.nft"); err != nil {
		failedStep = "nft 应用"
		failedDetail = strings.TrimSpace(out) + " " + err.Error()
	} else if err := writeFileSafe("/etc/dnsmasq.d/rr-domain-ipset.conf", policyroute.RenderDnsmasqIpset(assigned)); err != nil {
		failedStep = "写入 dnsmasq ipset 片段"
		failedDetail = err.Error()
	} else if _, err := runner.Run("systemctl", "restart", "dnsmasq"); err != nil {
		failedStep = "重启 dnsmasq"
		failedDetail = err.Error()
	}

	if failedStep != "" {
		resp["error"] = failedStep + "：" + failedDetail
		resp["applied"] = false
	} else {
		resp["applied"] = true
		// 全部子步骤成功后再持久化，避免"运行态已变更、持久化失败"
		// 回滚成旧配置的不一致状态。
		if err := s.store.Set("policy", "domain_rules", string(b)); err != nil {
			resp["error"] = "持久化失败：" + err.Error()
		}
	}
	writeJSON(w, 200, resp)
}

// ---------- 行为记录 ----------

// 行为记录用进程内环形缓冲（默认 2 万条）。它记录的是"最近发生了什么"，
// 不是审计证据；要长期留存应该导出到 syslog / 时序库，不做在这里。
var (
	behaviorStore = behavior.NewStore(20000)
	onlineTracker = behavior.NewOnlineTracker()
)

func (s *Server) handleBehaviorRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := behavior.Query{
		Kind:    q.Get("kind"),
		MAC:     q.Get("mac"),
		IP:      q.Get("ip"),
		Keyword: q.Get("keyword"),
	}
	if v := q.Get("since"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			query.Since = n
		}
	}
	if v := q.Get("until"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			query.Until = n
		}
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			query.Limit = n
		}
	}
	if v := q.Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			query.Offset = n
		}
	}
	recs, total := behaviorStore.Query(query)
	writeJSON(w, 200, map[string]interface{}{"records": recs, "total": total})
}

func (s *Server) handleBehaviorStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]interface{}{
		"stats":   behaviorStore.Stats(),
		"exempts": behaviorStore.Exempts(),
		"online":  onlineTracker.Online(),
	})
}

// handlePostBehaviorRecord 接受上报（DPI/认证/终端模块），并顺带更新上下线状态。
func (s *Server) handlePostBehaviorRecord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Records []behavior.Record `json:"records"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11140, "json decode fail", err.Error()))
		return
	}
	if len(req.Records) == 0 || len(req.Records) > 500 {
		writeJSON(w, 422, errBody(11141, "bad batch", "单次最多 500 条，且不能为空"))
		return
	}
	now := time.Now().Unix()
	for i := range req.Records {
		if req.Records[i].TS == 0 {
			req.Records[i].TS = now
		}
	}
	behaviorStore.Add(req.Records...)
	// 上下线记录同时更新在线表
	for _, rec := range req.Records {
		if rec.Kind == behavior.KindOnline && rec.MAC != "" {
			extra := onlineTracker.Observe(rec.MAC, rec.IP, rec.Terminal, rec.TS)
			behaviorStore.Add(extra...)
		}
	}
	writeJSON(w, 200, map[string]interface{}{"accepted": len(req.Records), "total": behaviorStore.Stats()["total"]})
}

func (s *Server) handleGetBehaviorExempt(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]interface{}{"exempts": behaviorStore.Exempts()})
}

func (s *Server) handleSetBehaviorExempt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Exempts []behavior.Exempt `json:"exempts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, errBody(11142, "json decode fail", err.Error()))
		return
	}
	if err := behaviorStore.SetExempt(req.Exempts); err != nil {
		writeJSON(w, 422, errBody(11143, "exempt invalid", err.Error()))
		return
	}
	b, _ := json.Marshal(req.Exempts)
	_ = s.store.Set("behavior", "exempts", string(b))
	writeJSON(w, 200, map[string]interface{}{"exempts": behaviorStore.Exempts(), "saved": true})
}
