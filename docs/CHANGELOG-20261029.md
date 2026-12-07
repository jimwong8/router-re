# CHANGELOG 2026-10-29（终审收口 2026-12-07 补录）

本轮（p99 → p124 批次 + p126 文档终审）全部落地项：

## 一、p99-p124 功能批次（26 个批次）

- IPv6（ND/PD/地址/RA）+ DHCPv6 server（p128/p130/p131：V6RangeStart/V6RangeEnd/V6PrefixLen/EnableRA + `GET/POST /api/v1/dhcp/v6`，200/422 三连验证）
- VLAN 管理（`internal/l2/vlan.go`，`GET/POST /api/v1/vlan`）
- DHCP 静态绑定（`internal/dhcp` StaticLease{MAC,IP} + `GET/POST /api/v1/dhcp/config`）
- DHCP 自定义选项与租约表（`dhcp_options_ext.go` / `dhcp_lease_ext.go`；修「保存不清空自定义选项」）
- DNS 设置（`internal/dnsproxy`，`GET /api/v1/dns/config`）
- 静态路由（`internal/route/static.go`，`GET/POST /api/v1/route/static`）
- 策略路由双栈合并 + 真实命中数 + 对账（修「清空只清 store、内核规则还在跑」「对账键对不上导致每次全删全加」「回滚 ip rule counter 真机不认」）
- DDNS（`internal/ddns` + `internal/ddnsup`，5 服务商 + 打码 + IPv6 归一化）
- VPN 客户端（`internal/vpnclient`，`GET /api/v1/vpn/client`）
- 连接数限制（`internal/nac`，`GET/POST /api/v1/nac/connlimits` + `/apply`）
- ARP 绑定（`internal/acl/arp.go`，`GET /api/v1/security/arp`）
- MAC 黑白名单（`GET/POST /api/v1/acl/mac-filter`；`/api/v1/security/mac` 为兼容别名，读写同一份状态）
- 网址/URL/域名过滤（`internal/webfilter`，渲染 + dnsmasq 下发）
- 流量审计（`internal/traffic` + `internal/fwlog`，`GET /api/v1/traffic/top`）
- iPerf / 吞吐测速（`internal/iperf`，`POST /api/v1/tools/iperf/run`、`GET /tools/iperf/status`）
- WOL 网络唤醒（`internal/remote` Wake，`POST /api/v1/wol/wake`）
- 抓包 tcpdump（`server/tools_capture.go` 4 端点：start / {id}/stop / status / {id}/download）
- SNMP（`internal/snmp` v2c/v3 + Trap，`GET /api/v1/snmp/config`）
- 内网穿透 frp（`internal/frp`，`GET/POST /api/v1/frp/config`）
- 路由器重启（`POST /api/v1/system/reboot`，confirm 门禁，参数走 slice）
- 子网换算（`GET /api/v1/tools/subnet`：network/netmask/broadcast/首末主机/主机数）
- FTP 开关（`internal/remote.Access` FtpEnabled/FtpPort）
- 任务队列（`internal/taskq`，`GET/POST /api/v1/tasks`、`GET /api/v1/tasks/{id}`）
- 双机热备（`internal/ha`，`GET /api/v1/ha/config|status`、`POST /api/v1/ha/config|sync|import`）
- SMS 网关（`internal/sms`）
- 端口镜像 / 多线负载（per-member rx/tx 取真实接口计数器）/ 端口触发 / ALG / mDNS 中继
- 错误码去重（p123：10454/10480/10496 二次出现改码为 10498/10499/10500，conflicts=0）
- 模糊测试（p122：168 用例无 500/panic；`/api/v1/security/mac` 状态共享、HA 非 http(s) peer_url 当场 422）
- 前端/接口修复批次：WAN 详情加载失败不静默、uptime_sec 用 ?? 兜底、ip -j 表号字段是 table 不是 lookup（stale 恒为 0）、qos 清空终端限速后拆根 qdisc

## 二、文档收口（p126-docs-close，2026-12-07）

- `docs/remaining-work.md`：缺口表从 11 项削减到 5 行（DPI 2 项 + 无线 3 项设计取消）；iPerf / 抓包 / frp / 路由器重启 / 子网换算 / 任务队列 / 双机热备 / MAC 黑白名单 8 项转为「已清零」并附 9090 实测证据；「已清零」表显式列出 p99…p124 全部 26 个批次。
- `docs/ikuai-vs-routerre-feature-comparison.md`：逐项表 8 处过期 ❌ 全部翻案为 ✅（MAC 黑白名单、iPerf、抓包、内网穿透、路由器重启、子网换算、任务队列、双机热备）；RBAC 由「⚠ 单一 admin」更正为 ✅（pbkdf2 + 三角色 + 最后 admin 防自锁）；删除「日志中心是完全空白」的过时论断；第 1-9 节标题的已覆盖项数与总览表 `179.5 / ~72%` 完全同步（旧稿残留的 1/3/1.5/2/0.5/0.5/11 六处数字已改为 16/43/31/16/22/24，8/9 节原本即正确）。
- 无线 AC / Mesh / 信道扫描三项永久标「❌ 已取消 / 设计取消」，不再当作待补齐缺口。
- 新增机器校验：`internal/docsync` + `GET /api/v1/docs/consistency`——核查已清零表批次覆盖、逐项表过期 ❌（「已取消/设计取消」白名单）、CHANGELOG 是否记到 p124、以及第 1-9 节小标题项数与总览表是否逐节一致；单测含阴性对照（缺批次、裸 ❌、反超表的 ❌ 不得误判、标题数字漂移必须点名）。

## 三、验证

- `CGO_ENABLED=1 go build ./...` rc=0；`go test ./internal/docsync ./internal/server` 通过。
- 9090 真实 HTTP 逐端点复核：`/api/v1/acl/mac-filter`、`/api/v1/tools/subnet`、`/api/v1/tasks`、`/api/v1/ha/config`、`/api/v1/frp/config`、`/api/v1/tools/iperf/status` 均 200。
- `GET /api/v1/docs/consistency` 返回 `consistent: true`（missing_batches 空、stale_marks 空）。
