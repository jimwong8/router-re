# w10-portal — Portal 一键认证真实网关对接（短信 webhook + 微信网页授权）

任务 id：w10-portal

## 主控接线注记（2026-12-08，主控已完成第 5 节待办接线）

工人交付 portalauth 包后，主控完成路由接线收口：
- `portal_server.go`：启动时按 `portalauth.LoadConfig(s.store, os.Getenv)` 构建 SMS/WeChat 客户端；新增终端侧路由 `POST /portal/sms/send`（限流+邻居表识设备+webhook 下发）、`GET /portal/wechat/authorize`（state 随机暂存+302 跳转）、`GET /portal/wechat/callback`（state 校验→code 换 openid→授权→nft 重下发→303 回首页）。
- `checkCredential`：sms 改为真实 `Verify(phone, code)`；wechat 从 onepress 无条件放行中拆出，改为真实 `ExchangeCode`（无 code/未配置明确拒绝）；onepress 保持原语义。
- `authportal/template.go`：sms 模板改为「获取验证码」独立表单 + 登录表单双表单；wechat 模板改指 `/portal/wechat/authorize`。
- 验证：新增 `portal_wiring_test.go`（httptest webhook 全链路：下发→错误码拒绝→正确码通过→复用拒绝；微信未配置拒绝）PASS；`go test` server/authportal/portalauth 全绿；活体实例上页面渲染含 sms/send 表单、wechat/authorize 未配置时 503 明确拒绝。短信 send 在活体受邻居表门禁限制（环回测试环境无邻居条目时 503），终端真实 LAN 设备不受影响。

## 结论

- 已实现独立网关包 `mgmtd/internal/portalauth`：真实 HTTP 短信 webhook 下发/校验、微信网页授权 URL + code 换 openid；未配置明确拒绝，失败如实透传，不假成功、不泄露 secret。
- 单测 12/12 PASS；`CGO_ENABLED=1 go build ./...` rc=0；临时实例 E2E 4/4 PASS。
- **未注册任何 HTTP 路由**：任务明确禁止改 `mgmtd/internal/server/server.go`。`scripts/wave10_portal_e2e.sh` 实测 `/api/v1/portal/sms/send` 仍为 mux 404（符合本任务边界）。接线点见第 5 节，待主控处理。
- 未改 `server.go`、未改 `portal_server.go`、未 git commit。

## 1. 现状清单

### 已有

| 层 | 位置 | 能力 |
|---|---|---|
| 管理 API | `mgmtd/internal/server/server.go:577-583,743-745` | `GET/POST /api/v1/portal/config`、`GET /portal/clients`、`POST /portal/authorize|revoke|logout`、`GET /portal/status`、`GET /portal/templates`、`POST /portal/template`、`GET /portal/preview` |
| 终端认证服务 | `mgmtd/internal/server/portal_server.go` | 独立端口监听；`GET /` 渲染模板，`POST /portal/auth` 校验凭证 → 邻居表反查 MAC → `portal.Manager.Authorize` → 重写 nft |
| 模板/渲染 | `mgmtd/internal/authportal/template.go` | 内置 password/voucher/sms/wechat；`RenderHTML` 按 kind 输出手机号+验证码或一键按钮；XSS/伪协议校验完整 |
| 授权与 nft | `mgmtd/internal/portal/{manager,apply}.go` | MAC/IP 授权集合、nft 渲染与应用 |
| 前端 | `web/src/views/Portal.vue` | 只调 config/clients/status/authorize/revoke/logout，无短信/微信配置项 |
| 前端 | `web/src/views/AuthPortal.vue` | 只调 templates/template/preview，模板 kind 可选 sms/wechat，但仅是页面模板 |

### 缺失（审计属实）

1. `portal_server.go:201 checkCredential()` 中：
   - `case "onepress", "wechat": return nil` —— 微信认证目前是**无条件放行**，不是真实授权；
   - `case "sms": return fmt.Errorf("短信认证尚未配置")` —— 无下发、无校验；
2. 无短信 webhook 客户端、无验证码生成/存储/过期/一次性校验；
3. 无微信 `code -> openid` 调用，无 appId/appSecret 读取，无授权跳转 URL；
4. 无 `sms_webhook_url/token/template`、`wechat_appid/appsecret` 配置读写（`POST /portal/config` 只接受 enabled/port/minutes/auth_method/auth_password）；
5. 无发送验证码/微信回调路由（受本任务“禁止改 server.go”约束，未擅自注册）。

## 2. 实现内容

新增包 `mgmtd/internal/portalauth/`（不依赖 server，后续可直接 import）：

| 文件 | 内容 |
|---|---|
| `config.go` | `Config` + `LoadConfig(store, getenv)`：config store 的 `portal.*` 优先，env 回退；`Redacted()` 只回布尔/模板/appid，绝不回 token/secret/URL；错误类型 `*Error` 带稳定 `Code()`；超时默认 5s，上限 120s |
| `sms.go` | `SMS.SendCodeContext(ctx, phone)`：crypto/rand 生成 6 位码 → `POST {phone,code,template}` JSON → **仅 2xx 后**暂存；`Verify(phone, code)`：5 分钟 TTL、一次性、最多错 5 次、常量时间比较 |
| `wechat.go` | `WeChat.AuthorizeURL(redirectURI,state)`：`snsapi_base` 授权地址；`ExchangeCode(ctx, code)`：GET 官方 `sns/oauth2/access_token`，解析 openid，errcode/errmsg 原样带出 |
| `*_test.go` | config 2 + sms 5 + wechat 5 = 12 个用例 |

