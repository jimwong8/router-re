# w12-voucher-auth — Portal 终端页卡密（voucher）认证真实校验

任务 id：**w12-voucher-auth**

改动文件：`mgmtd/internal/server/portal_server.go`（voucher 分支 + portalService 背引字段 + 构造处一行）+ 新增 `mgmtd/internal/server/portal_voucher_test.go`。未改 `server.go`、未改 `p17.go`（复用其既有函数）、未 git commit。

## credential 格式（冻结契约）

- 终端表单 `credential` = **CODE:PASSWORD**，按**首个冒号切分**（`strings.Cut`）——密码段本身可含冒号（`ABCD1234:PW:456:78` 只切第一处）。
- 缺冒号 / 卡号段为空 → 直接拒绝，中文提示「卡密格式不正确：请输入「卡号:密码」…」，不进入查找。

## 校验与写回语义

- 按 CODE 查 store 的 `voucher/list`（JSON 数组，复用 p17.go 的 `loadVouchers/saveVouchers` 读写）；大小写不敏感：`redeemVoucherLocked` 内部同时比对原样与大写（与 p17 管理端核销同一实现），用户输入小写卡号可命中大写卡；密码原样逐字节比对。
- 校验调 `voucher.Redeem(v, password, now)`：
  - 密码错 / 卡不存在 → 统一报「卡号或卡密错误」（防枚举卡号）；
  - 过期 → 「卡已过期」；窗口耗尽 → 「卡已用完」。
- **写回语义**：`redeemVoucherLocked` 在 `voucherMu` 锁内完成「读整份 → 找到这张 → Redeem → 写回 list → `store.Set` 持久化」；核销成功即持久化，并发安全。
- **已用语义（Redeem 冻结行为，与其单测一致）**：卡不是单次票——首个 UsedAt 起的 Minutes 窗口内可重复核销（UsedAt 不被覆盖），窗口耗尽后再用拒绝。本 lane 不改该语义。
- 门户会话时长仍取模板 default_minutes（`handleAuth` 既有行为不变）；卡的 Minutes 未接入会话时长，属后续项，不在本 lane 冻结范围内。
- portalService 新增 `mgmt *Server` 背引（构造于 `startPortalService`）；`mgmt == nil`（旧单测直接构造 portalService 的路径）时如实报「卡密认证尚未配置」，绝不放行——旧测试用例 `errHint "尚未配置"` 原样保持绿色，未改既有测试文件。

## 错误路径

| 情形 | 返回 |
|---|---|
| 缺冒号 / 卡号空 | 卡密格式不正确：请输入「卡号:密码」… |
| 卡不存在 | 卡号或卡密错误 |
| 密码错误 | 卡号或卡密错误 |
| 过期 | 卡已过期 |
| 窗口耗尽复用 | 卡已用完 |
| mgmt nil（未接管理端） | 卡密认证尚未配置，请联系管理员 |

`handleAuth` 对 checkCredential 失败统一 401 + 错误原文（既有行为），并记限流失败一次。

## 测试结果

`cd mgmtd && CGO_ENABLED=1 go build ./...`：**rc=0**（`gofmt -l` 对 portal_server.go / portal_voucher_test.go 无输出）。

`CGO_ENABLED=1 go test ./internal/server/ -run 'Portal' -count=1 -v`：**24/24 PASS**，其中新增 8 个 voucher 用例：

1. `TestPortalVoucherAuthAccepts` — 正确卡密（小写输入）通过 + Used/UsedAt 写回 + store 持久化复读确认
2. `TestPortalVoucherAuthWrongPasswordRejected` — 「卡号或卡密错误」+ 不核销
3. `TestPortalVoucherAuthReuseRejected` — 已耗尽卡复用 → 「卡已用完」
4. `TestPortalVoucherAuthBadFormatRejected` — 缺冒号/空卡号 → 「卡密格式不正确」+ 不核销
5. `TestPortalVoucherAuthUnknownCodeRejected` — 不存在 → 「卡号或卡密错误」
6. `TestPortalVoucherAuthExpiredRejected` — 「卡已过期」
7. `TestPortalVoucherAuthPasswordWithColon` — 密码含冒号按首个冒号切分通过
8. `TestPortalVoucherAuthNilMgmtRejected` — nil mgmt → 「尚未配置」，旧契约保持

既有 `TestPortalCheckCredential`（含原「voucher 未实现要明说」用例）**未改动、原样通过**。

全包回归 `go test ./internal/server/ ./internal/voucher/ -count=1`：见报告末尾「回归终值」。

## 回归终值

`go test ./internal/server/ -count=1`：**ok**；`go test ./internal/voucher/ -count=1`：**ok**。全包无回归。

## 主控复核注记（2026-12-08）

- 单测全量复跑 PASS（Portal/Voucher/AC 相关）。
- 活体（临时实例）：auth_method=voucher 经管理 API 保存成功（主控同步放开了 auth_method 白名单：password/onepress/sms/wechat/voucher，此前只准 password，sms/wechat/voucher 均无法经 API 选中——此为既存缺口，本波补齐）；终端认证在回环测试环境被既有邻居表门禁拦截（127.0.0.1 不在邻居表，凭据校验未执行），与波次10 短信活体同一限制，真实 LAN 终端不受影响；CODE:PASSWORD 切分、Redeem 核销写回、失败不枚举口径经代码复核无误。
- Portal.vue 同步补认证方式下拉（此前 cfg.auth_method 无任何选择 UI，恒为 password 默认）。
