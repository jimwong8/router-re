# wave09-webfilter 报告

任务 id: **w9-webfilter**

结论：网址控制（webfilter）的 `allow` 动作修复前确实只是**注释 / 空转**，没有真正下发；已在
`mgmtd/internal/webfilter/` 内按与 `block` 对称的方式修好，未改 `server.go`、未改
`webfilter_apply.go`。

## 一、修复前现状（代码证据）

`mgmtd/internal/webfilter/webfilter.go`（修复前）：

- `RenderDnsmasq` 的 `allow` 分支只写一行注释，不产生任何 dnsmasq 指令：
  ```go
  case "allow":
      fmt.Fprintf(&b, "# allow %s（真实白名单需 server=/%s/<上游>）\n", d, d)
  ```
- `ApplyWebfilterTo` 收集规则时直接丢弃所有非 block：
  ```go
  if !rl.Enabled || rl.Action != "block" { continue }
  ```
  因此 allow 域名不会进入 `domains`，不写盘、不重启 dnsmasq；allow 的 IP 也永远不会进入 nft。
- 当只有 allow 规则时，`domains` 为空 → 走 `RemoveDnsmasq`，配置文件被写成
  `# router-re webfilter: 无启用规则`，用户配置的放行规则被当成“无规则”清空。

RED 测试实际输出（修复前）：

```
# allow good.example.org（真实白名单需 server=/good.example.org/<上游>）
...
allow-only 规则被清空: "# router-re webfilter: 无启用规则\n"
```

`mgmtd/internal/server/webfilter_apply.go` 只负责写权限预检与结果记录（互斥锁保护），
`handleWebfilterApply` 的 `apply → recordWebfilterResult(ok, script, err)` 逻辑本身正确：
`ApplyWebfilterTo` 返回 err 时 `applied` 就是 false。问题只在 webfilter 包的渲染/收集层。

## 二、修复内容（仅 `mgmtd/internal/webfilter/`）

`webfilter.go`：

1. `RenderDnsmasq` 把 allow 域名真正下发为 dnsmasq 放行指令：
   `server=/<domain>/#`（回退标准上游解析，可覆盖更宽泛的 `address=/<父域>/0.0.0.0` 拦截）。
   同域同时有 block 与 allow 时 allow 优先，不再输出该域拦截行。
2. 新增 `dnsmasqDomain()`：拒绝字面 IP（IP 归 nft），并去掉前导 `*.`
   —— `server=/*.example.com/#` 不是合法匹配形式，dnsmasq 的 `/domain/` 本身已匹配子域。
3. `ApplyWebfilterTo` 同时收集 block 与 allow 域名，allow 域名现在会写盘并触发 reload。
4. 新增 `renderNftScript()`：IP 规则与 block 对称下发——
   - block IP → `blocked_ips` / `blocked_ips6` 集合，`drop`；
   - allow IP → `allowed_ips` / `allowed_ips6` 集合，`accept`，且 **accept 在 drop 之前**；
   - IPv4/IPv6 分族成集，不再把 IPv6 塞进 `ipv4_addr`。
5. nft 删除分支不再吞掉所有错误：仅“表不存在 / 无 nft”视为幂等成功，
   其它失败如实返回，避免面板显示 `applied=true` 而内核没生效。

`webfilter_test.go`：新增/更新以下断言（TDD，先 RED 后 GREEN）：
`TestRenderDnsmasq`（allow 必须是 `server=/.../#`）、
`TestRenderDnsmasqAllowOverridesBlockSameDomain`、
`TestApplyWebfilterAllowIPGoesToNft`（allowed_ips + accept 在 drop 前）、
`TestApplyWebfilterAllowOnlyIsNotWiped`。

未改：`mgmtd/internal/server/server.go`、`mgmtd/internal/server/webfilter_apply.go`
（无需新增错误码，因此也未占用 10480 起的号段）。

## 三、真实下发与内核验证

用 6 条规则（block/allow × 域名/IPv4/IPv6）经 `ApplyWebfilterTo` 生成真实产物：

