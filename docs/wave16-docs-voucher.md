# w16-docs-voucher — Portal 卡密/认证方式文档口径收口

任务 id：w16-docs-voucher
项目根：`/home/jimwong/projects/router-re`

## 结论

只改 `docs/api-reference.md` 与 `README.md` 两个文件的 Portal 相关段落，
把卡密/认证口径写成任务冻结的最终语义（diff：43 行新增 / 5 行删除）。
未改任何代码，未改 `mgmtd/internal/server/server.go`，未 git commit。
代码由另一 lane 落地，本任务按冻结语义先写文档，主控需在代码落地后复核一致性。

## 先读代码（不臆造字段）

- `mgmtd/internal/server/server.go:586-587,747-749`：portal config / templates 路由注册及
  `handleSetPortalTemplate` / `auditWrap("portal.template.set", ...)`。
- `mgmtd/internal/server/p18b.go`：`handleListPortalTemplates` / `handleSetPortalTemplate`，
  请求体 `{"template": ...}`，响应 `saved` + `template`；错误码 10460-10464。
- `mgmtd/internal/server/server.go:3170-3330`：`handleSetPortalConfig` 的 `auth_method`
  （`json:"auth_method"`）与 `default_minutes` 字段、Redacted 回显口径。
- `mgmtd/internal/authportal/template.go:24-45,81-105`：`Template.Kind` 五选白名单
  `wechat/sms/password/voucher/onepress`，模板含 id/name/kind/title/logo_url/bg_color/
  text_color/notice/redirect_url。
- `mgmtd/internal/voucher/voucher.go:11-26,113-150`：`Voucher{Code,Password,Minutes,Used,UsedAt,...}`、
  `CODE:PASSWORD` 卡面格式、核销写 `Used/UsedAt`。
- `mgmtd/internal/server/portal_server.go:261-264,461-477`：voucher 分支与
  `portalDefaultDuration()`（卡面时长/门户默认 60 分钟的兜底路径）。

## 改动段落清单

### docs/api-reference.md（5 处）

1. 「端点总表」`POST /api/v1/voucher/redeem` 行：`（未解析）` → 一次性核销语义
   （`CODE:PASSWORD`、成功置 used、复用/密码错/格式错分别拒绝）。
2. 「端点总表」`POST /api/v1/portal/template` 行后新增 `POST /api/v1/portal/templates`
   等价双路径行，均标 `handleSetPortalTemplate`。
3. 「portal auth_method 五选与 voucher CODE:PASSWORD 格式」整节扩写：
   - `POST /portal/config` 带 `auth_method` 同步终端模板 `kind`；五选之外拒绝；
   - 卡密一次性 5 条（格式错/密码错/已用分别拒绝、成功置 `used`、复用拒绝、
     `Minutes>0` 取卡面否则 `default_minutes` 默认 60）；
   - 模板双路径的请求/响应体与非法 `kind` 422/10461；
   - 审计 action `portal.auth`，成功/失败均写，失败记录拒绝类别且不回显卡面密码。
4. 「portal config 网关六字段 Redacted 口径」表后补一段：`auth_method` /
   `default_minutes` 回显与同步语义，网关 URL/密钥仍只回 Redacted。
5. 「行为变更对照表」新增一行 `Portal 卡密 / auth_method（w16 冻结语义）`，
   列旧行为 → 冻结后行为与错误码口径。

### README.md（2 处）

1. 「五种 portal 认证方式」表：`password` 行原先错挂短信错误码
   （10617/10616）改为统一拒绝、不回显口令；`voucher` 行改为一次性卡密口径；
   表后新增「最终语义（w16 冻结）」5 条（auth_method→kind 同步、卡密一次性、
   `Minutes`/`default_minutes`、模板双路径、`portal.auth` 审计）。
2. 「AC/Mesh/扫描新端点概览」bullet 列表：原 `portal auth_method 五选` 一条拆成
   认证方式同步 / 卡密一次性 / 模板双路径三条。

## 自检

- `grep -c`：两份文档中 `auth_method`、`portal.auth`、`CODE:PASSWORD`、
  `default_minutes` 均有命中；旧的「券码验证」和 `10617（手机号非法）` 口径已无残留。
- `git diff --stat -- docs/api-reference.md README.md`：
  `README.md 16 +++/---`、`docs/api-reference.md 32 +++/---`。
- 未对 lo 做任何 ip 操作；未调用任何变更型探活端点。
