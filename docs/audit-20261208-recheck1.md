# 审计报告 wave08-audit-recheck1

**任务 id**: wave08-audit-recheck1  
**审计对象**: 项目根 /home/jimwong/projects/router-re，mgmtd 后端在 mgmtd/，运行实例 http://127.0.0.1:9090（账号 admin / admin123，Bearer token 验证，仅 GET 探活）。  
**核对范围**: 交叉复核已完成的三份报告 docs/audit-20261208-auth.md（5 项）、docs/audit-20261208-devnet.md（9 项）、docs/audit-20261208-misc.md（9 项），共 23 项。  
**核对方法**: ① grep mgmtd/internal/ 代码（包/函数/端点定位，路径:行号）；② 真实 HTTP 带 token GET 对应端点（状态码 + 关键返回片段；401 只证明路由存在、不算实现证据，须带 token 重打看返回结构）。  
**约束**: 只读审计，未修改任何现有代码/配置/文档，未运行 go build/go test，未执行 scripts/ 下任何 e2e/probe 脚本，未 git commit；唯一写入本文档。原三份报告只读，问题仅写进本报告。  
**不一致说明**: 当前工作树代码与 9090 运行实例不一致时在该行注明（auth 段原报告的 server.go 行号为旧版本，均不属实；部分 POST 端点在旧实例返回 404，但工作树已注册，以 GET 探活为准）。

## 统计汇总

| 判定 | 计数 |
|------|------|
| ✅ 已实现 | 17 |
| ⚠ 部分实现 | 3 |
| ❌ 真缺失 | 3 |
| **总数** | **23** |

总数 23 = ✅17 + ⚠3 + ❌3，与逐项表 23 行逐行一致，汇总有效。

## 逐项判定表

### docs/audit-20261208-auth.md（认证计费，5 项）

| # | 功能 | 判定 | 代码证据 | HTTP 证据 |
|---|------|------|----------|-----------|
| 1 | PPPoE 服务端 | ✅ 已实现 | `mgmtd/internal/pppoe/` (config.go/apply.go/sessions.go)；`server.go:584-589` 注册 GET/POST /api/v1/pppoe/config, /api/v1/pppoe/users, /api/v1/pppoe/sessions, /api/v1/pppoe/status；`server.go:819-820` 注册 /api/v1/pppoe/multidial | GET /api/v1/pppoe/config → 200 `{"config":{"interface":"","local_ip":"","pool_start":"",...}}`；GET /api/v1/pppoe/users → 200；GET /api/v1/pppoe/sessions → 200；GET /api/v1/pppoe/status → 200；GET /api/v1/pppoe/multidial → 200 |
| 2 | Web 认证（Portal） | ✅ 已实现 | `mgmtd/internal/portal/` + `mgmtd/internal/authportal/`；`server.go:576-582` 注册 portal/clients/authorize/config；`server.go:742-744` 注册 portal/templates, portal/preview | GET /api/v1/portal/config → 200 `{"default_minutes":60,"enabled":false,"portal_port":8080}`；GET /api/v1/portal/clients → 200 `{"clients":[]}`；GET /api/v1/portal/templates → 200（含 password/sms/wechat/voucher）；GET /api/v1/portal/preview → 200（HTML 登录页） |
| 3 | 微信/短信/RADIUS/一键认证 | ⚠ 部分实现 | `mgmtd/internal/radius/` (client.go/apply.go)；`server.go:480-483` 注册 radius/config, radius/test；`authportal/template.go` 内置 wechat/sms/voucher/password kind；**无 wechat/sms 网关对接包** | GET /api/v1/radius/config → 200（RADIUS 完整）；**微信/短信/一键仅为模板占位，无实际网关对接代码**；POST /api/v1/radius/test（非 GET，旧实例 422 空 body 守卫，端点存在） |
| 4 | VPN 服务端（PPTP/L2TP/OpenVPN/IPSec） | ⚠ 部分实现 | `mgmtd/internal/vpn/`（wireguard keypair/config 生成，`server.go:483-484`）；`mgmtd/internal/vpnclient/`（客户端配置，`server.go:716-722` 注册 /api/v1/vpn/client）；**无 PPTP/L2TP/OpenVPN/IPSec 任何代码，无 VPN 服务端下发** | GET /api/v1/vpn/client → 200 `{"has_config":false,"interface":"wg0",...}`（仅 WireGuard 客户端能力，非服务端）；wireguard/keypair/config 均为 POST（不在 GET 探活范围，工作树已注册 `server.go:483-484`，旧实例 404 系未部署在途改动） |
| 5 | 账号管理 / 套餐 / 计费 | ✅ 已实现 | `mgmtd/internal/account/`（account.go/manager.go）；`mgmtd/internal/billing/`（billing.go/bill.go）；`mgmtd/internal/voucher/`；`server.go:920-925` accounts；`server.go:926-928` billing；`server.go:728` voucher/list；`server.go:822` accounting/report | GET /api/v1/accounts → 200 `{"accounts":[],"count":0}`；GET /api/v1/billing/plans → 200 `{"count":2,...}`；GET /api/v1/billing/summary → 200 `{"expired":0,"online":0,...}`；GET /api/v1/voucher/list → 200 `{"count":0,...}`；GET /api/v1/accounting/report → 200 `{"count":0,"report":[]}` |

