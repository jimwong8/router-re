# w13-cover-singles — 7 条单点端点自给覆盖

**任务 id**: w13-cover-singles
**项目根**: /home/jimwong/projects/router-re
**交付物**: `scripts/cover_singles_e2e.sh`（本报告是它的结果记录）
**约束遵守**: 未 git commit；未改 `mgmtd/internal/server/server.go`（本 lane 只新增脚本与本文档）；`CGO_ENABLED=1 go build ./...` rc=0；探活只用 GET + 登录 POST，未调用任何变更型宿主机端点（reboot 等）；未对 lo 做 ip addr/neigh 操作。

## 运行方式

```bash
cd /home/jimwong/projects/router-re && bash scripts/cover_singles_e2e.sh
```

脚本自起一次性实例 `127.0.0.1:9413`（内存 config store、临时 users/tasks/audit/plugin 目录），
生产 `:9090` 全程未被触达；退出时 trap 清理全部临时文件。构建在脚本内完成（`go build -o $TMP ./cmd/mgmtd`）。

## 逐端点口径（覆盖什么、为什么这样断言）

| # | 端点 | 覆盖口径 | 断言依据（handler 真实契约） |
|---|------|----------|------------------------------|
| 1 | `GET /api/v1/logs/categories` | 200 + `categories` 为非空数组，每项含 `key` | `logcategories.go handleGetLogCategories` → `logcenter.CategorySources` 返回 `key/name/desc/source/available` |
| 2 | `GET /api/v1/objects/groups/usage` | 空 store 下 200 + 同时含 `groups` 与 `dangling` | `objects_consumers_ext.go:104` 返回 `{groups, warnings, dangling}`（路由在该文件的 `registerObjectConsumerRoutes` 注册） |
| 3 | `GET /api/v1/route/current` | 200 + `routes` 为数组 + `count` 为数字 | `server.go:6532` 跑只读 `ip -json route show` 后返回 `{routes, count}`；只读命令，无数据面写入 |
| 4 | `POST /api/v1/multiwan/probe` | ① 非法 JSON → 422/10367 ② 缺 member → 422/10368 ③ 不可达目标 → 200 但 `up=false, fail_count=1, last_error` 原样回写, `usable_count=0` | `p13.go:258 handleMultiWANProbeResult` + `applyWANProbeResult`；member 取不存在的 `e2e-w13-probe`，因此 `ok=false` 走不到 `onWANStateFlip` 内核路径 |
| 5 | `POST /api/v1/radius/test` | ① 非法 JSON → 400/10007 ② 未配置 → 400/10044 ③ 配到 `127.0.0.1:19999`（关闭 UDP 口）后 → 500/10045 `radius auth failed` | `server.go:3022`；`radius.Config.Authenticate` 读超时（timeout_sec=1）后返回 error → handler 500，不伪造 accept |
| 6 | `POST /api/v1/users/{username}/password` | 建临时用户 `w13tmp` → 初始密码可登录 → 弱密码 422/10219 → 改密 200 → **旧密码登录 401、新密码 200** → 不存在的用户 409/10220 → 删除后登录 401 | `server.go:5052 handleSetUserPassword`（requireAdmin + `rbac.ValidatePassword` 8-64 位含字母数字 + `ChangePassword`）；登录走 `handleLogin` 的 RBAC 分支 |
| 7 | `POST /api/v1/tasks/{id}/cancel` | 不存在 id（body 非空以绕过空体守卫）→ 409/10517 `not found`；再 GET `/tasks` 200 证明任务队列可读、id 空间真实 | `p15.go:691 handleTaskCancel` → `taskq.Queue.Cancel` 对未知 id 返回 `task %q not found` |

`POST /api/v1/radius/config` 在 S5c 中作为前置显式断言（200 + `server`/`secret_set` 回读），因为它是 radius/test 唯一可控的前置条件。

## 结果行

实测复跑（主控亲自执行，非脚本自报）：

```
PASS: STATIC 7/7 single-point routes registered in mgmtd/internal/server
PASS: S1 GET logs/categories -> 200, categories[] with 9 keyed entries
PASS: S2 GET objects/groups/usage -> 200, groups/refs view (empty store)
PASS: S3 GET route/current -> 200, rows from live 'ip -json route show' (30 rows)
PASS: S4a POST multiwan/probe invalid json -> 422/10367
PASS: S4b POST multiwan/probe missing member -> 422/10368
PASS: S4c POST multiwan/probe unreachable -> 200, up=false fail_count=1 (no faked success)
PASS: S5a POST radius/test invalid json -> 400/10007
PASS: S5b POST radius/test unconfigured -> 400/10044
PASS: S5c POST radius/config -> 200 (pointed at closed 127.0.0.1:19999)
PASS: S5d POST radius/test unreachable server -> 500/10045 honest failure (no fabricated accept)
PASS: S6a POST users -> 201 temp user w13tmp (no hash echoed)
PASS: S6b login w13tmp with initial password -> 200
PASS: S6c POST users/{u}/password weak -> 422/10219
PASS: S6d POST users/{u}/password -> 200 changed=w13tmp
PASS: S6e login with OLD password after change -> 401 (old credential dead)
PASS: S6f login with NEW password -> 200 (new credential live)
PASS: S6g POST users/ghost/password -> 409/10220 honest not-found
PASS: S6h DELETE temp user -> 200, login afterwards 401 (reclaimed)
PASS: S7a POST tasks/{unknown}/cancel -> 409/10517 honest not-found
PASS: S7b GET tasks -> 200 (queue readable, id space real)

通过 21 / 共 21（SKIP 0，FAIL 0）
```

## 复核注记（两次运行的差异）

- 首跑 20/21，唯一 FAIL 是 S1：断言写成了 `grep -q '"categories"\['`，GNU grep BRE 下 `\[` 不能当字面 `[` 匹配（实测 `printf '{"categories":[' | grep -q '"categories"\['` 返回 1）。
  改为 `grep -qF '"categories":['`（S3 的 `"routes":[` 同步改成 `-qF`）后复跑 21/21。这是脚本缺陷，不是端点缺陷——首跑响应本身已是 200 且带 9 个 `key` 条目。
- SKIP 为 0：本组 7 条端点都有可在临时实例上真实命中的合法分支，无需声明跳过。
- 未做：`tasks/{id}/cancel` 的「成功取消一个真实任务」路径。造一个可取消任务需要拉起真实作业（可能触及宿主机），超出本 lane 的只读安全边界；对不存在 id 的 409 已证明 handler 与 taskq 的取消契约真实接线。
