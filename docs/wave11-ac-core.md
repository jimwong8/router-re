# w11-ac-core — 轻量 AC：AP 注册表 + 模板 + 配置拉取 + 心跳

任务 id：**w11-ac-core**

改动文件：`mgmtd/internal/server/ac_routes.go`（填实现，注册行方法+路径逐字未动）+ 新增 `mgmtd/internal/server/ac_routes_test.go`。未改 `server.go`（`s.registerACRoutes(s.mux)` 调用行为主控预建，server.go:449）、未 git commit。

## 端点表

| 方法 | 路径 | Handler | 说明 |
|---|---|---|---|
| GET | `/api/v1/ac/aps` | `handleACAPList` | 注册表列表；`online` 按 last_seen 5 分钟内计算（读时重算，不信存储里的旧值）；响应 `{aps,count}` |
| POST | `/api/v1/ac/aps` | `auditWrap("ac.aps.set", handleACAPUpsert)` | upsert `{mac,name,ip,model}`；MAC 校验归一化小写冒号（非法 422/13961）；空字段保留旧值，`last_seen` 只由心跳刷新 |
| GET | `/api/v1/ac/template` | `handleACTemplateGet` | 读模板；`wpa_passphrase` 不回显明文，只回 `wpa_passphrase_set` 布尔 |
| POST | `/api/v1/ac/template` | `auditWrap("ac.template.set", handleACTemplateSet)` | band 白名单 2.4g/5g/6g（空归一 2.4g）；channel=0 用频段默认，非 0 按频段范围校验（2.4g:1-14；5g:36-64/100-144/149-165；6g:1/5/9…233）；`wpa_passphrase` 三态：不传=保留、""=清除、非空=设置（8-63 无控制字符）；SSID 非空≤32 字节无控制字符 |
| GET | `/api/v1/ac/config/{mac}` | `handleACConfig` | 未注册 → 404/13962；已注册但模板未配置 → 422/13961（不给 AP 半截配置）；已注册 → 模板 JSON（**含明文 passphrase**，AP 起 hostapd 必需）+ hostapd 配置片段文本 |
| POST | `/api/v1/ac/heartbeat` | `auditWrap("ac.heartbeat", handleACHeartbeat)` | `{mac,ip,model}` upsert 并刷新 last_seen；未注册自动注册（name 留空待管理端补） |

鉴权：全部端点 `s.auth` 包裹（含 config 拉取——拉取响应含明文 passphrase，必须鉴权）；三个写端点加 `s.auditWrap`。**AP 侧独立 token 为后续项**：当前 AP 拉配置/心跳用的也是管理员 Bearer，建议后续给 AP 发独立长效 token 并限权（本次未做，报告注明）。

## store 键

| 键 | 内容 |
|---|---|
| `ac` / `ap/<mac>` | `acAP` JSON（mac/name/ip/model/online/last_seen；mac 为小写冒号形式） |
| `ac` / `template` | `acTemplate` JSON（ssid/band/channel/wpa_passphrase/hidden） |

枚举方式：`config.Store` 接口无枚举，注册表列表经 `Export()`（FileStore/MockStore 均实现）按前缀 `ac.ap/` 扫描；未实现 Export 的 Store 降级返回空列表不报错。

错误码：13961（请求非法：JSON 解析 400 / 校验失败 422）、13962（AP 未注册 404）、13963（store 读写失败 500）——主控在桩文件预冻结，未新增。

## hostapd 片段渲染

复用 `internal/wireless.RenderHostapd`（ssid/hw_mode/wpa 全套，band→hw_mode+默认信道映射与 wireless 一致），模板显式 channel 时覆盖 `channel=` 行，hidden 追加 `ignore_broadcast_ssid=1`。口令为空时保持 wpa=2 不带 passphrase——hostapd 启动失败为显性故障，不静默降级开放网络（wireless 包修过的真实事故，不在 AC 复活）。

## 测试结果

`cd mgmtd && CGO_ENABLED=1 go build ./...`：**rc=0**。

`go test ./internal/server/ -run 'TestAC' -count=1 -v`：**7/7 PASS**（每例 0.67-0.76s，走真实 mux + 真实鉴权层）：

1. `TestACAPListEmpty` — 空注册表 200/count 0
2. `TestACAPRegisterAndList` — 注册（连字符大写 MAC）→ 归一化小写冒号；未心跳 online=false；列表 count/字段一致
3. `TestACTemplateRoundtripNoPlaintext` — POST 带 `super-secret-pass-123`，GET 响应全文不含明文、`wpa_passphrase_set=true`；band 往返一致；非法 band 422/13961
4. `TestACConfigUnregisteredIs404` — 未注册拉取 404/13962
5. `TestACHeartbeatRegistersAndRefreshes` — 心跳自动注册、online=true、last_seen 落盘并在列表反映
6. `TestACInvalidMACIs422` — 4 种非法 MAC 全 422/13961 且不落盘
7. `TestACConfigPullRendersSnippet` — 拉取片段含 `ssid=Office/channel=44/hw_mode=a/wpa=2/wpa_passphrase=…/ignore_broadcast_ssid=1`（显式 channel 覆盖默认 36→44 生效）

全包回归 `go test ./internal/server/ ./internal/wireless/ -count=1`：见文末「回归终值」。

## 回归终值

`go test ./internal/server/ -count=1`：**ok（184.6s）**；`go test ./internal/wireless/ -count=1`：**ok**。全包无回归。

## 补记（主控/复核用）

- 管理端 upsert 不清 `last_seen`：改名/改 IP 不打断在线判定，在线状态唯一驱动源是心跳。
- `POST /api/v1/ac/aps` 空 body 会先撞全局空体守卫（既有行为），未到 handler，属既有契约非本 lane 改动。
- config/{mac} 模板未配置分支用 422/13961 而非 13962：13962 语义冻结为「AP 未注册」，模板缺失属请求侧条件不满足，不复用未注册码。

## 主控复核注记（2026-12-08）

主控活体复跑（临时实例）：列表空→注册→模板往返不回明文（wpa_passphrase_set 布尔）→config 拉取 404/200 分支→心跳自动注册刷新→非法 MAC 422，全部与报告一致；7 个单测复跑 PASS。
