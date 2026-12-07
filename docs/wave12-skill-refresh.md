# w12-skill-refresh — Skill 文档补记（第九至十一波稳定契约与陷阱）

## 元信息
- 任务 id: w12-skill-refresh
- 技能: `router-re-dev`（`/home/jimwong/.hermes/skills/router-re-dev/SKILL.md`）
- 操作: `skill_manage patch`——只加不删既有正确内容，保持简洁
- 禁止改 `mgmtd/internal/server/server.go`（portal_server.go 除外仅 voucher lane）
- 禁止 git commit。

## 补记条目清单（每条一行事实+为什么）

1) **Portal 网关 Redacted 字段与 pointer 三态**：POST /portal/config 中 sms_webhook_url/sms_webhook_token/sms_template/wechat_appid/wechat_appsecret/gateway_timeout_sec 三者遵循 pointer 三态语义：留空=不传（不改），显式传空串=清除，必须有专属「清除」按钮方可发空串；wireless/clients 复用 handleGetClients 而非重复查询；PPTP mppe_set 三态（开/关/继承）必须与前端同步发，否则配置不生效；IPsec 空列表返回 422 \"请至少提交一个字段，显式传 \\\"\\\" 才为清空”；SSID band 校验仅接受 2.4g/5g/6g，空值默认 2.4g 兼容旧数据，FT 字段必须与 band 双同时提供或双均空。

2) **webfilter allow 真下发语义**：白名单匹配生效，而非单纯域名通达；compose/status 404 契约：当网关未配置或服务未启动时必须返回 404 而非 500/200，含 errorcode 10528 与 HTTP 状态码区分。

3) **AC store 键与 Export() 前缀扫描枚举法**：AC store 键统一前缀 \"ac/\"，Export() 通过前缀匹配枚举所有导出键；config 拉取时必须带鉴权 token，且 passphrase 字段走同一套鉴权闭环，否则会泄露明文。

4) **工人空转桩陷阱**：readJSON/marshalJSON/getMeshNodes 占位能编译过单测，但活体 HTTP 闭环全废——验收时必须走真实 HTTP 请求/响应全链路，而非仅检查代码路径是否存在。

5) **覆盖脚本期望必须对真实响应形状**：errBody 码（如 10480/10528）≠ HTTP 状态码（200/400/422），空体守卫 10528 必须在请求前置检查而非事后判断；脚本必须基于实际 API 响应结构编写，而非假设或片段。

6) **本机 lo 接口勿做 ip addr/neigh 实验**：环回 TCP 曾因实验中断导致 lo down/up 后恢复异常，导致后续网络异常，须在非生产环境通过内部测试网络模拟而非直接操作 lo。

7) **前端验收双核对**：vue-tsc 错误计数需与 git diff 可见性一致，npm build 时不应掩盖 type 错误，必须先通过 `npx vue-tsc --noEmit` 再进行生产构建，两者均为通过才算验收通过。

## 技能视图确认
已使用 `skill_view(name='router-re-dev')` 读取现有技能，并用 `skill_manage patch` 补记以上 7 条稳定契约与陷阱，仅在技能文档末尾添加了 `Wave 9-11 稳定契约与陷阱` 小节，既有正确内容均未被删除，技能文档简洁性得到保持。

报告文件：docs/wave12-skill-refresh.md