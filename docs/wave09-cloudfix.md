# w9-cloudfix — cloud 策略白名单悬空引用修复

## 结论

- 处置：**实现 `GET /api/v1/wireless/clients`**，而不是删除白名单条目。
- 理由：前端确实会调用该路径（`web/src/views/CloudConsole.vue:729` 的 `execPaths` 远程执行下拉项），删掉白名单会让云端控制台选到该项时直接 403/拒绝，属于把 404 换成 403，没有修好能力缺口。
- 实现：复用现有 `/api/v1/clients` 的合并数据逻辑（`handleGetClients`：`ip neigh` + DHCP 租约），**没有新写无线采集**。因此该端点返回的是设备全部已发现终端（含有线），不是无线专用列表；当前仓库没有无线关联/AC 侧数据源，不臆造字段。
- 白名单条目 `mgmtd/internal/cloud/policy.go:50` 保留不动，悬空引用已由真实路由补齐。

## 1. 白名单在 cloud 包里怎么用

`mgmtd/internal/cloud/policy.go` 定义设备侧二次校验（默认拒绝）：

- `allowedReadPrefixes`：仅 GET 可穿透隧道的路径前缀，`/api/v1/wireless/clients` 在第 50 行。
- `allowedWrites`：极小写操作集合，必须带控制台二次确认。
- 调用方：
  - `mgmtd/internal/cloud/agent.go:386`：设备 agent 收到云端 exec 帧后先 `PathAllowed(f.Method, f.Path)`，防止云端被拿下后打穿设备内网。
  - `mgmtd/internal/cloud/service.go:633`：云端下发前再校验一次；`service.go:639` 用 `NeedConfirm` 判写操作。
  - `service.go:514` / `service.go:1004`：`AllowedList()` 把能力边界展示给控制台。
- 结论：白名单是**设备侧 ACL**，不是装饰性字符串；路径悬空 = 云端控制台能看到/选择、设备端却 404。

## 2. 前端调用核查

- `web/src/views/CloudConsole.vue:729`：`execPaths` 数组包含 `'/api/v1/wireless/clients'`。
- 该数组绑定单设备远程执行的路径下拉框，选中后走 `POST /cloud/v1/devices/{id}/exec`，由服务端按白名单转发到设备。
- 构建产物 `mgmtd/internal/server/webdist/assets/cloud-*.js` 同样包含该路径（线上控制台可见）。
- 另有 `web/src/views/CloudConsole.vue:1134-1137` 的概览探测固定请求 system/stats/interfaces/wan，不涉及本端点。

判定：前端**确实有调用入口**（用户可选可执行），因此按任务规则选择“实现 + 保留白名单”。

## 3. 最终处置与理由

| 方案 | 结果 |
|---|---|
| 删除 `policy.go:50` | 云端控制台仍会展示该选项，执行时被设备侧 ACL 拒绝（403），能力缺口从 404 变成 403，且与前端下拉框不一致 |
| 实现路由（已采用） | 保留白名单语义，云端执行返回真实终端列表，404 消除，前端无需改动 |

实现刻意不新建 `wireless` 采集逻辑：仓库现有无线包只有 SSID 配置（`internal/wireless`），没有 station/关联表读取；`client.List` + `dhcp` 租约合并是唯一真实终端数据源。复用 `handleGetClients` 也保证两个端点响应形状完全一致。

## 4. 改动文件清单

- `mgmtd/internal/server/server.go:459`（+1 行，唯一获准的 server.go 改动）：
  `s.mux.HandleFunc("GET /api/v1/wireless/clients", s.auth(s.handleGetClients))`
- `mgmtd/internal/server/wireless_clients_route_test.go`（新增）：断言路由已注册（未登录 401 JSON 而非 mux 纯文本 404）、登录后 200、`clients`/`count` 结构正确、字段集合与 `/api/v1/clients` 一致。
- `mgmtd/internal/cloud/policy_wireless_clients_test.go`（新增）：断言 `GET /api/v1/wireless/clients` 被设备侧白名单放行且不要求写确认。
- `docs/wave09-cloudfix.md`（本报告）。

未改 `policy.go`、未改 `web/src`、未 git commit、未重启 9090 上不属于本任务的实例。

## 5. 测试结果

```
$ cd mgmtd && CGO_ENABLED=1 go build ./...
BUILD_RC=0

$ go test ./internal/cloud/ -count=1
ok  github.com/jimwong/router-re/mgmtd/internal/cloud  3.124s
CLOUD_RC=0

$ go test ./internal/server/ -run 'TestWirelessClientsRouteRegistered|TestAllSourceRoutesAreRegistered' -count=1
--- PASS: TestAllSourceRoutesAreRegistered (0.35s)   # 已校验 539 条路由全部真实注册
--- PASS: TestWirelessClientsRouteRegistered (0.66s)
ok  github.com/jimwong/router-re/mgmtd/internal/server  1.036s
SERVER_RC=0

$ go test ./internal/server/ -count=1        # 整包回归
ok  github.com/jimwong/router-re/mgmtd/internal/server  164.748s
FULL_SERVER_RC=0
```

真实实例端到端（临时二进制 + 端口 19093，未碰 9090）：

```
GET /api/v1/wireless/clients（无 token） -> HTTP 401
{"code":"10003","detail":"missing token","message":"unauthorized"}

GET /api/v1/clients          -> HTTP 200, clients=26
GET /api/v1/wireless/clients -> HTTP 200, clients=26
keys_equal: True   sample_equal: True
```

- 401 而非 404 证明路由已进入鉴权链；200 与字段一致证明复用了真实 clients 数据逻辑。
- `gofmt -l` 对 `server.go` 有报错，diff 定位在 `handleGetClientLimits`（第 2700 行附近）的既有未格式化代码，非本任务新增行；未整体格式化以免覆盖并行工人在该文件上的改动。

## 6. 遗留观察（超出本任务范围，未修）

同为 `allowedReadPrefixes` 的其余条目中，以下路径与 `server.go` 实际注册不一致，同样属于悬空引用：

- `/api/v1/tailscale/config|status` → 实际为 `/api/v1/vpn/tailscale/...`
- `/api/v1/easytier/config|status` → 实际为 `/api/v1/vpn/easytier/...`
- `/api/v1/vpn/servers`、`/api/v1/alerts`、`/api/v1/route/table` → 全仓无对应 GET 路由

本任务仅获准为 `wireless/clients` 加一行注册，故未处理；建议后续统一做“白名单路径 ↔ mux 路由”一致性守卫（本次未加，因会立即命中上述存量项）。
