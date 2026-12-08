# w14-security-sweep — 只读安全复核

任务 id：`w14-security-sweep`
范围：`mgmtd/internal/**`（重点 `internal/server`），只读，未改任何代码。
结论口径：**OK** = 查过且判定安全；**风险** = 需处理；**误报** = 初看可疑、查完不成立。

## 0. 结论摘要

| 级别 | 数量 | 内容 |
|---|---|---|
| 高 | 0 | 未发现未鉴权的变更型端点、未发现硬编码真实密钥 |
| 中 | 2 | 特权操作无审计（服务启停 / kill 进程）、BGP peer 口令明文回显 |
| 低 | 4 | 审计日志 0644、`err.Error()` 回显内部细节、IPTV 流无 token 且注释与实现不符、`roleAllows` 在 rbacMgr 为 nil 时 fail-open |
| 误报 | 6 | 见第 6 节 |

鉴权覆盖：**561 条路由，10 条无 `s.auth`**（全部为预期公开面，判定见第 2 节），
**0 条变更型端点无鉴权**。

---

## 1. 方法

1. 用括号配平解析器扫描 `internal/server/*.go`（排除 `_test.go`）里全部
   `HandleFunc(` 注册，拆出 `(pattern, handlerExpr)`，按 handler 表达式是否包含
   `.auth(` / `acAuth(` / `alertEngineAuth(` / `auth(` 分类；多行注册一并还原，
   不靠肉眼。
2. 对无鉴权项逐个阅读 handler 实现与注册位置（是否另一个 mux / 另一个监听器）。
3. `grep` 硬编码口令/密钥/令牌字面量，人工排除测试文件与环境变量读取。
4. `grep` CORS、`err.Error()` 写出点、`password|secret|token` 响应字段与 `Redacted()` 用法。

---

## 2. 未鉴权端点清单（10 条，逐项判定）

| # | 位置 | 路由 | 判定 | 依据 |
|---|---|---|---|---|
| 1 | `server.go:361` | `GET /api/v1/health` | OK | 仅返回 `{"status":"ok","version":v}`，无敏感数据；用于看门狗/升级探活。 |
| 2 | `server.go:368` | `POST /api/v1/auth/login` | OK | 登录入口本身必须公开；限流（`server.go:976-981`，`loginLimiter` 按源 IP）、常量时间比较（`server.go:1003-1004`）、失败才计配额。 |
| 3 | `server.go:4122` | `GET /assets/` | OK | `embed.FS` 静态资源；`webembed.go:16` 对 `/api/` 前缀显式 404。 |
| 4 | `server.go:4123` | `GET /` | OK | 同上，SPA 首页；嵌入 FS 对含 `..` 的路径返回错误 → 404，无路径穿越。 |
| 5 | `portal_server.go:92` | `GET /`（门户监听器） | OK | 独立监听器（`:port`，`portal_server.go:101/111`），认证页本身公开，CSP `default-src 'none'`（:145）。 |
| 6 | `portal_server.go:94` | `POST /portal/auth` | OK | 门户认证（password/voucher/onepress），有每 IP 限流 `portalAuthMaxPerWindow=10/分钟`（:35-36）。 |
| 7 | `portal_server.go:96` | `POST /portal/sms/send` | OK | 有独立限流（:308）+ 必须先能识别到该 IP 的 MAC（:312），避免任意人刷短信费用。 |
| 8 | `portal_server.go:97` | `GET /portal/wechat/authorize` | OK | OAuth 跳转入口。 |
| 9 | `portal_server.go:98` | `GET /portal/wechat/callback` | 风险(低) | 回调必须公开；未在本文件看到 `state` 校验，微信侧 `code` 一次性、且需 AppSecret 换 token，实际利用面小。建议后续核对 state 防 CSRF（非本期阻断项）。 |
| 10 | `p_iptv.go:23` | `GET /api/v1/iptv/stream/{name}` | 风险(低) | 见第 5 节 F3：注释声称"可选 token 控制"，实现里**没有任何 token 校验**。 |

