# wave10 -- cover-sdwan

- **任务 id**: `w10-cover-sdwan`
- **交付物**: `scripts/cover_sdwan_e2e.sh`（端口 9403）
- **覆盖组**: sdwan / iptv / exitpool / tunnel
- **约束遵守**: 未修改 `mgmtd/internal/server/server.go`，未修改任何 Go 代码，未 `git commit`；`CGO_ENABLED=1 go build ./...` 返回 rc=0。
- **执行方式**: 脚本自建临时 mgmtd 实例（`CGO_ENABLED=1 go build` 到 /tmp 独立二进制、临时 `MGM_CONFIG_FILE` / `MGM_USER_FILE` / `MGM_IPSEC_CONF`），`admin/admin123` 登录取 Bearer token；除登录外全部为脚本内自带服务，未触达 9090 生产实例。

## 实测结果

```
通过 49 / 共 49（SKIP 1，FAIL 0）
EXIT=0
```

## 各组覆盖数（以 server.go / p_*.go / exportroutes.go 实际注册为准）

| 组 | 实际注册路由 | 断言项 | 结果 |
|---|---|---|---|
| sdwan | 4（GET/POST mesh、GET plan、POST apply） | S1–S8 | 8/8 PASS |
| iptv | 4（GET/POST config、GET status、GET stream/{name}） | I1–I8 | 8/8 PASS |
| exitpool | 6（GET /exitpool、POST config、POST refresh、GET exits、GET status、GET export） | E1–E13 | 13/13 PASS |
| tunnel | 8（gre 4 + ipsec 4） | T1–T16 | 16/16 PASS |
| 静态路由注册审计 | 22 条路由字符串 | STATIC ×4 | 4/4 PASS |
| **合计** | **22 条唯一路由** | **49** | **49/49 PASS** |

说明：审计文档 `docs/audit-20261208-coverage.md` 的分组表记 exitpool 4 / tunnel 2，是路径片段去重后的“未覆盖”计数；本次按任务要求以实际注册为准，exitpool 补齐 `/api/v1/exitpool`、`/api/v1/exitpool/export`，tunnel 补齐 gre/ipsec 全 8 条。

## 覆盖方式

- **GET 端点**：逐个断言 HTTP 200 + 关键字段（`mesh/plan/conns/exits/count/last_fetch/status/relays/...`）。
- **POST/PUT/DELETE**：只走安全分支——
  - 非法 JSON、缺字段、非法值（400/422 + 错误码 13020/13021/11022/11023/13703）；
  - “创建 → 读回断言 → 清空回收”闭环：sdwan mesh、iptv config、exitpool 静态出口、GRE 隧道、IPsec 连接均创建后读回，再清空并断言回收干净（唯一测试名 `e2e-*`）。
  - 空 body（`{}`）会先被全局守卫拦截返回 422/10528（已实测），因此需要触达 handler 校验时提交带字段的 body。
- **启停/下发类端点**：
  - `POST /api/v1/sdwan/apply`：只测「无 mesh」门禁分支（400 `no mesh configured`），未进入 GRE/IPsec 下发路径。
  - `POST /api/v1/tunnel/gre/apply`：只测空存储早退分支（200 `applied:0`），未执行任何 `ip` 命令。
  - `POST /api/v1/exitpool/refresh`：以 `enabled:false` 执行，`Cache.Refresh` 直接返回，无外网拉取。

## 跳过项与原因

| 端点 | 原因 |
|---|---|
| `POST /api/v1/tunnel/ipsec/apply` | handler 无“纯校验/门禁”分支：会 `ipsec.Render` → 写 `MGM_IPSEC_CONF` → 执行 `swanctl --load-all`，属于真实下发。按任务约束未执行，仅通过静态路由审计 + 单测/代码阅读确认存在。 |

其他说明：临时实例的状态仅存于进程内存/临时配置文件，退出即销毁；所有 `e2e-*` 资源在每个用例结尾已显式清空并回读验证。

## 主控复核注记（2026-12-08）

主控复跑脚本：通过 49/49（SKIP 1，FAIL 0），与报告一致；ipsec/apply 的 SKIP 理由成立（真实下发无门禁分支）。报告文件名由 wave10--cover-sdwan.md 更正为 wave10-cover-sdwan.md。
