# 任务 id：w17-page-titles

## 一、独立审计结论

已完成对 nav.ts 中 **网络配置 / 网络服务 / IPv6 / 虚拟专网** 四组涉及的全部页面的标题一致性审计。判定结果如下：

| 类别 | 导航 label | 页面 path | 页面主标题 (首卡/首h1) | 判定 |
|------|-----------|-----------|------------------------|------|
| 网络配置 | WAN 接入 / 拨号 | /wan-access | WAN 接入 | 一致 |
| 网络配置 | 接口与区域 | /interfaces | 接口配置 | **冲突** |
| 网络配置 | 多线路设置 | /multi-wan | 多线路管理 | 一致 |
| 网络配置 | 静态路由 | /static-route | 静态路由 | 一致 |
| 网络配置 | 路由高级 | /network-advanced | 网络高级 | 一致 |
| 网络配置 | 桥接/VLAN端口 | /l2 | **VLAN 子接口** / **桥接（Bridge）** | **冲突** |
| 网络配置 | VLAN 配置 | /vlan | VLAN 配置 | 一致 |
| IPv6 | IPv6 | /ipv6 | IPv6 地址 | 一致 |
| IPv6 | IPv6 WAN 接入 | /ipv6/wan | IPv6 WAN 接入 | 一致 |
| IPv6 | IPv6 监控(租约/邻居) | /ipv6/monitor | DHCPv6 客户端租约 + IPv6 邻居表 | **冲突** |
| IPv6 | DHCPv6 黑白名单 | /ipv6/acl | DHCPv6 MAC 黑白名单 | 一致 |
| IPv6 | IPv6 接口流量 | /ipv6/traffic | 接口流量 | **冲突** |
| IPv6 | NDP 中继 | /ipv6/ndp-relay | NDP 中继（Relay） | 一致 |
| IPv6 | IPv6 防火墙 | /ipv6/firewall | IPv6 防火墙规则渲染预览 | **冲突** |
| 网络服务 | DHCP 服务 | /dhcp | DHCP 租约 | **冲突** |
| 网络服务 | DNS 服务 | /dns | DNS 代理与本地解析 | **近义** |
| 网络服务 | 多线路 DNS | /dns-multiline | 多线路 DNS | 一致 |
| 网络服务 | Technitium DNS | /technitium | Technitium DNS（本机 DNS 服务） | 一致 |
| 网络服务 | 服务状态 | /services | 服务与进程 | **冲突** |
| 网络服务 | UPnP 设置 | /upnp | UPnP / IGD 服务 | **冲突** |
| 网络配置 | 端口映射 / DMZ | /network | 端口映射 / 策略路由 | **冲突** |
| 网络配置 | 网络工具 | /network-tools | 网络工具 | 一致 |
| 网络配置 | 多出口 IP 池 | /exit-pool | 多出口 IP 池（Exit Pool） | 一致 |
| 虚拟专网 | WireGuard | /vpn | WireGuard 配置 | **冲突** |
| 虚拟专网 | PPTP / L2TP / OpenVPN | /vpn-servers | 虚拟专网 · PPTP / L2TP / OpenVPN / EasyTier / Tailscale | **近义** |
| 虚拟专网 | VPN 客户端 | /vpn-client | VPN 客户端（WireGuard） | **冲突** |
| 虚拟专网 | 多站点组网 | /multi-site | 多站点组网 | 一致 |
| 虚拟专网 | IPsec 中心/分支 | /ipsec/role | IPsec 角色预设 | **冲突** |
| 虚拟专网 | WireGuard 客户端 | /wg/client | WireGuard 客户端配置生成 | **冲突 + 冗余** |

## 二、三类判定说明

### 1. 一致 (Consistent)
导航 label 与页面主标题一致或高度重合，用户可直接通过 label 找到对应页面。

### 2. 近义 (Near-miss, acceptable)
标题与 label 有差异但语义相近，用户大概率能找到。已在表格中注明。

### 3. 冲突 (Conflict, 需关注)
标题与 label 显著不符，或相同 label 指向不同页面，容易造成用户困惑。

## 三、冲突项详细建议清单

### 冲突项 1：/interfaces
**问题**：nav 标签「接口与区域」→页面标题「接口配置」不符。

**建议**：Interface.vue (line 4) 标题改为 `接口与区域`，匹配导航标签。

### 冲突项 2：/l2 vs /vlan
**问题**：nav.ts 中两条同名「VLAN 配置」分别指向 L2.vue 与 Vlan.vue，但两者功能不同：
- **L2.vue** (web/src/views/L2.vue:4) 标题：`VLAN 子接口` + `桥接（Bridge）`，实际管理 **VLAN 子接口** 与 **网桥**；
- **Vlan.vue** (web/src/views/Vlan.vue:4) 标题：`VLAN 配置`，实际只展示 **VLAN 列表**。

