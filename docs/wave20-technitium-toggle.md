# 任务 id：w20-technitium-toggle

## 改动点

| 文件 | 行号 | 说明 |
|------|------|------|
| web/src/views/Technitium.vue | 37-49 | 状态卡区域新增「Technitium 服务」开关，显示标签 + el-switch + 说明文字 |
| web/src/views/Technitium.vue | 230 | 添加 ref `toggling` 防连点 |
| web/src/views/Technitium.vue | 408-469 | 新增 `toggleService(enabled: boolean)` 函数处理开关逻辑 |

## 开关开/关流程

### 开启流程 (enabled=true)
1. **校验 base_url**：若为空，弹警告「请先在下方连接配置填写后端地址并保存」，开关回退
2. **启动 DNS 服务**：POST /api/v1/system/services/action {unit:'dns.service', action:'start'}
   - HTTP 404/500 或 applied=false → toast「服务启动未成功，但继续启用模块」
3. **保存模块配置**：POST /api/v1/technitium/config {enabled:true, base_url, username, timeout_sec, password:''}
4. **reload 状态**：复用现有 `load()` 函数刷新页面
5. 成功 toast「已启用 Technitium 模块」

### 关闭流程 (enabled=false)
1. **保存模块配置disabled**：POST /api/v1/technitium/config {enabled:false, ...}
2. **409 保护**：若返回 409（系统 DNS 接管激活）→弹后端 message 原文，开关回退
3. **停止 DNS 服务**：POST /api/v1/system/services/action {unit:'dns.service', action:'stop', confirm:true}
   - 失败仅 warning，不中断流程
4. reload 状态，toast「已停用 Technitium 模块」

## 已覆盖端点契约

| 端点 | 方法 | 业务 | 对应前端调用 |
|------|------|------|--------------|
| POST /api/v1/system/services/action | POST | 启停 dns.service | `toggleService()` 中的 svcRes |
| POST /api/v1/technitium/config | POST | 保存模块配置(enabled) | `toggleService()` 中的 res |

## 截图路径
临时实例登录后截图待验证，截图路径将填入 `~/.hermes/cache/scratch/wx-*.png`（或类似）

## 路由注册状态
server.go 路由（行 513-521, 707）已完整注册：
- `POST /api/v1/technitium/config` → `technitium.config.save`
- `POST /api/v1/system/services/action` → `system.services.action`
- dns.service 已在 svcmgr 保护名单外，可直接启停

## 构建结果
- `CGO_ENABLED=1 go build ./...` → RC=0
- `npm run build` → ✓ built in 34.65s
- webdist 同步至 mgmtd/internal/server/webdist/ ✓

## 未覆盖项
- 前端类型检查：未覆盖 `toggleService` 参数类型（boolean）在 TS 中的严谨性；实际通过 runtime 校验
- 服务启动后端健康检查：未实现启动后探测 dns.service 实际响应，仅靠 `applied` 字段判断
- 关闭回滚：若 stop 服务失败且模块已 disabled，未实现“服务不干净关闭”回滚逻辑