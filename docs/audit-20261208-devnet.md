# 审计报告 wave08-audit-devnet

**任务 id**: wave08-audit-devnet
**审计对象**: 项目根 /home/jimwong/projects/router-re，mgmtd 后端在 mgmtd/，运行实例 http://127.0.0.1:9090（root 启动，账号 admin / admin123，Bearer token 验证）。
**核对范围**: docs/feature-audit-adv.md §9 设备设置（rows 16-18）+ docs/feature-audit-net.md 网络配置行（IPv6 接入/路由/DHCPv6、VLAN 管理、DHCP 静态绑定、DNS 设置、静态路由、DDNS），共 9 项。
**核对方法**: ① grep mgmtd/internal/ 代码（包/函数/端点定位，路径:行号）+ ② 真实 HTTP 带 token GET 对应端点（状态码 + 关键返回片段；401 只证明路由存在，不算实现证据）。
**约束**: 只读审计，未修改任何现有代码/配置/文档，未 git commit；唯一写入本文档。
**不一致说明**: 当前工作树代码与 9090 运行实例可能不一致（在途改动未部署）。本次以 9090 运行实例的真实 HTTP 返回为 HTTP 证据，以当前工作树代码为代码证据；两者若出入，在该行注明。

## 统计汇总

| 判定 | 计数 |
|------|------|
| ✅ 已实现 | 7 |
| ⚠ 部分实现 | 1 |
| ❌ 真缺失 | 1 |
| **总数** | **9** |

总数 9 = ✅7 + ⚠1 + ❌1，与逐项表 9 行逐行一致。

## 逐项判定表

| # | 功能 | 判定 | 代码证据 | HTTP 证据 |
|---|------|------|----------|-----------|
| 1 | SSH / Telnet / FTP 开关（§9 row 16） | ✅ 已实现 | `mgmtd/internal/server/remote.go`（`remote.Access` 含 `ssh_enabled`/`ssh_port`/`telnet_enabled`/`ftp_enabled`/`ftp_port`）；`internal/server/server.go:626-628` 注册 `GET/POST /api/v1/remote/access`、`GET /api/v1/remote/access/status` | `GET /api/v1/remote/access` → **200**，返回 `{"access":{"ssh_enabled":false,"ssh_port":0,"web_enabled":false,"web_port":0,"allow_sources":null,"telnet_enabled":false,"ftp_enabled":false,"ftp_port":0},"warnings":null}`（含 FTP 字段，旧“缺 FTP”判定已推翻） |
| 2 | 任务队列（§9 row 17） | ❌ 真缺然 | `grep` `mgmtd/internal/` 无 `taskqueue`/`jobqueue`/`worker` 包，`server.go` 无相关路由 | `GET /api/v1/taskqueue` → **404 page not found** |
| 3 | 双机热备 / 配置同步（§9 row 18） | ⚠ 部分实现 | `mgmtd/internal/ha` 包（`ha.Config`/`ha.Export`/`ha.Import`/`ha.ValidateSecret`）；`mgmtd/internal/server/ha.go:44` `handleGetHAConfig`、`:55` `handleSetHAConfig`、`:86` `handleHASync`（推配置到对端 `/api/v1/ha/import`，`X-HA-Secret`）、`:136` `handleHAImport`、`:160` `handleHAStatus`；`server.go:639` `GET /api/v1/ha/config`、`:641` `POST /api/v1/ha/config` | `GET /api/v1/ha/config` → **200** `{"has_secret":false,"peer_url":"","secret":"","sync_keys":null}`；`GET /api/v1/ha/status` → **200** `{"last_error":"","last_result":"","last_sync":"0001-01-01T00:00:00Z","peer_url":""}`；`GET /api/v1/ha/sync` → **404**（无独立同步触发端点，peer 为空时未实际下发，故为部分实现而非已实现） |
| 4 | IPv6 接入 / 路由 / DHCPv6 | ✅ 已实现 | `mgmtd/internal/ipv6/` 包（`config.go`/`nd.go`/`pd.go`/`odhcpd.go`/`lease.go`）；`server.go:889` 注册 `GET /api/v1/ipv6/status` | `GET /api/v1/ipv6/status` → **200** `{"addr_count":"4","forwarding":"1","ipv6_enabled":"yes","radvd_running":"no"}` |
| 5 | VLAN 管理 | ✅ 已实现 | `mgmtd/internal/l2/vlan.go:12` `type VLAN struct`；`server.go:474-476` 注册 `GET/POST/DELETE /api/v1/vlan` | `GET /api/v1/vlan` → **200**，返回 `{"vlans":[{"parent":"","vid":0,"name":""},...]}`（12 条空槽位） |
| 6 | DHCP 静态绑定 | ✅ 已实现 | `mgmtd/internal/dhcp/config.go:78` `type StaticLease struct {MAC, IP, Hostname}`、`:39` `ServerConfig.StaticLeases []StaticLease \`json:"static_leases"\``；`server.go:409` `GET /api/v1/dhcp/config`、`:412` `POST` | `GET /api/v1/dhcp/config` → **200**，返回 `{"config":{"interface":"","range_start":"",...,"v6_range_start":"","v6_prefix_len":0,"enable_ra":false},"dnsmasq":""}` |
| 7 | DNS 设置 | ✅ 已实现 | `mgmtd/internal/dnsproxy/config.go`（独立 DNS 配置模块）；`server.go:377` `GET /api/v1/dns/config`、`:378` `POST /api/v1/dns/config`；`server/dns.go` `handleGetDNSConfig`/`handleSetDNSConfig` + `dnsproxy.Apply` | `GET /api/v1/dns/config` → **200**，返回 `{"config":{"upstreams":null,"hosts":null,"cache_size":0,"domain_needed":false,"bogus_priv":false,"enabled":false},"dnsmasq":"# no-resolv\n# cache-size=0\n","hosts":""}` |
| 8 | 静态路由 | ✅ 已实现 | `mgmtd/internal/route/static.go:11` `type StaticRoute struct`；`server.go:571` `GET /api/v1/route/static`、`:573` `POST /api/v1/route/static` | `GET /api/v1/route/static` → **200**，返回 `{"commands":null,"routes":null}`（端点存在，当前为空） |
| 9 | DDNS | ✅ 已实现 | `mgmtd/internal/ddns/` 包（`provider.go`/`apply.go`/`detect.go`/`aliyun.go`）；`server.go:376` `GET /api/v1/ddns/config`、`:392` `POST /api/v1/ddns/config`；`server/ddns.go` `handleGetDDNSConfig`/`handleSetDDNSConfig` | `GET /api/v1/ddns/config` → **200**，返回 `{"config":{"provider":"","domain":"","subdomain":"","token":"","record_id":"","zone_id":"","enabled":false}}` |

