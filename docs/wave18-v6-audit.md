# w18-v6-audit — IPv6 能力矩阵只读审计（后端 API × 前端页面 × 导航可达）

- 任务 id: **w18-v6-audit**
- 性质: **只读审计**，未改任何代码，未 `git commit`，未调用任何变更型端点（无 HTTP 请求；仅读源码/路由注册）
- 范围: `mgmtd/internal/**`（handler + 校验 + 渲染器）、`web/src/views/*.vue`、`web/src/router/index.ts`、`web/src/nav.ts`
- 证据约定: 每格给 `文件:行`；"后端支持"均为**代码级**结论，未做真机下发验证（本任务禁变更端点）
- 工作区状态提示: 审计时 `web/src/views/Ipv6Firewall.vue` 有**他人未提交改动**（`git status` 显示 M，195+/33-），已同时审计 HEAD 语义与当前工作区实际内容——见 §3.1 的 ⚠ 项（前端新增写入调用指向**不存在的后端端点**，上线即 404）

---

## 1. 结论摘要（先看这段）

1. **IPv6 阻断能力后端是有的，但入口在"安全增强"而不是"IPv6 防火墙"页。** 中央防火墙规则 `POST /api/v1/firewall/rules` 用 `table inet router`，渲染器按地址自动选 `ip` / `ip6`（`firewall/render.go:37,162-172,226,237`）。`/security-plus` 的 `AddrInput` 占位符明示支持 v6。而 IPv6 组里的「IPv6 防火墙」页 HEAD 版本只有 **GET plan + POST export 预览/导出**（`ipv6fw_routes.go:16-18`）。
2. **QoS 终端限速（per-client）IPv6 是真正端到端支持的**：选择器支持 `ip6:`、单地址/CIDR（`qos/client_limit.go:194-205`），nft 渲染 `ip6 saddr`（`:259-262`），tc 过滤器 `protocol ipv6`（`:452-456`），前端有明确 v6 占位符（`Qos.vue:60`）。**HTB 分类限速对 v6 是假支持**：校验接受 v6（`htb/htb.go:147-151`）但渲染固定 `protocol ip` + `u32 match ip dst`（`:241,253`），v6 规则静默不匹配。
3. **Quota（终端配额/限速）后端校验接受 IPv6，但渲染器硬编码 `ip saddr`（v4）**（`quota/policy.go:76-86` vs `quota/render.go:153`），v6 target 会生成非法/无效 nft 规则；前端也没有任何 v6 提示（`Quota.vue:20-21,178`）。
4. **分流三条线只有"策略路由"能落 v6**：`portmap.RenderCommands` 检测 `:` 后走 `ip -6 rule add`（`portmap/policyroute.go:493-512`），前端文本框接受 v6（`RoutingPolicy.vue:125,144`）。**域名分流对 v6 完全未实现**（nft `set type ipv4_addr` + `ip daddr`，`policyroute/domain.go:197,203,225`；dnsmasq ipset 也是 v4 语义）。**多线负载对 v6 未实现**（`lb/render.go:33` 只允许 `ip rule add fwmark`；健康探测无 `-6`，`lb/health.go:51-52`）。
5. **导航层是最大缺口**：7 个 IPv6 页面都有路由+导航（`nav.ts:104-116`，`router/index.ts:107-113`），但「安全」「策略中心」等组里的 ACL/QoS/Quota/分流/域名分流/多线负载/静态路由页**没有任何 IPv6 标识**（`nav.ts:42,50-52,60-61,85`），且 IPv6 总览页 **0 个跳转入口**（`Ipv6.vue` grep `router-link/to=/router.push` = 0）。
6. **发现一个会在上线后立刻报错的未提交改动**：工作区 `Ipv6Firewall.vue:277,296` 新增 `POST /api/v1/ipv6/firewall/rules` 与 `DELETE /api/v1/ipv6/firewall/rules/{id}`，后端**不存在**这两个路由（`ipv6fw_routes.go` 仅 plan/export；全仓 grep 仅前端命中）。详见 §3.1 ⚠。

