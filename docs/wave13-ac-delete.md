# w13-ac-delete — AC 注册表删除 + 模板清空

任务 id：`w13-ac-delete`

## 1. 结论

- `DELETE /api/v1/ac/aps/{mac}` **在本 lane 开始前就已存在**（w12 收口时落地：
  `mgmtd/internal/server/ac_routes.go` 的 `handleACAPDelete` + 注册行，审计动作
  `ac.aps.delete`，测试在 `ac_delete_test.go::TestACAPDelete`）。本次未重写，
  只在 `ac_routes_test.go` 补了独立的往返用例 `TestACAPDeleteRoundTrip`（含
  MAC 归一化断言），避免删除语义只被一个文件钉住。
- `DELETE /api/v1/ac/template` **本次新实现**：清空模板，幂等。
- 路由注册全部落在 `mgmtd/internal/server/ac_routes.go` 的 `registerACRoutes()`
  内；`server.go` 未改动（`server.go:449` 已有 `s.registerACRoutes(s.mux)`，
  因此注册行对 `server.go` 的装配可见）。

## 2. 端点契约

### 2.1 DELETE /api/v1/ac/aps/{mac}（既有，w12）

| 项 | 值 |
|---|---|
| 鉴权 | `s.auth` |
| 审计 | `auditWrap("ac.aps.delete")` |
| 成功 | `200 {"deleted":true,"mac":"aa:bb:cc:dd:ee:ff"}`（mac 小写冒号归一） |
| 未注册 | `404` `code=13962` |
| MAC 非法 | `422` `code=13961` |
| store 故障 | `500` `code=13963` |

实现：`acNormalizeMAC(r.PathValue("mac"))` → 读 `ac/ap/<mac>` 判存在 → `store.Unset(ac, ap/<mac>)`。

### 2.2 DELETE /api/v1/ac/template（本次新增）

| 项 | 值 |
|---|---|
| 鉴权 | `s.auth` |
| 审计 | `auditWrap("ac.template.delete")` |
| 请求体 | 无（忽略） |
| 成功 | `200 {"cleared":true}` |
| 幂等 | 模板本来不存在时同样 `200 {"cleared":true}` |
| store 故障 | `500` `code=13963`（`errBody(13963,"ac store delete failed",...)`） |

实现：`s.store.Unset(acStoreSection, acTemplateOption)`，即删 `ac.template` 键。

**幂等选择与理由**：走"幂等 200"，不返回 404。`FileStore.Unset`/`MockStore.Unset`
对缺失键都是 no-op（`internal/config/filestore.go:125`、`mock.go:60`），语义天然
对齐；现场重试或重复下发"清空"时后置条件已成立，再报错只会让编排脚本变复杂。
AP 删除则不同——404 有诊断价值（误删/删错 MAC 要能看出来），且 AP 注册表是
"有/无"列表，保留 404 与 mesh 删除一致。

**错误码**：未新增错误码。`13961-13963` 是 w11-ac-core 冻结的 AC 段
（bad request / not found / store），本端点唯一的失败面是 store 写入，沿用 13963。
任务书里"错误码从 10480 起"与本文件既有 AC 段冲突，按文件内既有约定接续，
不另开段（同一模块两套码段会让现场按 code 检索失效）。

## 3. 清空模板后的可观测行为（已用单测钉死）

- `GET /api/v1/ac/template` → `200`，默认视图：`ssid=""`、`band="2.4g"`、
  `channel=0`、`hidden=false`、`wpa_passphrase_set=false`
  （`handleACTemplateGet` 对 nil 模板返回 `&acTemplate{Band:"2.4g"}`）。
- `GET /api/v1/ac/config/{mac}`（AP 已注册）→ `422` `code=13961`，
  `error="template not configured"` —— 显性失败，不给 AP 下发半截配置。
- AP 注册表不受影响（模板与 AP 注册是两个键）。

## 4. 改动清单

| 文件 | 改动 |
|---|---|
| `mgmtd/internal/server/ac_routes.go` | 新增 `handleACTemplateDelete`；`registerACRoutes` 内加 1 行注册 |
| `mgmtd/internal/server/ac_routes_test.go` | 新增 `TestACAPDeleteRoundTrip`、`TestACTemplateDeleteRoundTrip`、`TestACDeleteRequiresAuth` |
| `docs/wave13-ac-delete.md` | 本报告 |

未改动：`mgmtd/internal/server/server.go`（按任务约束）、任何其他 lane 文件。
无 git commit。备份：`ac_routes.go.bak-w13-<ts>`、`ac_routes_test.go.bak-w13-<ts>`。

## 5. 验证结果（真实执行）

```
$ cd mgmtd && CGO_ENABLED=1 go build ./...
rc=0

$ gofmt -l internal/server/ac_routes.go internal/server/ac_routes_test.go
（无输出）

$ CGO_ENABLED=1 go test ./internal/server/ -run 'TestACAPDelete|TestACTemplate|TestACDelete|TestACConfig|TestACAP|TestACHeartbeat|TestACInvalidMAC|TestACToken|TestACDevice' -v
--- PASS: TestACAPDelete (0.68s)
--- PASS: TestACAPListEmpty (0.75s)
--- PASS: TestACAPRegisterAndList (0.81s)
--- PASS: TestACTemplateRoundtripNoPlaintext (0.89s)
--- PASS: TestACConfigUnregisteredIs404 (0.69s)
--- PASS: TestACHeartbeatRegistersAndRefreshes (0.75s)
--- PASS: TestACInvalidMACIs422 (0.73s)
--- PASS: TestACConfigPullRendersSnippet (0.67s)
--- PASS: TestACDeviceEndpointsRequireAuth (0.73s)
--- PASS: TestACTokenAdminEndpoints (0.66s)
--- PASS: TestACDeviceTokenAuthFlow (0.67s)
--- PASS: TestACAPDeleteRoundTrip (0.70s)
--- PASS: TestACTemplateDeleteRoundTrip (0.82s)
--- PASS: TestACDeleteRequiresAuth (0.73s)
PASS
ok  github.com/jimwong/router-re/mgmtd/internal/server  10.326s

$ CGO_ENABLED=1 go test ./internal/server/ -run AC
ok  github.com/jimwong/router-re/mgmtd/internal/server  18.500s
```

### 运行态探活：不可用（如实记录）

任务前提称 mgmtd 跑在 `127.0.0.1:9090`。实测该端口**拒绝连接**
（`ss -ltnp` 无 9090；curl `Failed to connect ... 连接被拒绝`），前置 nginx 的
`http://127.0.0.1/api/v1/ac/*` 回 `502`。因此无法对运行中实例做 GET 探活；
本期判据 = 编译通过 + 单测全绿 + handler 代码存在性。
变更型端点（DELETE）按任务约束**未**对任何实例发起请求。

## 6. 测试覆盖点

`TestACTemplateDeleteRoundTrip`：注册 AP → 设模板（5g/44/口令）→ GET 有 ssid →
DELETE 200 `cleared:true` → GET 回默认视图 → 重复 DELETE 仍 200 → AP 已注册时
`GET /config` 回 422/13961。

`TestACAPDeleteRoundTrip`：连字符 MAC 注册 → 连字符路径删除 → 响应 mac 归一化为
小写冒号 → 列表 count=0 → 重复删 404/13962 → 非法 MAC 422/13961。

`TestACDeleteRequiresAuth`：无凭据 DELETE 两个端点均 401，且事后注册表与模板
均未被改动（防止 401 前先动 store 的写法）。
