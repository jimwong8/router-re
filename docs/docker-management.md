# Docker 管理

## 范围
router-re 管理**本机 Docker 引擎与常用资源**：服务开关、容器、镜像、网络、数据卷和磁盘占用。它通过受控的 `docker` CLI 执行操作，不直接暴露 Docker HTTP API；所有 ID/名称/镜像引用/驱动均有白名单校验。

## API
- `GET /api/v1/docker` → 真实状态
  - `installed`：docker CLI 是否存在
  - `service_installed`：docker.service 是否存在
  - `systemd_available`
  - `active` / `enabled` / `socket`
  - `version` / `available` / `detail`
- `POST /api/v1/docker/service`
  - `{"enabled":true}`：enable + start `docker.service` 和 `docker.socket`
  - `{"enabled":false,"confirm":true}`：disable + stop 两个单元；缺少 `confirm` 返回 422/10681
- `GET /api/v1/docker/containers` → 容器列表（含已停止）
- `POST /api/v1/docker/containers/{id}/action`
  - `{"action":"start|stop|restart|pause|unpause|kill|remove"}`
  - `remove` 必须 `confirm:true`
- `GET /api/v1/docker/images` → 本地镜像
- `POST /api/v1/docker/images/pull` → `{"ref":"busybox:latest"}`
- `POST /api/v1/docker/images/{id}/remove` → 必须 `confirm:true`
- `GET /api/v1/docker/networks`
- `POST /api/v1/docker/networks` → `{"name":"app-net","driver":"bridge"}`
- `POST /api/v1/docker/networks/{id}/remove` → 必须 `confirm:true`
- `GET /api/v1/docker/volumes`
- `POST /api/v1/docker/volumes/{name}/remove` → 必须 `confirm:true`
- `GET /api/v1/docker/df` → 镜像/容器/卷/构建缓存磁盘占用
- `GET /api/v1/docker/containers/{id}/detail` → 精简 inspect
- `GET /api/v1/docker/containers/{id}/logs?tail=500` → 限长 2000 行 / 256KiB
- `GET /api/v1/docker/containers/{id}/stats` → CPU/内存/网络/磁盘/进程数
- `POST /api/v1/docker/containers/{id}/exec` → `{"argv":["ps","-ef"],"confirm":true}`，白名单只读命令
- `GET /api/v1/docker/compose/projects` → 白名单目录扫描
- `GET /api/v1/docker/compose/status?project=demo` → 服务数/容器数/运行数/状态
- `GET /api/v1/docker/compose/project?project=demo` → 读取 YAML
- `POST /api/v1/docker/compose/project` → 新建项目（YAML + confirm）
- `PUT /api/v1/docker/compose/project` → 编辑项目（YAML + confirm）
- `POST /api/v1/docker/compose/action` → `{"project":"demo","action":"up|down|restart|stop|pull|logs","confirm":true}`

## 为什么同时操作 docker.socket
Debian 的 `docker.service` 由 `docker.socket` 按需拉起。只 stop service 时，下一次客户端连接会重新激活 dockerd，造成“已关闭”假象。必须同时 disable/stop `docker.service` 与 `docker.socket`。

## 安装
Debian 12：
```bash
apt-get update && apt-get install -y docker.io
```
未安装时 UI 显示明确提示并禁用开关，不伪造在线状态。

## 验收
- 无 confirm 停止 → 422/10681
- 开启 → active=true、socket=true、version 可见
- 关闭 → 1 秒后回读 active=false、enabled=false、socket=false
- 容器 stop/start 真实改变 state；remove 无 confirm → 422/10693；kill 无 confirm → 422/10704
- 镜像 pull 真实拉取 busybox；image remove 无 confirm → 422/10696
- 网络 create/remove 真实生效；remove 无 confirm → 422/10699
- 卷 remove 无 confirm → 422/10701
- 容器详情/日志/stats/受控 exec 真实通过；exec 拒绝 sh，无 confirm 返回 422/10707
- Compose 项目扫描、logs、restart 真实通过；down 无 confirm 返回 422/10710
- Compose 目录仅 /srv/docker、/opt/docker、/var/lib/docker-projects
- Compose 新建固定 /srv/docker/<project>/docker-compose.yml；编辑仅限已登记项目
- 保存前执行 `docker-compose config -q` 校验，YAML 限 256KiB
- Compose 状态实测 created → up 后 running；编辑、stop、down 全链路通过
- 容器/Compose 标签页浏览器截图 Qwen3-VL 判定 PASS
- `scripts/quality_gate.sh` PASS