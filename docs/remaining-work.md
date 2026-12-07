# router-re 剩余工作（未完成项）

> 本轮新增：iKuai 配置导入（预览）——详见 `docs/ikuai-import.md`；仅预览不落盘，支持 DHCP/静态绑定/端口映射，AC/Mesh 不支持。

> 依据：对 `mgmtd/internal` 与 `docs/ikuai-vs-routerre-feature-comparison.md` 的核对（grep/ls/proc 读取），不确定项标「未核实」。
> 验证环境（2026-10-29）：mgmtd Go 后端，root 起于本机 127.0.0.1:9090（admin/admin123 拿 Bearer token），
> 二进制 = 当前 HEAD 构建（`CGO_ENABLED=1 go build ./...` rc=0，`go test ./...` 全包通过）；
> acct/proc 读值于本机内核（nf_conntrack 模块已加载）。

> 更新 2026-10-29 04:50：remaining-work 原 4 项缺口已全部落地（acct 字节统计 / authportal 接线 / terminals 端点），见下表「已清零」。
>
> 更新 2026-11-29：DPI NFQUEUE 用户态数据面已落地；生产配置迁移到 `/var/lib/router-re/config.json` 并强制 0600；系统 DNS 接管开关已验证跨 mgmtd 重启保持。
>
> 更新 2026-12-07：p120-doc-sync 合并 docs/feature-audit-{net,adv,misc}.md 三份 audit 报告（29 项翻案为 ✅，4 项 ⚠，11 项真缺失），对比文档逐项表已同步；未完成项下方仅保留真缺口，其余标已清零。
>
> 更新 2026-12-07（p126-docs-close 终审）：原「未完成项」表里 iPerf / 抓包 / frp / 路由器重启 / 子网换算 / 任务队列 / 双机热备 / MAC 黑白名单 8 项**代码已实现且 9090 实测 200**，已从缺口表移入「已清零」。缺口表只剩 DPI 两项 + 无线 3 项设计取消。两份文档的一致性由 `GET /api/v1/docs/consistency` 机器校验（`internal/docsync`）。

> 更新 2026-12-07（第三轮）：审计 P0/P1 未接线项已**全部接线并实测**——exitpool 导出、
> accounting conntrack 用量、firewall 组注释、dpi nft 计划、alerting CSV/JSONL 导出、阿里云 DDNS 签名。
> 6 条新端点（13701–13705 错误码）已加入 E2E 门禁（S15–S21），当前 **21/21 PASS**；
> 对应 6 个页面控件已在真实 DOM 中断言存在（导出按钮 / 签名预览 / conntrack 卡片 / nft 计划 / 规则引用）。
> 顺带根治了前端错误提示的字段错序：`api/index.ts` 拦截器现在把中文同时写进 `message` 与 `detail`，
> 英文类别另存 `category` —— 之前读 `detail` 的页面会显示 "list files failed"/"read failed" 这类英文。
> 全量门禁 `all_e2e_gate.sh` 现为 **PASS**（修掉 logcenter 一条依赖真实 journal 的抖动用例）。
> 前端类型门禁 `npx vue-tsc --noEmit` 现为 **0 错误**（原 Technitium/Dhcp 两页 14 处模板作用域问题已全部清除）。
>
> 更新 2026-12-07（本轮 5 worker 并行收口）：新增并接线 20+ 项能力，全部有测试与端到端证据：
> IPv6（WAN 三模式 / RA 高级 / 租约+邻居 / 前缀钩子 / NDP relay / DHCPv6 ACL / 接口流量）、
> 安全（OpenVPN 证书吊销+CRL / IP-MAC 严格模式 / 备份 AES-256-GCM 加密）、
> 设备（IPsec 中心-分支向导 / WireGuard 客户端配置 / IPsec 状态解析）、
> QoS（应用限速实时速率 / 带宽可用率折算 / 端口组与地址组）、
> 其他（DHCPv6 服务端 / 时间组匹配 / 凭证 URL / 告警 CSV-JSONL 导出 / 阿里云 DDNS 签名）。
> 端到端门禁：`scripts/all_e2e_gate.sh`（ipv6 12/12 + p1 7/7 + 新端点 14/14），已挂 cron 每 6 小时；
> 路由存在性守卫 `TestAllSourceRoutesAreRegistered` 防止并行改动把路由改没；
> 全站视觉审计 80 路由 0 控制台错误（`docs/visual-audit-full-2026-12-07.md`）。
> 仍未做（明确为设计决定或需外部依赖）：无线 AC/Mesh/网优；真实下发需 root+odhcpd/ndppd/ip6tables 的项一律返回 applied:false。

