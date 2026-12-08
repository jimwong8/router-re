# w15-iptv-relay-real — IPTV 中继真实数据面验证（本地 UDP 发送端）

任务 id：w15-iptv-relay-real
结论：**数据面已用真实 UDP 数据报端到端跑通并做到字节级一致**。两条编码路径（裸 MPEG-TS / RTP 封装）各跑一轮，收发字节数、包数、内容 hash 全部对齐；阻断点不存在。仓库级 `go build ./...` 当前 rc=1，但失败点全部来自**其他 lane 正在编辑的 `internal/server` 文件**（详见 §6），与本 lane 改动无关；本 lane 触及的包 `go build`/`go vet`/`go test` 全绿。

## 1. 数据面路径（以代码为准，非猜测）

| 环节 | 位置 | 行为 |
|---|---|---|
| 路由注册 | `internal/server/server.go:296` → `s.iptv()`；实现 `internal/server/p_iptv.go:23-26` | `GET /api/v1/iptv/config`、`POST .../config`、`GET .../status`（均 auth）、`GET /api/v1/iptv/stream/{name}`（无 auth，配置了 stream_token 才校验 `?token=`） |
| 订阅 | `internal/iptv/relay.go:69 Subscribe()` → `128 startLocked()` | 第一个观众到来才 `net.ListenMulticastUDP("udp", iface, addr)` 加入组播；`SetReadBuffer(4MB)` |
| 收流 | `relay.go:161 pump()` | `ReadFromUDP` → `stripRTP` → 每订阅者 `chan []byte`（缓冲 64，满了丢包并计 dropped） |
| 剥离 | `iptv.go:130 stripRTP()` | `pkt[0]==0x47` 视为裸 TS 原样转发；`pkt[0]>>6==2` 视为 RTP，剥掉 12B 固定头 + CSRC + 扩展头 |
| 出流 | `p_iptv.go:handleIptvStream` | 每个数据报单独 `w.Write` + `Flush`，`Content-Type: video/mp2t` |

要点（决定验证方式的硬约束）：**只支持组播组**——`Channel.Validate()` 明确拒绝非组播地址（`iptv.go:85`），不存在 `udp://` 单播源分支。所以发送端必须发到组播组，由 mgmtd 加入该组接收。

## 2. 环境偏差与处置（如实记录）

- 任务书写“在 eth0 上组播发送”，但本机**没有 eth0**：实际网卡是 `ens18`（`10.100.1.18/16`，flags 含 MULTICAST）。改用 `ens18` 作为组播收发接口，写入通道配置 `iface: "ens18"`。
- 全程未做任何 `ip addr` / `ip neigh` 变更操作（仅只读 `ip -o addr show` 用于确认网卡名），未碰 lo。
- 临时实例：`MGM_ADDR=127.0.0.1:9432`（生产 9090 全程未访问），独立二进制 + mktemp 配置/用户/插件/任务/审计文件，退出后 kill + 删除临时目录（已核查端口 9432 返回 `000`、无残留进程、临时目录 0 个）。

## 3. 第 1 轮：裸 MPEG-TS（0x47 同步字节，无 RTP 头）

配置：`{"listen":"127.0.0.1:9432","idle_timeout_sec":30,"channels":[{"name":"smoke","group":"239.255.42.42:12345","iface":"ens18","enabled":true}]}` → POST 返回 `{"ok":true,...}`。
发送端（python 标准库 `socket`，`IP_MULTICAST_IF=10.100.1.18`、TTL=1、LOOP=1）：200 个数据报，每报 376B = 2×188B TS，每个 TS 包 `[0]=0x47`、`[1:3]=序号`、其余字节为可预测图案。

| 项 | 值 |
|---|---|
| 发送 | `datagrams=200 wire_bytes=75200 payload_bytes=75200` |
| curl 读 stream 端点 | `HTTP 200 bytes=75200`（与 payload 完全相同） |
| 中继统计（订阅期间 → 发送后） | `running:false→true`、`clients:0→1`、`packets:0→200`、`bytes:0→75200`、`dropped:0` |
| 逐包校验 | `parsed_dgrams=200 valid=200 invalid=0`，`seq_range=[0,199]`，`distinct=200`，`missing_in_range=0`，`contiguous_from_0=True` |
| 字节比对 | recv `sha256=e9ba8e8d7cfcb821949f81073f676b21100c613ec743f2787508bd4aa4afa1e6`，本地重建的期望流同 hash，`cmp` → **BYTE_IDENTICAL=yes** |

## 4. 第 2 轮：RTP 封装（真实 IPTV 常见形态，验证剥头）

同一通道、同一实例（未重启）。发送 100 个数据报：12B RTP 头（`0x80,0x21`，SSRC=0xDEADBEEF）+ 7×188B TS（1316B payload），线包 1328B。

