# w17-nav-verify — 导航整理只读复验报告

**任务 id:** w17-nav-verify  
**项目根:** /home/jimwong/projects/router-re  
**执行结论:** 视觉验收通过。改前 132 生产侧栏与改后当前工作树侧栏已对比；新侧栏 网络配置/网络服务/IPv6 三组按冻结方案整理，错位项已迁出；窄屏无横向溢出；死链复查 0；临时实例已精确清理。

## 1. 截图证据（三张主图，全页 1440x900 + 窄屏 390x844）

| 用途 | 视口 | 实例 | 绝对路径 |
|------|------|------|----------|
| 改前旧侧栏 | 1440x900 全页 | 132 生产 http://10.100.1.132:9090（admin/admin123，只读登录，未改任何配置） | /home/jimwong/projects/router-re/docs/wave17-nav-verify-before-132.png |
| 改后新侧栏 | 1440x900 全页 | 临时实例 127.0.0.1:9440（当前工作树，MGM_ALLOW_EPHEMERAL_STORE=1） | /home/jimwong/projects/router-re/docs/wave17-nav-verify-after-9440.png |
| 改后窄屏溢出检查 | 390x844 全页 | 同上临时实例 | /home/jimwong/projects/router-re/docs/wave17-nav-verify-after-9440-narrow.png |

辅助侧栏裁剪图（分组标题放大看）：`docs/wave17-nav-verify-before-132.sidebar.png`、`docs/wave17-nav-verify-after-9440.sidebar.png`、`docs/wave17-nav-verify-after-9440-narrow.sidebar.png`。

## 2. 视觉结论（实测 DOM 文本，非猜测）

### 改前（132 生产，旧侧栏）
分组：系统概览 1 / 监控中心 7 / 策略中心 15 / 对象管理 4 / **网络配置 28** / 无线管理 3 / 虚拟专网 4 / 接入管理 4 / 扩展服务 11 / 日志中心 6 / 设备设置 5。

网络配置 28 项含明显错位项：IPv6、IPv6 WAN 接入、IPv6 监控(租约/邻居)、DHCPv6 黑白名单、IPv6 接口流量、NDP 中继、IPv6 防火墙（7 项 IPv6 内容）、IPsec 中心/分支、WireGuard 客户端、备份与恢复、限速实时速率、端口组/地址组、IP-MAC 严格模式、DHCP 服务、DNS 服务、多线路 DNS、Technitium DNS、UPnP 设置、网络工具。

### 改后（当前工作树临时实例，新侧栏）
分组：系统概览 1 / 监控中心 8 / 策略中心 17 / 对象管理 4 / **网络配置 9** / **网络服务 6** / **IPv6 7** / 无线管理 3 / 虚拟专网 6 / 接入管理 4 / 扩展服务 11 / 日志中心 6 / 设备设置 6。

- 网络配置（9 项，纯核心链路）：接口与区域 → WAN 接入 / 拨号 → 多线路设置 → 静态路由 → 路由高级 → 桥接/VLAN端口 → VLAN 配置 → 端口映射 / DMZ → 多出口 IP 池。不再包含 备份与恢复、限速实时速率、IPv6、IPsec/WireGuard、防火墙组、DHCP/DNS 等。
- 网络服务（6 项）：DHCP 服务 → DNS 服务 → 多线路 DNS → Technitium DNS → UPnP 设置 → 网络工具。
- IPv6（7 项）：IPv6 总览 → IPv6 WAN 接入 → DHCPv6 黑白名单 → NDP 中继 → IPv6 防火墙 → IPv6 接口流量 → IPv6 监控(租约/邻居)。独立组，不再嵌在网络配置内。
- 错位项归位：备份与恢复 → 设备设置（第 6 项）；限速实时速率 → 监控中心末尾（第 8 项）；IPsec 中心/分支、WireGuard 客户端 → 虚拟专网（共 6 项）。
- 各分组标题完整可见，活动组可展开（el-sub-menu/el-menu-item 渲染正常，DOM 文本与 nav.ts 全量一致）。

### 窄屏 390x844
`document.documentElement.scrollWidth (390) == clientWidth (390)`，无横向滚动条，无内容被右侧裁切；导航与顶栏正常。

## 3. 死链复查（脚本：parse web/src/nav.ts 全部 path vs web/src/router/index.ts 路由表）

- nav 路径数 88，router 路由表 91。
- 死链（nav 有、router 无）：**0**，清单空。
- router 多出的 3 条非死链：`/login`（登录页，不在导航）、`/objects → /groups`（兼容重定向）、`/:pathMatch(.*)*`（404 通配）。
- 关于“AuthPortal/CloudConsole 的第二入口豁免”：本树 `/portal`、`/cloud` 各只有一条注册，不存在重复入口，无需豁免，死链仍为 0。

## 4. 临时实例清理确认

临时 mgmtd（CGO_ENABLED=1 go build -o /tmp/mgmtd-verify，MGM_ADDR=:9440，MGM_USER_FILE 临时文件，MGM_ALLOW_EPHEMERAL_STORE=1，admin/admin123）已精确 kill（PID 1341492），`curl http://127.0.0.1:9440/api/v1/health` 返回连接失败（端口已关），`/tmp/nav-verify-instance` 与二进制已删除；未 git commit。

## 5. 报告文件

本报告：/home/jimwong/projects/router-re/docs/wave17-nav-verify.md
