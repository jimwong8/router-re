# w13-cover-docker2 — Docker 剩余 6 端点覆盖脚本

- 任务 id: w13-cover-docker2
- 脚本: scripts/cover_docker2_e2e.sh（bash -n 通过；临时实例端口 9397，独立二进制/配置/用户库，不碰 9090）
- 时间: 2026-12-08 07:0x CST；未 git commit；未创建/未删除任何真实 docker 资源（remove 仅对「经 docker inspect 预检确认不存在」的唯一带 PID id 操作，存在性预检发现同名竟存在则 FATAL 拒跑）

## 环境事实与任务背景的差异（如实声明）

任务背景写「本机无 docker daemon」，实测 `docker info` 可用、`systemctl is-active docker` = **active**（/usr/bin/docker 存在）。脚本因此对两种引擎态都做了真实断言分支：
- engine-on（本机现状）：不存在资源 → handler 500/10694，detail 透传 docker daemon 原文（not found / No such object / no such volume 措辞不统一，匹配用 `no such|not found` 不区分大小写）
- engine-off：detail/logs/stats/exec → 500/10694 detail `docker engine is not ready`（ErrNotReady）；network/volume remove → **200** + `{"available":false,"items":[],"detail":"Docker 引擎未运行，请先开启 Docker 服务"}`（dockerListError → dockerList 信封，注意这个分支没有 code 字段，不是错误码）

## 每端点断言口径（21 条，全部来自实读 handler/mgr 代码，非猜测）

| 端点 | 断言 | 期望（依据） |
|---|---|---|
| GET /containers/{id}/detail | 非法id(bad!id) | 500 + code"10694" + detail `invalid container id`（docker.go:365 无专分支，mgr 先过 containerIDPattern） |
| | 不存在id | engine-on: 500/10694 + `not found`；engine-off: 500/10694 + `docker engine is not ready`（resources.go:377 pattern→requireReady→inspect） |
| GET /containers/{id}/logs | 非法id | 同上 500/10694 invalid container id（ContainerLogs 先验 pattern，tail 钳位 1..2000） |
| | 不存在id?tail=5 | 同 detail 双分支 |
| GET /containers/{id}/stats | 非法id | 同上（ContainerStats:453 先验 pattern） |
| | 不存在id | 同双分支 |
| POST /containers/{id}/exec | `{}` | 422/10528（auth 中间件 rejectEmptyWriteBody，非 handler 码） |
| | `{bad` | 400/10680 invalid JSON body（handler 解码分支） |
| | `{"argv":["ls"]}` 缺confirm | 422/10707 confirm required to exec in container |
| | `{"argv":[],"confirm":true}` | 400/10705 invalid exec argv（len(argv)==0） |
| | `{"argv":["curl"],"confirm":true}` | 400/10706 exec binary not allowed（白名单 ls/ps/df/... 无 curl） |
| | 非法id + 合法体 | 500/10694 + `invalid container id`（handler 的 switch 无此错误串 → **default 分支**，daemon 无关，实测确认） |
| | 不存在id + confirm + ["ls"] | engine-on: 500/10694 + `No such container`；engine-off: 10694 + not ready（requireReady 在 run 之前） |
| POST /networks/{id}/remove | `{}` | 422/10528 |
| | `{"confirm":false}` | 422/10699 confirm required to remove network |
| | 非法id + confirm | 400/10703 invalid network id（handler 专分支，daemon 无关） |
| | 不存在id + confirm（先 inspect 预检） | engine-on: 500/10694 + `not found`；engine-off: 200 + available:false + 引擎未运行 |
| POST /volumes/{id}/remove | `{}` | 422/10528 |
| | `{"confirm":false}` | 422/10701 confirm required to remove volume |
| | 非法name + confirm | 400/10700 invalid volume name |
| | 不存在name + confirm（先 inspect 预检） | engine-on: 500/10694 + `no such volume`；engine-off: 200 + available:false + 引擎未运行 |

诚实错误分支口径：本机 engine-on 下 6 端点对不存在资源均返回 handler 的真实错误信封（500/10694 带 daemon 原文 detail），无一处伪造 PASS；engine-off 分支为 ErrNotReady/dockerList 诚实信封。守卫分支（10528/10680/10707/10699/10701/10705/10706/10703/10700）与 daemon 状态无关。

## 复跑结果（真实输出）

```
通过 21 / 共 21（SKIP 0，FAIL 0）
引擎态：docker daemon 运行中（不存在 id 分支 = No such*）
SCRIPT_RC=0
```

过程记录：首轮 19/21 —— 2 条 FAIL 是断言措辞过窄（daemon 原文是 `not found`/`no such volume` 而非 `No such network`，且一处硬编码漏改），修 matcher 为 `no such|not found`(-qiE) 后复跑 21/21；两次 FAIL 均非 handler 缺陷（500/10694 信封与 detail 透传本就是契约）。

脚本尾无 heredoc 残行（tail -3 = fi / [ FAIL -eq 0 ] || exit 1 / exit 0）。
