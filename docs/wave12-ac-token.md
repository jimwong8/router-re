# w12-ac-token — AC AP 侧设备 Token 鉴权

任务 id: `w12-ac-token`
日期: 2026-12-08
状态: 已实现并通过单测；仅改动 `mgmtd/internal/server/ac_routes.go` 与 `ac_routes_test.go`，未 git commit。

## 为什么做

`GET /api/v1/ac/config/{mac}` 会下发**含明文 WPA passphrase** 的模板与 hostapd 片段。
此前该端点与 `POST /api/v1/ac/heartbeat` 只接受管理员 Bearer token，真实的 AP
（hostapd 侧脚本、无管理界面账号）无法自助拉取配置，只能由管理员把口令抄到 AP 上——
既不可运维，也让管理员 token 必须被复制到每台 AP 上，权限过大。本任务给 AP 侧加一个
**设备 token**：权限只覆盖 AP 需要的两个端点，可独立轮换/清除，不触碰管理员会话。

## 实现

文件: `mgmtd/internal/server/ac_routes.go`（注册行在文件内 `registerACRoutes`，
`server.go` 未改动，其调用行 `s.registerACRoutes(s.mux)` 保持原样）

1. 新增 store 键 `ac/ap_token`（单值，整台 AC 共用一个设备 token）
   - `acGetDeviceToken()` / `acSetDeviceToken()`：空串 = 清除（走 `Store.Unset`，
     不让"未设置"与"设成空串"在存储层混淆）。
2. 新增管理端点（仅 `s.auth` 管理员）：
   - `GET  /api/v1/ac/token` → `{"token_set": bool}`，不回明文（管理员也读不到旧值，
     轮换即重新 POST）。
   - `POST /api/v1/ac/token` `{"token": "..."}`（`s.auth + s.auditWrap("ac.token.set")`）
     → `{"token_set": bool}`。空串清除；非空要求 8-128 个可打印非空白 ASCII。
3. 新增中间件 `acAuth`，仅用于 AP 侧两个端点：
   - `X-AC-Token` 非空且与 store token **常量时间相等**（两侧先 SHA-256 再
     `subtle.ConstantTimeCompare`，耗时与 token 长度无关）→ 直接放行；
   - 其余情况回落 `s.auth`（完整管理员校验：会话代数、RBAC、空写体守卫）。
4. 注册行（`registerACRoutes` 内）：
   - `GET /api/v1/ac/config/{mac}` → `s.acAuth(s.handleACConfig)`
   - `POST /api/v1/ac/heartbeat` → `s.acAuth(s.auditWrap("ac.heartbeat", ...))`
   - 新增 `GET/POST /api/v1/ac/token` → `s.auth(...)`

错误码接在项目现有最大错误码（11910）之后顺序使用：
`11911` token 端点 body 解析失败、`11912` token 形态非法、`11913` store 读写失败。
（现有 13961/13962/13963 是 w11 AC 段的旧码，不重复占用。）

## 安全语义

- **失败关闭**：store 未设 token 时设备路径恒不成立，只认管理员 token。漏配不会
  意外把含明文口令的配置接口变成匿名可读。
- **清除即失效**：`POST {"token":""}` 后原设备 token 立刻 401；管理员不受影响。
- **不泄露**：GET/POST token 响应只有 `token_set` 布尔；401/500 响应不含配置内容；
  审计日志记录 `ac.token.set` 但目标只有路径，无 token 值。
- **最小权限**：设备 token 只能访问 config 拉取与 heartbeat，`/ac/aps`、`/ac/template`
  等仍然只认管理员 token。
- **常量时间**：比较前双方 SHA-256，避免长度差异带来的计时侧信道。
- 设备路径放行时不注入 `ctxKeyActor`，审计 actor 为 `-`，与管理员操作可区分。

## 测试

`mgmtd/internal/server/ac_routes_test.go` 新增：

| 用例 | 覆盖 |
|---|---|
| `TestACDeviceEndpointsRequireAuth` | 无凭据 config/heartbeat 401/10003；store 未设 token 时任意 X-AC-Token 仍 401 |
| `TestACTokenAdminEndpoints` | token 端点非管理员 401；过短 token 422/11912；设置后 GET 只回 token_set 且无明文；空串清除；GET 无 `token` 字段 |
| `TestACDeviceTokenAuthFlow` | 正确 X-AC-Token 拉取 200（含 hostapd channel=44）+ 心跳 200/online=true；错误 token 两处均 401；管理员 Bearer 两处仍 200；清除后设备 token 立即 401、管理员仍 200 |

实测（`mgmtd/` 目录，无 overlay）：

```
$ CGO_ENABLED=1 go build ./...          # rc=0
$ CGO_ENABLED=1 go test ./internal/server -run 'TestAC' -count=1 -v
--- PASS: TestACAPListEmpty ... 11 个 AC 相关用例全部 PASS
ok  github.com/jimwong/router-re/mgmtd/internal/server  6.954s
```

全量 `go test ./internal/server -count=1` 在同一工作副本上跑过一次：`ok`（178s）。

## 备注

- 期间另一个 lane 正在改 `portal_server.go`，一度令 `go build ./...` 失败
  （`redeemVoucherLocked` 返回值个数不匹配）。未修改该文件，等其提交后复测
  `CGO_ENABLED=1 go build ./...` rc=0。
- 运行中的 `127.0.0.1:9090` 是旧二进制，新端点要重启后才可见；本任务按要求
  未对运行实例做变更型探测，也未重启生产进程。
- 未执行 git commit。