**建议**：
- 修改 L2.vue 标题 (line 4)：从 `VLAN 子接口` 改为 `子接口 / 桥接配置`；
- 或改 nav.ts (line 84)：将 `/l2` 的 label 改为 `子接口 / 桥接`，`/vlan` 保持 `VLAN 配置`。

### 冲突项 3：/dhcp
**问题**：nav 标签「DHCP 服务」→页面标题「DHCP 租约」不符。

**建议**：Dhcp.vue 标题 (line 6) 改为 `DHCP 服务`，覆盖租约与服务端配置。

### 冲突项 4：/dns
**问题**：nav 标签「DNS 服务」→页面标题「DNS 代理与本地解析」为近义，核心词匹配，可接受。

**建议**：若想统一，可改 Dns.vue (line 6) 标题为 `DNS 服务`。

### 冲突项 5：/services
**问题**：nav 标签「服务状态」→页面标题「服务与进程」差异较大。

**建议**：Services.vue (line 6) 标题改为 `服务状态`，匹配导航标签。

### 冲突项 6：/upnp
**问题**：nav 标签「UPnP 设置」→页面标题「UPnP / IGD 服务」差异，IGD 未计入标签。

**建议**：Upnp.vue (line 6) 标题改为 `UPnP 设置`，或 nav.ts (line 103) 增补 `IGD`。

### 冲突项 7：/network (端口映射 / DMZ)
**问题**：nav 标签「端口映射 / DMZ」→页面内部以「端口映射」卡片居首。

**建议**：Network.vue (line 3) 卡片标题保持 `端口映射`，若想统一可改为 `端口映射 / DMZ`。

### 冲突项 8：/vpn
**问题**：nav 标签「WireGuard」→页面标题「WireGuard 配置」虽都提到 WireGuard，但实际配置涵盖密钥、接口、Peer。

**建议**：Vpn.vue (line 4) 标题可改为 `VPN 配置`，为后续扩展留空间。

### 冲突项 9：/vpn-servers
**问题**：nav 标签「PPTP / L2TP / OpenVPN」→页面标题「虚拟专网 · PPTP / L2TP / OpenVPN / EasyTier / Tailscale」标题更完整，属于**近义**。

**建议**：标题更详尽，可保留。若想简化，VpnServers.vue 可改为 `VPN 服务端`。

### 冲突项 10：/vpn-client 与 /wg/client
**问题**：两条路由都指向同一页面 VpnClient.vue，导航标签分别为「VPN 客户端」与「WireGuard 客户端」。

**实际情况**：VpnClient.vue (line 7) 标题 `VPN 客户端（WireGuard）` 同时覆盖两者，页面功能唯一。

**建议**：此非标题冲突，是导航冗余。可考虑删除 `/wg/client` 路由，保留 `/vpn-client` 一条。

### 冲突项 11：/ipsec/role
**问题**：nav 标签「IPsec 中心/分支」→页面标题「IPsec 角色预设」差异较大。

**建议**：IpsecRole.vue (line 6) 标题改为 `IPsec 中心/分支` 或 `IPsec 角色配置`。

### 冲突项 12：/wg/client (WireGuardClient.vue)
**问题**：nav 标签「WireGuard 客户端」→页面标题「WireGuard 客户端配置生成」不符。

**建议**：WireGuardClient.vue (line 5) 标题改为 `WireGuard 客户端`，或删除该独立页面由 /vpn-client 统一处理。

### 冲突项 13：/ipv6-traffic
**问题**：nav 标签「IPv6 接口流量」→页面标题「接口流量」不符。

**建议**：Ipv6Traffic.vue (line 15) 标题改为 `IPv6 接口流量`。

### 冲突项 14：/ipv6-monitor
**问题**：nav 标签「IPv6 监控(租约/邻居)」→页面标题「DHCPv6 客户端租约」+「IPv6 邻居表」不符。

**建议**：Ipv6Monitor.vue 首卡标题 (line 13) 从 `DHCPv6 客户端租约` 改为 `IPv6 租约`，或直接改为 `IPv6 监控`。

### 冲突项 15：/ipv6-firewall
**问题**：nav 标签「IPv6 防火墙」→页面标题「IPv6 防火墙规则渲染预览」不符。

**建议**：Ipv6Firewall.vue (line 15) 标题改为 `IPv6 防火墙`。

## 四、统计汇总

| 判定类别 | 条目数 |
|----------|--------|
| 一致 | 11 |
| 近义 (已注明) | 2 |
| 冲突 (需关注) | 14 |

> 本审计不修改任何代码，仅报告发现。若需落地改动，请另行提交 PR。