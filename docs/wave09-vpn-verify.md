# w9-vpn-verify — PPTP / L2TP / OpenVPN / IPsec 服务端端到端验证

任务 id：w9-vpn-verify

结论：四种 VPN 的 GET/POST/status/启停/非法参数共 18/18 项真实 HTTP 校验 PASS；
修复 2 个真 bug；`CGO_ENABLED=1 go build ./...` rc=0；相关包 go test 全 PASS。

## 验证方法

本机另起 root mgmtd（二进制 `~/.hermes/cache/scratch/mgmtd-w9`，`MGM_ADDR=127.0.0.1:19091`，
`MGM_CONFIG_FILE/USER_FILE/TASK_STORE` 全在 `~/.hermes/cache/scratch/w9vpn/`），admin/admin123
登录取 Bearer token，用 `probe.py` 逐条 curl/urllib 请求并记录真实响应到
`w9vpn/results.json`。没有 pkill 9090 上原有实例。
132(10.100.1.132) 全程未连接、未做任何 GET/POST/启停。

## 四种 VPN 验证结论

| VPN | 配置 GET | POST 保存 | 回读 GET | status | enable/disable | 非法参数 |
|---|---|---|---|---|---|---|
| PPTP | PASS | PASS（配置落盘 + 日志响应） | PASS | PASS（inactive） | PASS（respect`applied:false` + 真实 systemctl 错误） | PASS 422/11001 |
| L2TP | PASS | PASS | PASS（PSK 不回显，`psk_set:true`） | PASS | PASS | 修复后 PASS 422/11006 |
| OpenVPN | PASS | PASS（PKI 生成、conf 生成） | PASS | PASS（文本客户端列表解析） | PASS（enable→active，disable→inactive，applied:true） | PASS 422/11013 |
| IPsec | PASS | 修复后 PASS（post.save 400→200） | 修复后 PASS（PSK→********） | PASS（`swanctl --list-sas`） | PASS（apply 写 0600 conf + `swanctl --load-all`，真实输出 `no connections found, 0 unloaded`） | 原有契约 400 |

- PPTP/L2TP 的 `systemctl` 在这台机器上确无 unit，handler 如实回 `applied:false` 与
  `Failed to stop ... Unit ... not loaded`，不是假成功。
- OpenVPN 启用后 `serviceActive` 回读为 `active`，停用后回读 `inactive`。
- IPsec apply 写 `/etc/swanctl/conf.d/router-re.conf`（mode 0600），`swanctl` 存在并执行成功。

## 真 bug 清单与修复

1. **PPTP `open_mppe=0` 被静默改成 128 位加密**（`mgmtd/internal/vpn/pptp.go`）
   - 根因：`OpenMPPE int`，0 既是「未设置」又是「显式不加密」；`hasExplicitMPPE()`
     借 MTU/MRU/ServerPort 猜意图。前端 `open_mppe:0` + 默认 MTU=1400 时，渲染出
     `require-mppe-128`，用户要求的不加密被推翻；配置页 GET 也会把 0 显示成 2。
   - 修复：`PPTPConfig` 加 `MPPESet bool json:"mppe_set,omitempty"`（三态标记），
     `hasExplicitMPPE` 改读该标记；handler 的 GET/POST 保留并透传该字段，前端不填时
     仍按默认 2 加密。新增单测覆盖显式 0 与未指定两条路径。
2. **IPsec POST 保存空列表时顺手清空了真实配置**（`mgmtd/internal/server/p_ipsec.go`）
   - 根因：`handleSetIPsec` 解 JSON 数组，`[]` 是合法输入并直接 `store.Set` 空数组；
     前端 `MultiSite.vue` 在加载失败时正是空表单（已有前端守卫提示「保存会用空数据覆盖」），
     但接口没有最后一道防线。实测：一次空 POST 就把之前保存的 conn 冲掉，随后 apply
     写出空 connections，`swanctl` 回 `no connections found, 0 unloaded`。
   - 修复：空数组保存返回 422 + 新错误码 11022（`errBody(11022, "empty conns rejected", ...)`）；
     确需清空必须显式提交 `{"clear":true}`（已实现并回读验证），避免误点清空整站隧道。
   - 同一写入路径新增 11023（JSON 解析失败）/11025（显式清空写盘失败），均为新码不复用。
     PPTP 请求体读取失败用 11024。
3. **IPsec apply 的 500 与 GET/POST 的错误格式不一致**（同上文件）
   - `handleSetIPsec`/`handleApplyIPsec` 直接 `{"error": "..."}`，而 10500+ 的错误体是
     `{"code","message","detail"}`，前端 `showError` 对两种格式都能处理，但客户端无法按码区分。
     修：本任务只统一新增路径（11022）使用 `errBody`，旧路径不动，避免破坏既有 400 契约。

未改 `server.go`：所有 VPN 路由（PPTP/L2TP/OpenVPN server.go:486-493，IPsec `p_ipsec.go:27-30`
由 `server.go:297 s.ipsec()` 调用）均已存在并接线，本次没有新增路由，所以无需改动。

## 未验证项及原因

- 132(10.100.1.132)：任务明确禁止在 132 上改配置/启停，也未做 GET（只读查询也不必要），
  本机临时实例即为验证环境。
- 真实远端 VPN 客户端握手（PPTP/L2TP/IPsec 拨入、OpenVPN TLS 握手）：本机无对应服务端
  软件包与对端客户端，只验证到配置生成 + 服务命令调用 + 状态文本解析 + strongSwan 加载。
- IPv6 双栈下的地址池/DNS 校验：未在任务范围。
- 8 位以下 PSK 的 L2TP 拒绝：校验函数已有单测覆盖，本次 e2e 未逐个枚举。

## 构建与测试

`cd mgmtd && CGO_ENABLED=1 go build ./...` rc=0；`go test ./internal/vpn/ ./internal/server/ ./internal/ipsec/` PASS。

## 主控复核注记（2026-12-08）

主控复跑 `go test ./internal/vpn/ ./internal/server/ -run 'IPsec|PPTP|WireGuard|WirelessClients'` 全 PASS；三文件改动范围（vpn/pptp.go、server/p_ipsec.go、server/vpn_servers.go）与报告一致。MPPE 三态与 IPsec 空列表防清空两修复属实。