关键行为：

- **绝不假成功**：webhook 超时、网络不可达、非 2xx 都返回 `10613`，验证码不写入 pending；之后 `Verify` 必然失败。
- **未配置明确拒绝**：短信 `10612`，微信 `10614`，错误文本直接说明缺哪个配置项。
- **secret 不外泄**：网络错误不包装 `*url.Error`（其含完整 URL），统一报“不可达或超时”；微信错误只含 `errcode/errmsg`；`Redacted()` 不含 URL/token/secret。
- **参数安全**：请求体 `json.Marshal`，无 shell 拼接；SQL/命令参数不涉及。

## 3. 配置项

优先级：config store `portal.<key>`（非空） > 环境变量 > 默认值。

| config key | 环境变量 | 说明 |
|---|---|---|
| `portal.sms_webhook_url` | `PORTAL_SMS_WEBHOOK_URL` | 必填；短信网关 POST 地址 |
| `portal.sms_webhook_token` | `PORTAL_SMS_WEBHOOK_TOKEN` | 可选；非空时发 `Authorization: Bearer <token>` |
| `portal.sms_template` | `PORTAL_SMS_TEMPLATE` | 可选；默认 `portal-auth`，随请求体 `template` 下发 |
| `portal.wechat_appid` | `PORTAL_WECHAT_APPID` | 微信网页授权 appId |
| `portal.wechat_appsecret` | `PORTAL_WECHAT_APPSECRET` | 微信 appSecret；只用于请求，不返回 |
| `portal.gateway_timeout_sec` | `PORTAL_GATEWAY_TIMEOUT_SEC` | 1-120 秒，默认 5 |

webhook 请求样例：

```
POST <sms_webhook_url>
Content-Type: application/json
Authorization: Bearer <token>   # 仅配置了 token 时

{"phone":"13800138000","code":"123456","template":"portal-auth"}
```

## 4. 测试结果

```
$ CGO_ENABLED=1 go build ./...
BUILD_RC=0

$ go test ./internal/portalauth/ ./internal/portal/ ./internal/authportal/ -count=1
ok  internal/portalauth   0.222s   # 12/12 用例
ok  internal/portal       0.010s
ok  internal/authportal   0.014s
RC=0

$ scripts/wave10_portal_e2e.sh    # 临时二进制 :19118，自建 config/user，登录拿 token
PASS: GET portal/config
PASS: GET portal/templates
PASS: GET portal/preview
PASS: pending: /portal/sms/send not registered (404，符合禁止改 server.go)
RESULT: PASS 4/4
E2E_RC=0
```

覆盖的失败路径：未配置（10612/10614）、webhook 非 2xx（10613）、webhook 超时（10613）、下发失败后码不可验证、微信 errcode=40029 透传（10615）、微信 HTTP 502 透传、错误文本不含 appSecret、验证码一次性/错误码。

## 5. 未做项 / 待主控接线（因禁止改 server.go）

1. **短信认证接入终端流程**：`portal_server.go:201 checkCredential()` 的 `case "sms"` 改为 `gateway.SMS.Verify(r.FormValue("phone"), r.FormValue("code"))`；错误码 10612/10613/10616/10617 转成页面提示。
2. **发送验证码路由**：需新增（建议挂在 portal 终端服务 mux，不占管理 API）：`POST /portal/sms/send`，body `{phone}`，调用 `SMS.SendCodeContext`；若放管理 API 则需在 `server.go` 注册——本任务未做。
3. **微信网页授权**：`handlePage` 对 `kind=wechat` 不再直接渲染表单，而是 302 到 `WeChat.AuthorizeURL(<portal>/portal/wechat/callback, state)`；新增 `GET /portal/wechat/callback`，用 `ExchangeCode` 换 openid 后再走 `portalMgr.Authorize`。
4. **移除伪认证**：`checkCredential` 的 `case "wechat"` 目前 `return nil`，接线时必须删除该分支，否则微信模板仍是“点一下即放行”。
5. **管理端配置读写**：`handleSetPortalConfig`/`portalConfigFromStore` 在 `server.go`，本任务禁止修改。接线时增加上述 6 个字段，GET 响应使用 `Config.Redacted()`，POST 时 secret 空值表示“不修改”（参考现有 `AuthPassword *string` 三态做法）。
6. **前端**：`Portal.vue` 目前无短信/微信配置表单；接线后补 url/token/template/appid/secret（secret 只显示“已设置”）。
7. **验证码存储**：当前为单实例内存 map；若 portal 服务多实例/重启需换持久化或 Redis。单实例 mgmtd 场景可用。

## 6. 改动文件

- `mgmtd/internal/portalauth/config.go`（新增）
- `mgmtd/internal/portalauth/sms.go`（新增）
- `mgmtd/internal/portalauth/wechat.go`（新增）
- `mgmtd/internal/portalauth/config_test.go`（新增）
- `mgmtd/internal/portalauth/sms_test.go`（新增）
- `mgmtd/internal/portalauth/wechat_test.go`（新增）
- `scripts/wave10_portal_e2e.sh`（新增，临时实例 E2E）
- `docs/wave10-portal.md`（本报告）

未改：`mgmtd/internal/server/server.go`、`portal_server.go`、`web/src`、`internal/portal`、`internal/authportal`。