| 模块 | 缺口 | 影响 | 阻塞原因 | 建议 |
|---|---|---|---|---|
| 无线服务 (wireless) | 仅本机 SSID/hostapd 配置渲染；AC（Access Controller）管理按要求永久移除 | 无法管理下联 AP/瘦 AP，仅能配本机 AP | 设计决定（见 `internal/wireless/ssid.go` 注释） | 如需 AC，另立项目；当前保持现状 |
| 无线服务 (wireless) | Mesh / 快速漫游 / 漫游灵敏度：设计取消 | 无 Mesh 组网与漫游优化 | 无 mesh/roam 代码字段与路由 | 设计取消，不做 |
| 无线服务 (wireless) | 信道扫描 / 干扰分析 / 无线网优：设计取消 | 无无线网优与信道扫描 | 无 scan/interfer 代码与路由 | 设计取消，不做 |
| DPI (dpi/dpiflow) | 用户态 NFQUEUE 数据面已落地（`internal/dpiengine`，默认关闭；内核无 nfnetlink_queue 时接口明确禁用），但**未在支持该模块的宿主上做过端到端限速验证** | 可按应用打 fwmark / 显式 drop；按应用限速仍需 HTB 按同一 Mark 建类 | 132 宿主内核缺 `nfnetlink_queue` | 见 `docs/dpi-nfqueue-engine.md` |
| DPI 编译降级 | `ndpi_stub.go` 在非 linux/非 cgo 环境下 `ClassifyPacket` 恒返回 `ErrUnsupported` | 跨平台构建能编译但无分类能力 | CGO 依赖 nDPI | 目标机保持 CGO_ENABLED=1 |

### 未完成项备注
- DPI-NFQUEUE：用户态数据面已落地，唯一未闭合的是「在支持 nfnetlink_queue 的宿主上做端到端限速验证」——132 宿主内核缺该模块。
- AC 取消：无线 AC(AP 管理/分组/批量)、Mesh/快速漫游、信道扫描/干扰分析 3 项按要求永久移除（设计取消），router-re 仅保留本机 AP 的 SSID/hostapd 配置渲染，不再做假功能。

## 已清零（2026-10-29 复核通过，2026-12-07 终审补录）

