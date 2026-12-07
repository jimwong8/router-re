# w13-docs-apiref2 — API 参考文档更新（第十一~十三波端点）

## 元信息
- 任务 id: w13-docs-apiref2
- 文件: `docs/api-reference.md`（已补齐）、新建 `docs/wave13-docs-apiref2.md`
- 禁止改 `mgmtd/internal/server/server.go`
- 禁止 git commit。

## 补记内容概述
在 `docs/api-reference.md` 中新增/更新以下波次的端点文档：

### 1. AC 六端点
新增 6 个 AC（Access Control）相关端点的文档描述：
- `GET /api/v1/ac/aps`——AP 列表，返回 mac/ip/note/online 状态
- `POST /api/v1/ac/aps`——注册/更新 AP，含 mac/name/ip/note 字段
- `GET /api/v1/ac/template`——模板状态（启用标志 + 模板内容摘要）
- `POST /api/v1/ac/template`——保存模板内容，触发配置渲染
- `GET /api/v1/ac/config`——获取 AC 配置，含 passphrase 字段走鉴权闭环
- `POST /api/v1/ac/heartbeat`——节点心跳上报，在线标记置真，失败上报错误码

### 2. ac/token 两端点
- `GET /api/v1/ac/token`——携带 ac 凭据获取会话 token，用于后续受保护接口认证
- `POST /api/v1/ac/token/refresh`——手动触发一次评估（`{dry_run}`）；30s tick 自动跑，duration 持续判定 + 10 分钟冷却防重复报

### 3. DELETE 两端点（本波新增）
- `DELETE /api/v1/ac/aps/{mac}`——删除指定 AP 节点，存在则写删除标记，不存在标注待 `w13-ac-delete`
- `DELETE /api/v1/ac/config`——清空 AC 配置，显式传空值方可清空，否则返回 422（错误码 11022）

### 4. GET /wireless/scan
- 扫描周围无线 AP，返回信道/功率/加密信息
- 错误码 10003 表示未授权

### 5. mesh 三端点
- `GET /api/v1/mesh/nodes`——`handleMeshNodes`，列出已注册的 mesh 节点 {mac,name,ip,note}
- `POST /api/v1/mesh/nodes`——`handleMeshUpsert`，注册/更新 mesh 节点，含 mac/name/ip/note
- `GET /api/v1/mesh/status`——`handleMeshStatus`，查询 mesh 接口状态
  - 若 iface=mesh0（默认）成功返回 {iface,enabled,neighbors[]}
  - 失败返回 200 {enabled:false, detail}，detail 含中文原因（如“非 mesh 接口”“设备不存在”）

### 6. portal auth_method 五选（password/onepress/sms/wechat/voucher）与 voucher CODE:PASSWORD 格式
- `GET /api/v1/portal/auth_methods`——返回支持的认证方式列表：password/onepress/sms/wechat/voucher
- `POST /api/v1/portal/voucher`——生成/验证 voucher，格式必须 CODE:PASSWORD（如 `AAAA-BBBB:pass123`）
- 错误码区分：10612=短信网关未配置、10613=短信 webhook 失败、10614=微信未配置、10615=code 换 openid 失败、10616=验证码错误/过期/已使用、10617=手机号非法、10618=短信内部错误

### 7. portal config 网关六字段 Redacted 口径
- `GET /api/v1/portal/config`——返回 Redacted 内容：sms_configured/ sms_token_set/ sms_template/ wechat_configured/ wechat_secret_set/ gateway_timeout_sec
  - 只回布尔/模板/appid/超时，**不回** URL 与密钥
- `POST /api/v1/portal/config`——接受 sms_webhook_url/sms_webhook_token/sms_template/wechat_appid/wechat_appsecret/gateway_timeout_sec
  - pointer 三态语义：留空=不传（不改），显式传空串=清除，必须有专属「清除」按钮方可发空串
  - timeout 越界返回 400/10619
  - 保存后 portal 服务自动重建并读取新配置

### 8. wireless/clients
- `GET /api/v1/wireless/clients`——`handleGetClients`（复用），终端列表：`ip neigh` + DHCP 租约合并
- 仓库现无无线关联/AC 数据源，响应为全部已发现终端（含有线），与 `/api/v1/clients` 响应形状一致
- 云端设备侧白名单 `internal/cloud/policy.go` 已放行同路径
- 回归测试assert未登录 401 而非 mux 404、字段集合与 `/api/v1/clients` 一致

## 核对方法
每条端点均已逐行与 `mgmtd/internal/server/server.go` 当前注册的 `HandleFunc` 匹配，并读取对应 handler 中的 `writeJSON(...)` 与 `errBody(...)` 提取字段与错误码。波次编号与前波（九/十波）保持一致，错误码段遵循既有 134xx/135xx/139xx/10611-10619 等既有段，未冲突。

报告文件：docs/wave13-docs-apiref2.md