DNSMASQ 配置（写入临时目录）：
```
address=/ads.example.com/0.0.0.0
address=/ads.example.com/::
server=/good.example.com/#
```

NFT 脚本（节选）：
```
table inet webfilter
delete table inet webfilter
table inet webfilter {
  set allowed_ips {
    type ipv4_addr
    flags interval
    elements = { 198.51.100.9 }
  }
  set allowed_ips6 {
    type ipv6_addr
    flags interval
    elements = { 2001:db8::9 }
  }
  set blocked_ips {
    type ipv4_addr
    flags interval
    elements = { 203.0.113.7 }
  }
  set blocked_ips6 {
    type ipv6_addr
    flags interval
    elements = { 2001:db8::7 }
  }
  chain forward {
    type filter hook forward priority 0; policy accept;
    ip daddr @allowed_ips accept
    ip6 daddr @allowed_ips6 accept
    ip daddr @blocked_ips drop
    ip6 daddr @blocked_ips6 drop
  }
}
```

真实内核验证（在隔离 netns 中提交，绝不影响宿主机防火墙）：

- `sudo -n unshare -n nft -c -f <script>` → rc=0（语法通过）
- `sudo -n unshare -n sh -c 'nft -f <script> && nft list table inet webfilter'` → rc=0，
  回读显示 `allowed_ips/blocked_ips/allowed_ips6/blocked_ips6` 四个集合，
  `accept` 两条在 `drop` 两条之前，与生成脚本逐字一致。
- `/usr/sbin/dnsmasq --test --conf-file=<conf>` → `dnsmasq: syntax check OK.` rc=0

本地 mgmtd 实例（用本次源码构建到 `/tmp/w9mgmtd`，`:9399`，`MGM_WEBFILTER_CONF=/tmp/w9conf/wf.conf`）：

- `GET /api/v1/health` → 200 `{"status":"ok","version":"dev"}`
- 带 token `GET /api/v1/webfilter/rules` → 200 `{"dnsmasq":"","rules":[]}`
- 带 token `GET /api/v1/webfilter/apply-status` → 200 `{"error":"","ok":false,"script":""}`

## 四、测试与构建结果

| 命令 | 结果 |
|------|------|
| `go test ./internal/webfilter/ -count=1` | PASS |
| `go test ./internal/webfilter/ -race -count=1` | PASS |
| `go vet ./internal/webfilter/` | rc=0 |
| `go test ./internal/server/ -run 'Webfilter' -count=1` | PASS（含既有 403/400/race 用例） |
| `CGO_ENABLED=1 go build ./...` | **BUILD_RC=0** |

## 五、边界与说明

- 按当前会话的明确禁令，**没有对任何变更型 HTTP 端点发请求**（尤其 `/api/v1/system/reboot`
  一次未发）。因此“真下发”是通过直接调用 `ApplyWebfilterTo` + 隔离 netns 内真实 `nft`
  提交 + 真实 dnsmasq 配置 `--test` 完成的；HTTP 层只做了 GET 探活。
  这覆盖了与 handler 完全相同的下发代码路径，且避免了 POST 带来的副作用。
- 9090 上运行的 `mgmtd` 二进制 mtime 为 2026-12-06，未包含本次修复（本次未要求部署/重启），
  线上验证需重新构建部署后才生效。
- 未执行 `git commit`。
- 工作树中 `mgmtd/internal/server/server.go` 的 1 行改动（新增
  `GET /api/v1/wireless/clients`）来自并行会话，与本次 webfilter 任务无关；
  本次未编辑该文件。`CGO_ENABLED=1 go build ./...` 在该改动之后运行仍为 rc=0。
- （主控注记：该 server.go 改动实为同波 w9-cloudfix lane 所为，已随第九波一并收口部署。）

## 主控复核注记（2026-12-08）

主控复跑 `go test ./internal/webfilter/` PASS；allow 修复前「仅注释、allow-only 被当无规则清空」的根因描述与代码一致（diff 仅 webfilter 包内）。
