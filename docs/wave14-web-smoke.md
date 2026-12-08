# w14-web-smoke — 前端双入口冒烟脚本

任务 id：w14-web-smoke
脚本：`scripts/web_smoke_e2e.sh`（可执行，`bash -n` 通过）
报告：本文件

## 0. 结论

脚本已实现并连续复跑 **3 次**，每次 `通过 14 / 共 14（SKIP 0，FAIL 0）`。
自起临时实例、独立二进制、独立端口 9431、mktemp 配置/用户/插件/任务/审计文件，退出时精确清理（进程、临时目录、端口全部归零）。
未修改 `mgmtd/internal/server/server.go`，未 git commit，未对 lo 做任何 ip addr/neigh 操作。

## 1. 涉及的既有路由（只读核对，未改动）

| 断言对象 | 注册位置 |
|---|---|
| `GET /`（SPA 主入口 + SPA 兜底） | `mgmtd/internal/server/server.go:4123` → `handleWebEmbed` |
| `GET /assets/`（静态资源，缺失必须 404） | `mgmtd/internal/server/server.go:4122` → `handleWebEmbed` |
| `GET /cloud.html` | `server.go:4123` 的 `GET /` 兜底命中 `webdist/cloud.html`（`mgmtd/internal/server/webembed.go` 按路径直读嵌入文件，读不到才回落 index.html） |
| `GET /api/v1/health` | `server.go:361` |
| `POST /api/v1/auth/login` | `server.go:368` |
| `GET /api/v1/system/info`（受保护，带 token） | `server.go:369` |

本 lane 点名文件是脚本与报告，`server.go` 按任务约束不动；上述路由均已存在，冒烟是对既存注册的真实 E2E 断言。

## 2. 断言清单（14 条，脚本内编号与输出一致）

1. `GET /` → 200，且 body 含 `id="app"`（主入口挂载点）与 `/assets/main-*.js` 引用
2. `GET /cloud.html` → 200，且含云端入口标记 `远程管理中心` + `/assets/cloud-*.js`，且**内容与 index.html 不相同**（证明 SPA 兜底没把 cloud entry 吞成主入口）
3–8. 从 index.html + cloud.html 解析出全部 6 个 `/assets/` 引用，逐个 200 且非空：
   `cloud-BLsBGcmS.css`(6242B)、`cloud-Bqaxel2c.js`(48864B)、`index-CzBk39__.js`(1003090B)、`index-DhoDyWsQ.css`(361022B)、`main-eITCyALV.css`(33029B)、`main-Urj19DjF.js`(951572B)
9. 主 JS bundle `main-*.js` 单独断言 200 且 >1000 字节
10. 缺失资源 `/assets/does-not-exist-w14.js` → **404**（未被 SPA 兜底成 index.html，否则浏览器把 HTML 当 JS 执行）
11. `GET /api/v1/health` → 200 且 `"status":"ok"`（实际返回 `{"status":"ok","version":"dev"}`）
12. `POST /api/v1/auth/login`（admin/admin123）→ 200 且解析出 token（长度 157）
13. 带 `Authorization: Bearer` → `GET /api/v1/system/info` 200 且含 `hostname` 与 `go_version`
14. 不带 token 同一端点 → **401**（前端 401 跳登录的分支有真实来源）

## 3. 复跑结果行（三次，逐字）

第 1 次（修契约后）：
```
通过 14 / 共 14（SKIP 0，FAIL 0）  端口 9431  临时目录已清理
```
第 2 次（连跑验证幂等）：
```
通过 14 / 共 14（SKIP 0，FAIL 0）  端口 9431  临时目录已清理
```
第 3 次（清理后独立复跑）：
```
通过 14 / 共 14（SKIP 0，FAIL 0）  端口 9431  临时目录已清理
```

清理证据（脚本结束后独立核查）：
- `pgrep -af 'mgmtd-smoke$'` → 无残留进程
- `curl --noproxy '*' 127.0.0.1:9431/api/v1/health` → `000`（端口已释放）
- `ls -d /home/jimwong/.hermes/cache/scratch/mgmtd-smoke.*` → 0 个（mktemp 目录已删除）

## 4. 实例隔离方式（按 skill router-re-e2e-coverage 规约）

- 二进制：`cd mgmtd && CGO_ENABLED=1 go build -o <tmp>/mgmtd-smoke ./cmd/mgmtd` —— 临时目录内，不覆盖生产二进制
- 环境变量全部指向临时目录，不写 `/etc`、`/var`、`/var/lib/router-re`：
  `MGM_ADDR=127.0.0.1:9431`、`MGM_CONFIG_FILE`、`MGM_USER_FILE`、`MGM_SESSION_SECRET`、
  `MGM_ADMIN_USER/PASSWORD=admin/admin123`、`MGM_PLUGIN_DIR`、`MGM_TASK_STORE`、`MGM_AUDIT_LOG`、
  `MGM_DHCP_LEASES_FILE`、`MGM_WOL_TARGETS`
- 启动前先探端口：若 9431 已有服务应答则 `exit 2` 拒绝复用（绝不接管别人的实例，更不碰 9090）
- 就绪判定：轮询 `/api/v1/health` 至 200，超时打印实例日志尾部并 `exit 2`
- 清理：`trap ... EXIT INT TERM`，SIGTERM→最多 5s 等待→SIGKILL，然后 `rm -rf` 临时目录
- 环回一律显式 `curl --noproxy '*'`（本机有 10809/7890 类代理，不加会把 127.0.0.1 也接走，得到假 502）

## 5. 过程中发现并修正的契约偏差（写作经验，非产品缺陷）

- 初版把 `GET /api/v1/system/info` 断言成含 `"version"`，实测 422→200 但无该字段。
  读 `mgmtd/internal/system/info.go` 后确认真实结构是 `hostname/cpu_model/cpu_cores/mem_total_kb/mem_avail_kb/os_version/go_version`，
  版本号在 `/api/v1/health` 的 `version` 里。已改为断言 `hostname + go_version`，并在脚本里用注释记下这份契约。
  → 与本 skill 的既有教训一致：断言前先打一次真实响应看 JSON 形状，别凭直觉猜字段名。
- 初版探测端口的写法 `code=$(curl ... || echo 000)` 会把 curl 自己打印的 `000` 再追加一次，得到 `000000` 导致误判“端口被占用”；
  已统一改成 `code=$(curl ... || true); code=${code:-000}`。

## 6. 已知遗留（不在本任务范围）

- `mgmtd/internal/server/webdist/` 里的嵌入产物仍是旧构建（`main-Urj19DjF.js`），而 `web/` 源码已随 w13-nav-audit 等 lane 变化；
  本脚本断言的是“嵌入产物自洽可服务”，不负责同步 webdist。同步需另起一步（`npm run build` + 拷贝 dist），且会与其他 lane 冲突，故未做。
- 生产 mgmtd（127.0.0.1:9090）在本次执行期间未运行（`curl` 连接被拒），冒烟全程只使用自起 9431 实例。
