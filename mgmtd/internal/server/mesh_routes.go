package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

const (
	errMeshBadRequest = 13981
	errMeshProbe      = 13982
	errMeshNotFound   = 13983
	// 复用全局通用码：JSON 编码失败 / store 读写失败
	errMeshJSON  = 10482
	errMeshStore = 10483
)

// meshNode 是存储在 config store 中 mesh/node/<mac> 的单条目。
type meshNode struct {
	MAC  string `json:"mac"`
	Name string `json:"name,omitempty"`
	IP   string `json:"ip,omitempty"`
	Note string `json:"note,omitempty"`
}

// normalizeMAC 将 MAC 归一化为小写冒号格式（mesh/node/<mac> 的 store 键使用）。
func normalizeMAC(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, "-", ":")
	raw = strings.ReplaceAll(raw, ".", ":")
	raw = strings.ToLower(raw)
	if macRegex.MatchString(raw) {
		return raw
	}
	return ""
}

// VerifyMAC 检查 MAC 字符串是否为有效的标准 colon 格式。
var macRegex = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)

func VerifyMAC(raw string) bool { return macRegex.MatchString(strings.TrimSpace(raw)) }

// registerMeshRoutes 已由主控在 server.go 中注册， lane 只填实现、禁改注册行。
//
// 鉴权（2026-12-08 主控修复）：三条路由原先裸挂在 mux 上，未带 s.auth，
// 实测 132 上不带 token 的 POST /api/v1/mesh/nodes 直接写进生产 config store
// （返回 200 upserted）。写接口必须走 s.auth + auditWrap，读接口也必须鉴权，
// 否则 LAN 内任何人可读拓扑/注入假节点。
func (s *Server) registerMeshRoutes(mux *http.ServeMux) {
	// GET /api/v1/mesh/nodes
	mux.HandleFunc("GET /api/v1/mesh/nodes", s.auth(s.handleMeshNodes))
	// POST /api/v1/mesh/nodes
	mux.HandleFunc("POST /api/v1/mesh/nodes", s.auth(s.auditWrap("mesh.nodes.set", s.handleMeshUpsert)))
	// DELETE /api/v1/mesh/nodes/{mac}
	mux.HandleFunc("DELETE /api/v1/mesh/nodes/{mac}", s.auth(s.auditWrap("mesh.nodes.delete", s.handleMeshDelete)))
	// GET /api/v1/mesh/status?iface=mesh0
	mux.HandleFunc("GET /api/v1/mesh/status", s.auth(s.handleMeshStatus))
}

// handleMeshDelete 删除一个已注册的 mesh 节点（store 键 mesh/node/<mac>）。
// 没有删除入口时，误注册的节点只能改配置文件，upsert 只增不减。
func (s *Server) handleMeshDelete(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("mac")
	mac := normalizeMAC(raw)
	if mac == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errMeshBadRequest, "invalid_mac", "MAC 地址格式不正确，应为 xx:xx:xx:xx:xx:xx"))
		return
	}
	v, err := s.store.Get("mesh", "node/"+mac)
	if err != nil {
		// store 故障（磁盘/权限/锁）不能伪装成 404，否则调用方以为节点本来就不存在
		writeJSON(w, http.StatusInternalServerError, errBody(errMeshStore, "store_error", err.Error()))
		return
	}
	if v == "" {
		writeJSON(w, http.StatusNotFound, errBody(errMeshNotFound, "mesh_node_not_found", "未找到该 mesh 节点: "+mac))
		return
	}
	if err := s.store.Unset("mesh", "node/"+mac); err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(errMeshStore, "store_error", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"deleted": true, "mac": mac})
}

// handleMeshNodes 列出已注册的 mesh 节点。
func (s *Server) handleMeshNodes(w http.ResponseWriter, r *http.Request) {
	nodes := s.getMeshNodes()
	writeJSON(w, http.StatusOK, map[string]interface{}{"nodes": nodes, "count": len(nodes)})
}

// handleMeshUpsert 通过 POST {mac,name,ip,note} 写入/更新 mesh/node/<mac>。
// MAC 接受 colon/连字符/点分写法，统一归一化为小写 colon 形式；
// 无法归一化时返回 422 + errMeshBadRequest (13981)。
// 写入 store 键：mesh section, option node/<mac>，值为 JSON 编码的 meshNode。
func (s *Server) handleMeshUpsert(w http.ResponseWriter, r *http.Request) {
	var input struct {
		MAC  string `json:"mac"`
		Name string `json:"name,omitempty"`
		IP   string `json:"ip,omitempty"`
		Note string `json:"note,omitempty"`
	}
	if err := readJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody(10481, "bad_request", "请求体解析失败"))
		return
	}

	// 先归一化再校验：AC 侧接受 AA-BB-CC-DD-EE-FF / aa.bb.cc… 这类写法，
	// 这里原来直接对原始串跑 VerifyMAC，导致带连字符的 MAC 被判非法（422）。
	mac := normalizeMAC(input.MAC)
	if mac == "" {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errMeshBadRequest, "invalid_mac", "MAC 地址格式不正确，应为 xx:xx:xx:xx:xx:xx"))
		return
	}

	node := meshNode{
		MAC:  mac,
		Name: strings.TrimSpace(input.Name),
		IP:   strings.TrimSpace(input.IP),
		Note: strings.TrimSpace(input.Note),
	}

	// 写入 store：mesh/node/<mac>
	jsonValue, err := marshalJSON(node)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(errMeshJSON, "json_error", "JSON 编码失败"))
		return
	}
	if err := s.store.Set("mesh", "node/"+mac, jsonValue); err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(errMeshStore, "store_error", err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"mesh_node": node, "action": "upserted"})
}

