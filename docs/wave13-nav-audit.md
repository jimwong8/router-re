# w13-nav-audit — 前端 nav / router / views 三方一致性审计

任务 id：w13-nav-audit
范围：`web/src/nav.ts`、`web/src/router/index.ts`、`web/src/views/*.vue`
（`AuthPortal.vue`、`CloudConsole.vue` 为独立入口页面，不参与主应用路由比对，见下）

## 1. 三方计数（审计前 = 审计后）

| 来源 | 数量 | 明细 |
|---|---|---|
| 菜单 `nav.ts` 菜单项 path | 88 | 11 个一级分组，路径无重复 |
| 路由 `router/index.ts` 全部 path | 91 | 89 条 `component` 路由 + 2 条 `redirect`（`/objects`→`/groups`、`/:pathMatch(.*)*`→`/login`） |
| 页面 `views/*.vue` | 91 | 89 个被路由引用（含 `Login.vue`）+ 2 个非主应用页面 |

换算关系：88 条菜单项 = 88 条非登录 `component` 路由，一一对应（`nav.ts` 文件头注释的“只挂真实存在的路由”约定当前成立）。

独立入口页面（按任务约定排除并在此注明）：
- `views/CloudConsole.vue` — 由 `web/cloud.html` + `src/cloud-main.ts` 独立挂载（`createApp(CloudConsole)`），属云端控制台入口，走 `/cloud/v1/*` 接口，不进主应用 `router`。
- `views/AuthPortal.vue` — 无任何路由、无任何 `import` 引用，也没有独立 html 入口；它是认证门户页面的历史残留，属“页面有但路由无”的真孤儿（本任务只报告不删，见 §4）。

## 2. 死链清单与修复

### 2.1 `nav.ts` 菜单 → 路由：0 条死链

88 个菜单 path 全部命中 `component` 路由，无“菜单有但路由无”。

### 2.2 页面内跳转 → 路由：2 条死链（已修）

`Dashboard.vue` 的「快捷入口」`quickLinks` 数组用 `$router.push(q.path)` 跳转，其中两项指向不存在的路由。
因为 `router` 末尾是 `{ path: '/:pathMatch(.*)*', redirect: '/login' }`，而登录后 `beforeEach` 又把 `/login` 弹回 `/`，用户点击后表现为“点了没反应/被踢回首页”，是隐性死链。

| 页面 | 原值 | 修复后 | 依据 |
|---|---|---|---|
| `views/Dashboard.vue` | `/wan`（标签“WAN 链路”） | `/wan-access`（标签“WAN 接入”） | 路由表里没有 `/wan`；WAN 链路/拨号的实际页面是 `WanAccess.vue`（`/wan-access`），后端接口 `/api/v1/wan/*` 也由该页消费 |
| `views/Dashboard.vue` | `/system`（标签“系统设置”） | `/sysctl`（标签保持“系统设置”） | 路由表里没有 `/system`；系统级设置页是 `Sysctl.vue`（`/sysctl`，消费 `/api/v1/system/kernel-params`、`/api/v1/identity`、`/api/v1/webadmin`），是“系统设置”语义最贴近的已有页面 |

其余 8 个快捷入口（`/interfaces`、`/clients`、`/dhcp`、`/dns`、`/threat`、`/l7`、`/stats`、`/alerts`）均命中路由，未改。

选择“补指向已有页面”而非“删条目”的依据：这两个入口有明确的用户意图（WAN 接入、系统设置），对应页面都已实现且功能完整，删除入口等于把已实现的功能藏起来；`nav.ts` 文件头也明确了“点进去一个空页面比没有入口更糟”的原则，这里不存在空页面。

### 2.3 全量交叉校验（脚本化）

对 `web/src` 下所有 `.vue`/`.ts`（排除 `router/index.ts`、`nav.ts`）扫描 `router.push` / `$router.push` / `router-link` / `:to` / 模板字符串路径，逐条比对 `component` 路由集合：
- 修复前：未命中 2 条（即上表两条）
- 修复后：未命中 0 条
扫描中的非路由字面量已人工核过并排除：`/etc/disk_user`（`Files.vue`/`FileServices.vue` 的文件系统根目录，非路由）、`/api/v1/*`（后端接口）、`/8` `/16` `/24` 等（`utils/presets.ts` 掩码位数）、`CloudConsole.vue` 内的 `/exec` `/upgrade` `/labels`（云控制台内部 tab key，且该页不属主应用路由）。

## 3. 孤儿页清单（只报告，不删）

### 3.1 正常的路由级“孤儿”（不进菜单是正确的）

| 路由 | 说明 |
|---|---|
| `/login` | 登录页，不该出现在业务菜单里 |
| `/objects` → `/groups` | 旧链接兼容别名，昵称重定向到 `/groups`（菜单里叫“IP / MAC / 终端分组”） |
| `/:pathMatch(.*)*` → `/login` | 兜底 404 规则 |

### 3.2 真实孤儿页面：`views/AuthPortal.vue`

- 无路由、无 `import`、无独立 html 入口（`vite.config.ts` 的 `rollupOptions.input` 只有 `main`/`cloud`）。
- 内容为 Portal 认证门户模板管理（调 `/api/v1/portal/template(s)`），功能与 `Portal.vue`（`/portal`，已在菜单“接入管理”）重叠。
- 处置建议（不在本任务范围）：确认是否被 `Portal.vue` 取代，若已取代则后续波次删除文件；否则补 `/auth-portal` 路由并在“接入管理”挂菜单。本波不动，避免与其他 lane 的文件冲突。

## 4. 未修观察项（非死链，超出“只修死链”范围）

1. `nav.ts` 有两个菜单项标签完全相同：`/l2` 与 `/vlan` 都叫“VLAN 配置”（分别指向 `L2.vue` 桥/VLAN 页与 `Vlan.vue` VLAN 配置页）。不是死链，但同一侧边栏出现两条同名项会让用户分不清；建议后续把 `/l2` 改名为“桥接 / VLAN 端口”之类。
2. 同一菜单分组内 `ik` 字段有复用（如 `/dpi-flow` 与 `/behavior` 都是 `monitor_app_flow`，`/vpn` 与 `/wg/client` 都是 `wireguard`），这是 iKuai `func_name` 映射的固有现象，不影响跳转。

## 5. 验证

- `cd web && npm run build` → 成功，`✓ built in 37.65s`（仅 chunk >500 kB 的既有体积告警）。
- 构建产物校验：`dist/assets/main-*.js` 中 `wan-access` 命中 2 次（路由 + 快捷入口），`path:"/system"` 命中 0 次，确认修复已进入产物。
- 本任务未触碰 `mgmtd/internal/server/server.go`；未做任何 `ip addr` / `ip neigh` 操作；未 git commit。
