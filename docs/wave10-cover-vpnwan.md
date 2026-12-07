# w10-cover-vpnwan — vpn + wan 组端点覆盖

- 任务 id：`w10-cover-vpnwan`
- 日期：2026-12-08
- 覆盖脚本：`scripts/cover_vpnwan_e2e.sh`（临时 mgmtd 实例，端口 9401）
- 实测结果：`PASS 14 / 14`（SKIP 3，FAIL 0，exit code 0）
- 未改 `mgmtd/internal/server/server.go`

## 一、未覆盖端点清单（按 server.go 实际注册 × 审计文档口径复算）

审计文档 `docs/audit-20261208-coverage.md` 只给出分组计数（vpn 8、wan 5）与代表例；
具体清单以 server.go 注册为全集，剔除已被 `scripts/*.py|*.sh` 或 `mgmtd/**/*_test.go`
命中的路径后得到：

vpn 组（8）：
1. GET /api/v1/vpn/pptp/services
2. POST /api/v1/vpn/pptp/services
3. GET /api/v1/vpn/l2tp/services
4. POST /api/v1/vpn/l2tp/services
5. GET /api/v1/vpn/openvpn/services
6. POST /api/v1/vpn/openvpn/services
7. POST /api/v1/vpn/openvpn/client-conf
8. GET /api/v1/vpn/openvpn/status

wan 组（5）：
1. GET /api/v1/wan/links/candidates
2. GET /api/v1/wan/access/list
3. GET /api/v1/wan/access/log
4. POST /api/v1/wan/access/preview
5. POST /api/v1/wan/dial

（easytier / tailscale / vpn client 组已有 `e2e_easytier.py`、`e2e_tailscale.py`、
`e2e_test.py` 命中，不在本次范围。）

## 二、各组覆盖数与实测

| 组 | 端点数 | 脚本用例 | 结果 |
|---|---|---|---|
| vpn | 8 | V1–V8 | 8 PASS |
| wan | 5 | W1–W5 | 5 PASS |
| 回收检查 | — | CLEANUP | 1 PASS |
| 合计 | 13 | 14 | 14 PASS / 0 FAIL |

逐条实测输出（真跑 `bash scripts/cover_vpnwan_e2e.sh`，rc=0）：

```
PASS: V1 vpn/pptp/services GET
PASS: V2 vpn/pptp/services POST invalid server_ip -> 422/11001
PASS: V3 vpn/l2tp/services GET
PASS: V4 vpn/l2tp/services POST malformed body -> 400/11005
PASS: V5 vpn/openvpn/services GET
PASS: V6 vpn/openvpn/services POST invalid proto -> 422/11013
PASS: V7 vpn/openvpn/client-conf missing remote -> 422/11016
PASS: V8 vpn/openvpn/status GET parsed 1 client
PASS: W1 wan/links/candidates GET
PASS: W2 wan/access/list GET
PASS: W3 wan/access/log GET
PASS: W4 wan/access/preview dry-run (password masked)
PASS: W5 wan/dial invalid iface -> 422/10552
PASS: CLEANUP 临时 store 未被 vpn 写脏

通过 14 / 共 14（SKIP 3，FAIL 0）
```

测试姿势说明：
- GET 逐个断言关键结构键（config/status/writable、psk_set、tun、candidates、
  interfaces+summary、source+log+lines、clients/common_name）。
- POST 只走校验/门禁分支，且这些分支在 handler 中先于任何落盘/拨号：
  `ValidatePPTP` 11001、JSON 解码 11005、`ValidateOpenVPN` 11013、
  client-conf 缺 remote 11016、`IfaceOK` 10552。
- `wan/access/preview` 是干跑端点，断言返回 `peers_content`/`chap_line` 且
  密码被替换为 `***`（响应体全文中检索不到明文口令），不写 `/etc`。
- `vpn/openvpn/status` 用合法管理端口文本走 `?text=` 参数，断言真的解析出
  客户端（`common_name=alice`），而不是只对空文件返回 `clients: []`。
- `TOTAL` = 14，含 1 条回收检查（临时实例/临时文件由 trap 清理，store 未被写脏）。

## 三、跳过项与原因

| 跳过项 | 原因 |
|---|---|
| WAN_DIAL_REAL | `POST /wan/dial` 的 `up`/`down` 会真实操作宿主机 pppd 拨号/挂断；只测 iface 门禁分支，不触发真实拨号。 |
| VPN_SERVICE_APPLY | pptp/l2tp/openvpn 的合法配置会写 `/etc/ppp`、`/etc/xl2tpd`、`/etc/ipsec*`、`/etc/openvpn` 并启停系统服务；只测校验分支。 |
| OPENVPN_CLIENT_CONF_ISSUE | client-conf 合法请求需创建 CA 并签发客户端证书、写 PKI 目录；只测 remote 缺失守卫。 |

以上均属「启停真实服务 / 拨号 / 下发硬件」类端点，按任务要求只验证校验与门禁分支。

## 四、附带小修：docker compose status 契约统一

- 文件：`mgmtd/internal/server/docker.go`（`handleDockerComposeStatus`）
- 改动：`ComposeStatus` 返回 `compose project not found` → `404 / 10711`
  （与 `GET /docker/compose/project` 一致）；`invalid compose project` →
  `400 / 10722`（与缺 project 参数一致）；其余错误仍为 `500 / 10694`。
- 未改 `server.go`，未新增错误码（复用既有 10711 / 10722 / 10694）。
- 回归测试：`mgmtd/internal/server/docker_compose_status_test.go`
  - `TestDockerComposeStatusMissingProjectIs404` —— 先验证 RED（改前实测
    `status 500, want 404: {"code":"10694",...}`），修复后 PASS。
  - `TestDockerComposeStatusRequiresProject` —— 缺参仍 400/10722。
  - `go test ./internal/server/ -run TestDockerComposeStatus -count=1 -v` 两条 PASS。
- `CGO_ENABLED=1 go build ./...` rc=0；`gofmt -l` 对上述两文件无输出。

## 五、结论

vpn 8 条 + wan 5 条未覆盖端点全部有真实脚本命中（13/13），脚本自起临时实例、
本地真跑通过（PASS 14 / 14，rc=0）；三个变更型分支按约束只测门禁并在本文声明。
docker compose status 的不存在项目已从 500/10694 改为 404/10711，并有回归测试。

## 主控复核注记（2026-12-08）

主控复跑：TestDockerComposeStatus PASS；脚本通过 14/14（SKIP 3，FAIL 0）。compose/status 不存在项目 500/10694→404/10711 与 invalid 10722 的区分属实。
