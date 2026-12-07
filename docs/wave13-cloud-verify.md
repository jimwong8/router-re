# w13-cloud-verify — 云端管理中心双入口完整性核查

任务 id: `w13-cloud-verify`
日期: 2026-12-08
结论: **完整**。双入口构建、产物、内嵌与后端 API 全部对得上；未改动任何代码，只写本报告。
（`web/src/views/CloudConsole.vue` 没有 vue-router 是**设计如此**——它是 `cloud.html` 独立入口的单页控制台，用 `el-tabs` 切换面板，不是 SPA 路由页，故不能据此判为"遗留"。）

## 一、双入口结构

`web/vite.config.ts`：

```ts
rollupOptions: { input: { main: 'index.html', cloud: 'cloud.html' } }
```

| 入口 | HTML | 引导脚本 | 用途 |
|---|---|---|---|
| main | `web/index.html` | `src/main.ts`（vue-router SPA） | 本机路由器管理 |
| cloud | `web/cloud.html` | `src/cloud-main.ts` | 远程管理中心（router-cloud 提供） |

`src/cloud-main.ts`：`createApp(CloudConsole)` + `ElementPlus` + element-plus CSS，
mount 到 `#app`，只有一个根组件、无路由——与 `cloud.html` 的单页定位一致。

`CloudConsole.vue`（1410 行）结构：登录卡 → 头部（在线/告警/搜索/过滤/刷新/退出/改密）
→ `el-tabs` 面板：`overview`（概览卡片）、`dev`（设备列表+详情+批量）、`alerts`（告警）、
`rel`（版本发布/升级）、以及 tokens/policy/audit/exec 等抽屉与对话框。

## 二、构建产物（`cd web && npm run build`，rc=0，39.7s）

```
dist/cloud.html   615 B
dist/assets/cloud-Bqaxel2c.js        48.86 kB   ← cloud 入口自身 chunk
dist/assets/cloud-BLsBGcmS.css        6.24 kB   ← CloudConsole.vue 的样式
dist/assets/index-CzBk39__.js      1,003.09 kB  ← 共享 vendor chunk（Vue+ElementPlus）
dist/assets/index-DhoDyWsQ.css      361.02 kB   ← 共享 vendor 样式
```

`dist/cloud.html` 实际引用（4 个文件全部存在）：

```html
<script type="module" src="/assets/cloud-Bqaxel2c.js"></script>
<link rel="modulepreload" href="/assets/index-CzBk39__.js">
<link rel="stylesheet" href="/assets/index-DhoDyWsQ.css">
<link rel="stylesheet" href="/assets/cloud-BLsBGcmS.css">
```

即：cloud 入口有**自己的 JS/CSS chunk**，另与主入口共享一份 vendor chunk（正常分块，
不是"混进 index.html"）。重复构建 hash 不变，产物稳定。

## 三、产物落位（router-cloud 内嵌）

`mgmtd/internal/cloud/service.go` 有 `//go:embed web`，`handleConsole` 对 `/`、
`/index.html`、`/cloud.html` 都返回 `web/index.html`。`scripts/build-all.sh` 把
`web/dist/cloud.html` 复制为 `mgmtd/internal/cloud/web/index.html`，并按 HTML 中的
`assets/...` 引用逐个复制（含共享 chunk），再 `go build ./cmd/router-cloud`。

实测：`diff mgmtd/internal/cloud/web/index.html web/dist/cloud.html` → **完全一致**；
`mgmtd/internal/cloud/web/assets/` 恰好是上述 4 个文件，无缺、无多余。

## 四、API 对应表（UI → 后端 handler）

CloudConsole 全部请求都是**绝对路径 `/cloud/v1/...`**，由 `cmd/router-cloud`
（`internal/cloud/service.go` + `releases.go`）提供，**不经过 mgmtd**。
`mgmtd/internal/server/server.go:459-461` 的 `/api/v1/cloud/devices*` 是另一套
「legacy 设备注册表」（`cloud.LegacyManager`，字段 name/ip/model），与本控制台无关，
不要用它判断 CloudConsole 是否有后端。

