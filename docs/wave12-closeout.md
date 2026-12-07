# wave12 主控收口（2026-12-08）

本波 6 个 lane：w12-voucher-auth / w12-ac-token / w12-scan-ui / w12-mesh-ui /
w12-skill-refresh 五条已 pass 交付；w12-final-audit 的 pane 空转未产出（lane_status
显示 idle 且无报告），其审计由主控在本文件内完成。

## 一、主控复核发现并修掉的真缺陷

1. **mesh/status 返回形状与前端契约不符（会显示空行）**
   后端 `parseMeshNeighbors` 只回 `[]string`（MAC），而 `Mesh.vue` 按
   `{mac, signal}` 渲染邻居表 —— 信号列与 MAC 列都会是空。已改为
   `[{mac, signal?}]`，解析 `signal: -NN dBm`；相同 MAC 合并、最后一次信号生效；
   无 signal 行时省略字段（不填 0，0 dBm 会被误读成极强信号）。
   测试同步断言去重信号 = -60、无 signal 时为 nil。
2. **AC 注册表只能增不能删**
   `POST /api/v1/ac/aps` 只 upsert，132 上探针 AP 只能改配置文件才能清掉。
   新增 `DELETE /api/v1/ac/aps/{mac}`（s.auth + auditWrap `ac.aps.delete`），
   不存在 404/13962，非法 MAC 422/13961，store 故障 500/13963。
3. **错 X-AC-Token 的报错文案误导**
   acAuth 在 token 不匹配时回落 s.auth，回的是 `missing token`，现场会以为 AP
   没发头。已改为显式 401 + 「X-AC-Token 与设备 token 不匹配（或管理员未设置
   设备 token）」。
4. **信道扫描错误提示重复**
   503 时后端 message 与 detail 同一句，前端拼成「请安装 iw 工具：请安装 iw 工具」。
   前端改为 detail 含 message 只显示一次（已重部署并浏览器实测只剩一句）。
5. **nav.ts 缩进错位 + 死图标键**
   w12-mesh-ui 插入的导航行缩进 2 空格、`ik: 'mesh_manage'` 是不存在的键
   （`ik` 目前根本没被 App.vue 消费）。已对齐并统一为 `ac_status`。
6. 早前（w11 收口）已修：mesh 三条路由无鉴权（132 实测无 token POST 写入生产
   store）、连字符 MAC 被拒、扫描 15s 超时未真正实现（补 execx.RunContext）。
   本期复核确认这些改动仍在且生效。

## 二、真实证据（132，mgmtd 4fe39ba6… → 本次重部署）

AC 设备 token 语义：
- GET ac/token 初始 `token_set:false`；短 token → 422/11912；
  合法 token → 200 `token_set:true`
- 设备 token 拉配置：已注册路径需先注册，未注册 → 404/13962（说明鉴权已通过）
- 错 token → 401 + 不匹配提示；无凭证 → 401
- 设备 token 心跳自动注册 AP → 200，管理员列表可见
- 清除 token（空串）→ `token_set:false`，设备 token 立即失效（401，失败关闭）
- DELETE ac/aps：删除探针 AP 200，列表 `count:0`，重复删除 404/13962
- audit 记录 `ac.aps.set` / `ac.aps.delete` / `ac.token.set` / `mesh.nodes.delete`
  的成功与失败（HTTP 404 也落一条 fail）

卡密（voucher）：
- POST /api/v1/voucher/generate {count:1,minutes:60} → 返回明文 code+password 一次
- GET /api/v1/voucher/list → 密码打码 `9T******RH`，remaining_min/expired 正确
- 错误密码核销 → 422/10437「卡号或卡密错误」（防枚举）
- DELETE /api/v1/voucher?code=… → removed:1，列表 count:0（探针已清理）

UI（真实浏览器 + 视觉模型逐条描述）：
- /mesh：面包屑「无线管理 / Mesh 管理」，表格列 MAC/名称/IP/备注/在线状态，
  空态「还没有注册的 Mesh 节点」，注册表单与状态查询卡齐全，无错乱/空白/乱码
- /wireless：信道扫描卡存在，点击「扫描周边 AP」后错误条只显示一句
  「请安装 iw 工具」（修复前重复两遍）
- /ac：AP 列表六列 + 注册表单 + SSID 模板表单（w11 已验，本轮未回归）

构建与测试：
- `go build ./...` rc=0
- `go test ./... -count=1` rc=0（server 包 ~188s，全包无一 FAIL）
  注：中途一次 FAIL 是 `TestPortalConfigUnsupportedAuthMethodRejected` 的
  旧编译产物（w12-voucher-auth 当时正在改该测试文件），重跑即绿；非代码回归。
- `npx vue-tsc --noEmit` rc=0；`npm run build` 成功
- 部署：deploy-dev.sh --build w12c，备份 mgmtd-132.bak-before-deploy-20261207-232148

## 三、未做 / 后续
- w12-final-audit lane 空转未产出；审计由本文件替代，任务账本仍标 dispatched。
- 卡密分钟数尚未接入门户会话时长（voucher-auth 报告已声明属后续项）。
- 132 未安装 iw，802.11s/扫描只在错误路径上验证；真实扫描需在有无线网卡的设备跑。
