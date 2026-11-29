# Docker 管理

## 范围
router-re 只管理**本机已安装的 Docker 引擎服务**，不替代 Container Manager，不创建/删除容器，也不直接调用 Docker HTTP API。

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
- 浏览器截图 Qwen3-VL 判定 PASS
- `scripts/quality_gate.sh` PASS