**"未包 auditWrap"的写端点 41 条**（全部有 `s.auth`，即鉴权无缺口，但审计有缺口）：
其中真正改状态且**完全无审计**的是下面两个（其余要么是 preview/dry-run，要么 handler
内部自己 `logAudit`）：

- `server.go:707` `POST /api/v1/system/services/action` → `p15.go:96`：**全文无 `logAudit`**。
- `server.go:711` `POST /api/v1/system/processes/kill` → `p15.go:170`：**全文无 `logAudit`**。

其余无 auditWrap 的写端点里，属 preview/测试性质的（`/diagnostics/*`、`/config/preview`、
`/firmware/plan`、`/notify/smtp/preview`、`/wan/access/preview`、`/ddns/preview`、
`/backup/export|import/validate`、`/radius/test`、`/alerts/test`、`/qos/live-rates`、
`/linkcheck/*`）处理建议见 F2；`POST /api/v1/auth/password` 已在 `server.go:940` 注明
handler 内部按结果精确记录（实测 `handleChangeOwnPassword` 内 2 处 `logAudit`）→ 误报。

---

## 3. 硬编码密钥/默认口令扫描

| 位置 | 内容 | 判定 |
|---|---|---|
| `server.go:257-258` | `cfg.AdminPassword = "admin123"`（未设 `MGM_ADMIN_PASSWORD` 时）+ 启动打 SECURITY NOTICE | 风险(中，已知/有护栏)：出厂默认口令。已有 `scripts/harden-mgmtd-password.sh` 随机化并落 `/root/.mgmtd-admin-password`（0600）。**本机运行态无法核实**：`127.0.0.1:9090` 当前拒绝连接（无进程监听），nginx :80 对 `/api/v1/ac/*` 回 502，故无法确认真实部署是否已设环境变量。建议在部署机 `systemctl cat mgmtd | grep MGM_ADMIN_PASSWORD` 或查看 unit 文件确认。 |
| `rbac/manager.go:35` | 同上默认口令兜底 | 同上 |
| 其余 | 未发现硬编码 API key / secret / 私钥字面量 | OK |
| `server.go:1522` | `"private_key": priv`（WireGuard 密钥对生成） | 误报：生成即一次交付，不落 store、不进日志（注释 `:1490-1492` 已声明），且端点走 `s.auth`。 |

---

## 4. CORS 与错误信息泄漏

### 4.1 CORS — OK
`grep -rn 'Access-Control' mgmtd/ deploy/ ops/ scripts/` **零命中**：既不回
`Access-Control-Allow-Origin`，也不回 `Allow-Credentials`。跨源页面读不到响应体。
鉴权走 `Authorization: Bearer`（`server.go:2124-2131`），不依赖 Cookie，故 **CSRF 不成立**
（浏览器无法自动携带 token；跨源表单 POST 打不中鉴权）。

安全响应头在 `ServeHTTP` 全局设置（`server.go:1481-1495`）：`X-Frame-Options: DENY`、
`X-Content-Type-Options: nosniff`、`Referrer-Policy: same-origin`、
CSP `default-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'`。OK。

### 4.2 错误响应泄漏 — 风险(低)，29 处
全包共 **29 处**把 `err.Error()` 直接写进响应体（`grep` 计数，排除测试）。典型：

| 位置 | 泄漏内容 |
|---|---|
| `p_iptv.go:139` | `http.Error(w, err.Error(), 503)` —— **该端点是未鉴权的**，上游订阅错误原文对匿名者可见 |
| `ac_routes.go:120,372,647` | store 路径/底层 IO 错误 |
| `appid.go:130,140,173,198,203,216,246,251,273` | 压缩包解析错误（含 entry 名） |
| `p9.go:200` | 响应里直接给 `"path": sessionsPath`（会话文件绝对路径）；`p9.go:195` 密码已打码 `***`，路径没打码 |
| `technitium.go:106` / `alertrules_routes.go:121...` | 配置加载错误原文 |

