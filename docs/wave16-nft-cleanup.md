# w16-nft-cleanup — Portal 启动残留 nft 表清理（w15 F5 修复）

- 任务 id: w16-nft-cleanup
- 改动文件（仅此两个）:
  - `mgmtd/internal/portal/apply.go`（修改）
  - `mgmtd/internal/portal/startup_cleanup_test.go`（新增）
- 未 git commit；无新错误码（本改动不新增 API 错误路径，10480 顺序规则未触发）；命令参数全部为 slice（`r.Run(nft, "delete", "table", "inet", "portal")`），未拼 shell 字符串。

## 入点（file:line，最终行号）

| 项 | 位置 |
|---|---|
| once 守卫（每进程一次） | `apply.go:71` `var staleTableCleanupOnce sync.Once` |
| lookup 注入点（测试替身） | `apply.go:75` `var lookupNft = execx.Lookup` |
| 清理函数 | `apply.go:89` `cleanupStalePortalTable(r execx.Runner)` |
| **Apply 入口挂钩** | `apply.go:116` `staleTableCleanupOnce.Do(func(){ cleanupStalePortalTable(r) })`（Apply 首行，先于 lookup 与建表事务） |
| 原有建表事务（未改语义） | `apply.go:123-127` 单事务 `nft -f -`（声明→删→重建，原子） |

入点选择依据（语义冻结要求"以 apply.go 的 Apply/Start 路径为准"）：apply.go **没有 Start**；portal 包唯一的 apply 入口就是 `Apply()`。真正随服务启动调用的 `startPortalService()`（server/portal_server.go:81）只起 HTTP 监听、不碰 nft，且不在本 lane 允许修改的文件内。故按冻结语义落在 Apply 入口、每进程执行一次——首次 apply 即"本进程接管 portal"的确认点，此刻删残留表安全（紧跟原子重建，无裸露窗口）。

## 失败不阻断语义（冻结要求的逐条落实）

`cleanupStalePortalTable` 永不返回错误、永不阻断：

1. **表不存在**（最常见）：`nft delete table inet portal` 报 No such file or directory → 错误吞掉，继续。
2. **另一实例在跑**：删没删掉都不影响正确性——本进程紧跟的原子事务会接管同一张表；且 once 守卫保证本进程只尝试这一次，不会在每次授权/撤销时反复删对方的表。
3. **nft 缺失/无权限**：`lookupNft` 失败直接 return；真正的失败由随后的建表事务如实上报（`Apply` 返回 `nft apply failed`），不在预删除处阻断。
4. **事务本身失败时 fail-open**（真机验证见下）：预删除先执行，即使随后的 `nft -f -` 建表失败，残留的 drop 表也已经摘掉——LAN 恢复连通，而不是像 w15 那样被锁死。

执行顺序：`预删除（尽力）→ lookup → 原子事务（声明→删除→重建）`。

## 测试结果

单测（`startup_cleanup_test.go`，fake runner 记录调用顺序，重置 once 与 lookup 注入点，4 个新测试全过）：

- `TestApplyCleansStaleTableBeforeFirstApply`：首次 Apply 的调用序 = `RUN:…nft delete table inet portal` → `INPUT:table inet portal`（删在事务前，参数为 slice）
- `TestApplyCleanupFailureDoesNotBlockApply`：删除失败 → Apply 仍成功、事务仍执行
- `TestApplyStartupCleanupRunsOnce`：同一进程三次 Apply 只删一次
- `TestApplyStartupCleanupNftMissingIsNoop`：nft 缺失 → 零命令发起、Apply 如实报 not found

`CGO_ENABLED=1 go build ./...` rc=0；`go vet ./internal/portal/` 干净；portal 包 15/15 PASS（含既有 11 个测试无回归）；server 包 `Portal|Voucher` 相关测试 PASS（6.4s）。

## 真机端到端（root + 真实 nft，探针跑完已删）

前置安全核查：宿主 `nft list tables | grep -c portal` = 0、9090 未运行 → 探针不影响任何在跑实例；桩表只含 `set authorized`（无链），对转发零影响；全程只动 `table inet portal`。

- 阶段 A（fail-open 实证）：真机创建残留桩表 → 注入事务失败的自定义 runner 调 `Apply` → **表已消失**（错误如实上报）。证明预删除在真实 nft 上先于事务执行且事务失败不回滚"已摘除的残留表"。
- 阶段 B（正常路径）：`Apply(DefaultRunner)` → 表重建且内容正确（set authorized / 授权 MAC / chain forward / `tcp dport 8080 accept` / 尾部 drop）→ `portal.Remove` 摘表 → 宿主还原（探针后复核 `grep -c portal` = 0）。

## 残留窗口（如实说明）

预删除挂在 Apply 入口 = 服务启动到首次 apply 之间若进程被杀，残留表仍可能短暂存在到下一次 apply；语义冻结明确选择了"apply 入口执行一次即可"的范围。与修复前相比的本质差别：修复前残留表要等到**下一次授权/撤销事件**（可能永远不来，w15 实测即此形态）才被事务顺带删掉，且事务失败时残留 drop 链继续锁死 LAN；修复后首次 apply 前必删、事务失败也不留锁死状态。若要把窗口彻底压到服务启动瞬间，需在 `startPortalService()`/server 启动路径挂钩，超出本 lane 文件白名单。
