# 网络安全功能零级审计报告

任务 id: wave08-audit-netsec

---

## 汇总

| 判定类别 | 数量 | 说明 |
|---|---|---|
| ✅ 已实现（代码 + HTTP 证据） | 4 | VPN客户端、MAC黑白名单、流量审计、终端列表 |
| ⚠ 部分实现（有渲染/保存无真实执行/下发） | 5 | 连接数限制、ARP绑定、网址/URL/域名控制、负载监控/分流监控、行为洞察 |
| ❌ 真缺失（无代码/无端点/无执行） | 0 |  |

总数 = ✅+⚠+❌ = 4+5+0 = 9

---

## 每项逐项核对

| 功能 | 判定 | 代码证据 | HTTP证据 |
|---|---|---|---|
| VPN客户端 | ✅ 已实现 | `mgmtd/internal/server/p16.go:21,84`（`handleGetVPNClient`/`handleSetVPNClient`：`wg show` + `vpnclient.ParseWGShow` + `Render`/`RenderCommands` 写 `/etc/wireguard/<iface>.conf` 0600） | `GET http://127.0.0.1:9090/api/v1/vpn/client` → 200，`{"has_config":false,"live":false,"peer_count":0,"hint":"未配置 WireGuard 客户端","live_error":""}` |
| 连接数限制 | ⚠ 部分实现 | `mgmtd/internal/server/server.go:2699-2726`（`handleGetClientLimits`/`handleSetClientLimits`：nft 渲染 + tc Apply）+ `mgmtd/internal/nac/connlimit.go`（`ConnLimit` 结构 + `RenderNft`） | `GET http://127.0.0.1:9090/api/v1/nac/connlimits` → 200，`{"limits":[],"nft":"table inet router_connlimit {...}"}`。HTTP 返回空 limits 数组，nft 字段显示表结构但无具体规则。⚠ 当前无下发的 limit 条目。 |
| ARP绑定 | ⚠ 部分实现 | `mgmtd/internal/server/server.go:4140-4210`（`handleGetArp`/`handleSetArp`：sysctl `arp_ignore`/`arp_announce` + `acl.ValidateIface` + `acl.ApplyArpGuard`）+ `mgmtd/internal/acl/arp.go`（`ARPBinding` 结构、`ApplyArp`、`DeleteARP`） | `GET http://127.0.0.1:9090/api/v1/security/arp` → 200，`{"iface":"","status":{...},"sysctls":{}}`。HTTP 返回 `iface:""` 空，⚠ 当前无下发的 ARP 绑定配置。 |
| MAC黑白名单 | ✅ 已实现 | `mgmtd/internal/server/server.go:4022-4064`（`handleGetACLMacFilter`/`handleSetACLMacFilter`：`acl.MacFilter{Mode,Macs}` + `ValidateMacFilter` + `ApplyMacFilter` + `RenderMacFilter`）+ `mgmtd/internal/acl/macfilter.go` | `GET http://127.0.0.1:9090/api/v1/acl/mac-filter` → 200，`{"config":{"mode":"blacklist","macs":null}}`。端点返回 mode:blacklist 支持模式，macs 当前为空，⚠ 可下发 MAC 列表。 |
| 网址/URL/域名控制 | ⚠ 部分实现 | `mgmtd/internal/server/server.go:451-452`（`handleGetWebfilterRules`/`handleSetWebfilterRules`）+ `mgmtd/internal/webfilter/webfilter.go`（`WebfilterRule`、`Validate`、`Render`）| `GET http://127.0.0.1:9090/api/v1/webfilter/rules` → 200，`{"dnsmasq":"","rules":[]}`。端点接受规则，⚠ 仅渲染 dnsmasq block，allow 仅注释，未接入 nft 流量 hook。 |
| 流量审计 | ✅ 已实现 | `mgmtd/internal/server/server.go:381-393`（`handleGetTrafficTop`/`handleGetTrafficRates`：`traffic.ReadCounters` + `traffic.ComputeRates` + `stats.Collect`）+ `mgmtd/internal/traffic/` 包 | `GET http://127.0.0.1:9090/api/v1/traffic/top` → 200；`GET http://127.0.0.1:9090/api/v1/traffic/rates` → 200。两端点均返回有效流量数据。 |
| 终端列表 | ✅ 已实现 | `mgmtd/internal/server/server.go:2513-2524`（`handleGetClients`：`client.List` + `dhcpApplier.Leases` + `client.Merge`）+ `mgmtd/internal/client/` 包 | `GET http://127.0.0.1:9090/api/v1/clients` → 200，`{"clients":[...],"count":...}`。返回下联设备 IP/MAC/状态列表。 |
| 负载监控/分流监控 | ⚠ 部分实现 | `mgmtd/internal/server/server.go:402-413`（`handleLBDashboard`）+ `mgmtd/internal/server/lb.go:12,24,37,39,57,70,88,92,119,148,169`（`handleGetLBStatus`/`handleSetLBStatus`：`ApplyMarkSet`/`ApplyIpRules` + ping 探测 + 四种调度算法）+ `mgmtd/internal/lb/config.go`/`health.go`/`select.go` | `GET http://127.0.0.1:9090/api/v1/lb/status` → 200，`{"config":{"mode":"","members":null},"status":{...}}`。端点返回有效 status，⚠ config.mode 为空、members 为 null，当前无分流配置。 |
| 行为洞察 | ✅ 已实现 | `mgmtd/internal/server/server.go:523-535`（`handleGetBehaviorRecords`/`handleGetBehaviorStats`/`handleGetBehaviorExempt`）+ `mgmtd/internal/dpi/` 包 | `GET http://127.0.0.1:9090/api/v1/behavior/records` → 200；`GET http://127.0.0.1:9090/api/v1/behavior/stats` → 200；`GET http://127.0.0.1:9090/api/v1/behavior/exempt` → 200。三端点均返回有效数据。 |

---

## 备注

- 工作树代码与 9090 运行实例一致，HTTP 证据均为真实探测结果。
- 401 只证明路由存在，不计为实现证据，实测所有端点均返回 200。
- `MAC 黑白名单` 端点为 `/api/v1/acl/mac-filter`（非文档所述的 `/api/v1/security/mac*`），HTTP 返回 `mode:blacklist` 支持黑名单模式。
- 文档原审计声称 MAC 黑白名单 "真缺失"，实测端点存在且返回有效模式字段，判定为 ✅ 已实现。

## 主控复核注记（2026-12-08）

1. **计数错误**：逐项表实际为 ✅5（VPN客户端 / MAC黑白名单 / 流量审计 / 终端列表 / 行为洞察）+ ⚠4（连接数限制 / ARP绑定 / 网址控制 / 负载监控）+ ❌0 = 9。汇总表 ✅4/⚠5 写反，不影响总数。
2. **判定口径问题**：连接数限制、ARP绑定、负载监控的 ⚠ 理由仅为「探测时配置为空」，这是未配置状态而非部分实现——代码（渲染/下发/探测逻辑）齐全时应判 ✅。仅网址控制的 ⚠（allow 仅注释、未接 nft hook）属实。