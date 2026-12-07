# w10-docs-apiref — api-reference 第九/十波补登

任务 id：**w10-docs-apiref**

交付：`docs/api-reference.md` 新增「第九/十波补登（2026-12-08）」章节 + 概览端点计数复核。未 git commit；除该文件外未改任何文件。

## 补登条目清单（与代码逐条核对）

### 新端点

| 条目 | 代码核对证据 |
|---|---|
| `GET /api/v1/wireless/clients`（新） | `server.go:459` `s.mux.HandleFunc("GET /api/v1/wireless/clients", s.auth(s.handleGetClients))`；复用 `handleGetClients`；云端白名单 `internal/cloud/policy.go:50`；回归测试 `wireless_clients_route_test.go` |

### 契约变更

| 条目 | 代码核对证据 |
|---|---|
| PPTP `mppe_set` 三态 | `internal/vpn/pptp.go:32` `MPPESet bool json:"mppe_set,omitempty"`；`hasExplicitMPPE` 改读标记（pptp.go:208）；handler 透传 `vpn_servers.go:209-237`；11024 = PPTP 请求体读取失败（vpn_servers.go:224） |
| IPsec 空列表 422/11022 | `server/p_ipsec.go:84` `errBody(11022, "empty conns rejected", ...)`；显式 `{"clear":true}`（p_ipsec.go:65-69）；11023 JSON 解析失败；11025 显式清空写盘失败。端点路径核对为 `POST /api/v1/tunnel/ipsec`（p_ipsec.go:28-30，经 server.go:297 `s.ipsec()` 注册） |
| webfilter allow 真下发 | `internal/webfilter/webfilter.go:99` `server=/%s/#`；同域 allow 优先（:101-102）；`ApplyWebfilterTo` 同时收集 block/allow（:179-216）；nft `allowed_ips`/`allowed_ips6` accept 先于 drop（:279-289）；无新增错误码 |
| SSID band 字段与校验 | `internal/wireless/ssid.go:23` `Band string json:"band"`；`BandModes` 白名单 2.4g/5g/6g（:27）；空值归一 `normalizeBand`（:30）；校验失败中文报错（:109-110）由既有 422/10032 承载（server.go:2063）；hostapd/wpa_supplicant 渲染映射（:150/:200）；前端 band 接入见 `docs/wave10-web-band.md` |
| compose/status 404 统一（已修，确认后登） | `server/docker.go:441-457` `handleDockerComposeStatus`：不存在项目 404/10711（:453）、缺参/非法 400/10722（:444/:457）、其余 500/10694。工作树已含修复（`docker.go` 修改 + `docker_compose_status_test.go` 未跟踪），w10-cover-vpnwan §四 + 主控复跑 TestDockerComposeStatus PASS 双证 |
| Portal 网关新配置项 | `internal/portalauth/config.go:35-40` 六个键；错误码 10612–10618（config.go:24-30）；终端侧路由 `POST /portal/sms/send`、`GET /portal/wechat/authorize|callback`（`server/portal_server.go:91-93`，portal 独立端口 mux，非 /api/v1）；`checkCredential` sms→真实 `Verify`、wechat→真实 `ExchangeCode`（portal_server.go:223-229） |

## 与代码核对方式

1. 依据来源：先读 `docs/wave09-*.md`（7 份）与 `docs/wave10-*.md`（7 份）全部报告，提取涉及端点/契约/错误码的条目，再逐条到源码验证：
   - 路由注册：`grep -n 'HandleFunc' mgmtd/internal/server/server.go`（及 `p_ipsec.go`、`portal_server.go`）
   - 错误码：`grep -n '11022\|11023\|11024\|11025\|1061[0-9]'` 于对应 handler 文件
   - 字段/语义：直接读 `internal/vpn/pptp.go`、`internal/webfilter/webfilter.go`、`internal/wireless/ssid.go`、`internal/portalauth/config.go`、`server/docker.go`、`server/p_ipsec.go`
2. 概览计数复核：`grep -cE 'HandleFunc\("(GET|POST|PUT|DELETE) /api/v1/' server.go` = 482，去重后仍 482（无重复注册）；按方法 GET 239 / POST 225 / PUT 3 / DELETE 15。旧概览 276 已过期，更新为 482 并注明口径与日期。
3. Portal 管理面诚实标注：`server.go` `handleSetPortalConfig`（:3133-3230）现仍只接受 enabled/portal_port/default_minutes/auth_method/auth_password —— 6 个网关字段未进管理 API（w10-portal §5.5 接线项），文档以「待办」注明，未虚报。

## 结果

- `docs/api-reference.md`：+1 章节（新端点 1 条、契约变更 6 条、Portal 网关 3 路由 + 6 配置项 + 7 错误码 + 1 待办注记），概览计数 276→482。
- 全部条目均有 server.go/handler 源码行号证据；compose/status 经代码确认已修后登入（非待办）。

## 主控补记（2026-12-08）

上文「待办：网关字段未进管理 API」已由主控补完接线：POST /portal/config 接受 6 网关字段（pointer 三态，timeout 越界 400/10619），GET 只回 Redacted。api-reference 对应注记已同步更新。