---

## 2. 能力矩阵（功能 × 后端 × 前端入口 × 导航可达）

图例：✅ 支持（含代码证据）｜⚠ 部分/有坑｜❌ 未实现｜— 不适用

### A. 阻断（firewall / ACL）

| 功能 | 后端支持 | 前端入口 | 导航可达 | 证据 |
|---|---|---|---|---|
| 通用防火墙规则增删改（含 IPv6 源/目的） | ✅ 读写规则集，`table inet router`，地址族自动 `ip`/`ip6`；混族单条会明确报错 | `/security-plus` 防火墙规则卡，`AddrInput` 可填 v6（`fd00:200:*` 等） | ✅ 侧边栏「安全 → 安全增强」，但**不在 IPv6 组** | 路由 `server.go:399-400`；渲染 `firewall/render.go:37,162-172,226,237,239-246`；校验地址 `firewall/groups.go:103`；前端 `SecurityPlus.vue`（AddrInput） |
| 「IPv6 防火墙」专页 | ⚠ HEAD: 仅 `GET /api/v1/ipv6/firewall/plan`（预览）+ `POST .../export`（导出）；**无写端点** | HEAD: 只读预览/导出；工作区未提交改动已加"新增/删除"抽屉 | ✅ 侧边栏「IPv6 → IPv6 防火墙」 | `ipv6fw_routes.go:16-18`；`server.go:445`；HEAD 页面顶部自述"仅生成规则文本，不会下发" |
| ⚠ 工作区新增的 IPv6 防火墙写操作 | ❌ **端点不存在** → 运行期必然 404 | `Ipv6Firewall.vue:277` POST `/api/v1/ipv6/firewall/rules`；`:296` DELETE `.../rules/{id}` | 同上 | 后端全仓无该路由：`grep -rn "ipv6/firewall/rules" mgmtd/` = 0；`ipv6fw_routes.go` 仅 2 条注册 |
| 防火墙规则存储 | 规则存 store section `firewall`（`loadAllFwRules`/`storeJSON`），非独立文件 | — | — | `server.go:399-400` handler；`ipv6fw_routes.go:24-26` 读取全部规则再过滤 v6 |
| ACL（Security 页）接受 IPv6 地址/网段 | ⚠ 校验层接受（`isValidNet` 用 `net.ParseCIDR/ParseIP`，v6 通过），但**渲染层 v4 硬编码**：直接地址输出 `ip saddr/ip daddr`（`acl.go:283-295`），源分组显式拒绝 v6 条目（`acl.go:243-249`），集合为 `type ipv4_addr`（`acl.go:249`）→ v6 规则写入内核时失败或语义错误 | `/security` ACL 卡：源/目的 `PresetInput`（`Security.vue:70,73`），无 v6 提示；分组下拉只列 IP 组（`Security.vue:209-210`） | ✅「安全 → 访问控制(ACL)」；不在 IPv6 组 | 校验 `acl/acl.go:109-112,129-135`；渲染 `acl.go:283-295`；v6 拒绝 `acl.go:243-245`；前端 `Security.vue:290,355` |
| DHCPv6 MAC 黑白名单 | ⚠ 只保存配置 + 生成命令，`applied=false` 从不下发；无逐条删除（整表覆盖） | `/ipv6/acl` 多选标签 + 批量导入 + "保存并生成命令" | ✅「IPv6 → DHCPv6 黑白名单」 | handler `ipv6ext2.go:22-80`（store key `ipv6/acl`，`:24,59`，`applied:false` `:74`）；前端 `Ipv6Acl.vue:50,153-183` |
| DHCPv6 ACL 的 LAN 接口字段 | ⚠ **字段名不匹配**：后端读 `lan_iface`（`ipv6ext2.go:41-44`），前端发 `iface`（`Ipv6Acl.vue:156-159`）→ 用户填的接口永远被忽略，固定用 `lan0` | 同上 | 同上 | `ipv6ext2.go:41` `LANIface string \`json:"lan_iface"\``；`Ipv6Acl.vue:157` `iface: form.value.iface` |

