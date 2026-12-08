# w18-v6-navreach — IPv6 页面导航可达性只读核查

- 任务 id: w18-v6-navreach（只读审计，未改任何代码，未 git commit）
- 方法: web/src/views/ 全量 v6 文件 × router/index.ts 路由 × nav.ts IPv6 组，三方对照 + 逐页读内容 + 后端能力交叉核实（只读 grep/读码，未起实例、未调变更端点）
- 标注约定: 以下"后端支持"结论均为**代码级**证据（本任务只读，未做真机端到端下发验证）

## 1. 三方对照表（7 文件 × 7 路由 × 7 导航项）

| views 文件 | 路由 (router/index.ts) | nav.ts IPv6 组项 | 页面实际标题/内容 | 判定 |
|---|---|---|---|---|
| Ipv6.vue (424 行, 6 卡) | /ipv6 (L107) | IPv6 总览 (L108) | IPv6 地址 / RA(radvd) / DHCPv6 服务端 / ND 参数(sysctl) / 前缀委派 PD / IPv6 状态 | ✓ 有路由有导航；但"总览"实为功能操作页（见 §3） |
| Ipv6Wan.vue | /ipv6/wan (L108) | IPv6 WAN 接入 (L109) | "IPv6 WAN 接入" + "下发计划" | ✓ |
| Ipv6Acl.vue | /ipv6/acl (L110) | DHCPv6 黑白名单 (L110) | "DHCPv6 MAC 黑白名单" + "即将执行的命令" | ✓（nav 为缩写，语义一致） |
| Ipv6NdpRelay.vue | /ipv6/ndp-relay (L112) | NDP 中继 (L111) | "NDP 中继（Relay）" + "即将执行的命令" | ✓ |
| Ipv6Firewall.vue | /ipv6/firewall (L113) | IPv6 防火墙 (L112) | "IPv6 防火墙规则渲染预览"，顶部警告"**仅生成规则文本，不会下发到内核**" | ⚠ 见断点 B1：label 暗示可管理，实际纯只读预览+导出 |
| Ipv6Traffic.vue | /ipv6/traffic (L111) | IPv6 接口流量 (L113) | "接口流量"（只读统计） | ✓ |
| Ipv6Monitor.vue | /ipv6/monitor (L109) | IPv6 监控(租约/邻居) (L114) | "DHCPv6 客户端租约" + "IPv6 邻居表" | ✓ |

- **有页面无路由: 0**
- **有路由无导航入口（孤儿路由）: 0**
- **导航有但页面内容与 label 不符: 0 硬不符**，1 处语义落差（Ipv6Firewall，B1）

## 2. 总览页子页入口

**Ipv6.vue 内零跳转元素**：全部 7 个 Ipv6*.vue 中 `router-link / router.push / _openTab / to="/ipv6*"` 命中数均为 0（grep 实测）。用户从总览页到任何子页只能靠侧边栏，总览页自身不提供卡片/链接入口。且总览页 6 张卡全是"地址/RA/DHCPv6/ND/PD/状态"操作与展示，没有 v6 全局状态摘要（WAN 是否有 v6、防火墙规则数、流量概览）→ 见断点 B5。

## 3. 用户动线（侧边栏常驻 → 任意 IPv6 页均为 1 击）

### 动线 A：想做 IPv6 阻断 —— **闭环存在，但动线跨组且有误导**

真实动手点不在 IPv6 组，而在安全组：

```
侧边栏「安全」组 →「安全增强」(/security-plus, 1 击)
  → 防火墙规则卡 → 添加行 → Src/Dst 用 AddrInput 填 IPv6
    （占位符明示支持 v6 模式："IP/CIDR，或模式 fd00:200:*、@device:<MAC>"）
  → POST /api/v1/firewall/rules
  → 中央表 table inet router 真实下发（render.go:37 + apply.go:374，
     inet 表族 v4/v6 同表，原子重建）
```

- 误导点：用户按直觉点进「IPv6」组 →「IPv6 防火墙」(/ipv6/firewall)，发现整页只读（渲染预览/导出 nft/JSON/复制），顶部自述"不会下发到内核"。该页实为**中央防火墙规则的 v6 视图**（`handleIPv6FwPlan` = `loadAllFwRules()` + `expandIPv6FwRules()`，ipv6fw_routes.go:24-26），没有任何编辑入口。