| UI 调用（CloudConsole.vue） | 后端路由（service.go / releases.go） | 校验 |
|---|---|---|
| `POST /cloud/v1/login` | 128/423 `handleLogin` → `{token,user}` | ✅ |
| `POST /cloud/v1/change-password` | 129/469 `handleChangePassword`（old/new_password） | ✅ |
| `GET /cloud/v1/overview` | 133/505 → `devices_total/devices_online/server_uptime/now/policy` | ✅ 字段一致 |
| `GET /cloud/v1/devices` | 134/524 → `{devices}`（`online` 由 Hub 回填） | ✅ |
| `DELETE /cloud/v1/devices/{id}` | 135 `handleDeleteDevice` | ✅ |
| `PATCH /cloud/v1/devices/{id}/labels` | 136 `handleSetLabels` | ✅ |
| `POST /cloud/v1/devices/{id}/exec`（GET/POST 透传 + 批量） | 137/… `handleExec` → `{status,body(base64),error}`；UI `atob(body)` | ✅ |
| `POST /cloud/v1/devices/{id}/upgrade`（`{confirm: 设备名}`） | 148 `releases.go:283` 校验 confirm==dev.Name，回 `{ok,version,sha256,size}` | ✅ |
| `GET /cloud/v1/tokens` / `POST` / `DELETE {id}` | 139-141 `handleListTokens/CreateToken/DeleteToken` | ✅ |
| `GET /cloud/v1/audit?limit&q&device&action&result` | 142 `handleAudit`（前缀匹配 action，回 `entries/total/matched`） | ✅ |
| `GET /cloud/v1/overview` 里的 policy | 143 `handlePolicy` 另有端点；概览内嵌 policy | ✅ |
| `GET /cloud/v1/releases/latest` | 146 `releases.go:231` → `{release}`；无发布目录时 404 | ✅ UI 已 try/catch，不拖垮刷新 |

`/cloud/v1/agent/*`（enroll/report/result/stream）与 `/cloud/v1/releases/download`
是设备侧/下载通道，控制台不直接调用，属同一 mux，已在 service.go 注册。

## 五、运行态证据（本机临时实例，不触碰 9090）

`go build -o /tmp/w13/router-cloud ./cmd/router-cloud` 后以
`-addr 127.0.0.1:18444 -store <tmp>/state.json -release-dir <tmp>/releases` 启动（临时目录，
验证完即停）：

```
GET /                          → 200 text/html（返回 cloud.html，含 4 个 assets 引用）
GET /assets/cloud-Bqaxel2c.js  → 200
GET /assets/index-CzBk39__.js  → 200
GET /assets/index-DhoDyWsQ.css → 200
GET /assets/cloud-BLsBGcmS.css → 200
GET /cloud/v1/overview（无会话）→ 401 {"code":20100,"message":"unauthorized"}
POST /cloud/v1/login           → 200，token_len=160
GET /cloud/v1/overview         → 200
GET /cloud/v1/devices          → 200
GET /cloud/v1/tokens           → 200
GET /cloud/v1/audit?limit=5    → 200
GET /cloud/v1/releases/latest  → 404（release-dir 为空，符合预期）
```

另有 `CGO_ENABLED=1 go build ./...` rc=0；`CGO_ENABLED=1 go test ./internal/cloud` → ok。

## 六、发现的问题与修改

- **无功能缺陷，未改代码。**
- 一处**开发态限制（非缺陷，未改）**：`vite.config.ts` 的 dev/preview 代理只转发
  `/api/v1` → `127.0.0.1:9090`（mgmtd）。因此在 `npm run dev` 下打开 `/cloud.html`
  时，其 `/cloud/v1/*` 请求没有代理目标——生产形态是 `router-cloud` 自己同源提供
  页面与 API，不依赖该代理。要本地联调 cloud 控制台，需另起 `router-cloud` 并把
  `/cloud/v1` 指到它；因该目标地址随环境而异，未擅自写死进配置。

## 七、结论

双入口**完整**：vite 双 input 生效、`dist/cloud.html` 与独立 cloud chunk 产物齐全、
共享 vendor chunk 被正确复制进 `internal/cloud/web` 并 go:embed、页面路由结构与
`cloud-main.ts` 单页设计一致、控制台 15 个 API 调用与 `internal/cloud` 路由逐条对应、
临时实例端到端验证通过。CloudConsole 不是遗留文件，其"无 SPA 路由"是单页控制台的
既定形态；它的后端是 `cmd/router-cloud`，与 mgmtd 的 legacy `/api/v1/cloud/devices`
分属两套，不可混为一谈。未 git commit。
