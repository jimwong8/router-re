# w14-release-check — 发布就绪只读核查 + CHANGELOG 补建

任务 id: `w14-release-check`
日期: 2026-12-08
性质: 只读核查（未改任何代码、未 git commit / tag）。

## 一、版本现状

| 项 | 现状 | 证据 |
|---|---|---|
| git tag | **0 个**（仓库自 2026-10-27 首个提交起从未打 tag） | `git tag -l \| wc -l` → 0 |
| 提交总数 | 380 | `git rev-list --count HEAD` |
| 时间跨度 | 2026-10-27 ~ 2026-12-08 | `git log --reverse` / `-1` |
| 前端版本 | `0.1.0` | `web/package.json:3` |
| 后端版本 | 编译期注入，默认 `"dev"` | `cmd/mgmtd/main.go:15 var Version = "dev"`；`-ldflags "-X main.Version=x.y.z"` |
| 版本端点 | **无独立 `/version`**；`GET /api/v1/health` 返回 `{"status":"ok","version":v}`（空则 `dev`），无鉴权 | `internal/server/server.go:361-367` |
| 其它 version 出现 | 均为子系统版本（插件 / appid 库 / easytier / tailscale / 发布包），非产品版本 | `plugins.go`、`appid`、`easytier` 等 |

版本约定结论：项目此前没有 tag 约定（0 tag），前端锁在 0.1.0，二进制靠 ldflags 注入。
发布前需要主控显式给出 `main.Version`，否则 `/api/v1/health` 只会报 `dev`。

## 二、CHANGELOG 处置

- 已存在 **`docs/CHANGELOG-20261029.md`**（48 行，2026-10-29 首发批次 + 2026-12-07 终审补录，
  p99–p124 共 26 批明细）。**按"已有则不改"的原意，未改动该文件**。
- 缺少标准入口 **`CHANGELOG.md`**，已新建 **`docs/CHANGELOG.md`**（Keep a Changelog 格式）：
  - `[Unreleased]`：wave09–wave13（2026-12-08）、第七波 IPv6 模糊/告警/备份真恢复
    （2026-12-07~08）、iKuai 导入与契约修正（12-07）、端口分组/DNS 代理（12-06）、
    云控制台与 agent 独立账号（12-05）——**波次级条目 + 日期**，不逐条罗列 commit。
  - `[0.1.0]`（2026-10-27 ~ 2026-12-06，注明"内部开发版，未打 tag"）：骨架/鉴权/UCI/
    防火墙、p99–p124 26 批功能、质量项（错误码去重、168 用例模糊测试、文档收口），
    并指向 `docs/CHANGELOG-20261029.md` 与 `docs/api-reference.md` 作为明细。
  - 文末记录版本约定（package.json 0.1.0 / ldflags 注入 / health 暴露）。
- 归纳依据：`git log --date=short`（380 条）按波次与日期聚类，未虚构功能条目；
  条目均可回指到对应 `docs/wave*.md` 或提交主题。

## 三、建议的下一个版本号与标签名

- **建议版本**：`0.2.0`
- **建议标签**：`v0.2.0`（annotated，如 `git tag -a v0.2.0 -m "router-re 0.2.0: coverage clean-up closeout"`）
- 理由：0.1.0 是整个 380 提交开发期的内部版本，从未打 tag；本次是覆盖清零 +
  双入口核查的收尾，功能有新增（Portal 卡密、AC 设备 token、Mesh/扫描页）
  也有不兼容的语义修正（鉴权/备份恢复行为变化），按 SemVer 取 **0.2.0** 而非 0.1.1。
- 发布时需同步：`web/package.json` → `0.2.0`；构建加
  `-ldflags "-X main.Version=0.2.0"`；`docs/CHANGELOG.md` 把 `[Unreleased]`
  改名为 `[0.2.0] - 2026-12-08`。以上三项均**未执行**（按约束禁止 tag/commit，
  版本号也不由本 lane 擅自改）。

## 四、验证与限制

- `CGO_ENABLED=1 go build ./...` → **rc=0**（无代码改动，确认基线可发布构建）。
- `mgmtd/internal/server/server.go` 未改动（`git status` 无该文件变更）。
- 审计期 `127.0.0.1:9090` **没有监听**（`ss -lntp | grep 9090` 为空、`pgrep -f mgmtd`
  无进程），因此无法对运行态做 `GET /api/v1/health` 复核；版本端点行为取自 handler 源码。
  只做了只读检查，未启动/重启任何服务。
- 未执行 git tag / git commit。
