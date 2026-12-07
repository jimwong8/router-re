# wave08-audit-auth

任务 id：wave08-audit-auth

## 汇总

总数 = ✅ + ⚠ + ❌ = 5 项，逐项表逐行一致。

| 判定 | 数量 |
|------|------|
| ✅ 已实现 | 3 |
| ⚠ 部分实现 | 2 |
| ❌ 真缺失 | 0 |

## 逐项表

| 功能 | 判定 | 代码证据 | HTTP证据 |
|------|------|----------|----------|
| PPPoE 服务端 | ✅ | mgmtd/internal/pppoe/ (config.go/apply.go/sessions.go)；server.go:310-315,2083-2211 | GET /api/v1/pppoe/config → 200 {"config":{"interface":"","local_ip":"","pool_start":...}}；GET /api/v1/pppoe/users → 200；GET /api/v1/pppoe/sessions → 200；GET /api/v1/pppoe/status → 200；GET/POST /api/v1/pppoe/multidial → 200 |
| Web 认证 (Portal) | ✅ | mgmtd/internal/portal/ + mgmtd/internal/authportal/；server.go:304-309,396-398,1949-2042 | GET /api/v1/portal/config → 200 {"default_minutes":60,"enabled":false,"portal_port":8080}；GET /api/v1/portal/clients → 200 {"clients":[]}；GET /api/v1/portal/templates → 200 (含 password/sms/wechat/voucher)；GET /api/v1/portal/preview → 200 HTML |
| 微信/短信/RADIUS/一键认证 | ⚠ | mgmtd/internal/radius/ (client.go/apply.go)；server.go:293-295,1895-1943；authportal/template.go 内置 wechat/sms/voucher/password kind；无 wechat/sms 网关对接包 | GET /api/v1/radius/config → 200；POST /api/v1/radius/test → 422（空 body 守卫拒绝，端点存在）；RADIUS 完整；微信/短信/一键仅为模板占位，无实际网关对接 |
| VPN 服务端 (PPTP/L2TP/OpenVPN/IPSec) | ⚠ | mgmtd/internal/vpn/ (wireguard keypair/config 生成)；mgmtd/internal/vpnclient/ (客户端配置)；server.go:296-297,375-376,912-950 | POST /api/v1/vpn/wireguard/config → 404（路由未注册，代码在 internal/vpn 但无 handler）；POST /api/v1/vpn/wireguard/keypair → 404（同上）；GET /api/v1/vpn/client → 200 {"has_config":false,...}；仅 WireGuard 客户端能力，非 VPN 服务端；无 PPTP/L2TP/OpenVPN/IPSec 任何代码 |
| 账号管理 / 套餐 / 计费 | ✅ | mgmtd/internal/account/ (account.go/manager.go)；mgmtd/internal/billing/ (billing.go/bill.go)；mgmtd/internal/voucher/；server.go:516-524,2970-2990,p17.go | GET /api/v1/accounts → 200 {"accounts":[],"count":0}；GET /api/v1/billing/plans → 200 {"count":2,...}；GET /api/v1/billing/summary → 200 {"expired":0,"online":0,...}；GET /api/v1/voucher/list → 200 {"count":0,...}；GET /api/v1/accounting/report → 200 {"count":0,"report":[]} |

注：运行实例 9090 与当前工作树代码不一致——server.go 中注册了 POST /api/v1/radius/test、POST /api/v1/vpn/wireguard/keypair、POST /api/v1/billing/bills/generate，但实例返回 404，说明实例为旧二进制未部署在途改动。GET 端点与代码一致。
（主控复核：当前树 server.go:483 已注册 wireguard keypair，132 现行二进制含该注册，404 系审计时旧实例所致。）
2. **#4 VPN 服务端 ⚠ 判定错误，应为 ✅**：PPTP/L2TP/OpenVPN 服务端均有实现（`vpn_servers.go`，如 handleSetPPTP 写 pptpd.conf/chap-secrets 并启停服务据实返回 applied；注册在 server.go:486-493），IPSec 有 `GET/POST /tunnel/ipsec` + apply/status（p_ipsec.go:27-30）及 role-preset（server.go:951）。原报告「无任何代码」系只看了 vpn/client 与 wireguard keypair 两条路径、漏查 vpn_servers.go 所致。