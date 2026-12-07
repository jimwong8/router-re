# IPv6 能力说明（router-re mgmtd）

> 基于真实代码（`mgmtd/internal/ipv6/*`、`mgmtd/internal/server/{ipv6,ipv6ext,p9,ipv6pd_hook,ipv6_hook}.go`、`web/src/views/{Ipv6Wan,Ipv6Monitor}.vue`）。 honesty：WAN/RA 只保存并生成计划（`applied:false`），PD/地址/ND 真下发。

## 1. 能力矩阵

| 能力 | 代码位置 | API | 是否真实下发 |
|---|---|---|---|
| WAN 三模式 static/dhcp/relay | `internal/ipv6/wan.go` `ValidateWAN`/`RenderWAN` | `GET/POST /api/v1/ipv6/wan` | 否，仅保存+计划，`applied:false` |
| 前缀自动切分 | `internal/ipv6/prefix.go` `SubPrefix`/`AutoPrefixForLAN` | `POST /api/v1/ipv6/auto-prefix` | 否，纯计算 |
| RA 高级 ra_flags/dns/mtu 继承/dhcpv6 | `internal/ipv6/odhcpd.go` `RAAdvanced`/`RenderOdhcpd`/`InheritRAMTU` | `GET/POST /api/v1/ipv6/ra-advanced` | 否，仅渲染 UCI，`applied:false` |
| DHCPv6 租约读取 | `internal/ipv6/lease.go` `ParseDnsmasqDhcpv6Leases` | `GET /api/v1/ipv6/leases` | 读 `/var/lib/misc/dnsmasq.leases` |
| IPv6 邻居表 | `internal/ipv6/lease.go` `ParseIPv6Neighbors` | `GET /api/v1/ipv6/neighbors` | 真读 `ip -6 neighbor show` |
| PD 前缀变化钩子 | `internal/ipv6/hook.go` `DiffPrefix`/`HookRunner`/`CanChain`；`server/ipv6pd_hook.go` `onPDPrefixChanged`/`runPrefixHook` | `POST /api/v1/ipv6/pd`（hook_log） | 只在 PD set 时触发；DDNS/hosts 执行器尚未接入 |
| 地址管理 | `internal/ipv6/config.go` `ValidateAddr`/`ApplyAddr`/`DeleteAddr`/`ListAddr` | `GET/POST/DELETE /api/v1/ipv6/addresses` | 真下发 `ip -6 addr replace/del` |
| ND/PD 配置 | `internal/ipv6/nd.go` `ApplyND`/`ReadND`；`internal/ipv6/pd.go` `ValidatePD`/`ApplyPD` | `GET/POST /api/v1/ipv6/nd`、`/pd` | 真下发（PD 走 ApplyPD→dhcp6c 重启） |
| IPv6 地址/状态 | `internal/ipv6/config.go` `Status` | `GET /api/v1/ipv6/status` | 读内核 |

## 2. 部署前置依赖

| 组件 | 作用 | Debian 包 | 缺失时行为 |
|---|---|---|---|
| odhcpd | RA/DHCPv6 服务端（`RenderOdhcpd` 生成的 UCI 片段消费方） | `odhcpd` | WAN/RA 端点仍返回 `applied:false`+计划，不报错 |
| ndppd | relay 模式 NDP 代理（`RenderWAN` 输出 `ndppd -d -c /etc/ndppd-*.conf`） | `ndppd` | 计划里提示 `# ndppd must be installed`，不下发 |
| dhcp6c / odhcp6c | PD 客户端（`ApplyPD` 重启 `dhcp6c`，配置写 `/etc/dhcp6c.conf`） | `wide-dhcpv6-client` | ApplyPD 返回 `dhcp6c restart failed: systemctl/init.d` |
| dnsmasq | 租约文件 `/var/lib/misc/dnsmasq.leases` | `dnsmasq` | leases 端点返回 `leases:[]`+`reason: 租约文件不存在` |

代码路径：`server/ipv6ext.go` 的 `dhcpV6LeaseFile`、`os.ReadFile(dhcpV6LeaseFile)`；`internal/ipv6/pd.go` `ApplyPD` 的 `os.WriteFile(confPath)`；邻居端点 `execx.Runner.Run("ip", "-6","neighbor","show",...)`。

## 3. 与 iKuai 4.0.314 对照

| iKuai 脚本 | router-re 对应 | 差异/未覆盖 |
|---|---|---|
| `script/ipv6.sh` WAN 三模式 | `internal/ipv6/wan.go` | router-re 只保存+计划，iKuai 真下发 |
| `function/__dhcp6_addr_auto_get` | `internal/ipv6/prefix.go` `SubPrefix`/`AutoPrefixForLAN` | 纯函数，未接自动下发 |
| `function/__parent_dhcpv6_mtu_get` | `internal/ipv6/odhcpd.go` `InheritRAMTU` | RA 端点自动继承 WAN MTU |
| `script/dhcp6_lease.sh` | `internal/ipv6/lease.go` `ParseDnsmasqDhcpv6Leases` | 读 dnsmasq 租约文件 |
| `script/ipv6_neighbor.sh` | `internal/ipv6/lease.go` `ParseIPv6Neighbors` | `ip -6 neighbor show` |
| `script/dhcp6_acl_mac.sh` | 未实现 | DHCP6_ACL（MAC 黑白名单+ip6tables）未做 |
| 前缀变化钩子 | `internal/ipv6/hook.go`+`server/p9.go` `handleSetIPv6PD` | DDNS/hosts 执行器未接入（runPrefixHook 返回说明字符串） |
| 每接口 v6 流量 | 未实现 | 未做 |

