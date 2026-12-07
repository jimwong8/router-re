package accounting

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// IPUsage 是一对源/目的 IP 的聚合流量（同一对 IP 的多条连接求和）。
// sport/dport/proto 取该对 IP 第一条连接的字段，便于定位具体业务。
type IPUsage struct {
	SrcIP   string `json:"src_ip"`
	DstIP   string `json:"dst_ip"`
	Sport   int    `json:"sport"`
	Dport   int    `json:"dport"`
	Proto   string `json:"proto"`
	Bytes   uint64 `json:"bytes"`
	Packets uint64 `json:"packets"`
}

// conntrackPath 是首选数据源文件（/proc/net/nf_conntrack，依赖 nf_conntrack_acct）。
var conntrackPath = "/proc/net/nf_conntrack"

// conntrackCommand/conntrackArgs 一律以参数 slice 传给 exec.CommandContext，
// 绝不拼接 shell 字符串。
var (
	conntrackCommand  = "conntrack"
	conntrackArgs     = []string{"-L"}
	conntrackTimeout  = 5 * time.Second
	conntrackLookPath = exec.LookPath
	conntrackRun      = runConntrackCommand
	conntrackReadFile = os.ReadFile
)

func runConntrackCommand(ctx context.Context, name string, args []string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // name 固定，args 由代码构造，无 shell
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return out.Bytes(), errBuf.Bytes(), err
}

// firstField 取行内第一个 prefix= 字段的值（请求方向，与 ParseConntrackBytes 一致）。
func firstField(fields []string, prefix string) (string, bool) {
	for _, f := range fields {
		if strings.HasPrefix(f, prefix) {
			return f[len(prefix):], true
		}
	}
	return "", false
}

func firstProto(fields []string) string {
	for _, f := range fields {
		switch f {
		case "tcp", "udp", "icmp", "icmpv6", "sctp", "dccp", "gre", "esp", "ah", "udplite", "l2tp":
			return f
		}
	}
	return ""
}

// parseConntrackLine 解析一行 nf_conntrack 或 `conntrack -L` 输出：复用
// ParseConntrackBytes 取第一组 src 与第一个 bytes=（请求方向），再补第一组
// dst/sport/dport/packets/proto。无 bytes=（acct 未启用）、缺 src/dst 或
// 字节不可解析时返回 ok=false（畸形行跳过）。
func parseConntrackLine(line string) (IPUsage, bool) {
	src, b, enabled := ParseConntrackBytes(line)
	if !enabled || src == "" || b < 0 {
		return IPUsage{}, false
	}
	fields := strings.Fields(line)
	dst, ok := firstField(fields, "dst=")
	if !ok || dst == "" {
		return IPUsage{}, false
	}
	var pkts uint64
	if pv, ok := firstField(fields, "packets="); ok {
		n, err := strconv.ParseUint(pv, 10, 64)
		if err != nil {
			return IPUsage{}, false
		}
		pkts = n
	}
	sport, _ := strconv.Atoi(fieldOrEmpty(fields, "sport="))
	dport, _ := strconv.Atoi(fieldOrEmpty(fields, "dport="))
	return IPUsage{
		SrcIP: src, DstIP: dst, Sport: sport, Dport: dport,
		Proto: firstProto(fields), Bytes: uint64(b), Packets: pkts,
	}, true
}

func fieldOrEmpty(fields []string, prefix string) string {
	v, _ := firstField(fields, prefix)
	return v
}

// parseConntrackAll 把原始文本按 (src,dst) 聚合（同对 IP 多条连接字节/包数求和）。
// 空文本返回空切片+nil；非空但无有效条目返回中文 error。
func parseConntrackAll(raw string) ([]IPUsage, error) {
	if strings.TrimSpace(raw) == "" {
		return []IPUsage{}, nil
	}
	agg := map[string]*IPUsage{}
	for _, line := range strings.Split(raw, "\n") {
		u, ok := parseConntrackLine(line)
		if !ok {
			continue // 畸形行跳过，其余仍解析
		}
		key := u.SrcIP + "|" + u.DstIP
		if e, exists := agg[key]; exists {
			e.Bytes += u.Bytes
			e.Packets += u.Packets
		} else {
			cp := u
			agg[key] = &cp
		}
	}
	if len(agg) == 0 {
		return nil, fmt.Errorf("解析失败：未找到有效的 conntrack 条目（缺少 src=/dst=/bytes= 字段或 nf_conntrack_acct 未启用）")
	}
	out := make([]IPUsage, 0, len(agg))
	for _, v := range agg {
		out = append(out, *v)
	}
	return out, nil
}

// SnapshotByIP 解析 nf_conntrack 原始文本，返回按总字节降序的前 topN 条 IP 用量。
func SnapshotByIP(raw string, topN int) ([]IPUsage, error) {
	if topN <= 0 {
		topN = 20
	}
	all, err := parseConntrackAll(raw)
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Bytes != all[j].Bytes {
			return all[i].Bytes > all[j].Bytes
		}
		if all[i].SrcIP != all[j].SrcIP {
			return all[i].SrcIP < all[j].SrcIP
		}
		return all[i].DstIP < all[j].DstIP
	})
	if len(all) > topN {
		all = all[:topN]
	}
	return all, nil
}