### docs/audit-20261208-devnet.md（设备设置 §9 + 网络配置，9 项）

| # | 功能 | 判定 | 代码证据 | HTTP 证据 |
|---|------|------|----------|-----------|
| 1 | SSH / Telnet / FTP 开关（§9 row 16） | ✅ 已实现 | `mgmtd/internal/remote/access.go`（`remote.Access` 含 `ssh_enabled`/`ssh_port`/`telnet_enabled`/`ftp_enabled`/`ftp_port`）；`server.go:626-628` 注册 GET/POST /api/v1/remote/access、GET /api/v1/remote/access/status | GET /api/v1/remote/access → 200 `{"access":{"ssh_enabled":false,"ssh_port":0,"web_enabled":false,"telnet_enabled":false,"ftp_enabled":false,"ftp_port":0,...}}`（含 FTP 字段，旧“缺 FTP”判定已推翻） |
| 2 | 任务队列（§9 row 17） | ❌ 真缺失 | `grep mgmtd/internal/` 无 `taskqueue`/`jobqueue`/`worker` 包；`server.go` 无相关路由 | GET /api/v1/taskqueue → 404 page not found |
| 3 | 双机热备 / 配置同步（§9 row 18） | ⚠ 部分实现 | `mgmtd/internal/ha` 包（`ha.Config`/`ha.Export`/`ha.Import`/`ha.ValidateSecret`）；`mgmtd/internal/server/ha.go:44` `handleGetHAConfig`、`:55` `handleSetHAConfig`、`:86` `handleHASync`、`:136` `handleHAImport`、`:160` `handleHAStatus`；`server.go:639` GET /api/v1/ha/config、`:641` POST /api/v1/ha/config、`:643` GET /api/v1/ha/status | GET /api/v1/ha/config → 200 `{"has_secret":false,"peer_url":"",...}`；GET /api/v1/ha/status → 200 `{"last_error":"",...,"peer_url":""}`；**无独立同步触发端点（/api/v1/ha/sync → 404），peer_url 为空时未实际下发，故为部分实现** |
| 4 | IPv6 接入 / 路由 / DHCPv6 | ✅ 已实现 | `mgmtd/internal/ipv6/` 包（config.go/nd.go/pd.go/odhcpd.go/lease.go）；`server.go:889` 注册 GET /api/v1/ipv6/status | GET /api/v1/ipv6/status → 200 `{"addr_count":"5","forwarding":"1","ipv6_enabled":"yes","radvd_running":"no"}` |
| 5 | VLAN 管理 | ✅ 已实现 | `mgmtd/internal/l2/vlan.go:12` `type VLAN struct`；`server.go:474-476` 注册 GET/POST/DELETE /api/v1/vlan | GET /api/v1/vlan → 200 `{"vlans":[{"parent":"","vid":0,"name":""},...]}`（12 条空槽位） |
| 6 | DHCP 静态绑定 | ✅ 已实现 | `mgmtd/internal/dhcp/config.go:78` `type StaticLease struct {MAC, IP, Hostname}`、`:39` `ServerConfig.StaticLeases`；`server.go:409` GET /api/v1/dhcp/config、`:412` POST | GET /api/v1/dhcp/config → 200 `{"config":{"interface":"","range_start":"",...,"v6_range_start":"","v6_prefix_len":0,"enable_ra":false},"dnsmasq":""}` |
| 7 | DNS 设置 | ✅ 已实现 | `mgmtd/internal/dnsproxy/config.go`；`server.go:377` GET /api/v1/dns/config、`:378` POST；`server/dns.go` handleGetDNSConfig/handleSetDNSConfig + dnsproxy.Apply | GET /api/v1/dns/config → 200 `{"config":{"upstreams":null,"hosts":null,"cache_size":0,"domain_needed":false,"bogus_priv":false,"enabled":false},"dnsmasq":"# no-resolv\n# cache-size=0\n","hosts":""}` |
| 8 | 静态路由 | ✅ 已实现 | `mgmtd/internal/route/static.go:11` `type StaticRoute struct`；`server.go:571` GET /api/v1/route/static、`:573` POST | GET /api/v1/route/static → 200 `{"commands":null,"routes":null}`（端点存在，当前为空） |
| 9 | DDNS | ✅ 已实现 | `mgmtd/internal/ddns/` 包（provider.go/apply.go/detect.go/aliyun.go）；`server.go:376` GET /api/v1/ddns/config、`:392` POST | GET /api/v1/ddns/config → 200 `{"config":{"provider":"","domain":"","subdomain":"","token":"","record_id":"","zone_id":"","enabled":false}}` |