### B. 限速（QoS / Quota / HTB）

| 功能 | 后端支持 | 前端入口 | 导航可达 | 证据 |
|---|---|---|---|---|
| 终端限速（per-client，按 IP/CIDR/MAC/分组） | ✅ IPv6 单地址与 CIDR 均接受，`ip6:` 显式 kind；nft `ip6 saddr`；tc 过滤 `protocol ipv6` | `/qos` "按 IP/MAC 限速" 表单，占位符明示 `ip6:fd00::1`、`ip6:fd00:200:*`、`ip6:@device:<MAC>` | ⚠「策略中心 → 智能流控」可达，但导航无 v6 标识 | 解析 `qos/client_limit.go:180-212`；族判定 `:164-177`；nft `:259-262`；tc `:452-456`；前端 `Qos.vue:60`；路由 `server.go:373-374` |
| 分组方式限速（引用 IP 分组） | ✅ 走同一 per-client 渲染；分组成员为 v6 时正常（v6 由选择器渲染决定） | `/qos` 分组下拉 | 同上 | `qos/client_limit.go:243-262`；`Qos.vue:63-72` |
| HTB 智能流控分类（目的 IP 匹配） | ⚠ 校验接受 v6（`net.ParseIP/ParseCIDR`），**渲染固定 `protocol ip` + `u32 match ip dst` 并补 `/32`** → v6 规则静默不匹配 | `/qos` HTB 卡"匹配目的 IP"，占位符 `10.0.0.0/8`，无 v6 提示 | ⚠ 同上 | 校验 `htb/htb.go:147-151`；渲染 `htb/htb.go:241,247-253`；前端 `Qos.vue:209`；路由 `server.go:834-857` |
| 终端配额 / 配额限速（Quota） | ⚠ 校验接受 v6（`ParseIP`/`netip.ParsePrefix`，仅拒绝 /0），**渲染固定 `ip saddr`**（v4）→ v6 target 无效 | `/quota` 目标类型 IP/CIDR，占位符仅 `10.0.0.0/8`，无 v6 校验/提示 | ⚠「策略中心 → 终端限速」可达，无 v6 标识 | 校验 `quota/policy.go:72-90`；渲染 `quota/render.go:153`（`expr = "ip saddr " + host`）；前端 `Quota.vue:20-21,178`；路由 `server.go:859-864` |
| 接口级限速（RateLimit） | ✅ 与地址族无关（按接口 tc） | `/qos` 接口限速卡 | ⚠ 同上 | `qos/validate.go`；`server.go:372,375` |
| 限速实时速率 | ✅ 只读统计，与 v6 无冲突 | `/qos/live-rate` | ✅（导航「策略中心」） | `server.go:840`；`nav.ts:42` |

### C. 分流（策略路由 / 域名分流 / 多线负载）

