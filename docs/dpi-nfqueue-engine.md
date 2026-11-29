# DPI NFQUEUE 数据面

## 结论

DPI 不再只停留在用户态流表。新增 `internal/dpiengine` 作为 NFQUEUE 消费者：内核把转发包送进队列 → 用户态 `dpi.ClassifyFlow` 识别应用 → 按 `dpi/marks` 规则给包打 fwmark 或显式 drop → 立即给内核 verdict。默认关闭，内核/容器不支持时明确禁用，绝不下发会断网的 queue 规则。

## API

- `GET /api/v1/dpi/engine/status`
  - 返回 `config`、`status`（running/queue_num/packets/marked/dropped/errors/last_error/marks）、`kernel_available`。
- `POST /api/v1/dpi/engine`
  - body：`{"enabled":true,"queue_num":200,"max_queue_len":1024,"confirm":true}`
  - `confirm=true` 必填；错误码：
    - 10601 body 非法
    - 10602 缺少 confirm
    - 10603 参数越界（queue 1-65535，长度 1-65535）
    - 10604 服务未初始化
    - 10605 配置保存失败
    - 10606 nft 规则下发失败
    - 10607 内核队列打开失败（通常是缺 `nfnetlink_queue` 或 `CAP_NET_ADMIN`）
- 应用 → mark 映射来自已有的 `POST /api/v1/dpi/marks` 持久化的规则；开启/重下发时会热加载。

## 内核规则

下发内容（`dpiflow.RenderNfqueueRule`）：

```
table inet router_nfq {
    chain classify {
        type filter hook forward priority filter; policy accept;
        queue num 200 bypass
    }
}
```

- `bypass` 是硬性要求：用户态进程挂掉/退出时内核直接放行，避免整机断网。
- 关闭时先删 `router_nfq` 表，再停消费者；启动时若配置为关闭，也会清理崩溃残留的 queue 规则。
- 启动恢复失败（内核不支持/打开失败）不会留下 queue 规则，服务照常启动。

## 安全行为

- 任何解析/分类/回写失败都 `accept`，并累计 `errors`/`last_error`。
- hook 内 panic 会被 recover，仍然给内核 `accept`。
- 未知应用不 drop、不打标。
- 只有规则显式 `action=drop` 才 drop；`mark`/`limit` 只设 fwmark，真正限速仍由 tc/HTB 按 mark 执行。
- 默认配置：关闭、队列 200、队列长度 1024。

## 验证

单元测试（假队列）：

```bash
cd mgmtd
CGO_ENABLED=1 go test ./internal/dpiengine/ ./internal/server/ -run 'DPIEngine|DetectedApp|UnknownAlways|ExplicitDrop|ClassifyError|PanicAccepts|OpenFailure|ValidateQueue' -count=1
```

真实内核队列（需要 root + `nfnetlink_queue`）：

```bash
sudo modprobe nfnetlink_queue
cd mgmtd
sudo env MGM_TEST_NFQUEUE=1 HOME=$HOME PATH=$PATH $(which go) test ./internal/dpiengine/ -run TestOpenRealQueue -count=1 -v
```

真实 9099 实例验收（本机已通过）：

- GET status：`kernel_available=true`
- POST enable queue 231：返回 nft `queue flags bypass to 231`
- 实际收到 2 个转发包，engine 正常 accept
- POST disable：`router_nfq` 表被删除，消费者停止

## 环境边界

- LXC/容器能否用取决于宿主内核是否提供 `nfnetlink_queue`。132 的宿主内核 6.8.12-9-pve 没有该模块，接口会返回 `kernel_available=false`，UI 开关置灰；这是预期行为，不是功能故障。
- 真正部署到路由器/有该模块的宿主后，GET status 会变为 true，开关才可用。
- 本模块只负责“识别 + 打标/显式丢弃”；按应用限速仍需在 DPI 规则里配置 `action=limit` 并由 HTB 按同一 Mark 建类。