// TotalBytes 求全部有效条目的字节总和（每条取请求方向第一个 bytes=）。
func TotalBytes(raw string) (uint64, error) {
	all, err := parseConntrackAll(raw)
	if err != nil {
		return 0, err
	}
	var total uint64
	for _, u := range all {
		total += u.Bytes
	}
	return total, nil
}

// ReadConntrackRaw 先读 /proc/net/nf_conntrack；不可读时降级执行
// `conntrack -L`（exec.CommandContext + []string 参数 + 5s 超时）。
// 两个来源都拿不到有效数据时返回明确错误，绝不返回空文本伪装成功。
func ReadConntrackRaw(ctx context.Context) (string, error) {
	raw, procErr := conntrackReadFile(conntrackPath)
	if procErr == nil && strings.TrimSpace(string(raw)) != "" {
		return string(raw), nil
	}
	if procErr == nil {
		procErr = fmt.Errorf("%s 为空（可能未加载 nf_conntrack 或未开启 nf_conntrack_acct）", conntrackPath)
	}

	if _, lookErr := conntrackLookPath(conntrackCommand); lookErr != nil {
		return "", fmt.Errorf("读取 %s 失败（%v），且未找到 %s 命令：需要 root 权限，或安装 conntrack 工具（apt install conntrack）；详见 detail", conntrackPath, procErr, conntrackCommand)
	}

	runCtx, cancel := context.WithTimeout(ctx, conntrackTimeout)
	defer cancel()
	stdout, stderr, runErr := conntrackRun(runCtx, conntrackCommand, conntrackArgs)
	if runErr != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("读取 %s 失败（%v），conntrack -L 执行超过 %s：请检查内核 conntrack 表是否过大或系统负载", conntrackPath, procErr, conntrackTimeout.String())
		}
		firstLine := strings.SplitN(strings.TrimSpace(string(stderr)), "\n", 2)[0]
		if firstLine == "" {
			firstLine = runErr.Error()
		}
		return "", fmt.Errorf("读取 %s 失败（%v），conntrack -L 退出非零：%s；需要 root 权限或允许普通用户执行 conntrack -L", conntrackPath, procErr, firstLine)
	}
	out := string(stdout)
	if strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("读取 %s 失败（%v），conntrack -L 输出为空：需要 root 权限，或确认内核 nf_conntrack 模块已加载并开启 nf_conntrack_acct", conntrackPath, procErr)
	}
	return out, nil
}

// errBody 与 server 包同形，便于前端按 code/message/detail 展示可操作错误。
func errBody(code int, msg, detail string) map[string]string {
	return map[string]string{"code": strconv.Itoa(code), "message": msg, "detail": detail}
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAcctJSON(w http.ResponseWriter, code int, v interface{}) { writeJSON(w, code, v) }

func queryTopN(r *http.Request) (int, error) {
	s := r.URL.Query().Get("top")
	if s == "" {
		s = r.URL.Query().Get("topn")
	}
	if s == "" {
		return 20, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("top 必须为正整数，收到 %q", s)
	}
	return n, nil
}

// HandleConntrack 处理 GET /api/v1/accounting/conntrack：优先 /proc，非 root
// 时降级 conntrack -L；两个来源都失败返回 500 + 具体中文操作指引。
func HandleConntrack(w http.ResponseWriter, r *http.Request) {
	topN, err := queryTopN(r)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errBody(13707, "参数错误", err.Error()))
		return
	}
	raw, err := ReadConntrackRaw(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13708, "读取 conntrack 失败", err.Error()))
		return
	}
	items, err := SnapshotByIP(raw, topN)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13709, "解析 conntrack 失败", err.Error()))
		return
	}
	total, err := TotalBytes(raw)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errBody(13709, "解析 conntrack 失败", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"entries": items, "total_bytes": total, "count": len(items)})
}

// HandleSnapshotByIP 处理 GET /api/v1/accounting/snapshot?topn=20：
// 与 conntrack 共用同一套数据源与降级逻辑。
func HandleSnapshotByIP(w http.ResponseWriter, r *http.Request) {
	topN, err := queryTopN(r)
	if err != nil {
		writeAcctJSON(w, http.StatusUnprocessableEntity, errBody(13707, "参数错误", err.Error()))
		return
	}
	raw, err := ReadConntrackRaw(r.Context())
	if err != nil {
		writeAcctJSON(w, http.StatusInternalServerError, errBody(13708, "读取 conntrack 失败", err.Error()))
		return
	}
	items, err := SnapshotByIP(raw, topN)
	if err != nil {
		writeAcctJSON(w, http.StatusInternalServerError, errBody(13709, "解析 conntrack 失败", err.Error()))
		return
	}
	total, err := TotalBytes(raw)
	if err != nil {
		writeAcctJSON(w, http.StatusInternalServerError, errBody(13709, "解析 conntrack 失败", err.Error()))
		return
	}
	writeAcctJSON(w, http.StatusOK, map[string]interface{}{
		"items": items, "total_bytes": total, "topn": topN,
	})
}