| 功能 | 后端支持 | 前端入口 | 导航可达 | 证据 |
|---|---|---|---|---|
| 策略路由（源/目的 CIDR、fwmark、iif） | ✅ v6 走 `ip -6 rule add`（args slice）；模式表达式 `fd00:200:*`、`@iface-prefix:`、`@device:` 由 server 展开 | `/routing-policy` 新增规则，from/to 占位符明示 `fd00:200:*`、`@iface-prefix:<接口>` | ⚠「策略中心 → 分流策略」，无 v6 标识 | 渲染 `portmap/policyroute.go:493-512`；校验接受 v6 `policyroute/syntax.go:215-220`；展开 `policy_routes_ext.go:118-139`；前端 `RoutingPolicy.vue:125,144`；路由 `policy_routes_ext.go:39-48` |
| 策略路由预览/回显示 | ⚠ 主路径用 `portmap.RenderCommands`（v6 正确）；**展开失败回退**用 `policyroute.RenderRule`，固定 `ip rule add`（v4）（`rule.go:146-166`）→ 回显 v6 规则时出现假命令 | `/routing-policy` 渲染列 | ⚠ 同上 | `policy_routes_ext.go:126-141`；`policyroute/rule.go:146-166` |
| 路由表内静态路由（dst/via） | ⚠ 存储+校验接受 v6（`ValidateRoute`），**预览渲染固定 `ip route add`（无 -6）** | `/routing-policy` 路由表面板 | ⚠ 同上 | `policyroute/table.go:73-95`（校验）；`policyroute/rule.go:170-190`（渲染无 -6）；调用点仅预览 `policy_routes_ext.go:62` |
| 域名分流（域名 → 路由表/拦截） | ❌ IPv6 未实现：nft `set type ipv4_addr`，规则 `ip daddr @set`；dnsmasq `ipset=/domain/set` 只覆盖 A（v4），AAAA 不进集合 | `/domain-route` 仅域名/动作/表/fwmark，无 family 选项 | ⚠「策略中心 → 域名分流」，无 v6 标识 | `policyroute/domain.go:197,203,225`；dnsmasq 渲染 `:143-157`；前端 `DomainRoute.vue`（无 v6 关键字，grep=0）；路由 `server.go`（`/api/v1/policy/domain-rules` 由 policy domain handler 提供） |
| 多线负载（LB） | ❌ 仅在 v4 RPDB 生效：`ip rule add fwmark <n> lookup <t>`（白名单正则硬编码，无 `-6`）；健康探测 `ping -I` 无 `-6`；网关校验 `net.ParseIP` 语法上接受 v6 但渲染/探测不支持 | `/lb` 成员网关 `PresetInput`，占位符 `1.1.1.1`，无 v6 提示 | ⚠「策略中心 → 多线负载」，无 v6 标识 | `lb/render.go:33,50-60`；`lb/health.go:51-52`；`lb/config.go:90,123`；前端 `Lb.vue:28,79`；路由 `server.go:919-925` |

### D. 顺带核查

| 功能 | 后端支持 | 前端入口 | 导航可达 | 证据 |
|---|---|---|---|---|
| 静态路由 IPv6（`::/0`、v6 网关） | ✅ Dest 含 `:` → `ip -6 route replace`；**无任何格式校验**，依赖 `ip` 命令报错（500） | `/static-route` 表单，占位符/预设仅 IPv4，无 v6 提示 | ✅「网络 → 静态路由」，无 v6 标识 | 渲染/下发 `route/static.go:30-52,56-72`；handler `server.go:576-578,2649-2679`（无校验）；前端 `StaticRoute.vue`（无 v6 关键字）；导航 `nav.ts:85` |
| DHCPv6 黑白名单是否完整增删改 | ⚠ 列表级编辑（多选标签可增删、可批量导入），**无逐行删除/编辑**；且 `applied=false` 从不落地 | `/ipv6/acl` | ✅「IPv6 → DHCPv6 黑白名单」 | `Ipv6Acl.vue:13-51,153-183`；`ipv6ext2.go:74` |
| IPv6 总览页入口 | — | 6 张卡：地址 / RA(radvd) / DHCPv6 / ND 参数 / PD / 状态；**无任何子页跳转** | ✅ 侧边栏可达；页内不可达子页 | `Ipv6.vue:3-33,35-77,79-99,101-151,153-183,185-194`；`grep router-link/to=/@click.openTab` 在 Ipv6.vue = 0 |
| NDP 中继 / IPv6 WAN / 流量 / 监控 | ✅ 有页面与端点 | 侧边栏 IPv6 组 4 项 | ✅ | `nav.ts:109-114`；`router/index.ts:108-112`；`server.go:901-902` 等 |