影响面：绝大多数在 `s.auth` 之后，只有已登录用户可见（运维成本 vs 内部路径暴露的权衡，
项目里普遍如此）。真正需要改的是 **未鉴权路径** 的那一处（`p_iptv.go:139`），以及
`p9.go:200` 的绝对路径回显。未发现 `debug.Stack()` 或 panic 栈写进响应（全包零命中；
`resolve_reapply.go:32` 的 `recover()` 只写日志）。

---

## 5. 明文回显面（`*_set` / Redacted 口径之外）

已正确处理（OK，列出来避免重复排查）：`ha.go:49 MaskedSecret`、`p9.go:195`（口令打码）、
`p_ipsec.go:49/134` `ipsec.Redacted`、`p_sdwan.go:105`、`wan_access.go:73 redactSpec`、
`technitium.go:105/185 cfg.Redacted()`、`portalauth .Redacted()`（`server.go:3264-3305`）、
`p16.go:56-60`（VPN client 响应剥私钥与 PSK）、`vpnclients.go:33`（`has_password` 布尔）、
`ac_routes.go` 模板 GET 只回 `wpa_passphrase_set`（AP 侧 `/ac/config` 回明文属设计，
AP 起 hostapd 必需）。

### F1 风险(中)：BGP peer 口令明文回显
`server.go:2363` 组装 `route.BGPPeer{Address: addr, Password: pw, ...}`，`:2378` 直接
`writeJSON(200, {"config": cfg, ...})`；而 `route/frr.go:109` 的字段标签是
`json:"password,omitempty"` —— **GET /api/v1/route/bgp 会把每个 peer 的口令原文回给前端**，
与全项目"只回 `Redacted`/布尔"的口径不一致。同一份配置在 `frr` 字段里出现是渲染必需，
`config` 里的明文不是。建议改为 `password_set` 布尔（与 `vpnclients` 一致）。

### F2 风险(中)：两个最敏感特权端点无审计
`POST /api/v1/system/services/action`（`p15.go:96`）与 `POST /api/v1/system/processes/kill`
（`p15.go:170`）全程没有 `logAudit` 调用，也没有 `auditWrap`。这两个端点能停/重启系统服务、
对任意 PID 发信号，是排障后"谁动过系统"最需要追溯的入口。同样无审计的还有
`/security/ddos`、`/policy/timeschedule`、`/ddns/records`、`/voucher/generate|redeem|DELETE`、
`PUT|DELETE /htb`、`/firmware/confirm`、`/ha/import`、`/vpn/client`、`/portal/template`
（共 41 条写端点未套 `auditWrap`，其中约 25 条属真实状态变更）。

### F3 风险(低)：IPTV 流无 token，注释与实现不符
`p_iptv.go:14-17` 注释写"stream 端点用 query string 里的 per-config token 控制访问"，
但 `handleIptvStream`（`:130-141`）只看 `Relay(name)` 是否存在，**没有读任何 token**，
`internal/iptv` 里也不存在 `Token` 字段。结果：任何能访问 9090 的主机（含门户 LAN 内
任意终端）都能拉流。若这是有意的（播放器带不了 JWT），注释就应改；若要 token，
现在等于没有。

### F4 风险(低)：审计日志文件 0644
`audit/audit.go:76` 以 `0o644` 打开审计日志（默认 `/var/log/router-re/audit.jsonl`）。
内容含账号名、动作、来源 IP、失败原因 —— 本机任意用户可读。建议 `0o600`（或 0640 +
同组）。另：`server.go:313-318` 在 `/var/log` 建不出来时回落到 `./audit.jsonl`，
仓库里 `internal/server/audit.jsonl`（481KB，0644）就是这样留下的运行产物 ——
建议加 `.gitignore` 并避免相对路径落盘。

### F5 建议(低)：`roleAllows` 在 rbacMgr 为 nil 时 fail-open
`server.go:2212-2214`：`if s.rbacMgr == nil { return true }`。当前 `rbacMgr` 在
`server.go:288` 构造时必定非 nil，所以是**死分支**；但它与 `rbac.Can` 的
"unknown role deny by default"（`rbac/permission.go:22-23`）方向相反，一旦将来
初始化失败被改成 nil，所有已登录用户都会获得全权。建议改成 `return false` 或
保留但加显式 panic/日志。

---

