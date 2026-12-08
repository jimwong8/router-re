# w15-docker-real — Docker 真实通道端点验证（真 daemon + 一次性容器）

任务 id：w15-docker-real
项目根：`/home/jimwong/projects/router-re`

## 结论

真 daemon（Docker 26.1.5+dfsg1）下，mgmtd 的 detail / stats / logs / exec / remove
五个端点全部走真实 docker CLI 通道，独立二次验证 **11/11 断言通过**
（`RESULT FAIL=0`，验证脚本 rc=0）。任务示例 `echo hello-w15` 未被白名单允许，
按 handler 契约得到诚实错误 400/10706；改用白名单内 `id` 真实执行成功。
写入一行日志后经 API 的 logs **真实读回成功**（非 SKIP）。

## 环境与方法

- 自起临时 mgmtd：`MGM_ADDR=127.0.0.1:9436` + 临时 `MGM_CONFIG_FILE` / `MGM_USER_FILE`，
  admin/admin123 登录取 Bearer；探活只用 GET（`GET /api/v1/docker`），登录用 POST。
- 一次性容器由 docker CLI 创建（镜像本地已存在、未拉取）：
  `docker run -d --name w15probe-90665 docker.1ms.run/library/python:3.12-slim sleep 300`
  实测全名 `w15probe-90665`，ID `aeeb4db8fd70dcb832fc69b18de1fa35b873a6aaae01fe0b2f8bcd59bf6b4634`。
- 变更型端点只调用任务点名的 `POST /docker/containers/{id}/exec` 与
  `POST /docker/containers/{id}/action`（仅对自己建的 w15probe 容器）。
  未调用 `/api/v1/system/reboot` 等宿主机变更端点；未对 lo 做 ip addr/neigh。
- 未改 `mgmtd/internal/server/server.go` 的注册行；docker 路由本已存在并可验收：
  `server.go:696-699`（detail/logs/stats/exec），`server.go:684`（action），
  `server.go:681-695` 其余 docker 路由。`docker.go` 与 `internal/dockermgr/` 未改动。
- 未 git commit。

### 构建口径（如实说明）

验证期间多个并行 lane 正在改 `mgmtd/internal/server/server.go` 注册行，工作树
`CGO_ENABLED=1 go build ./...` 当前 rc=1，报错均为他 lane 未完成 handler 的
undefined（如 `handleVPNEasyTierPreview`、`handleAuthSmsSend`、`handleDiagnosticsPing`），
与本任务点名的 Docker 代码无关，按约束未触碰该文件。因 `docker.go` 与
`internal/dockermgr/` 相对 HEAD 无改动，验证二进制取自 `git archive HEAD mgmtd`
干净快照，`CGO_ENABLED=1 go build ./cmd/mgmtd` rc=0，路由/字段与 HEAD 一致。

## 每端点真实响应摘录

**GET /api/v1/docker（GET 探活）** HTTP 200
```json
{"installed":true,"service_installed":true,"systemd_available":true,"active":true,"enabled":true,"socket":true,"version":"Docker version 26.1.5+dfsg1, build a72d7cd","available":true,"detail":"Docker 正在运行"}
```

**GET /api/v1/docker/containers/{id}/detail** HTTP 200
```json
{"args":["300"],"created":"2026-12-08T00:44:56.613560947Z","host_config":{"Binds":null,"PortBindings":{},"RestartPolicy":{"MaximumRetryCount":0,"Name":"no"}},"id":"aeeb4db8fd70dcb832fc69b18de1fa35b873a6aaae01fe0b2f8bcd59bf6b4634","image":"docker.1ms.run/library/python:3.12-slim","name":"w15probe-90665","network":{"Gateway":"172.17.0.1",...},"path":"sleep","state":{"Running":true,"Status":"running","Pid":...}}
```
断言：name 与容器全名一致，image/state/path/args/network 均为真实 inspect 数据。

**GET /api/v1/docker/containers/{id}/stats** HTTP 200
```json
{"id":"aeeb4db8fd70","name":"w15probe-90665","cpu_perc":"0.00%","mem_usage":"436KiB / 93.89GiB","mem_perc":"0.00%","net_io":"646B / 0B","block_io":"0B / 0B","pids":"1"}
```
真 daemon 单次非流式采样（`docker stats --no-stream`），非 mock。

**POST /api/v1/docker/containers/{id}/exec**（任务示例 `{"argv":["echo","hello-w15"],"confirm":true}`）HTTP 400
```json
{"code":"10706","detail":"exec binary not allowed","message":"exec binary not allowed"}
```
按 handler 代码：`Exec()` 白名单为 `ls/ps/df/du/free/cat/head/tail/grep/find/ip/ss/netstat/top/env/printenv/id/whoami`，
`echo` 不在其中——这是**诚实错误口径**，不是通道缺陷。
缺 confirm：`{"argv":["id"]}` → HTTP 422，`code=10707 confirm required to exec in container`。
白名单内实跑 `{"argv":["id"],"confirm":true}` → HTTP 200：
```json
{"applied":true,"output":"uid=0(root) gid=0(root) groups=0(root)"}
```

**GET /api/v1/docker/containers/{id}/logs?tail=50** HTTP 200（写入前后各一次）
```json
{"logs":""}
{"logs":"2026-12-08T00:45:04.963648750Z w15-log-90665"}
```
写入方式：`docker exec w15probe-90665 sh -c 'echo w15-log-90665 > /proc/1/fd/1'`，
即写 PID1 stdout（json-file 日志驱动捕获），经 API 带时间戳读回，无需 SKIP。

**POST /api/v1/docker/containers/{id}/action**（仅自己容器）
- 无 confirm：`{"action":"remove"}` → HTTP 422 `code=10693 confirm required to remove container`。
- 带 confirm：`{"action":"remove","confirm":true}` → HTTP 200
```json
{"applied":true,"output":"aeeb4db8fd70dcb832fc69b18de1fa35b873a6aaae01fe0b2f8bcd59bf6b4634"}
```
走的路线：**API 删除成功**（`ContainerAction` 内部 `docker rm -f`），未触发手工 `docker rm -f` 兜底。

## 清理确认

- 临时 mgmtd(:9436) 已 kill + wait；`ss -ltnp | grep :9436` 无监听。
- `docker ps -a --filter name=w15probe` 无残留（API 删除已生效，unique 名 `w15probe-90665`）。
- 临时目录、验证脚本、HEAD 干净快照、结果临时文件均已删除；未 git commit。
