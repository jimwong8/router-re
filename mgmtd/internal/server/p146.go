package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

func (s *Server) handleGetHTBSmartPlan(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	rootStr := strings.TrimSpace(r.URL.Query().Get("root_mbit"))
	// 先判断是不是没传，再交给 strconv。直接把空串丢给 ParseFloat，
	// 用户拿到的错误是 `strconv.ParseFloat: parsing "": invalid syntax`——
	// 那是 Go 的内部措辞，对调参的人毫无帮助。
	if rootStr == "" {
		writeJSON(w, 422, errBody(10577, "缺少 root_mbit 参数",
			"总带宽（Mbps），例如 ?iface=eth0&root_mbit=1000"))
		return
	}
	if iface == "" {
		writeJSON(w, 422, errBody(10576, "缺少 iface 参数",
			"要规划的接口名，例如 ?iface=eth0&root_mbit=1000"))
		return
	}
	root, err := strconv.ParseFloat(rootStr, 64)
	if err != nil {
		writeJSON(w, 422, errBody(10574, "root_mbit 不是合法数字",
			"收到 "+strconv.Quote(rootStr)+"，应为数字，例如 1000 或 100.5"))
		return
	}
	if root <= 0 {
		writeJSON(w, 422, errBody(10575, "root_mbit 必须大于 0",
			"值越界会让整形规则算出负的 rate，tc 会直接拒绝"))
		return
	}
	// collect terminals from arp
	terminals := []string{}
	data, err := os.ReadFile("/proc/net/arp")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			ip := fields[0]
			// basic validity
			if ip == "" {
				continue
			}
			terminals = append(terminals, ip)
		}
	}
	if len(terminals) == 0 {
		writeJSON(w, 422, errBody(11017, "no terminals", "no terminals found"))
		return
	}
	cfg, err := htb.PlanSmart(root, iface, terminals)
	if err != nil {
		writeJSON(w, 422, errBody(11017, "plan failed", err.Error()))
		return
	}
	if b, merr := json.Marshal(cfg); merr == nil {
		s.store.Set("htb", "smart-plan", string(b))
	}
	writeJSON(w, 200, map[string]interface{}{"config": cfg})
}
