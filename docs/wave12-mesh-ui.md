# w12-mesh-ui — Mesh 管理页

## 元信息
- 任务 id: w12-mesh-ui
- 新建文件: `web/src/views/Mesh.vue`
- 修改文件: `web/src/router.ts`（仅加入 Mesh 路由及 import），`web/src/nav.ts`（仅加入导航项）
- 未改 `mgmtd/internal/server/server.go`（仅 portal_server.go 受限，mesh routes 已由主控预建）
- 禁止 git commit。
- `cd web && npm run build` 成功。

## 后端契约（已上线，无需改 Go 码）
- `GET /api/v1/mesh/nodes` → `{nodes:[{mac,name,ip,note}],count}`
- `POST /api/v1/mesh/nodes {mac,name,ip,note}` → 写入/更新 `mesh/node/<mac>`
- `GET /api/v1/mesh/status?iface=` → `{iface,enabled,detail?,neighbors[]}`

## 页面结构
1. **节点列表**：带刷新按钮的表格，显示 MAC/名称/IP/备注/在线状态
2. **注册节点卡片**：MAC（含清除按钮）+ 名称 + IP + 注册按钮，MAC 格式简单校验
3. **状态查询卡片**：iface 输入框（默认 mesh0）+ 查询按钮；启用时显示邻居表格；未启用时显示详细说明文字

## 关键实现点
- **MAC 校验**：注册时做前端格式检查 `/^[0-9a-fA-F:.-]+$/`，不通过弹窗提示
- **三态状态查询**：
  - `enabled=true`：显示 `iface` 与邻居表格（`neighbors` 列出 `{mac, signal}`）
  - `enabled=false`：仅显示 `iface` 与 `detail` 中文说明（如“非 mesh 接口”“设备不存在”“执行 iw 失败”）
  - `iface` 输入框默认值 `mesh0`，变更实时生效
- **导航对齐**：参照 `Ac.vue` 卡片/表格风格，`navGroups` 中追加 `Mesh 管理`，`router.ts` 中挂载 `/mesh` 路由，均仅改 `router.ts` 与 `nav.ts` 与新页

## Build 结果
- `npx vue-tsc --noEmit`：0 错误（Wireless.vue 原有 2 个错误为先前遗留，本任务无新增）
- `npm run build`：成功，`built in 37.94s`，无 error，仅有体积较大 chunk 警告（非阻碍）

## 报告文件
docs/wave12-mesh-ui.md