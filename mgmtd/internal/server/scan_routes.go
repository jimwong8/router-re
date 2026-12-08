package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/wireless"
)

const errScanFailed = 13971

// scanTimeout 限制单次扫描时长。`iw dev X scan`（不带 dump）会主动扫信道，
// 在弱信号/驱动卡住时可以长时间不返回；没有超时会永久占住一个 goroutine。
const scanTimeout = 15 * time.Second

// ifacePattern 是无线接口名的白名单。Linux 接口名最长 15 字符，实际会带
// 点（wlan0.1）或连字符（wlan0-1），所以放开 . 和 -，但绝不允许 / 与空白
// （路径/参数注入的入口）。提到包级：每个请求编译一次正则既浪费也不必要。
var ifacePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func (s *Server) registerScanRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/wireless/scan", s.auth(handleWirelessScan))
}

func handleWirelessScan(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")

	// iface 必填
	if iface == "" {
		writeJSON(w, 422, errBody(errScanFailed, "iface 参数缺失", "请在查询参数中指定 iface=<无线网卡>"))
		return
	}

	// ifname 合法性校验：只能是字母数字下划线，禁止 ../ 空格等
	// 防止路径遍历攻击
	if !ifacePattern.MatchString(iface) {
		writeJSON(w, 422, errBody(errScanFailed, "iface 参数非法", "iface 只能包含字母、数字和下划线"))
		return
	}

	// 执行 iw dev <iface> scan dump，带 15s 超时（ctx 到期即杀进程）。
	// 使用 execx.RunContext 切片参数调用，不拼 shell 字符串。
	ctx, cancel := context.WithTimeout(r.Context(), scanTimeout)
	defer cancel()
	runner := execx.DefaultRunner{}
	output, err := runner.RunContext(ctx, "iw", "dev", iface, "scan", "dump")
	if err != nil {
		// 超时优先判定：否则会把 context deadline exceeded 当成普通扫描失败
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeJSON(w, 504, errBody(errScanFailed, "扫描超时", "iw 扫描超过 15 秒未返回，请确认无线网卡状态"))
			return
		}
		// 检查是否是 iw 未安装
		errStr := err.Error()
		if regexp.MustCompile(`executable file not found|command not found`).MatchString(errStr) {
			writeJSON(w, 503, errBody(errScanFailed, "iw 未安装", "请安装 iw 工具"))
			return
		}

		// 设备不存在或非无线设备
		writeJSON(w, 422, errBody(errScanFailed, "扫描失败", sanitizeErrText(errStr)))
		return
	}

	// 解析扫描结果
	aps := wireless.ParseScanOutput(output)

	// 构建响应
	resp := map[string]interface{}{
		"iface": iface,
		"count": len(aps),
		"aps":   aps,
	}

	writeJSON(w, 200, resp)
}
