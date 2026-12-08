# w16-audit-verify — 审计覆盖独立复验（只读）

任务 id：`w16-audit-verify`
复验时间：2026-12-08（CST）
项目根：`/home/jimwong/projects/router-re`
性质：只读独立复验。未修改任何源码；未 git commit；未重启/触碰任何既有服务。

## 结论（复数表）

扫描口径固定为：`mgmtd/internal/server/` 下所有非 `_test.go` 的 `*.go`；匹配
`HandleFunc("METHOD /path", ...)`，METHOD ∈ {POST, PUT, PATCH, DELETE}；鉴权包装
（`s.auth`/`s.acAuth`/局部 `auth` 闭包）不计为审计，**审计成立**判据是注册表达式含
`auditWrap` 或 handler 函数体/注册闭包内含 `auditWrap(...)` / `logAudit(...)`。

独立扫描器：Go AST（`go/parser`，避免正则被嵌套包装与内联 `func` 字面量误判），
在干净 `HEAD` worktree + 当前工作树 5 个 route 文件副本上运行（见「并发写说明」）。

| 指标 | 本次复数 | 说明 |
|---|---:|---|
| 写端点总数 | 276 | POST 253 / PUT 3 / PATCH 0 / DELETE 20；无重复路径注册 |
| 注册行含 `auditWrap` | 270 | 直接挂载 |
| handler 内部补审计 | 2 | backup/export（局部闭包 h 内 `auditWrap("backup.export")`）、backup/import/apply（内联 `auditWrap("backup.restore")`）；注册行扫描会误报 |
| 注册行与 handler 体内均无审计 | 4 | 详见下表 |
| 登录端点自身审计 | 1 | `handleLogin` 内 4 处 `logAudit("auth.login", …)` |

### 未包 `auditWrap` 清单（逐个核 handler 后的最终结果）

| 端点 | 注册位置 | 判定 | 依据 |
|---|---|---|---|
| `POST /api/v1/backup/export` | `backupapi.go:285` | 已审计（误报） | `backupapi.go:265` 局部 h 内 `backupRoutesServer.auditWrap("backup.export", …)` |
| `POST /api/v1/backup/import/validate` | `backupapi.go:287` | **未审计** | 内联闭包仅转调 `handleImportBackup`（`backupapi.go:137-212`），该函数体及 `verifiedBackupPayload` 均无 `auditWrap`/`logAudit`；注册行虽经 `s.auth`，但不留审计 |
| `POST /api/v1/backup/import/apply` | `backupapi.go:298` | 已审计（误报） | `backupapi.go:307` 内联 `auditWrap("backup.restore", …)` |
| `POST /api/v1/auth/login` | `server.go:368` | 公开且自身审计 | `server.go:968` 起 4 处 `logAudit("auth.login", …)`；**无 `s.auth`、无 `s.auditWrap` 包裹** |
| `POST /api/v1/ddns/preview` | `ddnsmulti_routes.go:23` | **未审计** | `s.auth(s.handleDDNSMultiPreview)`；handler 体 381-430 行无 `auditWrap`/`logAudit` |
| `POST /api/v1/ikuai/import/preview` | `ikuairoutes.go:40` | **未审计** | `s.auth(s.handleIkuaiImportPreview)`；handler 体 97-234 行无审计调用 |
| `POST /api/v1/ipv6/firewall/export` | `ipv6fw_routes.go:18` | **未审计** | `s.auth(s.handleIPv6FwExport)`；handler 体 94-236 行无审计调用 |

与波15 基线文档 `docs/wave15-audit-rest.md:70` 的差异：该文档记「275 条写端点 / 9 条未包
/ 补 4 / 剩 5 条未包」。本次独立复验为 **276 / 4 条真实未审计**：`backup/import/validate`、
`ddns/preview`、`ikuai/import/preview`、`ipv6/firewall/export`。差异来源：① 并行写入的
`server.go` 新增了 `POST /api/v1/portal/templates`（+1）；② 逐个核 handler 体后确认
`auth/login` 有 4 处 `logAudit`、`backup/export` 与 `backup/import/apply` 各自在内层
闭包/注册体内经 `auditWrap` 留痕，均不算真实缺口。波15 把 login 算进「纯探测无审计」
不成立；它把 validate 算进未审计则是成立的。