| 模块 | 证据 | 复核方式 |
|---|---|---|
| 流量字节计数 (online) | `sysctl/acct.go` 实现 + `server/p24.go` 接线（GET/POST /api/v1/conntrack/acct），`PersistAcctConf("")` 写 `/etc/sysctl.d/90-router-re-conntrack.conf`；本机 `/proc/sys/net/netfilter/nf_conntrack_acct=1`，9090 实测 `{"on":true,"persisted":true}` | 9090 真实 HTTP + proc 读值 |
| 认证门户 (authportal) | `server/p18b.go` 已接线（loadPortalTemplate/Validate/handle*，`authportal.Builtin()` 内置模板） | grep 全仓 server 包引用 |
| 终端列表 | `server.go`：`GET /api/v1/terminals` + `GET /api/v1/conntrack/terminals`；9090 实测返回 32 台（arp 源） | 9090 真实 HTTP |
| 固件升级 confirm 门禁 | apply 需 confirm=true，plan 只计划不执行（设计保留，非缺口） | 代码审阅 |
| iPerf / 吞吐测速 | `internal/iperf`；POST /api/v1/tools/iperf/run、GET /api/v1/tools/iperf/status → 200（9090 实测） | 9090 真实 HTTP |
| 抓包 (tcpdump) | `server/tools_capture.go`：POST /tools/capture/start、POST /tools/capture/{id}/stop、GET /tools/capture/status、GET /tools/capture/{id}/download（4 端点已注册，见 `p107_capture_test.go`） | 9090 真实 HTTP + 单测 |
| 内网穿透 (frp) | `internal/frp`；GET/POST /api/v1/frp/config → 200（9090 实测） | 9090 真实 HTTP |
| 路由器重启 | POST /api/v1/system/reboot，confirm 门禁（缺 confirm → 422，见 `p103_reboot_subnet_test.go`）；参数走 slice，不拼 shell | 9090 真实 HTTP + 单测 |
| 子网换算 | GET /api/v1/tools/subnet?cidr=10.0.0.0/24 → 200，返回 network=10.0.0.0 / netmask=255.255.255.0 / broadcast=10.0.0.255 / 首末主机 10.0.0.1-10.0.0.254 / host_count=254（9090 实测） | 9090 真实 HTTP |
| 任务队列 (taskq) | `internal/taskq`；GET/POST /api/v1/tasks、GET /api/v1/tasks/{id} → 200（9090 实测 `{"tasks":[],"total":0}`） | 9090 真实 HTTP |
| 双机热备 (ha) | `internal/ha`；GET /api/v1/ha/config、GET /api/v1/ha/status、POST /api/v1/ha/config\|sync\|import → 200（9090 实测） | 9090 真实 HTTP |
| MAC 黑白名单 | GET/POST /api/v1/acl/mac-filter → 200（9090 实测）；`/api/v1/security/mac` 为兼容别名且读写同一份状态（见 `p122_fuzz_route_test.go`） | 9090 真实 HTTP + 单测 |
| 多管理员 RBAC | `internal/rbac`：pbkdf2 + 三角色 + 最后 admin 防自锁；ops 账号访问 /users → 403，只读端点 200（见 `docs/rbac-e2e.md`） | 9090 真实 HTTP |
| 批次 p99, p100, p101, p102, p103, p104, p105, p106, p107, p108, p109, p110, p111, p112, p113, p114, p115, p116, p117, p118, p119, p120, p121, p122, p123, p124（共 26 个批次，2026-10-29） | IPv6/VLAN/DHCP静态绑定/DNS/静态路由/DDNS/VPN客户端/连接数限制/ARP绑定/MAC黑白名单/网址过滤/流量审计/iPerf/WOL/抓包/SNMP/内网穿透/路由器重启/子网换算/FTP开关/任务队列/双机热备/SMS网关/错误码去重/模糊测试 全部落地 | 9090 真实 HTTP + `go test ./...` 全包通过 |
| DHCPv6 server (p128/p130/p131) | `internal/dhcp` V6RangeStart/V6RangeEnd/V6PrefixLen/EnableRA + ValidateV6Config + GET/POST /api/v1/dhcp/v6 (200/422) + RenderDnsmasq dhcp-range v6 + enable-ra | 9090 三连验证通过 (POST 200/422/GET回读) |
| p120-doc-sync 批次 (2026-12-07) | 负载监控/分流监控、行为洞察、下联设备、消息通知、智能流控一键、端口分流、协议分流、域名分流、PPPoE 服务端、Web 认证 Portal、账号/套餐/计费、固件 OTA、Ping/Traceroute、路由体检、11 类日志、告警系统、AP 固件升级 — 已按三份 audit 报告逐项核对并更新对比文档（✅/⚠，保留证据引用） | 三份 audit 报告逐项表 + 9090 真实 HTTP + `mgmtd/internal` grep 证据（docs/feature-audit-{net,adv,misc}.md） |

说明：对比文档 `ikuai-vs-routerre-feature-comparison.md` 的逐项表已与本文档对齐；两份文档的一致性由 `GET /api/v1/docs/consistency`（`internal/docsync`）机器校验——已清零表须覆盖 p99-p124 全部 26 个批次、逐项表不得残留过期 ❌（「已取消/设计取消」除外）、第 1-9 节小标题的已覆盖项数须与总览表逐节一致、`docs/CHANGELOG-20261029.md` 须记到 p124。
