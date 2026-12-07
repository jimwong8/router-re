# 覆盖补齐报告：plugins + htb + dpi 端点 e2e

**任务 id**: w10-cover-plugins
**覆盖对象**: 项目根 /home/jimwong/projects/router-re，mgmtd 后端 mgmtd/internal/server
**覆盖脚本**: scripts/cover_-cover-plugins_e2e.sh（端口 9404，自起临时 mgmtd 实例，临时 config/user/plugin 目录，登录 admin/admin123 取 Bearer token）
**验收**: 无 git commit；未修改 mgmtd/internal/server/server.go；未改任何 Go 代码；CGO_ENABLED=1 go build ./... rc=0；脚本本地真跑通过

## 计数口径

以 docs/audit-20261208-coverage.md 分组表与 server.go 实际注册（HandleFunc 的 method+path）为准，逐条枚举后补脚本：

| 组 | server.go 注册 | 本脚本覆盖 | 备注 |
|---|---|---|---|
| plugins | 4 | 4 | GET /api/v1/plugins；POST /api/v1/plugins/{id}；GET /api/v1/plugins/{id}/log；GET /api/v1/plugins/{id}/version |
| htb | 17 | 17 | /htb/usable-rate、/htb/root、/htb/config、/htb/apply、/htb/smart-apply、/htb/class-stats、/htb/class-stats/diff、/htb/smart-plan、/htb/cleanup、/api/v1/htb (POST/GET/PUT/DELETE)、/htb/limit-rules、/htb/show、/htb/report |
| dpi | 15 | 15 | /api/v1/dpi/rules、/dpi/marks、/dpi/classify、/dpi/flows、/dpi/apps、/dpi/tracker-stats、/dpi/classify-payload、/dpi/mark-rules、/dpi/engine/status、/dpi/engine（server.go:461-474 + 560-561） |

注：任务表述中的“dpi 14 条/共 35 条”按 server.go 实测为 dpi 15 条（/api/v1/dpi/analyze-pcap 与 /api/v1/dpi/flow-stats 同注册于 server.go），脚本全部覆盖；额外覆盖 GET /api/v1/dpi/plan（exportroutes.go 注册，只读预览，不计入上表）。合计覆盖 36 条已注册路由（plugins 4 + htb 17 + dpi 15）。

## 实测结果

脚本启动独立 mgmtd 实例（MGM_ADDR=:9404，MGM_PLUGIN_DIR 指向临时目录，绝不写 /etc/router-re/plugins，不触达 127.0.0.1:9090 生产实例），逐条断言：

- **plugins 12 条断言**：列表含 state_dir 指向临时目录；空 body 守卫 422/10528；未知插件 422/11501；未知动作 422/11506；enable→readback enabled=true→disable→readback enabled=false 的完整开关闭环（标记文件仅写临时目录，不启动任何进程）；日志 200 空 lines；版本探测 422/11508（未安装）；start 422/11504；stop 422/11505（均因 LookPath 失败，不拉起真实进程）。
- **htb 33 条断言**：usable-rate 折算 200/非法 media 422/13602；root 缺 iface 422/13603（不下发 tc）；config 空存档 200；config 持久化 200 + readback（唯一名 e2e-htb-if/e2e-cls）；apply 无 confirm 200 dry_run:true（不下发）；apply {} 回退存档 200 dry_run:true；smart-apply 无存档 422/11018（两次）；class-stats 默认 eth0 200；class-stats/diff 非法 body 422/13500、elapsed_sec<=0 422/13502、合法 200；smart-plan 五级校验 10577/10576/10574/10575 均 422，合法参数 200（/proc/net/arp 有终端，写入临时 store）；cleanup {bad 422/10186、iface=lo 422/10187、无 confirm 200 dry_run:true；POST /api/v1/htb 空体 422/10528、classes 缺省 422/10182、iface=lo 422/10187；create→readback→clear 闭环：classes=[]+confirm=true 返回 cleared=true，readback applied:false（回收干净，未碰真实接口 tc）；GET/PUT/DELETE /api/v1/htb 405/10597；limit-rules/show/report 各 200 结构断言（show 用不存在接口 e2e-show-if，只读 tc 输出带 error 字段）。
- **dpi 26 条断言（含额外 dpi/plan）**：rules/marks GET 200 空存档；POST /dpi/rules 空体 422/10528、非法 rule 400/10043（render 失败，在 ApplyMarks 之前返回，**不下发 nft/tc**）；POST /dpi/marks 空体 422/10528、rules=[]+iface=lo 422/10187（clearDPIRules 回环拦截，**不下发**）；classify 缺/非法 dport 400/10007、dport=80 200（cgo 构建返回 dport/protocol/category）；flows/apps/tracker-stats/mark-rules GET 各 200 结构；classify-payload 空体（动作型白名单）200、非法 hex 422/10051、合法 ascii 200（纯计算，无副作用）；mark-rules POST 空体 422/10528、app_ports=nil 422/10054、端口越界 422/10055（在持久化与 nft 下发之前返回）；engine/status 200；engine POST 空体 422/10528、confirm=false 422/10602、confirm=true+enabled=false 200 applied:true（安全路径，只写临时 store）；flow-stats 200；额外 dpi/plan 200 applied:false。

**未跳过任何端点（SKIP 0）**：涉及下发真实数据面的写路径（POST /dpi/rules / /dpi/marks 非空规则、POST /dpi/mark-rules 成功路径、POST /dpi/engine enabled=true、htb apply/cleanup/alias confirm=true on real iface）均仅走校验/门禁分支，已在脚本中声明并对应断言；不涉及启停真实服务/拨号/下发硬件。未调用 /api/v1/system/reboot 或任意变更型端点探活；审计探活全部为 GET（登录 POST 除外）。

## 跳过项与原因

无。全部 36 条已注册路由均有对应的真实 HTTP 断言；数据面下发分支仅通过守卫/校验码（400/422/10528/10043/10187/10602 等）覆盖，未产生宿主机副作用。

## 汇总行

通过 73 / 共 73（SKIP 0，FAIL 0）
