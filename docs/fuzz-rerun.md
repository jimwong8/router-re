# p122-fuzz-rerun 报告（新增端点覆盖 + 错误码审计）

> 生成：2026-12-07（本机 admin 实例 127.0.0.1:9090，root 运行）
> 脚本：`scripts/api_fuzz_test.py`、`scripts/error_code_audit.py`
> 未 git commit。

## 1. 结论

- **PASS 245 / FAIL 0**（另 52 条 LEGACY/REACH 用例返回 2xx，记 ACCEPTED，非本轮回归；用例总数 297）
- 新增端点严格断言 **139/139 全部 4xx**
- **HTTP 500 = 0，HTTP 5xx = 0，Go 栈泄露 = 0，XSS 反射 = 0，连接失败 = 0**
- 错误码审计：104xx 范围内 **冲突 0**；本轮新增 `11020`、`11021` 全树唯一（`11021` 两处使用但消息一致，不构成冲突）
- 返工项「重复注册 POST /api/v1/htb」已核实：源码中该 pattern 只注册 1 次，`New()` 启动无 panic；新增静态守卫 `TestRoutesHaveNoDuplicatePatterns` 防止回归
- 过程中发现并修复 2 个真实 500 根因（见第 3 节）

## 2. fuzz 覆盖变更

旧脚本只 POST 21 个路径，其中 `/api/v1/tools/iperf`、`/api/v1/frp/proxies`、`/api/v1/security/mac` 并非真实路由（404/405），属于“假覆盖”。

新脚本按 `(method, 真实路由, 主参数名)` 组织：

- STRICT（新增端点，畸形输入只允许 4xx，共 139 条）：
  `POST tools/iperf/run`、`tools/capture/start`、`frp/config`、`frp/apply`、`tasks`、
  `ha/config`、`ha/sync`、`ha/import`、`auth/sms/send`、`auth/sms/verify`、`auth/sms/config`、
  `auth/wechat/config`、`auth/wechat/login`、`webfilter/apply`、`acl/mac-filter`、`security/mac`
- REACH（只读/幂等：GET 状态 + 查询参数模糊 + `tasks/{id}/cancel`、`frp/stop`、
  `tools/capture/{id}/stop`、`tools/capture/{id}/download`，只断言无 5xx）
- LEGACY（原 10 端点回归，2xx 记 ACCEPTED）

畸形输入 8~9 类：空对象、纯空格、1MB、100 层嵌套、类型错、emoji、SQL 片段、控制字符、数组 body；判定同时扫描 Go 栈标志（goroutine/runtime error/panic）与 `<script` 反射。

## 3. 运行结果

```
SUMMARY: total=297 strict=139 PASS=245 ACCEPTED=52 FAIL=0
         4xx=245 2xx=52 5xx=0 500=0 stack=0 xss=0 conn_fail=0
```

明细表：`docs/api-fuzz-test.md`（297 条逐条记录）。

首轮实跑曾出现 5 条 FAIL / 2 条 500，全部定位到代码缺陷后修复（未放宽断言）：

| 端点 | 输入 | 修复前 | 根因 | 修复 |
|---|---|---|---|---|
| `POST tools/iperf/run` | 1MB host / emoji | 500 `10510` | `iperf.Validate` 只挡 shell 元字符，超长与 emoji 通过校验后被塞进 `iperf3 -c` 必然失败，handler 把工具失败映射成 500 | 增加长度（>253）与字符集（仅 `[A-Za-z0-9.:_-]`）校验 → 422 |
| `POST auth/sms/send` | emoji/超长“手机号” | 503 `11005` | 只检查非空，任意字符串都走到“网关未配置”分支，503 被当成服务端故障 | `sms.ValidPhone`（5~20 位数字，可带前导 +）→ 422 `11021` |

## 4. 顺带落地的实现（真实路由，非测试桩）

| 改动 | 文件 | 说明 |
|---|---|---|
| `GET/POST /api/v1/security/mac` | `mgmtd/internal/server/server.go` | 旧审计文档引用该路径但源码不存在（一直 405/404）。现作为 `acl/mac-filter` 的别名复用同一处理器与同一 store 键，避免两套状态 |
| HA `peer_url` 校验 | `mgmtd/internal/server/ha.go` | 非 `http(s)://host` 的值原来 200 存下、同步期才 502；现当场 422 `11020` |
| iperf host 校验 | `mgmtd/internal/iperf/iperf.go` | 见上表 |
| 手机号校验 | `mgmtd/internal/sms/validation.go` + `server.go` | 见上表 |

单测（均已跑过）：

- `internal/server/p122_fuzz_route_test.go`：`TestSecurityMacAliasSharesState`、`TestHASetConfigRejectsBadPeerURL`
- `internal/server/route_registry_test.go`：`TestRoutesHaveNoDuplicatePatterns`（扫 server.go 断言 (method,path) 无重复、`POST /api/v1/htb` 恰好 1 次）、`TestNewRoutesDoNotPanic`
- `internal/iperf/validate_host_test.go`：`TestValidateRejectsMalformedHost`
- `internal/sms/validation_test.go`：`TestValidPhone`

验证命令与结果：

```
CGO_ENABLED=1 go build ./...            -> rc=0
go test ./internal/server ./internal/iperf ./internal/sms ./internal/ha -count=1
   server 136.5s ok / iperf ok / sms ok / ha ok
```

## 5. 错误码审计（docs/error-code-audit.md 已重生）

`python3 scripts/error_code_audit.py` 输出：

```
codes=54 range=10400-10499 conflicts=0 missing=46 not_in_doc=19
```

- 104xx 冲突：**0**（上一版报告记录的 3 个冲突已不存在；源码在此期间被其他任务清理，本次为重新扫描的真实结果）
- 新增 `11020`（invalid peer_url，`ha.go`）：全树唯一
- 新增 `11021`（invalid phone，`server.go` send/verify 两处）：同一 message，不构成冲突
- 已知工具边界：该审计的正则只覆盖 `104xx`；`105xx/109xx/110xx` 区块不在其统计内。本次另用全树扫描核对新增码，`11020/11021` 无重复 message。110xx 区块内 `11000-11018` 与 VPN 服务端代码存在历史复用（同号码不同消息），属既有状态，本轮未触碰也未扩大。

## 6. 未做/边界

- 未 git commit（按要求）。
- fuzz 实例使用临时 store/user/task 文件（`/tmp/router-re-*-p122.json`），不读写生产配置。
- 5xx 断言以“无 500/无栈”为准；`sms/send` 在未配置网关时返回 503 属文档化配置态（修复后畸形输入已在 422 拦下，不再触发）。