## 6. 判定为误报的项（查过不成立）

| 初看可疑 | 结论 |
|---|---|
| `POST /api/v1/auth/password` 未套 `auditWrap` | 误报：`server.go:940` 注明 handler 内按结果精确记录，`handleChangeOwnPassword` 内确有 2 处 `logAudit`，避免重复记录。 |
| `alertengine_routes.go:46` 用 `alertEngineAuth` 而非 `s.auth` | 误报：机器侧凭证（引擎回调）独立鉴权，属设计。 |
| 无全局 panic 恢复中间件 | 误报：`net/http` 每连接自带 recover，栈只进日志不进响应；全包无 `debug.Stack` 写出。 |
| `/api/v1/ac/config/{mac}` 回模板明文口令 | 误报：AP 起 hostapd 必需，端点走 `acAuth`（设备 token 常量时间比较 `ac_routes.go:99-103` + 管理员 Bearer 回落），管理端 GET 只回布尔。 |
| `vpn/upgrade` 生成的看门狗 shell 脚本 | 误报：`server.go:6080-6084` 全部经 `"$1".."$4"` 位置参数传值，脚本内无插值。 |
| rsyslog 目标渲染（换行注入 `omprog`） | 误报：`logship/syslog.go:65-70` 已有 `oneLine()` 把 `\n\r\t` 压平并丢弃控制字符，注释也写明了这条攻击面。 |

---

## 7. 优先级建议

| 优先级 | 项 | 建议 |
|---|---|---|
| P1 | F1 BGP 口令明文回显 | 响应改 `password_set` 布尔，渲染文本保持原样 |
| P1 | F2 服务启停/kill 无审计 | 两点各加 `auditWrap("system.service.action"/"system.process.kill")`，并补齐 `/security/ddos`、`/ddns/records`、`/voucher/*`、`/htb` 等状态变更端点 |
| P2 | F4 审计日志 0644 | `audit/audit.go:76` 改 0600；`audit.jsonl` 加 `.gitignore` |
| P2 | F3 IPTV 流 token | 要么实现 query token 校验，要么把注释改成"LAN 内公开" |
| P3 | F5 `roleAllows` fail-open 分支 | 改 `false` 或加断言 |
| P3 | 4.2 未鉴权路径的 `err.Error()` | 先改 `p_iptv.go:139`；`p9.go:200` 去掉绝对路径 |

---

## 8. 验证边界（如实记录）

- 本次为**静态只读复核**：未启动服务、未调用任何变更型端点、未执行 `ip addr/neigh`。
- 任务前提称 mgmtd 跑在 `127.0.0.1:9090`：实测**无进程监听**（连接被拒绝），
  nginx `:80` 对 `/api/v1/ac/*` 回 502，因此无法做运行态复查（也无法确认部署机
  是否设置了 `MGM_ADMIN_PASSWORD`）。全部结论来自源码与单测代码阅读。
- 行号取自当前工作区文件，未改动任何代码，无 git commit。

## 主控修复注记（2026-12-08，复核后落地）

- F1 BGP：GET/POST 响应 config 改 password_set 布尔，frr 预览渲染前清空口令（落盘渲染仍走 store 原文）；POST 留空口令保留该序号既有口令。活体验证：响应全文无口令明文（计数 0），留空保存后口令仍在。
- F2 审计：ha.import、system.services.action、system.processes.kill、security.ddos.set、policy.timeschedule.set、vpn.client.set、ddns.records.set、voucher.generate/redeem/delete、portal.template.set、firmware.confirm 共 12 端点补 auditWrap。
- F3 IPTV：Config 新增 stream_token（GET/SET 回显均只给 stream_token_set，留空保存不冲掉）；流端点配置 token 时强制 ?token= 常量时间比较（活体：无/错 token 401、对 token 200）；未配置 token 时维持播放器直连取舍。未鉴权错误响应改泛化文案（channel unavailable）。
- F4 审计日志权限 0644 → 0600。
- 微信 callback state 一项经复核为误报：state 随机生成、暂存于 ps.wxState、回调校验后清除（portal_server.go:66,344-370），无需修复。