---

## 3. 导航可达性矩阵

| 页面/功能 | 路由定义 | nav.ts 位置 | 分组 | 可达 | 备注 |
|---|---|---|---|---|---|
| IPv6 总览 | `/ipv6` (`router/index.ts:107`) | `nav.ts:108` | IPv6 | ✅ 1 击 | 页内无子页入口 |
| IPv6 WAN 接入 | `/ipv6/wan` (`:108`) | `nav.ts:109` | IPv6 | ✅ | |
| DHCPv6 黑白名单 | `/ipv6/acl` (`:110`) | `nav.ts:110` | IPv6 | ✅ | 只保存+预览，不下发；`lan_iface` 字段名错位 |
| NDP 中继 | `/ipv6/ndp-relay` (`:112`) | `nav.ts:111` | IPv6 | ✅ | |
| IPv6 防火墙 | `/ipv6/firewall` (`:113`) | `nav.ts:112` | IPv6 | ✅ | HEAD 只读；工作区改动写不存在的端点 |
| IPv6 接口流量 | `/ipv6/traffic` (`:111`) | `nav.ts:113` | IPv6 | ✅ | 只读 |
| IPv6 监控 | `/ipv6/monitor` (`:109`) | `nav.ts:114` | IPv6 | ✅ | |
| 中央防火墙规则（可写 v6） | `/security-plus` (`router/index.ts:154`) | `nav.ts:60` | 安全 | ✅ | **真正能做 v6 阻断的地方**，但导航不提示 |
| ACL（v6 校验过、渲染 v4） | `/security` (`:125`) | `nav.ts:49`（安全组） | 安全 | ✅ | 见 §2A |
| 终端限速 per-client（v6 可用） | `/qos` (`:88`) | `nav.ts:50` | 策略中心 | ✅ | 导航无 v6 标识 |
| 终端配额（v6 校验过、渲染 v4） | `/quota` (`:157`) | `nav.ts:51` | 策略中心 | ✅ | 导航无 v6 标识 |
| 分流策略（v6 可用） | `/routing-policy` (`:140`) | `nav.ts:52` | 策略中心 | ✅ | 导航无 v6 标识 |
| 域名分流（v6 不支持） | `/domain-route` (`:160`) | `nav.ts:61` | 策略中心 | ✅ | 导航空有入口，功能不覆盖 v6 |
| 多线负载（v6 不支持） | `/lb` (`:131`) | 策略中心 | 策略中心 | ✅ | 同上 |
| 静态路由（v6 可用） | `/static-route` (`:94`) | `nav.ts:85` | 网络 | ✅ | 前端无 v6 提示 |

**孤儿路由：0。有页面无导航：0。** 问题不是"找不到页面"，而是**同一能力分散在非 IPv6 分组、且 IPv6 组内的页面看起来像完整入口但实际只读/不落地**，用户按直觉走必然踩空。

---

## 4. 缺口清单（按 阻断 / 限速 / 分流 分组）

> "最小落地路径"分三档：
> **[纯前端]** 只改 Vue/导航/文案/链接，后端现成；
> **[前端+后端小改]** 后端已有主体逻辑，补渲染分支或字段映射；
> **[后端新端点]** 需要新增 handler + 路由注册（按任务约束，路由必须落在 `mgmtd/internal/server/server.go`，错误码接续现有最大号；当前 `errBody` 最大号约 50413，建议实现时再核一次）。

### A. 阻断