// handleMeshStatus 探测 mesh 接口状态并返回邻居列表。
// 查询参数 ?iface=mesh0（默认 mesh0）。
// 执行 `iw dev <iface> mesh station dump` 并解析邻居 MAC 与信号指标。
// 若无 iw / 设备不存在 / 非 mesh 接口 → 200 {enabled:false, detail:中文原因}
// 成功时返回 {iface, enabled:true, neighbors:[{mac,...}]}。
func (s *Server) handleMeshStatus(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = "mesh0"
	}
	// 与 /wireless/scan 同一白名单（ifacePattern 定义在 scan_routes.go）：
	// 虽然 execx 用 argv 而非 shell，接口名仍不该接受任意字符。
	if !ifacePattern.MatchString(iface) {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(errMeshBadRequest, "invalid_iface", "iface 只能包含字母、数字和下划线"))
		return
	}

	// 执行 iw dev <iface> mesh station dump
	runner := execx.DefaultRunner{}
	out, err := runner.Run("iw", "dev", iface, "mesh", "station", "dump")
	if err != nil {
		// iw 不可用、设备不存在或非 mesh 接口
		detail := "网关当前无 mesh 接口或 iw 工具不可用，请确认设备已启用 802.11s 模式"
		writeJSON(w, http.StatusOK, map[string]interface{}{"iface": iface, "enabled": false, "detail": detail, "neighbors": []interface{}{}})
		return
	}

	// 解析 iw 输出：每个邻居一行，格式如：
	//   Station 00:11:22:33:44:55 on mesh0
	//   signal: -50 dBm
	//   ...
	neighbors := parseMeshNeighbors(out)

	writeJSON(w, http.StatusOK, map[string]interface{}{"iface": iface, "enabled": true, "neighbors": neighbors})
}

// 编译一次即可：原实现在循环里 MustCompile + MatchString，
// mesh 邻居多时每行编译两次正则。
var (
	stationLineRe = regexp.MustCompile(`^Station\s+([0-9a-fA-F:]{17})\b`)
	signalLineRe  = regexp.MustCompile(`^signal:\s*(-?[0-9]{1,3})\s*dBm`)
)

// meshNeighbor 是一个 mesh 邻居。signal 未知时省略字段而不是填 0：
// 0 dBm 是"极强信号"，比"不知道"更容易被误读。
type meshNeighbor struct {
	MAC    string `json:"mac"`
	Signal *int   `json:"signal,omitempty"`
}

// parseMeshNeighbors 解析 `iw dev <iface> mesh station dump` 的输出。
// 每个邻居由 "Station <mac> on <iface>" 起头，随后若干缩进的指标行
// （signal: -52 dBm 等）。同一 MAC 重复出现时合并为一条，信号取最后一次。
func parseMeshNeighbors(output string) []meshNeighbor {
	neighbors := []meshNeighbor{}
	pos := make(map[string]int)
	cur := -1
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if m := stationLineRe.FindStringSubmatch(line); m != nil {
			mac := strings.ToLower(m[1])
			if i, ok := pos[mac]; ok {
				cur = i
				continue
			}
			neighbors = append(neighbors, meshNeighbor{MAC: mac})
			cur = len(neighbors) - 1
			pos[mac] = cur
			continue
		}
		if cur < 0 {
			continue
		}
		if m := signalLineRe.FindStringSubmatch(line); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil {
				sig := v
				neighbors[cur].Signal = &sig
			}
		}
	}
	return neighbors
}

// getMeshNodes 从 store 读取所有 mesh/node/<mac> 条目。
// config.Store 接口没有枚举能力，但 FileStore/MockStore 提供 Export()
// （键形如 "section.option"），按前缀扫描即可（与 ac_routes.go 同法）。
func (s *Server) getMeshNodes() []meshNode {
	// 空列表必须是 []meshNode{} 而不是 nil：nil 会被序列化成 "nodes": null，
	// 前端按数组遍历时会炸。mock/异常 store 无 Export() 时同样返回空数组。
	if s.store == nil {
		return []meshNode{}
	}
	exp, ok := s.store.(interface{ Export() map[string]string })
	if !ok {
		return []meshNode{}
	}
	prefix := "mesh.node/"
	out := []meshNode{}
	for k, v := range exp.Export() {
		if !strings.HasPrefix(k, prefix) || strings.TrimPrefix(k, prefix) == "" {
			continue
		}
		var n meshNode
		if err := json.Unmarshal([]byte(v), &n); err != nil || n.MAC == "" {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MAC < out[j].MAC })
	return out
}

// readJSON 是对 http.Request Body 的安全解析。主控修复（2026-12-08）：原桩体 return nil
// 不解码，导致 handler 的 input 恒空、合法 MAC 也被判非法；改为真实解码（限 1MiB）。
// 关闭 body 并拒绝尾随数据：只 Decode 第一个 JSON 值时，
// `{"mac":"aa:..:ff"}garbage` 或第二个 JSON 对象会被静默忽略，
// 后续校验只看第一个对象，留下"请求体里还有别的东西"的盲区。
func readJSON(r *http.Request, v interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected trailing data after JSON body")
	}
	return nil
}

// marshalJSON 编码为字符串（供 store 写入）。
func marshalJSON(v interface{}) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// writeJSON 是 http.ResponseWriter 的安全写入（已在 server.go 中提供）。
// 保持此处声明仅作文档；具体实行为 server.go 中的同名函数。
