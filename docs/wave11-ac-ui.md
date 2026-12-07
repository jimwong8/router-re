# w11-ac-ui — AC 管理前端页 + 路由导航接入

- 任务 id: w11-ac-ui
- 时间: 2026-12-08 05:38–05:54 CST
- 性质: 真实实现（新页面 + 导航接入），非测试任务

## 改动文件（严格限本 lane 白名单）

| 文件 | 改动 |
|---|---|
| web/src/views/Ac.vue | 新增（8.5KB）：AP 列表 / 注册 AP / SSID 模板 三卡 |
| web/src/router/index.ts | +1 行：`{ path: '/ac', component: () => import('../views/Ac.vue'), meta: { requiresAuth: true } }`（紧跟 /wireless，懒加载） |
| web/src/nav.ts | 无线管理分组 items 由 1 项 → 2 项：`{ path: '/ac', label: 'AC 控制器', ik: 'ac_status' }` |

未触碰：mgmtd/**（含 server.go 注册行，由主控预建于 server.go:449-451）、api 封装、Portal.vue。

## 页面结构（Ac.vue）

1. **AP 列表卡**：el-table 列 = MAC / 名称 / IP / 型号 / 在线状态（el-tag success·info）/ 最后心跳相对时间（30s 时钟刷新；`last_seen<=0` 显示「从未上报」）；顶部刷新按钮；底注说明轻量 AC 语义（AP 经 `/api/v1/ac/config/{mac}` 拉配置、`/api/v1/ac/heartbeat` 心跳）。
2. **注册 AP 卡**：inline 表单 MAC(必填校验)/名称/IP/型号 → `POST /api/v1/ac/aps`，成功后清空表单并 `await loadAps()` 回读。
3. **SSID 模板卡**：SSID 文本、频段下拉（2.4g/5g/6g）、信道 el-input-number(0-233)、WPA 密码密码框（show-password，placeholder 按 `wpa_set` 提示「留空则不修改当前密码」+ 状态注记「密码不回显，留空提交表示不修改」）、隐藏 SSID el-switch → `POST /api/v1/ac/template`，成功后 `loadTemplate()` 回读（密码框清空，wpa_set 状态刷新）。

## 契约对齐点（与冻结契约逐字核对）

- `GET /api/v1/ac/aps` → `res.data.aps`，`Array.isArray` 守卫（Go nil slice 序列化为 null 的白屏坑已防）
- `POST /api/v1/ac/aps` body `{mac,name,ip,model}`（trim 后提交）
- `GET /api/v1/ac/template` → `{ssid,band,channel,wpa_set,hidden}`；**不回填** passphrase（后端不回明文），`wpa_set` 仅作提示
- `POST /api/v1/ac/template` body `{ssid,band,channel,hidden}`；`wpa_passphrase` **仅非空时携带**（留空=不改，字段级缺失语义，避免空串覆盖）
- 字段名与 mgmtd/internal/server/ac_routes.go 的 json tag 逐字一致（mac/name/ip/model/online/last_seen；ssid/band/channel/wpa_passphrase/hidden）
- 错误路径统一 `showError`：后端 `{code,message,detail}` 的 message+detail 一并弹出
- `import api from '../api'` 共享 axios 实例（Bearer + 401 拦截），无自建实例

## 构建与类型验证（真实输出）

- `cd web && npm run build` → **✓ built in 44.12s**，产物含 `dist/assets/Ac-CcMq5r0o.js 6.63 kB`（懒加载 chunk 确认路由接入）；chunk>500kB 为既有警告非失败
- `npx vue-tsc --noEmit` → 0 error
- Ac.vue 单文件 `@vue/compiler-sfc` parse+compileTemplate+compileScript → 0 errors，script bindings 全部存在（模板标识符对账过）
- 重复路由/导航防护：`grep -c "'/ac'" router/index.ts`=1、`grep -c "path: '/ac'" nav.ts`=1、App.vue `to="/ac"`=0（App.vue 走 nav.ts 数据驱动，无需手写链接）

## 真实渲染验证（部分，含阻塞说明）

- 已验（Playwright 实开 dev server localhost:5199）：应用外壳渲染正常、`/ac` 未登录被路由守卫正确重定向 `/login`、登录页表单真实渲染
- **阻塞**：9090 后端在 05:46 起不可达（主控正在跑 TestAC 测试/部署周期，health=000 持续 90s+），登录链路 502/500，`/ac` 登录后视觉截图本轮未能完成；且 w11-ac-core 尚未合入，AC 4 端点此刻均为 501 桩，即使登录也只见错误提示+空表——完整视觉验收应由主控在 ac-core 落地后统一跑
- 探活合规：仅 GET /api/v1/health 与登录 POST，未碰任何变更型端点

## 姊妹改动注记（本 lane 未修，仅记录）

05:44–05:46 Portal.vue:61 被并行会话短暂写成 `@clearWechatSecret>` → `</button>`（Vite 全量 build 两次失败），兄弟会话随后自行修复为 `@click="clearWechatSecret">…</el-button>`，build 恢复。本 lane 全程未动该文件；两次失败均为共享 build 被兄弟改动阻塞，非本 lane 代码问题。