| # | 缺口 | 最小落地路径 | 建议契约 |
|---|---|---|---|
| A1 | 「IPv6 防火墙」页 HEAD 只读，用户以为能加规则 | **[前端]** 页面改为复用中央防火墙 API：列表用 `GET /api/v1/firewall/rules` 前端过滤 v6，或加只读提示 + 深链到「安全增强」；**同时撤销工作区里调用不存在端点的改动** | 无需新端点 |
| A2 | 工作区 `Ipv6Firewall.vue` 调 `POST/DELETE /api/v1/ipv6/firewall/rules`，后端 404 | **[二选一]** 前端改走 `POST /api/v1/firewall/rules`（整集覆盖，需先 GET 合并）；或 **[后端新端点]** 实现 v6 子集 CRUD | 方案 B：`POST /api/v1/ipv6/firewall/rules` body `{chain,proto,src,dst,dport,action,comment}` → 200 `{rule, plan}`；`DELETE /api/v1/ipv6/firewall/rules/{idx}` → 200 `{deleted:true}`；落盘仍用 firewall 规则集，仅接受 v6 地址（否则 422） |
| A3 | ACL 允许 v6 通过校验但渲染成 v4，静默失败 | **[前端+后端小改]** 校验层直接拒绝 v6（422 明确文案），或渲染层按 `addrFamily` 输出 `ip6 saddr/daddr` + `type ip6_addr` 集合 | 改 `acl/acl.go:243-249,283-295`；集合类型按条目族选择 |
| A4 | DHCPv6 ACL 前端字段 `iface` ≠ 后端 `lan_iface` | **[前端小改]** 改发 `lan_iface`（或后端兼容 `iface`） | `Ipv6Acl.vue:157` → `lan_iface` |
| A5 | DHCPv6 ACL 只保存不下发（`applied=false`） | **[后端新端点/增强]** 增加 apply（ip6tables/ipset 执行）或明确标注"仅预览"并去掉误导按钮 | `POST /api/v1/ipv6/acl/apply` → `{applied:true, plan}`；需先确认 ip6tables/ipset 可用 |
| A6 | IPv6 组"防火墙"入口与真实可写入口割裂 | **[纯前端]** nav 增加副标题/提示"可写规则在 安全增强"；Ipv6.vue 加卡片跳转 | 无需新端点 |

### B. 限速

| # | 缺口 | 最小落地路径 | 建议契约 |
|---|---|---|---|
| B1 | HTB 目的 IP 匹配接受 v6 但渲染 `protocol ip`，静默失效 | **[后端小改]** 渲染时按地址含 `:` 切 `protocol ipv6` + `u32 match ip6 dst <cidr>`（或直接拒绝 v6 并 422） | 改 `htb/htb.go:241-255`；校验 `:147-151` 同步 |
| B2 | Quota 接受 v6 但渲染 `ip saddr` | **[后端小改]** `renderOne` 按 target 族输出 `ip6 saddr`；或校验层拒绝 v6 | 改 `quota/render.go:145-155`；`quota/policy.go:72-90` 同步 |
| B3 | Qos/Quota 页面无 v6 提示，用户不知道能填 | **[纯前端]** Quota 占位符/帮助文案加 `fd00::/64`；Qos 已有 v6 提示，补到导航/页头 | 无需新端点 |
| B4 | 限速入口分散在"智能流控/终端限速"，IPv6 组无入口 | **[纯前端]** IPv6 总览加"IPv6 限速 → /qos"卡片；nav 项加 v6 徽标 | 无需新端点 |

### C. 分流