前端：`web/src/views/Ipv6Wan.vue`、`Ipv6Monitor.vue`，路由 `/ipv6/wan`、`/ipv6/monitor`。

## 4. 已知边界与坑

- IPv6 443 出网依赖上游：电信 v6 公网 443 可能被上游限制；测 v6 出网需清代理（`env -u http_proxy -u https_proxy -u all_proxy curl -6 --noproxy '*'`）。
- DNS 需 AAAA 源：`resolv.conf` 只有 v4 nameserver 时无 AAAA 解析（`Could not resolve host`）。
- `applied:false` 的含义：WAN/RA 端点只保存配置并生成计划/UCI，未下发到内核或 daemon；前端标签「未下发」。真下发仅地址（`ip -6 addr replace`）、ND（sysctl/proc）、PD（`ApplyPD` 写 dhcp6c.conf+重启）。
- 钩子仅在 PD set 时触发（`handleSetIPv6PD`→`onPDPrefixChanged`），非所有配置变更。

## 附：路由注册位置

路由在 `mgmtd/internal/server/server.go`（grep `ipv6`）：
- `GET/POST /api/v1/ipv6/wan`、`ra-advanced`、`status`、`leases`、`neighbors`
- `GET/POST /api/v1/ipv6/nd`、`pd`、`addresses`、`ra`、`auto-prefix`、`prefix-hook`

## 附：前端视图

- `web/src/views/Ipv6Wan.vue`：WAN/RA 配置表单，展示 `applied:false` 标签
- `web/src/views/Ipv6Monitor.vue`：租约/邻居/状态观测

## 附：包内 ND/PD 细节

- `internal/ipv6/nd.go`：`NDConfig` 字段 hop_limit/mtu/reachable_time_ms/retrans_timer_ms/dad_transmits/accept_ra/forwarding；`ApplyND` 写 `/proc/sys/net/ipv6/conf/<iface>/*`；`ReadND` 读回。
- `internal/ipv6/pd.go`：`PDConfig` upstream_iface/downstream_iface/prefix_len/subnet_id_bits/enabled；`ApplyPD` 写 `/etc/dhcp6c.conf` 并重启 dhcp6c（systemctl→init.d）。
- `internal/ipv6/config.go`：`Address{Addr,Iface}`；`ApplyAddr` 执行 `ip -6 addr replace`；`DeleteAddr` 执行 `ip -6 addr del`；`ListAddr` 读回；`Status` 读 `/proc/sys/net/ipv6/conf/all/forwarding`。

## 附：钩子细节

- `internal/ipv6/hook.go`：`MaxHookDepth=2`；`CanChain(depth)` 控制链式触发；`DiffPrefix` 比较 prefix/prefixlen/lanindex；`HookRunner.Run` 收集 DDNS/hosts 错误不短路。
- `server/p9.go`：`onPDPrefixChanged` 解析 old/new blob→DiffPrefix；`runPrefixHook` 当前返回说明字符串（执行器未接入）。

## 附：WAN RenderWAN 输出示例

- static：`ip -6 addr replace <addr>/<len> dev <iface>` + `ip -6 route replace default via <gw> dev <iface> metric <m>`
- dhcp：`sysctl net.ipv6.conf.<iface>.accept_ra=2` +（request_pd 时）`dhcp6c -p /run/dhcp6c-<iface>.pid -c /etc/dhcp6c-<iface>.conf <iface>`
- relay：`ip -6 route add fe80::/64 dev <upstream>` + `ndppd -d -c /etc/ndppd-<iface>.conf` + `# ndppd must be installed`

## 附：ACL/ndprelay

- `internal/ipv6/ndprelay.go`：NDP relay 配置渲染（relay 模式依赖）。
- `internal/ipv6/acl.go`：IPv6 ACL（与 IPv4 ACL 共用 nftables 表）。
- `internal/ipv6/traffic.go`：每接口流量计数（IPv4/IPv6 累计字节，无实时速率）。

## 附：错误码

- `internal/server/ipv6ext.go`：`errIPv6WANBody=13030`、`errIPv6WANConfig=13031`、`errIPv6RAAdvancedBody=13032`、`errIPv6RAAdvancedCfg=13033`、`errIPv6WANStore=13034`、`errIPv6RAAdvancedStore=13035`、`errIPv6LeaseParse=13036`、`errIPv6BadIface=13025`、`errIPv6NeighRead=13026`、`errIPv6LeaseRead=13027`。
- `internal/server/ipv6.go`：地址 10130-10137；`internal/server/p9.go`：ND 10190-10192、PD 10193-10195。
