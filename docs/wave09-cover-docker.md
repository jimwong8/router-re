# 报告 w9-cover-docker

**任务 id**：w9-cover-docker
**任务**：为 `/api/v1/docker/*` 已注册端点补真实覆盖脚本；不改 Go 代码、不 git commit、不污染既有 127.0.0.1:9090 实例。
**产物**：`scripts/docker_coverage_e2e.sh`（本次新建，唯一新增文件）

## 覆盖端点数

- 路由注册清单（server.go）共 25 条唯一 method+path，全部纳入脚本：25/25。
- GET（12）：`docker`, `containers`, `containers/{id}/detail`, `containers/{id}/logs`, `containers/{id}/stats`, `images`, `networks`, `volumes`, `df`, `compose/projects`, `compose/status`, `compose/project`；对应脚本 S1/S3/S16/S17/S18/S5/S8/S11/S15/S20/S21/S22。
- POST/PUT（13）：service, containers/create, containers/{id}/action, containers/{id}/exec, images/pull, images/{id}/remove, networks, networks/{id}/remove, volumes, volumes/{id}/remove, compose/project(POST+PUT), compose/action。

## 实测结果（真实运行，非推演）

- 环境：本机 dockerd active（26.1.5+dfsg1）、账号在 docker 组；`CGO_ENABLED=1 go build ./...` 在脚本内编译临时二进制成功。
- 运行方式：自起临时 mgmtd（端口 9396、临时配置/用户库），admin/admin123 登录取 Bearer；生产实例未受影响。
- 真跑命令：`bash scripts/docker_coverage_e2e.sh`
- 输出尾部：

```
通过 25 / 共 25（SKIP 0，FAIL 0）
PASS: CLEANUP 测试容器/网络/卷/镜像标签均已回收（不计入 25 个端点）
```

- 回收断言：测试容器（`w9probe9$$`）、网络、卷、镜像标签均通过 API + docker CLI 双重确认不存在；回收失败会 FAIL 并以非零退出码报错。

## 环境限制说明（如实记录，未伪造成功）

- S2 `POST /api/v1/docker/service`：仅实测 confirm 守卫（`enabled:false` 无 confirm → 422/10681），未执行成功切换——该分支需要 root 且会 stop/disable 宿主 docker.service，超出本任务边界。
- Compose 成功路径：本机 docker.io 无 `docker-compose` 二进制，S23（新建）仅测 confirm 守卫；S20/S21/S22/S24/S25 覆盖列表、缺参、不存在项目、非法 action 等错误分支。若将来安装 docker-compose，可补充完整 created→up→stop→down 链路（本次未改 Go）。
- S21 发现契约瑕疵（如实记录、未改代码）：`GET /compose/status?project=不存在` 返回 500/10694，而 `GET /compose/project?project=不存在` 返回 404/10711；建议后续统一为 404。
- S6 真实 pull 与 S7 删除镜像标签使用本地已有镜像（镜像源可达时），未触碰宿主真实镜像。
- 未对 `/api/v1/system/reboot` 发送任何请求。
- 无 SKIP（所有 25 个端点均有真实 HTTP 响应断言）。

## 评审与修订留痕

- 写完后经 council-review 审查（用时约 4 分钟）：指出固定测试名有覆盖生产同名容器/卷风险、清理路径应按归属标志位回收。已修订：测试名带脚本 PID 唯一化、移除预清理、仅在脚本自身成功创建资源后置位标志，trap 只回收本轮创建的资源。

## 主控复核注记（2026-12-08）

主控复跑本脚本：通过 25/25（SKIP 0，FAIL 0），cleanup 断言真实生效（测试容器/网络/卷/镜像标签双确认回收）。工人自报属实。S21 契约瑕疵（compose/status 不存在项目 500/10694 vs project 404/10711）记录在案，留待后续统一。
