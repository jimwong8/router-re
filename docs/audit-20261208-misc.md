# Audit Report — wave08-audit-misc

任务 id: wave08-audit-misc

## 汇总

| 判定类别 | 数量 |
|---|---|
| ✅ 已实现 | 7 |
| ⚠ 部分实现 | 0 |
| ❌ 真缺失 | 2 |
| 总数 | 9 |

（总数 = 7 + 0 + 2 = 9，与逐项表逐行一致。）

## 逐项表

| 功能 | 判定 | 代码证据 | HTTP证据 |
|---|---|---|---|
| 下联设备 | ✅已实现 | `mgmtd/internal/client/client.go` + 路由 `server.go:411` (`GET /api/v1/clients`) | `GET /api/v1/clients` → 200，body `{"clients":[{"ip":"10.250.25.2","mac":"ba:40:0e:ad:06:db","state":"REACHABLE",...}]}` |
| 消息通知 | ✅已实现 | `internal/notify/smtp.go`、`trap.go` + `internal/alerting/`；路由 `server.go:775-777`、`787-788` | `GET /api/v1/notify/smtp` → 200 `{"config":{"host":"","port":0,"enabled":false}}`；`GET /api/v1/alerts/rules` → 200 `{"count":1,"rules":[{"name":"SSH",...}]}` |
| 智能流控 | ✅已实现 | `internal/qos/` + `internal/htb/htb.go`；路由 `server.go:826-827` (`GET /api/v1/htb/config`)、`server.go:220-223` | `GET /api/v1/htb/config` → 200 `{"applied":false,"config":{"iface":"","root_rate_mbit":0,...}}`；`GET /api/v1/qos/limits` → 200 |
| 端口分流 | ✅已实现 | `internal/portmap/` (`portmap.go`、`policyroute.go`)；路由 `server.go:604` (`GET /api/v1/portmap/rules`) | `GET /api/v1/portmap/rules` → 200 `{"nft":"","rules":null}` |
| 协议分流 | ✅已实现 | `internal/l7filter/` + `internal/dpi/`；路由 `server.go:390` (`GET /api/v1/l7/stats`)、`server.go:275-276` | `GET /api/v1/l7/stats` → 200 `{"by_action":{},"by_type":{},"enabled":0,"total":0}` |
| 域名分流 | ✅已实现 | `internal/policyroute/` + `internal/dnsproxy/`；路由 `server.go:529-530` (`GET /api/v1/policy/domain-rules`) | `GET /api/v1/policy/domain-rules` → 200 `{"count":0,"rules":[]}` |
| AP管理/分组/批量(AC) | ❌真缺失 | `internal/wireless/ssid.go:4` 明确声明 "It deliberately does NOT implement an AC (Access Controller)"；路由 `server.go:458-459` 仅 `GET/POST /api/v1/wireless/ssids` | `GET /api/v1/wireless/ssids` → 200 `{"ssids":[]}`；无 `/api/v1/wireless/ac*`、`/ap/*` 路由 |
| AP固件升级 | ✅已实现 | `internal/firmware/` (`image.go`、`upgrade.go`)；路由 `server.go:769` (`GET /api/v1/firmware/inspect`) | `GET /api/v1/firmware/inspect` → 422 `{"code":"10300","message":"缺少 path 参数"}`（端点存在并执行，缺参数） |
| Mesh/快速漫游 | ❌真缺失 | `grep -rni 'mesh\|roam' mgmtd/internal/wireless/*.go` 无匹配；`internal/wireless/ssid.go` 仅 SSID/hostapd 渲染；无 mesh/roaming 配置字段 | 无 `/api/v1/mesh*`、`/api/v1/roaming*` 路由；`/api/v1/sdwan/mesh` 是站点 SD-WAN，非无线 Mesh/漫游 |

注：当前运行实例为本会话启动的 mgmtd（9090），代码与实例一致（无在途差异）。