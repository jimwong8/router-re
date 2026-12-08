# wave15 / w15-err-sanitize — 错误响应泄漏面收口

- 任务 id：`w15-err-sanitize`
- 范围：`mgmtd/internal/server` 下把 `err.Error()` 原文直接写进 HTTP 响应体的位置
  （波14 安全复核 4.2 报 29 处；本次逐文件复核后实际触及 **119 个调用点**，见 §3）
- 约束遵守：未 `git commit`；未改 `internal/server/server.go`（含全部注册行）；
  未新增/变更错误码（沿用既有 10xxx/11xxx/13xxx，语义不变）；
  `errsanitize_test.go` 中的 `os.ReadFile` 为包内固定文件名，不拼接 shell 字符串。
- 审计探活仅用 `GET`（详见 §4）。

## 1. 判定原则

| 响应面 | 处理 | 理由 |
|---|---|---|
| 未鉴权 / 低权限可见（IPTV stream、captive portal、预鉴权 store 路径） | **不回原文**：固定文案 + 服务端日志；确需保留摘要时用 `publicErrText`（去路径/URL/IP） | 匿名访客与住客不应看到网关内部路径、上游地址 |
| 管理员鉴权响应 | `sanitizeErrDetail`：保留错误摘要（`permission denied` / `connection refused` 等），抹掉文件绝对路径与堆栈行，限长 240 字 | 运维排障需要摘要，但不需要内部目录布局 |
| 解码 / 校验错误（`invalid character ...`、字段校验文案） | **保留原文** | 内容只来自请求体与校验规则，不含路径/上游信息，且直接可操作（见 §3.4） |

只动文案口径，状态码与 `code` 字段一律未改。

## 2. 收口机制（新增文件）

`mgmtd/internal/server/errsanitize.go`：

- `sanitizeErrText(string) string`：去 Go 堆栈行、把绝对路径压成基名
  （`/var/lib/router-re/ac/registry.json` → `registry.json`）、折行合并、限长。
  正则的路径前置字符限定为空白/标点，`http://10.1.2.3:5380/api/user/login`
  这类 URL 不被误伤（有单测）。
- `sanitizeErrDetail(error) string`：管理员端点的标准 detail。
- `publicErrText(error) string` / `publicErrOr(error, fallback)`：在上述基础上再把
  `http(s)://…` 换成 `<upstream>`、`IPv4(:port)` 换成 `<host>`；空错误回落固定文案。

`mgmtd/internal/server/errsanitize_test.go`：

- 单测覆盖：绝对路径泛化、URL 不误伤、堆栈清除、超长截断、public 层隐去上游与 IP。
- 守卫测试 `TestPublicErrorSurfacesDoNotEchoRawErrors`：`p_iptv.go` / `portal_server.go`
  出现裸 `err.Error()` 即失败（防回归）。
- 路由测试 `TestMultiDialResponseHidesAbsolutePath`：登录后 `GET /api/v1/pppoe/multidial`，
  断言 `path == filepath.Base(sessionsPath)` 且响应体不含 `/etc/ppp`。

## 3. 逐处清单

### 3.1 未鉴权 / 低权限可见（必改）

