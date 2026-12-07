package server

// 写端点的空请求体守卫。
//
// 背景：对 156 个写端点各发一次空 JSON `{}`，29 个返回 2xx。其中 12 个是真危险：
//
//	POST /objects/groups   `{}` → {"groups":[],"saved":true}   把所有对象分组清空
//	POST /behavior/exempt  `{}` → {"exempts":[],"saved":true}  清空豁免列表
//	POST /policy/domain-rules `{}` → 清空域名分流规则
//	POST /dns/multiline    `{}` → lines:null 清空多线路 DNS
//	POST /l3-apps          `{}` → enabled:false, subnets:[]  关掉 L3 应用识别
//	POST /alg              `{}` → 全部 false 关掉所有 ALG
//	POST /portal/config    `{}` → enabled:false 关掉认证门户
//	POST /technitium/config、/exitpool/config、/auth/wechat/config 同理
//	POST /ha/config        `{}` → {"status":"ok"} 什么都没做却报成功
//
// 根因是统一的：handler 用 json.Decode 解到结构体，`{}` 解码成功、所有字段是零值，
// 校验逻辑看"0 个分组"也合法，于是把整份配置覆盖写成空。前端只要有一次误调用、
// 或者别的脚本打错参数，配置就没了——而且界面会显示"已保存"。
//
// 判据是**有没有字段**，不是"列表是不是空"：
//	{"groups":[]}   用户主动清空 → 合法，放行
//	{}              没有任何字段   → 一定不是有意的配置请求，拒绝
//
// 动作型端点（apply/stop/refresh/test）本来就不带参数，走 emptyBodyOK 白名单。

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// emptyBodyOK 是不带请求体也合法的端点：它们的语义是"对当前配置执行动作"，
// 参数来自服务端已经存好的配置，请求体本来就没有字段。
//
// 维护规则：新增一个**动作型**端点（apply/stop/refresh/test/dry-run）时加到这里；
// 新增**配置型**端点（save/set/config/rules/groups/exempt）时不要加——
// 它就该拒绝空 body。
var emptyBodyOK = map[string]bool{
	// 把已存配置下发/应用，不接收新配置
	"POST /api/v1/l7/apply":             true,
	"POST /api/v1/lb/apply":             true,
	"POST /api/v1/nac/connlimits/apply": true,
	"POST /api/v1/htb/apply":            true,
	"POST /api/v1/htb/smart-apply":      true,
	"POST /api/v1/htb/cleanup":          true,
	"POST /api/v1/threat/apply":         true,
	"POST /api/v1/sdwan/apply":          true,
	"POST /api/v1/tunnel/gre/apply":     true,
	"POST /api/v1/tunnel/ipsec/apply":   true,
	"POST /api/v1/frp/apply":            true,
	"POST /api/v1/frp/stop":             true,
	"POST /api/v1/vpn/easytier/stop":    true,
	"POST /api/v1/vpn/tailscale/down":   true,
	// 触发一次刷新/检查，参数来自已存配置
	"POST /api/v1/exitpool/refresh":   true,
	"POST /api/v1/technitium/refresh": true,
	"POST /api/v1/lb/check":           true,
	"POST /api/v1/snmp/query":         true,
	"POST /api/v1/ddns/update":        true,
	// 纯计算/试运行，无副作用
	"POST /api/v1/l7/test":              true,
	"POST /api/v1/ips/test":             true,
	"POST /api/v1/alerts/test":          true,
	"POST /api/v1/quota/test":           true,
	"POST /api/v1/notify/smtp/preview":  true,
	"POST /api/v1/dpi/classify-payload": true,
	// 生成一次性凭据，无需入参
	"POST /api/v1/vpn/wireguard/keypair": true,
	// 登录态操作：登出当前会话
	"POST /api/v1/portal/logout": true,
	// 备份导出：读当前配置、生成备份文件，入参只有可选的 passphrase/modules。
	// {} = 导出全部模块（未加密），是合法调用；此前靠绕过鉴权才没被守卫拦。
	// 注意只放行 export：import/validate 与 import/apply 必须带 bundle，
	// 空 body 仍由守卫拒绝（且 apply 还要 confirm=true）。
	"POST /api/v1/backup/export": true,
}

// emptyBodyOKSuffix 是按后缀识别的动作型端点。
//
// 有些端点的资源标识在路径里而不是 body 里，例如
// POST /tools/capture/{id}/stop —— 停哪个抓包由路径决定，请求体本来就该是空的。
// 精确 map 覆盖不到带变量的路径，所以用后缀兜住这一族。
//
// 只收**明确的动作动词**。像 /config、/save、/rules 这种配置型后缀绝不能进来：
// 它们收到空 body 正是要拦的情况。
var emptyBodyOKSuffix = []string{
	"/stop", "/start", "/apply", "/refresh", "/check",
	"/cancel", "/cleanup", "/up", "/down", "/rotate",
	"/probe", "/sync", "/reload",
}

// emptyBodyOKPath 判断路径是否属于"空 body 合法"的动作型端点。
func emptyBodyOKPath(method, path string) bool {
	if emptyBodyOK[method+" "+path] {
		return true
	}
	if method != http.MethodPost {
		return false
	}
	for _, suf := range emptyBodyOKSuffix {
		if strings.HasSuffix(path, suf) {
			return true
		}
	}
	return false
}

// rejectEmptyWriteBody 判断并拦下"写端点收到空 JSON 对象"的情况。
// 返回 false 表示已经写好 422，调用方必须直接 return。
func rejectEmptyWriteBody(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return true // 读请求和 DELETE 不看 body
	}
	if r.Body == nil {
		return true
	}
	// 白名单里的动作型端点不检查：它们的空 body 是契约的一部分。
	if emptyBodyOKPath(r.Method, r.URL.Path) {
		return true
	}

	// 只读前 1MiB 判断；更大的 body 一定非空（pcap 上传、配置导入等），
	// 而且不该为了判空把整个上传读进内存。多读的 1 字节用来判断是否超限。
	const limit = 1 << 20
	buf, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	// 把已读部分和剩余部分拼回去，handler 仍然能读完整 body。
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), r.Body))
	if err != nil {
		return true // 读失败交给 handler 报错，不在这里替它判断
	}
	if len(buf) > limit {
		return true
	}

	if !bodyIsEmptyJSONObject(buf) {
		return true
	}
	writeJSON(w, 422, errBody(10528, "empty request body",
		"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，"+
			"空对象等于把现有配置清空，已拒绝。请至少提交一个字段；"+
			"确实要清空某项配置时，显式传该项的空值（例如 {\"rules\":[]}）。"))
	return false
}

// bodyIsEmptyJSONObject 判断 body 是否是"没有字段的 JSON 对象"。
// 空串、`null`、`{}`（含任意空白）算空；数组和非对象交给 handler 自己校验——
// 本函数只负责最常见的 `{}`，不做超出职责的判断。
func bodyIsEmptyJSONObject(b []byte) bool {
	t := bytes.TrimSpace(b)
	if len(t) == 0 {
		return true
	}
	if bytes.Equal(t, []byte("null")) {
		return true
	}
	if t[0] != '{' {
		return false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil {
		return false // 非法 JSON 交给 handler 报 400
	}
	return len(m) == 0
}