| # | 缺口 | 最小落地路径 | 建议契约 |
|---|---|---|---|
| C1 | 域名分流不支持 AAAA（set `ipv4_addr`） | **[后端小改]** 每域名双集合（v4/v6），dnsmasq 加 `ipset=/domain/set6` 需 dnsmasq 支持 `family=6`；nft 规则加 `ip6 daddr @set6` | 改 `policyroute/domain.go:195-230`；集合 `type ip6_addr`；渲染顺序不变 |
| C2 | LB 只建 v4 fwmark 规则，v6 流量不参与多线 | **[后端小改]** 同时下发 `ip -6 rule add fwmark ...`（白名单正则扩为 `^ip( -6)? rule add fwmark`）；健康探测按 target 族加 `-6` | 改 `lb/render.go:33,50-60`、`lb/health.go:51-52` |
| C3 | 策略路由预览回退路径输出 v4 `ip rule add` | **[后端小改]** `policyroute.RenderRule` 按 `from/to` 含 `:` 加 `-6`；`RenderTableRoutes` 同样 | 改 `policyroute/rule.go:146-190` |
| C4 | 路由表内 v6 静态路由预览无 `-6` | 同上（`RenderTableRoutes`） | 同 C3 |
| C5 | 分流三条线前端无 family 提示 | **[纯前端]** 表单占位符/说明加 v6 示例；导航加标识 | 无需新端点 |
| C6 | IPv6 总览无分流/限速/阻断入口 | **[纯前端]** 加 3 张跳转卡（→ /routing-policy、/qos、/security-plus、/ipv6/firewall） | 无需新端点 |

### D. 顺带

| # | 缺口 | 最小落地路径 |
|---|---|---|
| D1 | 静态路由前端无 v6 提示 | **[纯前端]** 占位符/预设加 `::/0`、`fd00::1` |
| D2 | 静态路由后端无校验，错配置到 apply 才 500 | **[后端小改]** 校验 Dest 为 `default`/CIDR、Gateway 为 IP，且族一致（v6 dest 不接受 v4 gw） |
| D3 | Ipv6.vue 无子页入口 | **[纯前端]** 加卡片/锚点跳转 |
| D4 | 导航无 v6 标识 | **[纯前端]** nav 项加 `v6` 徽标或分组说明 |

---

## 5. 关键代码路径索引（复核用）

```
后端
- 中央防火墙规则:   server.go:399-400 → handleGet/SetFirewallRules → firewall.RenderNftablesGroups
- IPv6 防火墙页:    ipv6fw_routes.go:16-18（仅 plan/export）; server.go:445
- ACL:              server.go:866-867 → acl.Validate + acl.Render（v4 硬编码 :283-295）
- DHCPv6 ACL:       server.go:901-902 → ipv6ext2.go:22-80（store "ipv6"/"acl"）
- QoS per-client:   server.go:373-374 → qos.ParseSelector / RenderNftMark / RenderTcFilters
- HTB:              server.go:834-857 → htb.Render（protocol ip）
- Quota:            server.go:859-864 → quota.Render（ip saddr）
- 策略路由:         policy_routes_ext.go:39-48 → policyroute / portmap.RenderCommands（-6 分支）
- 域名分流:         policyroute/domain.go（set ipv4_addr）
- LB:               server.go:919-925 → lb.RenderIpRuleScript / Checker
- 静态路由:         server.go:576-578,2649-2679 → route.RenderStaticCommands（-6 分支）

前端
- 路由:             web/src/router/index.ts:88,94,105-113,117,125,131,140,154,157,160
- 导航:             web/src/nav.ts:42,50-52,60-61,85,104-116
- IPv6 专页:        web/src/views/Ipv6*.vue（7 个）
- 承载 v6 能力的页: SecurityPlus.vue / Security.vue / Qos.vue / Quota.vue /
                    RoutingPolicy.vue / DomainRoute.vue / Lb.vue / StaticRoute.vue
```

## 6. 审计边界与未验证项

- 未启动 mgmtd，未登录，未调用任何 API（含只读）。所有"支持/不支持"结论来自 handler 校验与渲染器代码，**不是运行态证据**。
- 未验证 nft/tc/ip 在目标内核上的实际接受度（例如 `ip6 saddr` 集合类型、`u32 match ip6` 语法）；建议实现任务用 `nft -c` / `ip -6 rule` 干跑验证。
- 工作区存在他人未提交改动（`Ipv6Firewall.vue`、`ops/tasks.jsonl`），本报告已标注冲突风险，未修改、未提交。
- 错误码：本任务不新增端点；若按 §4 新端点落地，需先复核当前最大 errBody 号（本次扫描到 50413），再顺序接续。
