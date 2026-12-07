# w12-scan-ui — Wireless.vue 信道扫描区

- 任务 id: w12-scan-ui
- 时间: 2026-12-08 06:5x CST
- 性质: 真实实现（前端入口），只改 web/src/views/Wireless.vue，未 git commit

## 改动

web/src/views/Wireless.vue（唯一改动文件，+96 行）：
- 新增「信道扫描（周边 AP）」el-card（位于 SSID 配置卡之后）
- script 新增 scanIface/scanning/scanAps/scanDone/scanError 状态 + pickDefaultIface()/runScan()，onMounted 追加 pickDefaultIface()

未触碰：mgmtd/**（含 server.go）、router/nav/api 封装、其它 view。

## UI 结构

1. 接口输入框（默认 wlan0）+「扫描周边 AP」按钮（loading 态）
2. 错误 el-alert：后端 message+detail 原文展示；**失败不伪造空表**（清空结果、隐藏表格，仅亮错误条）
3. 结果 el-table：SSID（空显示「(隐藏/空 SSID)」）/ BSSID / 信道 / 信号 dBm / 加密 / 快速漫游 FT 标记（ft_enabled=true 显示 success tag，含 mobility_domain 时附「· MD <值>」；否则灰「—」）
4. 底注：共 N 个 AP，按信号强度降序（后端排序，前端直接用）

## 契约对齐点（与实时代码逐字核对）

- `GET /api/v1/wireless/scan?iface=<name>`（mgmtd/internal/server/scan_routes.go:26，auth 包裹）
- 响应 `{iface,count,aps:[...]}`；字段名与 mgmtd/internal/wireless/scan.go ScanResult json tag 逐字一致：`bssid/ssid/channel/signal/encryption/ft_enabled/mobility_domain`（后两个 omitempty，可选展示）
- 排序：ParseScanOutput 已按信号强度降序（scan.go:24 注释），前端不二次排序直接用
- 错误路径：422（iface 缺失/非法/扫描失败）、503（iw 未安装）、504（超时），`{code,message,detail}` 全部经 el-alert/数据区透出
- 默认接口来源：`GET /api/v1/interfaces`（server.go:376，{interfaces:[{name,ipaddr,rx/tx}]}）取第一个 `wl*` 命名接口；拿不到保持 `wlan0` —— 未臆造字段，只用已存在的 name
- `aps` 用 `Array.isArray` 守卫（Go nil slice → null 防白屏）

## build / grep 结果（真实输出）

- `cd web && npm run build` → **✓ built in 34.67s**
- 产物 grep：`grep -rl 'wireless/scan' dist/assets/` → **dist/assets/main-89YqHoT4.js**（含 `wireless/scan` 字面量）
- `npx vue-tsc --noEmit` → 0 error
- Wireless.vue 单文件 @vue/compiler-sfc：template errors 0，script OK

## 未验项（诚实声明）

- 9090 实例在本 lane 窗口内 health=000（主控部署/测试周期占用），端点在线探活与真实渲染截图未做成；按任务验收线（build 成功 + 产物 grep 命中）已达成，端点存在性以 scan_routes.go:26 注册行 + 路由代码为准
- 探活合规：仅 GET /api/v1/health；未对 lo 接口做任何 ip addr/neigh 操作，未触碰任何变更型端点
