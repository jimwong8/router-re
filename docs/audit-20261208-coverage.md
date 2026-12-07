# 审计报告 wave08-audit-coverage

**任务 id**: wave08-audit-coverage  
**审计对象**: 项目根 /home/jimwong/projects/router-re，mgmtd 后端在 mgmtd/，运行实例 http://127.0.0.1:9090（账号 admin / admin123，Bearer token 验证，仅 GET 探活）。  
**核对范围**: mgmtd/internal/server/*.go 中全部 HandleFunc 的 method+path 唯一字符串，与 scripts/*.py、scripts/*.sh、mgmtd 内 *_test.go 中的路径片段逐条比对。  
**约束**: 只读审计，未修改任何现有代码/配置/文档，未编辑 mgmtd/internal/server/server.go，未运行 go build/go test，未执行 scripts/ 下任何 e2e/probe 脚本；唯一写入本文档，未 git commit。

## 计数口径

- 枚举：用 `grep -rhoE 'HandleFunc\("[A-Z]+ /[^"]*"' mgmtd/internal/server/*.go` 提取全部 HandleFunc 的 method+path 字符串，去重后得到**唯一 method+path** 作为计数单位（排除 `METHOD ...`、`/path"` 等测试占位符与噪声）。
- 总数 = 唯一 method+path 条数。
- 已覆盖（covered）：该路径片段在 scripts/*.py、scripts/*.sh 或 mgmtd/*_test.go 中经 `grep -F` 命中，记录证据脚本名。
- 未覆盖（uncovered）：三处比对文件均未命中该路径片段。
- 口径校验：总数 必须等于 已覆盖 + 未覆盖。

## 统计汇总

| 项 | 计数 |
|---|------|
| 总数（唯一 method+path） | 540 |
| 已覆盖（covered） | 409 |
| 未覆盖（uncovered） | 131 |
| 校验：409 + 131 | = 540 ✅ |

判定口径说明：覆盖判定仅以路径片段是否出现在比对文件中为准；HTTP 401 只证明路由存在、不算实现证据，本次未将 401 用作覆盖证据。未覆盖的 GET 路由抽查了 10 条（只记录状态码，见下文），用于佐证工作树与 9090 运行实例的一致性。

## 未覆盖按资源前缀分组（和 = 131）

| 资源前缀（/api/v1/XXX） | 未覆盖数 | 代表例（method path） |
|---|---|---|
| docker | 20 | GET /api/v1/docker/containers；POST /api/v1/docker/containers/create |
| system | 12 | GET /api/v1/system/disks；POST /api/v1/system/reboot |
| technitium | 9 | GET /api/v1/technitium；POST /api/v1/technitium/config |
| vpn | 8 | GET /api/v1/vpn/l2tp/services；POST /api/v1/vpn/openvpn/services |
| dhcp | 7 | GET /api/v1/dhcp/options；POST /api/v1/dhcp/leases/static |
| wan | 5 | GET /api/v1/wan/access/list；POST /api/v1/wan/dial |
| policyroute | 5 | GET /api/v1/policyroute/hits；POST /api/v1/policyroute/iface-band |
| behavior | 5 | GET /api/v1/behavior/exempt；POST /api/v1/behavior/records |
| sdwan | 4 | GET /api/v1/sdwan/mesh；POST /api/v1/sdwan/apply |
| plugins | 4 | GET /api/v1/plugins；POST /api/v1/plugins/{id} |
| iptv | 4 | GET /api/v1/iptv/config；POST /api/v1/iptv/config |
| htb | 4 | GET /api/v1/htb/limit-rules；POST /api/v1/htb/smart-apply |
| exitpool | 4 | GET /api/v1/exitpool/status；POST /api/v1/exitpool/config |
| dpi | 4 | GET /api/v1/dpi/flow-stats；POST /api/v1/dpi/engine |
| vms | 3 | GET /api/v1/vms；POST /api/v1/vms/{name} |
| services | 3 | GET /api/v1/services/filesvc/{kind}；POST /api/v1/services/{name} |
| arp | 3 | GET /api/v1/arp/bindings；POST /api/v1/arp/bindings |
| appid | 3 | GET /api/v1/appid/categories；POST /api/v1/appid/import |
| tunnel | 2 | GET /api/v1/tunnel/gre/status |
| tools | 2 | GET /api/v1/tools/capture/{id}/download |
| tasks | 2 | GET /api/v1/tasks/{id} |
| policy | 2 | GET /api/v1/policy/domain-rules；POST /api/v1/policy/domain-rules |
| l3-apps | 2 | GET /api/v1/l3-apps；POST /api/v1/l3-apps |
| dns | 2 | GET /api/v1/dns/multiline；POST /api/v1/dns/multiline |
| voucher | 1 | POST /api/v1/voucher/batch-validate |
| users | 1 | POST /api/v1/users/{username}/password |
| route | 1 | GET /api/v1/route/current |
| radius | 1 | POST /api/v1/radius/test |
| qos | 1 | POST /api/v1/qos/live-rates |
| ovpn | 1 | GET /api/v1/ovpn/crl |
| objects | 1 | GET /api/v1/objects/groups/usage |
| multiwan | 1 | POST /api/v1/multiwan/probe |
| logs | 1 | GET /api/v1/logs/categories |
| docs | 1 | GET /api/v1/docs/consistency |
| ddns | 1 | GET /api/v1/ddns/check |
| accounting | 1 | GET /api/v1/accounting/snapshot |
| **分组和** | **131** | 与未覆盖总数一致 ✅ |

## 已覆盖证据脚本示例

| method | path | 证据脚本名（grep -F 命中） |
|---|---|---|
| GET | /api/v1/auth/login | scripts/e2e_mgmt.py，scripts/mgmt_modules_smoke.py |
| GET | /api/v1/portal/config | scripts/concurrent_write_test.py，scripts/config_persist_test.py，scripts/portal_lifecycle_test.py |
| GET | /api/v1/billing/plans | scripts/e2e_mgmt.py，scripts/mgmt_modules_smoke.py |
| GET | /api/v1/pppoe/config | scripts/e2e_services.py，scripts/wan_access_smoke.py |
| GET | /api/v1/radius/config | scripts/e2e_services.py |
| GET | /api/v1/vpn/client | scripts/e2e_test.py |
| GET | /api/v1/accounts | scripts/check_no_wireless_ac.py，scripts/e2e_mgmt.py，scripts/ui_acceptance_ext.py，scripts/uncovered_batch1_test.py |
| DELETE | /api/v1/alerting/rules | scripts/api_new_endpoints_e2e.sh，scripts/backup_restore_drill.sh |

其余 401 条已覆盖路由的证据脚本名同法可得（逐条明细见比对过程产出的 /tmp/coverage_detail.tsv，仅本次审计临时产物，未写入仓库）。

## 未覆盖的 GET 路由抽查（前 10 条，带 token，只记录状态码）

| 状态码 | method | path | 说明 |
|---|---|---|---|
| 404 | GET | /api/v1/accounting/snapshot | 端点在 9090 实例未注册（工作树可能未部署） |
| 200 | GET | /api/v1/appid/categories | 实例存活 |
| 200 | GET | /api/v1/appid/stats | 实例存活 |
| 404 | GET | /api/v1/arp/bindings | 端点在 9090 实例未注册 |
| 200 | GET | /api/v1/behavior/exempt | 实例存活 |
| 200 | GET | /api/v1/behavior/records | 实例存活 |
| 200 | GET | /api/v1/behavior/stats | 实例存活 |
| 404 | GET | /api/v1/dhcp/options | 端点在 9090 实例未注册 |
| 404 | GET | /api/v1/dhcp/pool-usage | 端点在 9090 实例未注册 |
| 200 | GET | /api/v1/dhcp/v6 | 实例存活 |

说明：抽查的 404 项表明当前 9090 运行实例与工作树代码不完全一致（部分路由在旧二进制中未注册）；200 项则表明对应路由在实例中可达。

## 判定结论

覆盖判定完成：540 条唯一 method+path 中，409 条已覆盖（证据脚本在 scripts/*.py、scripts/*.sh、mgmtd/*_test.go 中命中路径片段），131 条未覆盖（按资源前缀分组见上表，分组和 131 与未覆盖总数一致）。建议优先补齐 docker(20)、system(12)、technitium(9)、vpn(8)、dhcp(7) 等大组的脚本/测试覆盖。

## 主控复核注记（2026-12-08）

1. 主控以相同方法（含 _test.go 文件）复枚举得 542 条唯一 method+path，与本报告 540 相差 2（枚举口径含测试文件差异），未覆盖 131 与分组和需复跑比对脚本才能逐条对齐，结论方向不变。
2. vpn 组未覆盖项含 pptp/l2tp/openvpn services —— 本报告作为覆盖审计是合格的，但注意 auth 报告「VPN 服务端无代码」的说法与本表矛盾：实际 `vpn_servers.go` 有完整实现且真下发，IPSec 在 p_ipsec.go。未覆盖指「无脚本/测试覆盖」，不等于未实现。
