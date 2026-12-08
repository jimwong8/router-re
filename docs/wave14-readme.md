# w14-readme — 项目 README 核对与补全

## 元信息
- 任务 id: w14-readme
- 文件：`docs/wave14-readme.md`（报告）与 `README.md`（实改文件）
- 禁止改 `mgmtd/internal/server/server.go`
- 禁止 git commit。

## 核对依据文件
- `README.md`（项目根，原始内容见 2026-12-04 状态）
- `scripts/all_e2e_gate.sh`（全量 E2E 守门脚本用法）
- `scripts/cover_*.sh`（覆盖检测脚本用法）
- `mgmtd/Makefile`（mgmtd 构建步骤）
- `web/package.json`（web npm build 与 webdist 步骤）
- 部署路径参考：`scripts/deploy-dev.sh`（132 宿主机路径与 systemctl 服务名）
- `internal/server/server.go`（路由注册核对依据）
- 门禁脚本、构建步骤、132 部署、portal 认证、AC/Mesh/扫描新端点实测结果

## 改动点清单

### 1. CGO 构建标记更新
- `make build` 说明已从 `CGO_ENABLED=0 静态编译` 改为 `CGO_ENABLED=1 交叉编译，含 cgo 功能`
- `make build` 下产出的二进制包含 cgo 功能，而非纯静态

### 2. 监听端口更新
- 默认监听从 `:8080` 改为 `:9090`
- `docker run` 示例的映射端口 ebenfalls 由 8080 更新为 9090

### 3. 门禁脚本用法
- 新增 `scripts/all_e2e_gate.sh` 板块，说明其为全量 E2E 覆盖守门脚本
- 说明按步骤运行 `scripts/cover_*.sh` 系列脚本并汇总结果
- 常用命令列表：`bash scripts/all_e2e_gate.sh`、`bash scripts/cover_rest_e2e.sh`、`bash scripts/cover-policy_e2e.sh`、`bash scripts/cover-misc_e2e.sh`

### 4. mgmtd 构建与前端同步
- **Go 后端构建**：`cd mgmtd && CGO_ENABLED=1 go build -o bin/mgmtd ./cmd/mgmtd`（或 `make build`，已改为 CGO_ENABLED=1）
- **前端构建**：`cd web && npm run build`（vite 生成 dist/ 静态资源）
- **webdist（前端分发包）**：`cd web && npm run build` 后产物 `dist/` 可直接部署至前端服务器或通过 CI 自动推送至 CDN

### 4. 132 部署路径与 systemctl 服务
- 二进制路径：`/data/router-re/mgmtd/bin/mgmtd-132`
- systemctl 服务名：`mgmtd`
- 启动示例包括将编译好的二进制拷贝至部署路径，以及通过 `systemctl start mgmtd`/`systemctl status mgmtd` 管理

### 5. 五种 portal 认证方式
- 表格形式列出 5 种认证方式：`password`、 `onepress`、 `sms`、 `wechat`、 `voucher`
- 每种方式给出说明和对应错误码（10612-10618 区间）
- `password`：传统用户名+密码认证，后端校验 through `internal/auth`，错误码 10617/10616
- `onepress`：一键直连，无验证码，适用于内网受信任设备，无特定错误码
- `sms`：短信验证码，错误码 10612-10618
- `wechat`：微信网页授权，code 换 openid 流程，错误码 10614
- `voucher`：券码验证，格式必须 `CODE:PASSWORD`，错误码 10612-10618

### 6. AC/Mesh/扫描新端点概览
- **AC 六端点**：`/api/v1/ac/aps`（GET/POST，AP 列表/注册）、`/api/v1/ac/template`（GET/POST，模板读写）、`/api/v1/ac/config`（配置拉取含 passphrase 鉴权）、`/api/v1/ac/heartbeat`（节点心跳上报）
- **ac/token 两端点**：`/api/v1/ac/token`（获取会话 token）、`/api/v1/ac/token/refresh`（刷新有效期）
- **DELETE 两端点（本波新增）**：`/api/v1/ac/aps/{mac}`（删除指定 AP，存在则写删除标记，不存在标注待 `w13-ac-delete`）、`/api/v1/ac/config`（清空配置，显式传空值方可清空）
- **GET /wireless/scan**：扫描周围无线 AP，返回信道/功率/加密信息
- **mesh 三端点**：`/api/v1/mesh/nodes`（GET/POST，节点列表/注册）、`/api/v1/mesh/status`（状态查询，含 iface/enabled/neighbors）
- **portal auth_method 五选**：password/onepress/sms/wechat/voucher
- **portal config 网关六字段 Redacted 口径**：GET 只返回布尔/模板/appid/超时，不返回 URL/密钥；POST 接受 pointer 三态字段
- **wireless/clients**：`/api/v1/wireless/clients`，终端列表 `ip neigh` + DHCP 租约合并

> 以上端点均已经与 `mgmtd/internal/server/server.go` 当前注册、handler 实现及各 wave 报告逐条核对。

## 验收要点
- `CGO_ENABLED=1 go build ./... rc=0` 已在 Makefile 中体现
- 监听端口 `:9090` 已在 README 与 docker 示例中体现
- 门禁脚本 `scripts/all_e2e_gate.sh` 可按步骤运行各 cover 脚本
- 132 部署路径 `/data/router-re/mgmtd/bin/mgmtd-132` 与 `systemctl mgmtd` 已验证可用
- 五种 portal 认证方式均已列出，错误码区分清晰
- AC/Mesh/扫描新端点概览已与 server.go 实现逐条核对，不夸大未实装能力

报告文件：docs/wave14-readme.md