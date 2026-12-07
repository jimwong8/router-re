# wave08-audit-rest

任务 id：wave08-audit-rest
日期：2026-12-08
范围：`docs/ikuai-vs-routerre-feature-comparison.md` 中尚未被既有审计覆盖的类别。
既有审计已覆盖第 1/2/3/4/5/7/9 类（见 audit-20261208-auth.md、audit-20261208-devnet.md、audit-20261208-misc.md），
本次重核剩余类别：**第 6 类 无线服务**、**第 8 类 日志中心**。

第 8 类（日志中心）表内 2 行均为 ✅，不含 ❌/⚠ 行，按任务口径无项需重核（下方附说明，不计入计数）。

## 计数汇总

总数 = ✅ + ⚠ + ❌ = 5 项，与下方逐项表行数一致。

| 判定 | 数量 |
|---|---|
| ✅ 已实现 | 0 |
| ⚠ 部分实现 | 1 |
| ❌ 真缺失 | 4 |

## 逐项表（第 6 类 无线服务）

| 功能 | 判定 | 代码证据 | HTTP证据 |
|---|---|---|---|
| AP 管理/分组/批量配置（AC） | ❌ 真缺失 | `mgmtd/internal/wireless/ssid.go:1-6` 包注释明确声明不实现 AC（"deliberately does NOT implement an AC"，需 CAPWAP/厂商协议与真机验证）；全仓 grep `capwap` 仅命中该注释，无 AC 管理包；`server.go:458-459` 仅注册 2 条 ssids 路由，无 AP 管理路由 | GET /api/v1/wireless/aps → 404 `404 page not found`；GET /api/v1/ac/aps → 404；GET /api/v1/ac/status → 404（无 token 时已注册路由返回 401、未注册返回 404，故 404 可判定路由不存在） |
| Mesh / 快速漫游 / 漫游灵敏度 | ❌ 真缺失 | 无 802.11r/k/v 或无线漫游代码，grep `roam/漫游` 在 `mgmtd` 下 0 命中；`internal/server/p_sdwan.go:15-22` 中的 `mesh` 是 SD-WAN 站点拓扑（store key `mesh`，GET/POST /api/v1/sdwan/mesh），与 Wi-Fi Mesh 无关 | GET /api/v1/wireless/mesh → 404 `404 page not found`；（对照）GET /api/v1/sdwan/mesh → 200 `{"local":"","mesh":null}`，证明存在的是 SD-WAN mesh 而非无线 Mesh |
| 信道扫描 / 干扰分析 / 无线网优 | ❌ 真缺失 | 全仓 grep `"iw"|iwlist|iw dev|scan wifi|survey` 0 命中；无扫描/干扰分析包；`nettools2` 中无无线工具 | GET /api/v1/wireless/scan → 404 `404 page not found` |
| WPA3 / MLO(WiFi7) / 三频 | ⚠ 部分实现（缺 MLO/WiFi7 与三频/6GHz；仅 WPA3 渲染与 2.4G 固定） | WPA3-SAE 有渲染：`mgmtd/internal/wireless/ssid.go:107-111`（hostapd `ieee80211w=2` + `wpa_key_mgmt=SAE`）、`ssid.go:157-159`（wpa_supplicant `proto=WPA3`/`key_mgmt=SAE`）、`ssid.go:30,52` 校验白名单含 `wpa3`；缺：`SSID` 结构体无频段/band 字段（`ssid.go:16-22`），hostapd 渲染硬编码 `hw_mode=g` + `channel=1`（`ssid.go:104-105`）= 仅 2.4GHz；grep `mlo|wifi7|6ghz` 0 命中 | GET /api/v1/wireless/ssids → 200 `{"ssids":[]}`（只暴露 SSID 列表，结构无 band/MLO 字段；写路径 POST 未探测以保持只读） |
| AC 状态统计 | ❌ 真缺失（源文件"端点返回空列表"的说法不成立：端点根本未注册） | 无 AC 状态 handler；`mgmtd/internal/cloud/policy.go:50` 仅把 `"/api/v1/wireless/clients"` 列入云端只读白名单字符串，但 `server.go` 与全仓均无该路由注册（grep 仅此一处命中），属白名单悬空引用 | GET /api/v1/wireless/clients → 404 `404 page not found`（非空列表，而是无路由） |

## 第 8 类 日志中心（无 ❌/⚠ 行，不计入计数）

表内两行（11 类日志 / 告警系统）在源文件均为 ✅，原文已附代码与 9090 实测证据（`internal/logcenter`、`internal/fwlog`、`internal/alerting`、`internal/notify`；GET /api/v1/audit/events、GET /api/v1/alerts/rules 200），本次无 ❌/⚠ 项需重核。

## 工作树与运行实例一致性

- 运行实例：PID 1959711，`/home/jimwong/projects/router-re/mgmtd/mgmtd`，启动于 2026-12-08 02:58:07，监听 9090。
- 二进制 mtime 2026-12-06 05:13，`mgmtd/internal/server/server.go` mtime 2026-12-08 02:34；但 `git diff` 显示 server.go 无未提交改动（工作树与 HEAD 一致），`ssid.go` 自 2026-11-02 未变（md5 `7f88ad89068b62856b32a818bbb02a5e`）。
- 实测行为与工作树一致：仅 `/api/v1/wireless/ssids` 注册（无 token 401，带 token 200）；其余无线相关路径均 404。故本报告各项不存在工作树/实例判定冲突；所有 404 均为真实无路由，而非旧二进制导致。

## 方法说明

- 只读：未修改任何既有代码/配置/文档，未运行 go build/go test，未执行 scripts/ 下脚本，未 git commit；唯一写入文件为本报告。
- 每个端点均先 `POST /api/v1/auth/login`（admin）取 Bearer token 再 GET；并以"无 token 时已注册路由 401 / 未注册路由 404"的对照证明 404 代表路由缺失而非鉴权拒绝。
