# w14-ac-agent — AC 参考 AP 代理脚本

任务 id：w14-ac-agent
项目根：`/home/jimwong/projects/router-re`

## 交付物

- `scripts/ac-agent.sh`（bash，`set -euo pipefail`，已 chmod +x）
- 本报告 `docs/wave14-ac-agent.md`

未改动 `mgmtd/internal/server/server.go`；AC 路由注册行本已存在于
`mgmtd/internal/server/server.go:449`（`s.registerACRoutes(s.mux)`），
handler 与字段均按 `mgmtd/internal/server/ac_routes.go` 现状读取，未臆造字段。
未执行 git commit。

## 脚本用法

```bash
AC_MAC=aa:bb:cc:dd:ee:01 AC_TOKEN=<设备token> \
  [AC_BASE=http://127.0.0.1:9090] [AC_OUT=/tmp/hostapd-ac.conf] \
  scripts/ac-agent.sh
```

环境变量：

| 变量 | 默认 | 说明 |
|---|---|---|
| `AC_BASE` | `http://127.0.0.1:9090` | AC 服务基址 |
| `AC_MAC` | 必填 | 本 AP MAC，6 组十六进制 |
| `AC_TOKEN` | 必填 | `X-AC-Token` 值，管理员经 `POST /api/v1/ac/token {token}` 设置 |
| `AC_OUT` | `/tmp/hostapd-ac.conf` | hostapd 片段输出路径 |

依赖 `curl` + `jq`（缺 jq 直接非 0 退出并提示安装，不静默降级）。
解析只读 `GET /api/v1/ac/config/{mac}` 响应里的 `.hostapd` 字符串字段，
心跳体为 `POST /api/v1/ac/heartbeat` 的 `{mac,ip,model}`（现用 mac/ip），
本机 IP 取 `hostname -I` 第一个 token。命令参数一律不用 shell 字符串拼接执行。

失败语义：拉配置非 200 / JSON 无 `.hostapd` / 心跳非 200 均打印明确错误并非 0
退出；配置先写同目录临时文件再原子 `mv`，失败不覆盖、不留半截 `AC_OUT`，
trap 清理全部临时文件。

## 本地环路验证（临时 mgmtd 9430，测完已清理）

起独立实例：`CGO_ENABLED=1 go build ./cmd/mgmtd`，`MGM_ADDR=127.0.0.1:9430`
+ 临时 `MGM_CONFIG_FILE` / `MGM_USER_FILE`，admin/admin123 登录取 Bearer；
管理端建模板（SSID=`AC-Agent-Test-W14`、band=2.4g、channel=6、
passphrase=8+）、注册 AP `aa:bb:cc:dd:ee:01`、`POST /ac/token` 设 token。
只用 POST 登录与上述管理写入；探活全程 GET，未触碰任何变更型系统端点。

四步验证结果行：

1. 步骤1 PASS — `GET /api/v1/ac/config/aa:bb:cc:dd:ee:01` 带 `X-AC-Token` 返回 200，脚本输出 `步骤1: 配置拉取成功 (HTTP 200, mac=aa:bb:cc:dd:ee:01)`。
2. 步骤2 PASS — 输出 `步骤2: 已写入 .../hostapd-ac.conf（10 行）`，`grep ssid=AC-Agent-Test-W14` 命中，片段含 `interface=wlan0`、`hw_mode=g`、`channel=6`、`wpa=2`。
3. 步骤3 PASS — `步骤3: 心跳成功 (ip=10.100.1.18, 服务端 online=true)`；只读 `GET /api/v1/ac/aps` 核对该 MAC `online=true`、`ip=10.100.1.18`。
4. 步骤4 PASS — 第二轮脚本无任何 `步骤4:` 行（内容不变即静默），`AC_OUT` 两轮 sha256 一致。

附加断言 PASS：错误 token 时脚本 exit=91（401，明确报错），已有 `AC_OUT` 未被覆盖。
总计 12/12 断言通过（`RESULT FAIL=0`，验证脚本 rc=0）。

## 收尾

- `CGO_ENABLED=1 go build ./...`（`mgmtd/`）：rc=0。
- 临时 mgmtd（:9430）已 kill+wait，监听已消失；临时目录/临时片段文件已删除。
- 无 git commit。
