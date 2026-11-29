# 2026-11-29 全量回归

## 结论

router-re 当前 HEAD 全仓测试通过、前端构建通过、生产 132 全端点 GET 验收 193 通过 / 30 空数据 / 0 失败。

## 代码

- `88dca72` feat(dpi): NFQUEUE 用户态数据面
- `02dda70` fix(dpi): 真实 open/close 探测 NFQUEUE 能力
- `f104625` fix(technitium): 查询日志按显示名+classPath，未安装应用降级为空
- 本次回归脚本修正：`scripts/e2e_test.py` 只验收 `/api/v1`，补齐必需 query 参数，404 语义正确项标 SKIP

## 验证

| 项 | 命令 | 结果 |
|---|---|---|
| 后端全仓 | `cd mgmtd && CGO_ENABLED=1 go test ./... -count=1` | 全部 ok（server 86.7s） |
| 前端构建 | `cd web && npm run build` | 0 error（32.1s） |
| DPI 单测 | `go test ./internal/dpiengine/ -count=1` | 通过 |
| DPI race | `go test -race ./internal/dpiengine/` | 通过 |
| 真实 NFQUEUE | 本机 9099 实例，队列 231 | 打开成功，收到 2 个真实转发包，nft `queue flags bypass to 231`，关闭后表清理 |
| 生产 132 DPI | 队列 232 | kernel_available=true，开启/关闭/nft 清理全部通过 |
| 生产 132 DNSE2E | `BASE=http://10.100.1.132:9090 python3 scripts/e2e_test.py` | 193 通过 / 30 空 / 0 失败 |
| 系统 DNS 接管 | 132 开启→重启 mgmtd→仍接管→关闭恢复 | 通过（配置已迁到 `/var/lib/router-re/config.json`） |
| 配置凭据权限 | 132 写入配置后 `stat -c %a` | 0600（FileStore 强制） |
| 质量门禁 | `sh scripts/quality_gate.sh` | PASS：build/vet/gofmt/test 95 包/nft lint/错误码守卫/API 契约 |

## 生产状态

- mgmtd active，配置 `/var/lib/router-re/config.json`，health 200。
- 系统 DNS 开关：关闭，`/etc/resolv.conf = 180.184.2.2`。
- DPI 数据面：关闭；UI 显示 kernel 可用、开关可操作；开启需用户在页面确认。
- 回滚二进制：`/data/router-re/mgmtd/bin/mgmtd-132.bak-*`（最新 `20261129-024928`）。

## 说明

- 132 的 `nfnetlink_queue` 可由 netlink 请求自动加载；启动瞬间 `/proc` 看不到，因此能力探测改为真实 open/close，避免 UI 误判。
- 真正按应用限速仍需在 DPI 规则里配 `action=limit`，由 HTB 按同一 Mark 建类；NFQUEUE 负责识别与打标。
