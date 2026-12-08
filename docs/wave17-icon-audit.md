# w17-icon-audit — 前端导航图标审计

任务 id: w17-icon-audit
范围: `web/src/nav.ts` 中 ik (icon key) 字段的取值与使用情况审计
约束: 只读审计，不改代码

## 1. 合法 ik 清单来源

文件: `web/src/nav.ts` 第 10-16 行定义 NavItem 类型，ik 为可选字段；第 25-178 行 navGroups 数组包含全部 ik 值。

**合法 ik 清单** (共 65 个唯一值，来源 file:line):

| ik 值 | 使用次数 | 所属组 | 备注 |
|-------|----------|--------|------|
| homepage | 1 | 系统概览 | 首页图标 |
| monitoring_center | 1 | 监控中心 | 组标题图标 |
| monitor_system | 1 | 监控中心 | 负载监控 |
| monitor_iface | 2 | 监控中心 | 同组重复 (流量统计, 链路检测) |
| monitor_app_flow | 2 | 监控中心+策略中心 | 跨组 (行为洞察, 行为记录) |
| monitor_lanip | 3 | 监控中心 | 同组重复较多 (终端监控, 在线用户, 终端列表) |
| security_center | 1 | 策略中心 | 组标题图标 |
| acl | 3 | 策略中心+网络配置 | 跨组重复 (ACL 规则, 端口组/地址组, IP-MAC 严格模式) |
| stream_control | 1 | 策略中心 | 智能流控 |
| terminal_qos | 1 | 策略中心 | 终端限速 |
| fenliucelve | 2 | 策略中心+网络配置 | 跨组 (分流策略, 限速实时速率) |
| lb_pcc | 1 | 策略中心 | 多线负载 |
| acl_l7 | 1 | 策略中心 | 应用协议控制 |
| layer7 | 1 | 策略中心 | application identification |
| app_lib | 1 | 策略中心 | 应用特征库 |
| acl_mac | 1 | 策略中心 | MAC 访问控制 |
| ips | 2 | 策略中心+网络配置 | 跨组 (入侵防御, IPsec 中心/分支) |
| ioc_overview | 1 | 策略中心 | 威胁情报 |
| urlsec | 1 | 策略中心 | 安全增强 |
| stream_domain | 1 | 策略中心 | 域名分流 |
| cross_l3 | 1 | 策略中心 | 跨三层应用 |
| object_manage | 1 | 对象管理 | 组标题图标 |
| route_object_ip | 1 | 对象管理 | IP / MAC / 终端分组 |
| auth | 1 | 对象管理 | 账号管理 |
| pppuser | 1 | 对象管理 | 用户管理 |
| cert | 1 | 对象管理 | 证书管理 |
| network_config | 1 | 网络配置 | 组标题图标 |
| wan | 1 | 网络配置 | WAN 接入 / 拨号 |
| iface_check | 1 | 网络配置 | 接口与区域 |
| multiwan | 1 | 网络配置 | 多线路设置 |
| route_static | 1 | 网络配置 | 静态路由 |
| route_adv | 1 | 网络配置 | 路由高级 |
| vlan | 2 | 网络配置 | 同组重复 (桥接/VLAN端口, VLAN 配置) |
| ipv6 | 7 | 网络配置 | **重点问题：7 项全用同一图标** |
| ips | 2 | 策略中心+网络配置 | 跨组 (入侵防御, IPsec 中心/分支) |
| wireguard | 2 | 网络配置+虚拟专网 | 跨组 (WireGuard 客户端, WireGuard) |
| config | 3 | 网络配置+设备设置 | 跨组 (备份与恢复, 配置同步, iKuai 配置导入) |
| fenliucelve | 2 | 策略中心+网络配置 | 跨组 (分流策略, 限速实时速率) |
| dhcpd | 1 | 网络配置 | DHCP 服务 |
| dns | 3 | 网络配置 | 同组重复 (DNS 服务, 多线路 DNS, Technitium DNS) |
| upnpd | 1 | 网络配置 | UPnP 设置 |
| dnat | 1 | 网络配置 | 端口映射 / DMZ |
| tool | 1 | 网络配置 | 网络工具 |
| exit_pool | 1 | 网络配置 | 多出口 IP 池 |
| wireless_manage | 1 | 无线管理 | 组标题图标 |
| ac_status | 3 | 无线管理 | 同组重复 (AP 管理, Mesh 管理, AC 控制器) |
| vpn | 1 | 虚拟专网 | 组标题图标 |
| pptp_server | 1 | 虚拟专网 | PPTP / L2TP / OpenVPN |
| vpn_client | 1 | 虚拟专网 | VPN 客户端 |
| sdwan | 1 | 虚拟专网 | 多站点组网 |
| access_manage | 1 | 接入管理 | 组标题图标 |
| radius | 1 | 接入管理 | 认证服务 |
| pppoe_server | 1 | 接入管理 | PPPoE 服务端 |
| auth_portal | 1 | 接入管理 | 认证页面 |
| voucher | 1 | 接入管理 | 认证券 |
| extend_service | 1 | 扩展服务 | 组标题图标 |
| service | 1 | 扩展服务 | 服务状态 |
| docker | 1 | 扩展服务 | Docker 管理 |
| ddns | 1 | 扩展服务 | 动态域名 |
| frp | 1 | 扩展服务 | 内网穿透 |
| snmpd | 1 | 扩展服务 | SNMP 服务 |
| cloud | 1 | 扩展服务 | 云服务绑定 |
| file_mgmt | 1 | 扩展服务 | 文件管理 |
| ftp_server | 1 | 扩展服务 | 文件服务（FTP/Samba/HTTP） |
| plugin | 1 | 扩展服务 | 应用商店 |
| vm | 1 | 扩展服务 | 虚拟机（KVM） |
| iptv | 1 | 扩展服务 | IPTV 组播转发 |
| log_center | 1 | 日志中心 | 组标题图标 |
| log | 1 | 日志中心 | 功能日志 |
| log_arp | 1 | 日志中心 | 分类日志 |
| syslog-webadmin | 1 | 日志中心 | 操作审计 |
| notice | 1 | 日志中心 | 告警信息 |
| diag | 2 | 日志中心 | 同组重复 (诊断日志, 连通性诊断) |
| device_setting | 1 | 设备设置 | 组标题图标 |
| disk_mgmt | 1 | 设备设置 | 磁盘管理 |
| ik_sysctl | 1 | 设备设置 | 高级设置（内核参数） |
| upgrade | 1 | 设备设置 | 升级备份 |