### 动线 B：想做 IPv6 限速 —— **后端闭环在，UI 无标识（暗装能力）**

- 后端（代码级）：`internal/qos/client_limit.go` 的 `isIPv6Selector`（L168）自动识别 v6 地址/CIDR（非法值回中文报错），渲染 `proto = "ipv6"`（L453）。
- UI：侧边栏「策略中心」→「终端限速」(/quota, 1 击)。表单**无客户端 IP 格式校验**（grep pattern/validator/regex = 0），贴 v6 地址会被后端自动识别。但 Quota/Qos/QosLiveRate/Groups 四页 v6 关键词命中全为 0 → **界面上没有任何一处告诉用户"可以限速 IPv6"**。
- 注意：/quota 走 `/api/v1/quota/policies` + `/api/v1/quota/apply`（带"破坏性确认"），v6 链路未真机实测。

### 动线 C：想做 IPv6 分流 —— **后端闭环在，UI 无标识**

- 后端（代码级）：
  - 策略路由：`internal/portmap/policyroute.go:493` `v6 := src/dst 含 ":"` → **`ip -6 rule add` 分支**（L505，参数为 slice）；重叠检测引擎有 v6 用例（overlap_test.go:132 `TestOverlapIPv6Nested`）。
  - 静态路由：`internal/route/static.go:30` Dest 含 ':' → `ip -6 route replace`。
- UI：侧边栏「策略中心」→「分流策略」(/routing-policy, 1 击)。表单字段全通用文本（表ID/表名/路由/优先级/源(from)/目的(to)/fwmark/目标表/入接口(iif)），**无 family/协议族选择、无 v6 提示** → 源/目的直接填 v6 CIDR 后端即走 `-6` 路径，但用户从 UI 上看不出这一点。

## 4. 断点清单

| 编号 | 断点 | 等级 |
|---|---|---|
| B1 | /ipv6/firewall 是纯只读预览页（不下发、无增删改），nav label"IPv6 防火墙"暗示可管理；页面无一行指路文字告诉用户真实配置点在「安全增强→防火墙规则」 | 中（误导性最强） |
| B2 | 终端限速 v6 能力后端齐备但 UI 零标识（无 v6 占位/说明/校验放行提示），属"暗装"能力，用户无从发现 | 中 |
| B3 | 分流策略 v6 同上：表单无 family 标识，靠后端 `src/dst 含 ":"` 隐式判定 | 中 |
| B4 | 分流策略表单暴露 fwmark、入接口(iif) 输入框，但 ip rule 下发路径显式拒绝这两个条件（legacy.go:114/119 "只支持 from/to"）→ 填了必失败的死字段（非 v6 特有，用户必踩） | 中 |
| B5 | Ipv6.vue"总览"名不副实：零子页入口、无全局 v6 状态摘要卡；子页互达 100% 依赖侧边栏 | 低（侧边栏可补偿） |
| — | 孤儿页/断链路由/页面缺路由：均无 | — |

## 5. 改进建议（供后续 lane 参考，本任务未实施）

1. B1：Ipv6Firewall.vue 顶部加一行"规则请在 安全增强 → 防火墙规则 中配置，本页为只读预览"（可带跳转链接）。
2. B2/B3：Quota 与 RoutingPolicy 表单的 IP 类输入占位符补"支持 IPv6 地址/CIDR"。
3. B4：fwmark/iif 字段加 disabled + tooltip"当前 ip rule 下发路径暂不支持"，或后端补齐后放开。
4. B5：Ipv6.vue 顶部加子页快捷卡（WAN/防火墙预览/监控/流量），或把页面更名"IPv6 地址与服务"。

## 6. 诚实边界

- 全程只读：未起临时实例、未调任何变更型端点、未 git commit。
- 动线 B/C 的"后端支持"为代码级结论（isIPv6Selector / `ip -6 rule add` 分支 / `ip -6 route replace`），未真机下发验证；动线 A 的 `table inet router` 下发路径有既有 apply_real_nft_test.go 佐证。
- 未做浏览器截图级视觉验收（纯静态代码审计）。