| 项 | 值 |
|---|---|
| 发送 | `datagrams=100 wire_bytes=132800 payload_bytes=131600` |
| curl 读 stream 端点 | `HTTP 200 bytes=131600`（**恰好是剥头后的 payload**，不是 132800） |
| 中继统计 | `packets:200→300`、`bytes:75200→206800`（= 75200+131600）、`dropped:0` |
| 首字节 | `0x47`（RTP 头已剥离，`rtp_header_stripped=True`） |
| 逐包校验 | `dgrams=100 invalid_checks=0`，`seq_range=[0,99]`，`distinct=100`，`contiguous_from_0=True`；recv `sha256=b52e35ce712865c9edd3bd93c568da2622b35c307eeee3208c2a12fcc77cb77d` |

补充断言：`GET /api/v1/iptv/stream/nope`（未配置的通道）→ **404**，符合 handler 语义。

## 5. 新增单测（`internal/iptv/relay_dataplane_test.go`）

组播加入依赖环境（lo 无 MULTICAST 标志，容器/CI 里常失败），所以单测不打组播，而是直接驱动 `pump` 这个真实接收循环——它只依赖 `*net.UDPConn.ReadFromUDP`，用 127.0.0.1 单播喂同一个循环即可覆盖“收包→stripRTP→扇出→统计”整段逻辑：

- `TestRelayPumpFansOutDatagrams`：两个订阅者各收到裸 TS 与 RTP 两个包且内容完全一致；垃圾包**不**转发、**不**计入 `packets`；`packets=2`、`bytes=2×1316`、`dropped=0`、`clients=2`。
- `TestRelayStopClosesSubscribers`：`Stop()` 关闭订阅者通道且 `Stats().Running=false, Clients=0`。
- `TestRelayUnsubscribeDropsViewer`：退订只摘自己，另一订阅者仍可收包，`clients=1`。

结果：
```
CGO_ENABLED=1 go build ./internal/iptv/   → rc=0
CGO_ENABLED=1 go vet   ./internal/iptv/   → rc=0
CGO_ENABLED=1 go test  ./internal/iptv/ -count=1
  --- PASS: TestStripRTP (5 subtests)
  --- PASS: TestChannelValidate
  --- PASS: TestConfigValidate
  --- PASS: TestManagerReloadAndStats
  --- PASS: TestRelayPumpFansOutDatagrams (0.20s)
  --- PASS: TestRelayStopClosesSubscribers
  --- PASS: TestRelayUnsubscribeDropsViewer
  ok  github.com/jimwong/router-re/mgmtd/internal/iptv  0.214s
```
（写测试时踩到自己的坑并已修：最初用 `<-b` 判断“通道没被误关”，对未关闭的空通道会永久阻塞，导致 90s 超时 panic；改为非阻塞 select + 实际投递一个包。）

## 6. 仓库级 `go build ./...` 状态（阻断点如实记录，非本 lane 引入）

当前 `cd mgmtd && CGO_ENABLED=1 go build ./...` **rc=1**，错误全部是 `internal/server` 里注册了但尚无实现的 handler
（08:38 首轮还包含 `p9.go` 的 `filepath` 未导入与 `gsanitizeErrDetail` 未定义，08:45 复跑时这两处已被对应 lane 修掉，说明确实在并发收口中）：

```
internal/server/server.go:663:90: s.handleAuthSmsVerify undefined
internal/server/server.go:717/718/719: s.handleDiagnosticsPing/Traceroute/Portprobe undefined
internal/server/server.go:739/741: s.handleLinkCheckTargets/Probe undefined
internal/server/server.go:782:98: s.handleNotifySmtpPreview undefined
```

判据：
- `grep -rn "func (s \*Server) handleAuthSmsVerify|handleDiagnosticsPing|handleLinkCheckTargets" internal/` → **0 命中**，即这些 handler 尚未被对应 lane 写出来；
- `server.go` 的 mtime 在我开始之后被其他进程改过（08:31:10），`git status` 有 20+ 个 `internal/server/*` 文件同时处于 M；
- 本 lane 在仓库里只新增了 `internal/iptv/relay_dataplane_test.go`（`git status` 唯一相关条目），未改 `server.go`、未改任何注册行。

→ 该失败在并发 lane 收口后应自行消失；本 lane 不越权修改他人文件（也未 commit）。收口时复跑一次 `CGO_ENABLED=1 go build ./...` 即可确认。

### 6.1 收口复跑（已验证）

wave15 全部 lane 合并进 `2d6bfc0` 后复跑：

```
CGO_ENABLED=1 go build ./...   → rc=0
CGO_ENABLED=1 go vet   ./...   → rc=0
CGO_ENABLED=1 go test  ./... -count=1 → rc=0（全部包 ok，internal/server 183s）
```

上面 §6 列出的 6 个 undefined handler 已由对应 lane 补齐，阻断点消失。本条 lane 的 `internal/iptv` 数据面结论保持有效。


## 7. 清理

- 临时实例（pid 3595103）SIGTERM→等待→SIGKILL，`curl 127.0.0.1:9432/api/v1/health` → `000`；
- `pgrep -af "w15-iptv/mgmtd|send_ts.py"` → 无残留；
- `rm -rf` 临时目录后 `ls` → 0 个；
- 发送端 socket 每轮结束即 `close()`，组播组成员关系随 mgmtd 退出释放。