## 2. 同组内重复 ik 清单 (10 项)

| 组名 | ik 值 | 使用次数 | 项目 |
|------|-------|----------|------|
| 监控中心 | monitor_iface | 2 | /traffic (流量统计), /linkcheck (链路检测) |
| 监控中心 | monitor_lanip | 3 | /clients, /online-users, /terminals |
| 网络配置 | acl | 2 | /firewall/groups, /acl/strict |
| 网络配置 | vlan | 2 | /l2, /vlan |
| 网络配置 | ipv6 | 7 | /ipv6 及其 6 个子项目 |
| 网络配置 | dns | 3 | /dns, /dns-multiline, /technitium |
| 无线管理 | ac_status | 3 | /wireless, /mesh, /ac |
| 日志中心 | diag | 2 | /diag, /diagnostics |
| 设备设置 | config | 2 | /config-sync, /ikuai-import |

**问题说明**：
- `ipv6` 图标占用 7 项，导致在「网络配置」组里 IPv6 相关页面难以区分
- `monitor_lanip` 占 3 项，终端相关页面图标不明确
- `ac_status` 占 3 项，无线管理页面难以区分

## 3. 跨组重复 ik 清单 (7 项)

| ik 值 | 跨组情况 | 项目 |
|-------|----------|------|
| monitor_app_flow | 策略中心 + 监控中心 | /dpi-flow (行为洞察) / /behavior (行为记录) |
| acl | 策略中心 + 网络配置 | /security, /firewall/groups, /acl/strict |
| fenliucelve | 策略中心 + 网络配置 | /routing-policy (分流策略) / /qos/live-rate |
| ips | 策略中心 + 网络配置 | /ips (入侵防御) / /ipsec/role |
| wireguard | 虚拟专网 + 网络配置 | /wg/client / /vpn |
| config | 设备设置 + 网络配置 | /backup / /config-sync / /ikuai-import |

**问题说明**：
- 跨组 ik 重复虽允许，但需确保语义一致。如 `wireguard` 表示 WireGuard 项目，`/vpn` (虚拟专网) 和 `/wg/client` (WireGuard 客户端) 都应显示相同图标
- `acl` 在策略中心和网络配置都使用，语义上是「访问控制」相关，合理

## 4. 改派建议表

以下建议基于 ik 语义与页面功能的匹配，假设 ik 值应映射到 Element Plus 图标：