## 登录端点结论

`POST /api/v1/auth/login` 在 `server.go:368` 注册为 `s.mux.HandleFunc(..., s.handleLogin)`，
**未被任何鉴权包裹**（无 `s.auth`、无 `s.auditWrap`），公开可达。活体验证：临时实例不带
任何 Authorization 头 POST `{"username":"admin","password":"admin123"}` → **HTTP 200**
且返回 token（token 内容不在本报告留存）。登录成功/失败均在 handler 内以
`logAudit("auth.login", …)` 留痕，故「无 `auditWrap`」不等于「无审计」。

## 3 端点活体审计行摘录

临时实例：`MGM_ADDR=127.0.0.1:9438`，`MGM_AUDIT_LOG` 指向
`/home/jimwong/.hermes/cache/scratch/w16run/audit.jsonl`（进程结束已清理）。
先用**唯一一次公开登录 POST** 取 Bearer；其后 3 次均为写端点 POST/PUT。
全程未调用 `/api/v1/system/reboot` 或任何变更型探活端点；未对 `lo` 做任何 ip 操作。

| # | 请求 | HTTP | 审计落盘行 |
|---|---|---:|---|
| 1 | `POST /api/v1/voucher/generate` `{"count":1,...}` | 200 | `{"action":"voucher.generate","target":"/api/v1/voucher/generate","result":"ok","detail":"HTTP 200","actor":"admin","remote_ip":"127.0.0.1"}` |
| 2 | `POST /api/v1/system/services/action` `{"service":"definitely-not-a-real-service-w16","action":"restart"}` | 422 | `{"action":"system.services.action","target":"/api/v1/system/services/action","result":"fail","detail":"HTTP 422","actor":"admin","remote_ip":"127.0.0.1"}` |
| 3 | `PUT /api/v1/htb` `{"iface":"w16nonexistent0","classes":[],"confirm":false}` | 200 | `{"action":"htb.apply","target":"/api/v1/htb","result":"ok","detail":"HTTP 200","actor":"admin","remote_ip":"127.0.0.1"}` |

第 2 条用不存在的服务名，handler 返回 `10381 unit name required`，审计仍按 `result=fail`
落盘——证明 auditWrap 对失败路径同样生效。第 3 条首次用 `{}` 被空 body 守卫拦成 422、
未进 handler 因而**没有**审计行；改用非空 body（不存在的 iface、`confirm:false`、
dry-run，**不下发任何命令**）后进入 handler，审计行正常落盘。登录事件本身也落盘
`{"action":"auth.login","target":"admin","result":"ok","actor":"-"}`，证明公开端点自身留痕。

## 审计方法说明与边界

- 统计器先做过阳性/阴性自证：早期正则版把嵌套 `s.auth(s.auditWrap(...))` 误解析为
  `auth`、把内联 `func(w,r){...}` 截断，导致假报 5-7 条未审计；改用 Go AST + 逐 handler
  体核对后才定稿。上表 `backup/export` 与 `backup/import/apply` 两条即这类假阳性的实例。
- 未验证项：本次只做静态全量盘点 + 3 端点活体抽查，**未对 276 条写端点逐条发请求**。
  报告中的「未审计 4 条」是源码级判定（注册行 + handler 体均无审计调用）。
- 并发写说明：复验期间工作树存在另一会话的在制改动（`docs/wave16-docs-voucher.md`、
  `internal/voucher/voucher.go`、`internal/server/portal_server.go`、`server.go` 的
  `portal/templates` 注册），主树 `CGO_ENABLED=1 go build ./...` 因
  `voucher.go:185: syntax error: unexpected EOF` 暂时 rc=1；为免把他人半成品算进结论，
  复验在 `git worktree add --detach <scratch> HEAD` 的干净树上叠加当前 5 个 route 文件
  （`server.go`、`backupapi.go`、`ddnsmulti_routes.go`、`ikuairoutes.go`、
  `ipv6fw_routes.go`）完成，该树 `CGO_ENABLED=1 go build ./...` rc=0，
  临时二进制由此构建。未对主树做任何修复或提交。
- 临时实例清理：按 PID `3831079` 精确终止，未使用 `pkill -f`；`ss -ltn` 复查 9438 已
  释放；审计文件与二进制仅存于 scratch，可按需删除。