| 位置（改后行号） | 原状 | 处理 | 理由 |
|---|---|---|---|
| `p_iptv.go:62,72,94,105,110,114` | `"error": err.Error()` 直写 | 改 `sanitizeErrDetail(err)`（保留 `read body/invalid json` 前缀） | 管理端点，但错误来自文件/存储 IO，会带路径；统一走收口函数 |
| `p_iptv.go` stream（约 155-160） | 原本已是固定文案 `channel unavailable` | **保留**（未改） | 波14 已泛化；本次加守卫测试锁定 |
| `portal_server.go:188` | `ps.fail(..., err.Error())` | 改 `publicErrOr(err, "认证失败，请重试")` | 未鉴权 captive portal，访客可见；错误可能来自微信上游 |
| `portal_server.go:194` / `:402` | `"授权失败："+err.Error()` | 改固定文案 + `log.Printf` 服务端留原文 | 访客无排障价值，原文可能含内部实现 |
| `portal_server.go:203` / `:406` | `"…请联系管理员："+err.Error()` | 去掉原文（该分支上一行原本就有 `log.Printf`） | 同上 |
| `portal_server.go:333` | SMS 发送 `err.Error()` | 改 `publicErrOr(err, "验证码发送失败，请稍后重试")` | 上游短信错误可能含 URL |
| `portal_server.go:363` | 微信 AuthorizeURL 错误原文 | 改固定文案 | 可能含上游 URL/参数 |
| `ac_routes.go:120`（`acAuth`） | store 读失败直接把 `err.Error()` 回给带 `X-AC-Token` 头的请求 | 改固定 `"存储暂不可用"` + `log.Printf` 原文 | **预鉴权路径**：任何匿名请求带该头即可触发 store 读失败分支，原文会带 store 路径 |

### 3.2 绝对路径外发（波14 点名）

| 位置 | 原状 | 处理 | 理由 |
|---|---|---|---|
| `p9.go:201`、`p9.go:229` | 响应 `"path": sessionsPath`（`/etc/ppp/peers/router-re-sessions.json`） | 改 `filepath.Base(sessionsPath)` | 内部布局不外发；前端只用它展示文件名 |
| `p9.go:48` | IPv6 ND live `error: err.Error()` | 改 `sanitizeErrDetail` | sysctl 读失败会带 `/proc/sys/...` |
| `p9.go:118` | PD hook 日志 `herr.Error()` | 改 `sanitizeErrDetail(herr)` | hook 内部路径 |
| `p9.go:220,225` | 会话校验 / 保存失败原文 | 改 `sanitizeErrDetail` | 保存错误带 `/etc/ppp/...` |
| `technitium.go:473` | 双错误拼接，原文直写 | 两侧都走 `sanitizeErrDetail` | 配置目录路径 |
| `p126.go:30,38` | 文档核查错误原文 | 改 `sanitizeErrText/sanitizeErrDetail` | 含仓库绝对路径 |
| `scan_routes.go:65` | `errStr` 原文 | 改 `sanitizeErrText(errStr)`（第 58 行的原文仍保留给 `executable file not found` 判定） | 既有判定逻辑不变 |

### 3.3 管理员 detail 去路径（改）

以下均为 `s.auth` 后的端点，保留摘要、只做去路径/限长（每行一处，行号为改后）：

| 文件 | 行号 | 说明 |
|---|---|---|
| `appid.go` | 130,140,173,198,203,216,246,251,273 | multipart/zip 解析、导入失败 |
| `technitium.go` | 101,144,170,194,215,225,235,268,272,282,292,303,334,338,343,353,407,412,439,451,454,476,473 | 配置加载/保存、上游 API 失败、回读校验 |
| `alertrules_routes.go` | 121,148,166,183,199 | 规则加载/保存 |
| `alertengine.go` | 72,73,92,105 | 指标采集失败 `Reason` |
| `ddns.go` | 33,46,50,72,88,100,118,123,128,134,159 | 持久化/公网 IP 探测/NTP |
| `threat.go` | 57,79,83,98,123,129,193,232,237 | nft 下发/规则拉取 |
| `ipv6.go` | 14,28,37,41,56,60,64,81,85,111 | 地址增删/状态 |
| `wan_access.go` | 115,123,130,160,165,192,196,202,210,297,335 | peers/chap-secrets 写入、PPPoE 拨号 |
| `dhcp_options_ext.go` | 87,97,119,124,139,149 | options 校验/持久化（`detail` 字段） |
| `dhcp_lease_ext.go` | 56,66,95,100,133,141 | 租约回收/静态绑定 |
| `ac_routes.go` | 374,649,676 | `acStoreErr` 汇聚点、token store 读写 |
| `p16.go` | 119,136,145,259 | WireGuard/记录写入与保存 |