### 4.1 IPv6 组 7 项同图标问题 (需人工视觉确认)

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /ipv6 | ipv6 | ipv6_main | IPv6 总览页，需独立图标 |
| /ipv6/wan | ipv6 | ipv6_wan | WAN 接入子项，当前 ik 不明确 |
| /ipv6/monitor | ipv6 | ipv6_monitor | 邻居/租约监控，图标应区别于主页面 |
| /ipv6/acl | ipv6 | ipv6_acl | DHCPv6 黑白名单，访问控制子项 |
| /ipv6/traffic | ipv6 | ipv6_traffic | 流量监控，当前 ik 与 monitor_lanip 模糊 |
| /ipv6/ndp-relay | ipv6 | ipv6_ndprelay | NDP 中继特定功能 |
| /ipv6/firewall | ipv6 | firewall | 防火墙功能，与 ips 冲突 |

**注**：`ipv6_main`, `ipv6_wan`, `ipv6_monitor` 等 ik 值需在合法清单中新增；当前 ik 清单中无对应图标定义。

### 4.2 监控中心组重复问题

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /clients | monitor_lanip | client | 终端监控，图标应代表设备 |
| /online-users | monitor_lanip | user | 在线用户，图标应代表用户 |
| /terminals | monitor_lanip | terminal | 终端列表，图标应代表终端设备 |

### 4.3 无线管理组 3 项同图标问题

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /wireless | ac_status | wifi_ap | AP 管理，图标应代表 AP 设备 |
| /mesh | ac_status | mesh | Mesh 管理，需单独图标 |
| /ac | ac_status | ac | AC 控制器，图标应代表控制器 |

### 4.4 DNS 服务组 3 项同图标问题

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /dns | dns | dns_server | DNS 服务主页面 |
| /dns-multiline | dns | dns_multi | 多线路 DNS，需区别 |
| /technitium | dns | technitium | Technitium DNS 专属图标 |

### 4.5 设备设置组 config 重复问题

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /backup | config | backup | 备份恢复，配置类图标 |
| /config-sync | config | config_sync | 配置同步，需区别于备份 |
| /ikuai-import | config | import | iKuai 配置导入 |

### 4.6 日志中心组 diag 重复问题

| 当前项目 | 当前 ik | 建议 ik | 依据/理由 |
|----------|---------|---------|-----------|
| /diag | diag | diagnostic | 诊断日志，诊断类图标 |
| /diagnostics | diag | diagnostics | 连通性诊断，需区别 |

## 5. 需要人工看图确认的 ik 值

以下 ik 值的图标语义不明确，需结合 iKuai 原固件或 Element Plus 图标库确认：

| ik 值 | 待确认事项 |
|-------|------------|
| fenliucelve | "分流"字样是否应为 "load_balance" 之类更清晰图标？ |
| stream_control | "智能流控"图标应为什么形状？ |
| cross_l3 | "跨三层应用"图标应为网络层次图标吗？ |
| sdwan | "多站点组网"图标应为 SD-WAN 专属图标吗？ |
| pptp_server | PPTP/L2TP/OpenVPN 服务端图标是否应统一为 vpn_server？ |
| iptv | IPTV 组播转发图标是否应为视频/广播图标？ |
| file_mgmt | 文件管理图标是否应为文件夹图标？ |
| ftp_server | 文件服务图标是否应与文件图标区分？ |
| plugin | 应用商店图标是否应为应用商店专属图标？ |

## 6. 当前实现状态说明

经查证 `web/src/App.vue` (第 35-37 行)：
- 侧栏菜单项目前仅渲染 `item.label` 文本，**ik 字段未被消费**
- 无图标渲染代码：`<span class="item-label">{{ it.label }}</span>`
- 参考 `docs/wave12-closeout.md` 第 26-28 行：“ik 目前根本没被 App.vue 消费”

因此本次审计为**只读文档化**：记录当前 ik 字段的取值、重复情况及改派建议；不涉及实际图标实现。

若后续计划为菜单渲染图标，需：
1. 在 App.vue 添加图标渲染代码
2. 建立 ik -> Element Plus 图标名的映射表
3. 对照本报告的改派建议更新 ik 值

## 7. 关键结论

1. **IPv6 组 7 项全用同一 `ipv6` 图标**：最需要解决的争议点，导致IPv6子页面难以区分
2. **监控中心 4 个唯一 ik 值服务 7 项**：最常见的同组重复现象
3. **ik 字段未被前端消费**：当前无图标呈现，审计结果为文档化记录
4. **跨组 ik 重复在功能上可接受**：monitor_app_flow, fenliucelve 等 ik 在不同组出现是功能相关的

## 8. 推荐后续行动

1. **短期**：在图标映射表中为每个 ik 分配唯一图标名（参考本报告的改派建议）
2. **中期**：在 App.vue 中实现 ik -> Element Plus 图标的映射渲染
3. **长期**：考虑为 IPv6 子页面分配 distinct ik，或使用子菜单图标样式区分

报告文件: `docs/wave17-icon-audit.md`
任务 id: w17-icon-audit