### docs/audit-20261208-misc.md（杂项，9 项）

| # | 功能 | 判定 | 代码证据 | HTTP 证据 |
|---|------|------|----------|-----------|
| 1 | 下联设备 | ✅ 已实现 | `mgmtd/internal/client/client.go`；路由 `server.go:411` GET /api/v1/clients | GET /api/v1/clients → 200 `{"clients":[{"ip":"10.250.25.2","mac":"...","state":"REACHABLE",...}]}` |
| 2 | 消息通知 | ✅ 已实现 | `internal/notify/smtp.go`、`trap.go` + `internal/alerting/`；路由 `server.go:775-777`（notify/smtp）、`server.go:787-788`（alerts/rules） | GET /api/v1/notify/smtp → 200 `{"config":{"host":"","port":0,"enabled":false,...}}`；GET /api/v1/alerts/rules → 200 `{"count":0,"rules":[]}` |
| 3 | 智能流控 | ✅ 已实现 | `internal/qos/` + `internal/htb/htb.go`；路由 `server.go:826-827` GET /api/v1/htb/config；`server.go:371-374` GET/POST /api/v1/qos/limits | GET /api/v1/htb/config → 200 `{"applied":false,"config":{"iface":"","root_rate_mbit":0,...}}`；GET /api/v1/qos/limits → 200 |
| 4 | 端口分流 | ✅ 已实现 | `internal/portmap/`（portmap.go、policyroute.go）；路由 `server.go:604` GET /api/v1/portmap/rules | GET /api/v1/portmap/rules → 200 `{"nft":"","rules":null}` |
| 5 | 协议分流 | ✅ 已实现 | `internal/l7filter/` + `internal/dpi/`；路由 `server.go:390` GET /api/v1/l7/stats、`server.go:275-276` | GET /api/v1/l7/stats → 200 `{"by_action":{},"by_type":{},"enabled":0,"total":0}` |
| 6 | 域名分流 | ✅ 已实现 | `internal/policyroute/` + `internal/dnsproxy/`；路由 `server.go:529-530` GET/POST /api/v1/policy/domain-rules | GET /api/v1/policy/domain-rules → 200 `{"count":0,"rules":[]}` |
| 7 | AP管理/分组/批量(AC) | ❌ 真缺失 | `internal/wireless/ssid.go:4` 明确声明 "It deliberately does NOT implement an AC"；路由 `server.go:458-459` 仅 GET/POST /api/v1/wireless/ssids；**无 /api/v1/wireless/ac*、/ap/* 路由** | GET /api/v1/wireless/ssids → 200 `{"ssids":[]}`（仅 SSID，非 AC 管理/分组/批量） |
| 8 | AP 固件升级 | ✅ 已实现 | `internal/firmware/`（image.go、upgrade.go）；路由 `server.go:769` GET /api/v1/firmware/inspect | GET /api/v1/firmware/inspect → 422 `{"code":"10300","detail":"path= 指向服务器上的固件文件","message":"缺少 path 参数"}`（端点存在并执行，仅缺参数） |
| 9 | Mesh / 快速漫游 | ❌ 真缺失 | `grep -rni 'mesh\|roam' mgmtd/internal/wireless/*.go` 无匹配；`internal/wireless/ssid.go` 仅 SSID/hostapd 渲染；**无 mesh/roaming 配置字段** | 无 /api/v1/mesh*、/api/v1/roaming* 路由；/api/v1/sdwan/mesh 是站点 SD-WAN，非无线 Mesh/漫游 |

## 与原三份报告的差异（不一致项，原报告只读不改，仅在此注明）

1. **auth #1 PPPoE**：原报告代码证据 `server.go:310-315,2083-2211` **不属实**（旧版行号）；实际注册在 `server.go:584-589,819-820`。判定 ✅ 不变。
2. **auth #2 Portal**：原报告代码证据 `server.go:304-309,396-398,1949-2042` **不属实**；实际注册在 `server.go:576-582,742-744`。判定 ✅ 不变。
3. **auth #3 微信/短信/RADIUS/一键认证**：原报告代码证据 `server.go:293-295,1895-1943` **不属实**；实际 radius 注册在 `server.go:480-483`。判定 ⚠ 不变（RADIUS 完整，微信/短信/一键仅模板占位）。
4. **auth #4 VPN 服务端**：原报告代码证据 `server.go:296-297,375-376,912-950` **不属实**；实际 wireguard keypair/config 在 `server.go:483-484`，vpn/client 在 `server.go:716-722`。判定 ⚠ 不变（仅 WireGuard 客户端，非服务端，无 PPTP/L2TP/OpenVPN/IPSec）。原 HTTP 证据列出的 POST /api/v1/vpn/wireguard/config 404 属旧实例未部署；本重检仅以 GET /api/v1/vpn/client → 200 做 HTTP 证据。
5. **auth #5 账号/套餐/计费**：原报告代码证据 `server.go:516-524,2970-2990` **不属实**；实际 accounts `server.go:920-925`，billing `926-928`，voucher/list `728`，accounting/report `822`。原 HTTP 证据提到 `/api/v1/accounting/status/report`，**实际路由为 `/api/v1/accounting/report`**（server.go:822，GET → 200）。判定 ✅ 不变。
6. **devnet #1 SSH/Telnet/FTP**：原报告已标注“含 FTP 字段，旧缺 FTP 判定已推翻”，本重检确认 ✅（`internal/remote/access.go` 有 ftp_enabled/ftp_port，HTTP 200 返回含 ftp 字段）。
7. **devnet/misc 其余项**：代码证据行号与 HTTP 200 存活均属实，判定不变。

**校验**: 逐项表 23 行，计数 ✅17/⚠3/❌3，总数 23 与汇总一致，汇总有效。

## 主控复核注记（2026-12-08）

1. **devnet #2 任务队列 ❌ 不成立**：实际包为 `internal/taskq`，端点为 `/api/v1/tasks` 全套（server.go:647-650），本重检沿用了原报告的错误关键词与错误路径，未能纠正。详见 audit-20261208-devnet.md 复核注记。
2. **devnet #3 HA ⚠ 理由不成立**：同步端点为 `POST /api/v1/ha/sync`（server.go:640），重检仅试 GET 同样误判。
3. **devnet #5 VLAN 证据过时**：所引 12 条空槽位系旧实例（2026-12-06 构建），现行代码已修复，判定 ✅ 不变。
4. auth 段差异 #1–#5 的行号纠正属实，予以确认。