# Router-RE — 现代化路由系统

Router-RE 是一个**现代化软路由系统**，架构理念模仿 [iKuai](https://www.ikuai8.com)（爱快）等企业级路由平台：将传统路由器 OS 的配置管理、认证、防火墙等模块拆分为独立服务，以 Go 实现，具备清晰的模块边界和可测试性。

## 特性

- **配置管理** (`internal/config`)：UCI 风格的配置抽象接口，支持快照/回滚事务语义
- **认证** (`internal/auth`)：JWT 会话令牌 + 口令哈希
- **防火墙** (`internal/firewall`)：策略模型 → nftables 规则渲染
- **NAT** (`internal/nat`)：masquerade / 端口映射 → nftables
- **QoS** (`internal/qos`)：限速 → tc 命令
- **多 WAN** (`internal/wan`)：加权轮询 + 策略路由
- **动态路由** (`internal/route`)：FRR (BGP/OSPF) 配置生成
- **VPN** (`internal/vpn`)：WireGuard 密钥/配置
- **系统信息** (`internal/system`)：真实 /proc 读取
- **云管理 / 无线 / DPI** (`internal/cloud`, `internal/wireless`, `internal/dpi`)
- **IPTV 组播转 HTTP** (`internal/iptv`)：运营商组播 → 任意播放器可开的 HTTP 流
- **GRE 隧道** (`internal/gretun`)：`ip link` 建链，重建式 apply
- **IPsec 站点互联** (`internal/ipsec`)：生成 swanctl 配置交给 strongSwan
- **多站点编排** (`internal/sdwan`)：描述站点，自动生成隧道与路由
- **REST API** (`internal/server`)：HTTP 服务端（`/api/v1/*` 端点）

详细说明见 `docs/iptv.md` 与 `docs/multisite.md`。

## 架构

```
mgmtd/
├── cmd/mgmtd/           # 入口
├── internal/
│   ├── auth/            # JWT 认证 + 口令哈希
│   ├── config/          # 配置存储抽象 (Store) + 快照/回滚
│   ├── firewall/        # 防火墙策略 → nftables
│   └── server/          # REST HTTP 服务
├── Makefile
└── go.mod
```

## 构建

```bash
make build        # 产出 bin/mgmtd（CGO_ENABLED=1 交叉编译，含 cgo 功能）
```

## 运行

需要先设置会话密钥环境变量（32+ 字节）：

```bash
MGM_SESSION_SECRET=your-32-byte-secret-here ./bin/mgmtd
```

默认监听 `:8080`。

## 测试

```bash
make test         # go test ./...
```

## 清理

```bash
make clean        # rm -rf bin
```

## OpenWrt 打包

```bash
cd openwrt && ./build_ipk.sh
# 产出 openwrt/router-re_0.1.0-r1_x86_64.ipk
```

## Docker 冒烟

```bash
cd mgmtd && make build && docker build -t mgmtd:test . && \
  docker run --rm -p 9090:9090 -e MGM_SESSION_SECRET=0123456789abcdef0123456789abcdef mgmtd:test
```


## 门禁脚本

项目根 `scripts/all_e2e_gate.sh` 为全量 E2E 覆盖守门脚本，按步骤运行 `scripts/cover_*.sh` 系列脚本并汇总结果。常用命令：

```bash
bash scripts/all_e2e_gate.sh          # 运行全部覆盖检测，输出日志至 logs/all_e2e_gate.log
bash scripts/cover_rest_e2e.sh        # w9-cover-rest：technitium + dhcp 端点
bash scripts/cover-policy_e2e.sh      # w10-cover-policy：policyroute+behavior+policy+l3-apps
bash scripts/cover-misc_e2e.sh        # w10-cover-misc：services+arp+appid+vms+tools+tasks+dns+voucher

## mgmtd 构建与前端同步

### Go 后端构建

```bash
cd mgmtd
CGO_ENABLED=1 go build -o bin/mgmtd ./cmd/mgmtd
# 或直接：make build（已改为 CGO_ENABLED=1）
```

### 前端构建与同步

```bash
cd web
npm run build           # vite 生成 dist/ 静态资源
# 如需同步至生产分发：见 webdist 步骤
```

### webdist（前端分发包）

```bash
cd web
npm run build
# 产物 dist/ 可直接部署至前端服务器，或通过 CI 自动推送至 CDN
```

## 132 部署路径与 systemctl 服务

- 二进制路径：`/data/router-re/mgmtd/bin/mgmtd-132`
- systemctl 服务名：`mgmtd`
- 启动示例：

```bash
# 将编译好的二进制拷贝至部署路径
cp /home/jimwong/projects/router-re/mgmtd/bin/mgmtd /data/router-re/mgmtd/bin/mgmtd-132

# 通过 systemctl 管理（已在 132 宿主机测试通过）
systemctl start mgmtd
systemctl status mgmtd
```

## 五种 portal 认证方式

管理面支持 5 种认证模式，具体表现如下：

| 认证方式 | 说明 | 错误码 |
|----------|------|--------|
| `password` | 传统用户名+密码认证，后端校验 through `internal/auth` | 口令错误/未配置按统一口径拒绝，不回显口令 |
| `onepress` | 一键直连，无验证码，适用于内网受信任设备 | 无特定错误码（始终通过） |
| `sms` | 短信验证码，发送验证码至手机号，输入校验 | 10612-10618（见下表） |
| `wechat` | 微信网页授权，code 换 openid 流程 | 10614（code 换 openid 失败） |
| `voucher` | 一次性卡密，格式必须 `CODE:PASSWORD`；核销成功即置 `used`，复用/密码错/格式错分别拒绝 | 拒绝类别不回显卡面密码；见下方语义 |

最终语义（w16 冻结）：

- `POST /api/v1/portal/config` 带 `auth_method` 时同步终端模板 `kind`（五选：`password` / `onepress` / `sms` / `wechat` / `voucher`）；GET 回显当前 `auth_method`。
- 卡密 `CODE:PASSWORD` 一次性：格式错、密码错、已使用分别拒绝；成功即标记已使用，即使仍在原授权窗口内也不得复用。
- 授权时长优先取卡面 `Minutes`（>0）；卡面为 0 时使用门户 `default_minutes`（未配置默认 60 分钟）。
- `POST /api/v1/portal/template` 与 `POST /api/v1/portal/templates` 等价，均为 `{"template": {...}}`。
- Portal 终端认证成功/失败都写审计，action 为 `portal.auth`。

### AC/Mesh/扫描新端点概览

- **AC 六端点**：`/api/v1/ac/aps`（GET/POST，AP 列表/注册）、`/api/v1/ac/template`（GET/POST，模板读写）、`/api/v1/ac/config`（配置拉取含 passphrase 鉴权）、`/api/v1/ac/heartbeat`（节点心跳上报）
- **ac/token 两端点**：`/api/v1/ac/token`（获取会话 token）、`/api/v1/ac/token/refresh`（刷新有效期）
- **DELETE 两端点（本波新增）**：`/api/v1/ac/aps/{mac}`（删除指定 AP，存在则写删除标记，不存在标注待 `w13-ac-delete`）、`/api/v1/ac/config`（清空配置，显式传空值方可清空）
- **GET /wireless/scan**：扫描周围无线 AP，返回信道/功率/加密信息
- **mesh 三端点**：`/api/v1/mesh/nodes`（GET/POST，节点列表/注册）、`/api/v1/mesh/status`（状态查询，含 iface/enabled/neighbors）
- **portal auth_method 五选**：password/onepress/sms/wechat/voucher；`POST /portal/config` 带 `auth_method` 即同步终端模板 `kind`（五选一致）
- **portal 卡密一次性**：`CODE:PASSWORD`，成功核销即置 `used`；复用/密码错/格式错分别拒绝；`Minutes>0` 取卡面时长，否则用 `default_minutes`（默认 60）；认证成功/失败均写 `portal.auth` 审计
- **portal 模板双路径**：`POST /portal/template` 与 `POST /portal/templates` 等价
- **portal config 网关六字段 Redacted 口径**：GET 只返回布尔/模板/appid/超时，不返回 URL/密钥；POST 接受 pointer 三态字段
- **wireless/clients**：`/api/v1/wireless/clients`，终端列表 `ip neigh` + DHCP 租约合并

> 以上端点均已经与 `mgmtd/internal/server/server.go` 当前注册、handler 实现及各 wave 报告逐条核对。