### 3.4 保留（不改）及理由

| 位置 | 内容 | 理由 |
|---|---|---|
| `technitium.go:129,138,317,429` | `invalid body` / `invalid base_url` | JSON 解码与 URL 校验文案，仅来自请求体；`invalid base_url` 直接指出用户填错的值，运维价值高于泄漏风险（无内部地址） |
| `alertrules_routes.go:134` | `invalid body` | 同上 |
| `p9.go:57,61,93,97,153,163,209` | `invalid body` / `invalid nd|pd|mirror config` / `invalid session` | 校验器产出，内容为字段约束说明 |
| `ac_routes.go:423,489,612,664` | `invalid json` | 解码器文案 |
| `p_iptv.go` stream 155-160 | 固定 `channel unavailable` | 已是泛化文案（波14 已修） |
| `alertengine.go` 其余 `Reason` 文案 | 中文固定说明 | 不含错误原文 |

未发现 `debug.Stack()` / panic 栈写进响应（与波14 结论一致）。

## 4. 验证

构建（在 `HEAD + 本 lane 文件` 的干净 worktree 中执行，避免并行 lane 未完成的
`server.go` 引用干扰；主工作树同一时刻被其他 lane 改到编译不过，见 §5）：

```
$ CGO_ENABLED=1 go build ./...
rc=0

$ CGO_ENABLED=1 go test ./internal/server/ \
    -run 'TestAC|TestAppId|TestAppID|TestAppid|TestTechnitium|TestSanitize|TestPublic|TestMultiDial|TestPortal|TestDHCP|TestDDNS|TestIPv6|TestIptv|TestScan|TestAlertRules|TestAlert' -count=1
ok  github.com/jimwong/router-re/mgmtd/internal/server  79.0s
```

新增测试 6 个（`errsanitize_test.go`）全绿，其中：
`TestSanitizeErrTextStripsAbsolutePath`、`TestSanitizeErrTextKeepsURLHostPort`、
`TestSanitizeErrTextStripsStackFrames`、`TestSanitizeErrTextTruncates`、
`TestPublicErrTextHidesUpstreamAndHost`、`TestPublicErrorSurfacesDoNotEchoRawErrors`、
`TestMultiDialResponseHidesAbsolutePath`。

探活（只读 GET，未触碰任何变更型端点，尤其未调用 `/api/v1/system/reboot` 等）：
登录 `POST /api/v1/auth/login` 取 Bearer 后 `GET /api/v1/pppoe/multidial` 断言
`path` 为基名；单测内已完成同一断言，未对运行中的 127.0.0.1:9090 做写操作。

## 5. 边界与说明

- 主工作树 `mgmtd/internal/server/server.go` 在同一时刻被其他 lane 修改并引用了
  尚未落盘的 handler（如 `handleVPNEasyTierPreview`、`handleAuthSmsSend`），
  因此主树 `go build ./...` 当前被这些**非本 lane** 的未定义符号阻塞；本 lane
  所有文件在 `HEAD + 本 lane 改动` 的 worktree 中 `build rc=0`、测试全绿。
  本 lane 未对 `server.go` 做任何注册行的内容改动（注册行上可见的 diff——
  `handleEasyTierPreview → handleVPNEasyTierPreview` 等改名与新增路由——来自
  并行 lane；一次包级 `gofmt` 只可能带来空白对齐，`git diff -w` 可区分）。
- 未做全仓 959 处 `err.Error()` 的机械替换：docker/p15/policy 等文件不在波14
  点名范围，且大多为管理员排障文案；本 lane 按「未鉴权/低权限 + 绝对路径 +
  波14 点名文件」三条边界收口，避免大范围文案变更带来的回归面。
- 回滚：删除 `errsanitize.go` / `errsanitize_test.go`，`git checkout --` 上述
  16 个文件即可；无数据/配置迁移。