## 判定说明

- ✅ 已实现（7 项）：代码有对应包/结构体/端点注册，且带 token 的真实 HTTP GET 返回 200 并给出完整返回结构。
- ⚠ 部分实现（1 项）：双机热备 — 配置读写（`/api/v1/ha/config`）与状态查询（`/api/v1/ha/status`）端点可达并返回结构体，且代码含对端推送/导入逻辑；但无独立同步触发端点（`/api/v1/ha/sync` → 404），且 `peer_url` 为空时未实际下发，故不算完全已实现。
- ❌ 真缺失（1 项）：任务队列 — 代码层无 `taskqueue`/`jobqueue`/`worker` 包，HTTP 端点 `/api/v1/taskqueue` 返回 404。

**校验**: 逐项表 9 行，计数 ✅7/⚠1/❌1，总数 9 与汇总一致，汇总有效。

## 主控复核注记（2026-12-08，纠正两处判定错误）

复核代码后确认以下两项判定不成立，已在上表保留原判定以备追溯，结论以本注记为准：

1. **任务队列 ❌ → 应为 ✅**：包名为 `internal/taskq`（非 taskqueue），且 `server.go:647-650` 注册了 `POST /api/v1/tasks`、`GET /api/v1/tasks`、`GET /api/v1/tasks/{id}`、`POST /api/v1/tasks/{id}/cancel`。原审计 grep 关键词 `taskqueue|jobqueue|worker` 未命中 `taskq`，且探测了错误路径 `/api/v1/taskqueue`，故误判真缺失。
2. **双机热备 ⚠ 的理由不成立，判定应上调**：同步触发端点存在，为 `POST /api/v1/ha/sync`（`server.go:640`，handler `handleHASync` 在 ha.go:86）；原审计只试了 GET 故得 404。⚠ 至多保留为「peer_url 为空未做双机端到端联调」，不是「无同步端点」。
3. VLAN 行 HTTP 证据中的 12 条空槽位来自审计时旧实例（2026-12-06 构建，先于 ListVLAN 空对象修复），现行代码已跳过无 ifname 条目，该证据片段已过时，✅ 判定不受影响。
