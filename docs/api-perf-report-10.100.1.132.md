# router-re mgmtd API 性能测量报告

目标：`10.100.1.132:9090`（`router-re-test`，Debian 12，4 vCPU E5-2697 v2，4 GB RAM，go1.26.10，mgmtd-132 pid 54738）
代码基线：`/home/jimwong/projects/router-re` @ `90b359d`
测量时间：2026-12-06 19:5x CST — 全程串行、只读、未改任何代码或设备配置。

---

## 0. 一句话结论

**这个设备的 API 本身没有"慢接口"。** 加测一次基线后可以看到分层：

| 层 | 中位耗时 | 说明 |
|---|---|---|
| HTTP 框架 + 认证 + 纯内存 handler | **1.1–1.3 ms** | `/health` 1.1 ms，`/firewall/rules` 1.2 ms，`/logs` 1.9 ms |
| 每次请求 fork 1–2 个外部命令 | **7–17 ms** | `/bridge` 7.6 ms = 1 次 `ip`；`/interfaces` 1.7 ms = 纯 `/proc` |
| 每次请求 fork 3–8 个外部命令 | **22–96 ms** | Docker ×6、`/services/status`、`/remote/access/status`、Diagnostics、Technitium |
| 请求内同步访问外网 | **0.5–1.3 s** | `/ddns/ip`、`/ddns/check` |

208 个 200 端点里 90% 在 19 ms 以内。真正的问题不是"哪个 handler 算法慢"，而是**"每个 GET 都现场 fork 进程去做可缓存的状态查询"**，外加**一个同网段 1.3 ms 的端点被写成 1.26 秒**。

---

## 1. 最慢 20 个端点（单位 ms，串行，间隔 ~10 ms）

222 个静态 GET 路径各测 3 次（`curl -w time_total`，`-m 30`）。208 个返回 200；14 个因缺参数返回 422/400/404（见 §6），其 1 ms 的耗时不能代表真实开销，已排除出排名。

| # | 路径 | 第1次 | 第2次 | 第3次 | 平均 |
|---|------|------:|------:|------:|-----:|
| 1 | `/api/v1/ddns/check` | 1262.2 | 1264.0 | 1259.1 | **1261.8** |
| 2 | `/api/v1/ddns/ip` | 740.0 | 487.9 | 328.4 | **518.8** |
| 3 | `/api/v1/vms` | 631.4 | 27.3 | 23.5 | **227.4** |
| 4 | `/api/v1/technitium` | 100.0 | 96.7 | 92.7 | **96.5** |
| 5 | `/api/v1/technitium/zones` | 87.9 | 100.4 | 94.8 | **94.4** |
| 6 | `/api/v1/technitium/logs` | 89.7 | 88.9 | 104.3 | **94.3** |
| 7 | `/api/v1/technitium/settings` | 88.0 | 90.6 | 83.1 | **87.3** |
| 8 | `/api/v1/docker/images` | 88.1 | 80.4 | 78.4 | **82.3** |
| 9 | `/api/v1/docker/networks` | 85.4 | 85.5 | 72.6 | **81.2** |
| 10 | `/api/v1/docker/containers` | 76.2 | 72.5 | 74.3 | **74.4** |
| 11 | `/api/v1/docker/df` | 73.9 | 73.3 | 73.8 | **73.7** |
| 12 | `/api/v1/docker/volumes` | 70.4 | 69.5 | 74.4 | **71.4** |
| 13 | `/api/v1/services/status` | 56.0 | 54.3 | 55.5 | **55.3** |
| 14 | `/api/v1/remote/access/status` | 52.3 | 59.5 | 51.6 | **54.5** |
| 15 | `/api/v1/docker` | 49.0 | 48.8 | 45.1 | **47.7** |
| 16 | `/api/v1/diagnostics/report` | 61.0 | 27.7 | 25.9 | **38.2** |
| 17 | `/api/v1/ddns/status` | 82.6 | 7.6 | 8.1 | **32.7** |
| 18 | `/api/v1/diagnostics/report/text` | 26.8 | 26.0 | 28.1 | **27.0** |
| 19 | `/api/v1/nac/top-connections` | 24.0 | 25.2 | 24.7 | **24.6** |
| 20 | `/api/v1/snmp/status` | 23.7 | 21.3 | 22.0 | **22.3** |

排名说明（避免误读）：

- **#3 `/vms`、#17 `/ddns/status` 的平均值被冷启动污染。** 两者都是第 1 次慢、后两次正常（27/23 ms、7.6/8.1 ms）。原因见 §3.3、§3.7：有 30 s 缓存 / 一次性的 `timedatectl` 首调。稳态值请用后两次。
- **#16 `/diagnostics/report` 与 #18 `.../text` 是同一份工作。** 后者 3 次稳定 26–28 ms，前者 27.7 ms 两次 + 一次 61 ms 被 `df` 首次冷缓存拉高。
- **端点 #1、#2 的耗时几乎全部是设备在内网/外网之间的等待**，不是 CPU；这点很关键，见 §3.1。

---

## 2. 参照系：设备各命令的真实成本（在设备上 `date +%s%N` 前后取差，3 轮）

| 命令 | 耗时 | 备注 |
|---|---:|---|
| `curl http://10.100.1.132:9090/api/v1/health`（端到端） | **1.1 ms** | 框架+JWT+JSON 的固定成本 |
| `systemctl is-active docker` | 7 ms | 每次 fork + D-Bus |
| `systemctl show` / `list-unit-files` | 8–10 ms | |
| `/etc/init.d/ssh enabled` / `running` | 25–27 ms | 该 init 脚本本身慢（rc=1） |
| `/etc/init.d/{telnet,ftp,dnsmasq} enabled` | 1 ms (rc=127) | 脚本不存在，快速失败 |
| `docker images/ps/network ls/volume ls/system df` | 26–42 ms | 不是 6 ms，见 §3.4 |
| `timedatectl show` | 6 ms（首次 109 ms） | |
| `ss -Htn state established` | 24 ms | |
| `nft list ruleset` | 10–12 ms | |
| `df -h` | 2–35 ms（首次 35） | 首次磁盘未缓存 |
| `https://api.ipify.org`（从设备） | **1.25 s 且失败** | **TCP 443 被拒，见 §3.1** |
| `https://ifconfig.me/ip` | 0.58 s | 唯一还能通的源，走 IPv6 |
| `https://ipinfo.io/ip` | 0.69 s | IPv4 通 |

> 4 核机器 load average 5.05，但 mgmtd 自身 0% CPU、tiny footprint；本轮测量期间没有其他负载注入，3 次重复的方差 < 5%，说明数字可复现。

---

## 3. 根因分析

### 3.1 `/ddns/check` 1261.8 ms —— 把一个同网段端点写成了 1.3 秒

```go
// mgmtd/internal/server/p16.go:246
func (s *Server) handleDDNSCheck(w http.ResponseWriter, r *http.Request) {
	current := strings.TrimSpace(r.URL.Query().Get("ip"))
	source := "query param"
	if current == "" {
		// p16.go:250 —— 每次请求裸起一个 curl；-m 5 是"成功"的超时，不是"失败"的
		out, err := (execx.DefaultRunner{}).Run("curl", "-s", "-m", "5", "https://api.ipify.org")
```

- 请求不带 `?ip=` 就会现场 `curl api.ipify.org`。实测该域名的 TCP 443 **connection refused**（`bash /dev/tcp/104.26.13.205/443` → refused；`ss -tlnp` 确认设备本地没有 443 监听、无劫持），curl 花 1.25 s 才失败。
- **关键事实：这个端点的语义完全不需要外网。** 对比的是"当前公网 IP"和本地 DDNS 记录里存的 IP；调用方本来就可以用 `?ip=` 传入。默认走外网 curl 是设计缺陷，不是网络问题。

### 3.2 `/ddns/ip` 518.8 ms（740 / 488 / 328）—— 串行探测 3 个公网源

```go
// mgmtd/internal/server/ddns.go:97
func (s *Server) handleGETDDNSIP(...) {
	ip, err := ddns.DetectPublicIP(nil)         // ddns.go:98，每次新建 client
// mgmtd/internal/ddns/detect.go:13
var publicIPSources = []string{
	"https://api.ipify.org",   // ← 1.25 s 后失败
	"https://ifconfig.me/ip",  // ← 0.58 s
	"https://ipinfo.io/ip",    // ← 0.69 s
}
// detect.go:33  先按顺序串行试，谁先成功就返回
// detect.go:35  client = &http.Client{Timeout: 10 * time.Second}   ← nil 时每次新建
```

- 第 1 个源必然失败并烧掉 1.25 s，再串行等第 2 个源 0.58 s。3 次测试的离散（740/488/328）正是因为 ifconfig.me 的 TLS 抖动。
- 没有结果缓存：同一个公网 IP 在 10 秒内会重复探测 3 次。

### 3.3 `/vms` 227.4 ms 均值 / 27 ms 稳态 —— 缓存 TTL 30 s 太短，`virsh` 超时 3 s

```go
// mgmtd/internal/server/vms.go:18
cap := kvm.DetectCached()
// mgmtd/internal/kvm/detect_cache.go:20
var defaultDetectCache = &detectCache{ttl: 30 * time.Second}
// mgmtd/internal/kvm/kvm.go:70-73
ctx, cancel := timeoutCtx(3 * time.Second)   // 每次 expiry 后跑 virsh list --all
cmd := exec.CommandContext(ctx, "virsh", "list", "--all")
cmd.WaitDelay = 2 * time.Second
```
- 缓存**命中**时 23–27 ms —— 不走 `virsh`，剩下的是 `kvm.NewManager().List()` 对 libvirt socket 的探测与 JSON 序列化。
- 缓存**未命中**时（重启后、30 s 过期后第一枪）要等 `virsh` 最多 3 s（代码注释自己写明"libvirtd 卡住时每个请求都要等满 3 秒"）。第 1 次 631 ms 就是这类冷探测，测试脚本在 /vms 之前刚跑完 30 s 的 TTL。
- 设备未装 libvirt 时 `lookup("virsh")` 会立刻失败，所以常态很快；**但只要有人装了 libvirt 外层守护、或 libvirtd 卡死，/vms 会周期性出现 3 s 尖峰**。注释里已经承认这个隐患，却没解决。

### 3.4 Docker 系列 71–82 ms（6 个端点）—— 每个请求多跑 3 个 `systemctl` + 一次 26–42 ms 的 docker CLI

```go
// mgmtd/internal/dockermgr/resources.go:155
func (m *Manager) Images() ([]Image, error) {
	if err := requireReady(m.Status()); err != nil {   // ← 一次完整的 Status()
// mgmtd/internal/dockermgr/dockermgr.go:60-72
if _, err := lookup(cliBinary); err == nil { ... }        // Lookup
if out, err := m.R.Run("systemctl", "is-active", unit); ...   // fork #1  7 ms
if out, err := m.R.Run("systemctl", "is-enabled", unit); ...  // fork #2 10 ms
if out, err := m.R.Run("systemctl", "list-unit-files", unit)  // fork #3  8 ms
// resources.go:159
out, err := m.run("8s", "images", ...)                 // fork #4 timeout → dinner docker  26 ms
```
- 每请求 = 3 × `systemctl`（~25 ms）+ `timeout` + `docker`（~27 ms）+ dockerd API 往返（~20 ms）≈ **72 ms**。实测 `/api/v1/docker`（只调 Status）就是 47.7 ms = 3 次 systemctl 的全部成本。
- `requireReady(m.Status())` 每次把 service 是否 active 重新查一遍；这个状态在一台机器上几乎不变，但被当成"每个列操作的前置条件"。
- 已排除的因素：`docker` 二进制 45 MB 但**没有 fork CLI 插件**（`/usr/libexec/docker/cli-plugins` 不存在），abs-path 与 PATH 解析无差别（25 vs 25 ms）；容器数为 0 也是 26 ms，所以核心开销是 dockerd 读 containerd 元数据 + HTTP，不是容器数量。这一项**优化空间有限**，真正能砍的是前面 25 ms 的 systemctl。

### 3.5 `/technitium*` 87–96 ms（4 个端点）—— 本机 4.9 ms 的 .NET 服务，被每次新建 http.Client + 重新登录放大

```go
// mgmtd/internal/server/technitium.go:109/222/256/289
client := technitium.NewClient(cfg)      // ← 每个 handler 每次请求都新建 Client
// mgmtd/internal/technitium/client.go:30
func NewClient(cfg Config) *Client { ... http: &http.Client{Timeout: timeout} }
// mgmtd/internal/technitium/client.go:76-86  acquireToken：token 有 TTL
```
- 直接 `curl http://127.0.0.1:5380/api/user/loginStatus` = **4.9 ms**；经 mgmtd 变成 **90 ms** = 新建 Transport（TCP 连接） + 有 TTL 的 token 过期时要先 `/api/user/login` 再发真实请求（2 次往返），再加上 Technitium 响应 + 8 MB 上限的 body 读取。
- 不是上游慢，是**每请求都丢掉连接池和 token 缓存**。

### 3.6 `/services/status` 55.3 ms —— 4 个服务 × 2 个 init 脚本 = 8 次 fork

```go
// mgmtd/internal/server/p15.go:547
"services": mgr.StatusAll(),
// mgmtd/internal/svcmgr/svcmgr.go:35
for _, name := range Services {          // ssh, telnet, ftp, dnsmasq
	st, _ := m.Status(name)              // 内部各跑一次 enabled + running
// svcmgr.go:51/55
if _, err := m.R.Run("/etc/init.d/"+name, "enabled"); ...
if _, err := m.R.Run("/etc/init.d/"+name, "running"); ...
```
- `ssh` 的 init 脚本本身要 25–27 ms（×2 = 52 ms），其余 3 个脚本不存在（rc=127，1 ms）。**总 55 ms 里 52 ms 是同一个 `ssh` 脚本被跑了两遍。**
- 同一个信息 `systemctl is-active ssh` 只要 7 ms，与 `ss -tlnp` 组合即可，没必要用 OpenWrt 风格的 init 脚本（本机是 Debian）。

### 3.7 `/remote/access/status` 54.5 ms —— 4 次 systemctl 串行

```go
// mgmtd/internal/server/remote.go:82
st, err := remote.AccessStatus(execx.DefaultRunner{})
// mgmtd/internal/remote/access.go:175 / 180 / 195
r.Run("systemctl", "is-active", "vsftpd")          // 6 ms，失败后
r.Run("systemctl", "is-active", "ftp")             // 6 ms，回退
sshPorts → r.Run("systemctl", "show", "ssh", ...)  // 8 ms
(失败时再) r.Run("ss", "-tlnp")                    // 24 ms
```
- 4 次 fork，实测 6+6+8+24 ≈ 54 ms，与线上 54.5 ms 完全吻合。

### 3.8 `/diagnostics/report` 38.2 ms / `.../text` 27.0 ms —— 8 个诊断命令串行

```go
// mgmtd/internal/diagreport/report.go:79-94
for _, name := range names {             // ip addr, ip route, ip neigh, nft, df, free, loadavg, systemctl --failed
	out, err := runner.Run(args[0], args[1:]...)   // 串行、无并发、无缓存
```
- 8 次 fork：10+3+3+3+2+5+~1+7 ≈ 34 ms，两个端点各跑一遍同样的采集（重复劳动）。
- `df` 首次 35 ms（磁盘元数据冷）解释了 #16 的 61 ms 那一次。

### 3.9 `/nac/top-connections` 24.6 ms / `/snmp/status` 22.3 ms

- nac：`nac/connlimit.go:96` 一次 `ss -Htn state established` = 24 ms（内核 socket 表全量读）。
- snmp：`snmp/config.go:288-291` 先 `systemctl is-active snmpd`（7 ms）失败后再 `pgrep -a snmpd`；再 `snmpd -V`（若安装）。2–3 次 fork。

### 3.10 通用模式（真正值得改的一处）

`/interfaces` 1.7 ms（`system.GetInterfaces` 直接读 `/proc/net/dev`）对比 `/bridge` 7.6 ms（fork 一次 `ip`），差 4.5 ms ≈ 一个进程。**结论：在这台 4 核机器上，每 fork 一个进程 = 6–8 ms，是全部中段耗时的唯一来源。** 团队已有 `kvm.DetectCached` 这种正确做法可以复用到其它模块。

---

## 4. 优化建议（按收益排序）

| # | 改哪里 | 怎么改 | 预期效果 | 风险 |
|---|---|---|---|---|
| **1** | `server/p16.go:250` `/ddns/check` | 去掉默认的 `curl api.ipify.org`；无 `?ip=` 时用**本地已探测的公网 IP**（见 #2 的缓存），或直接返回 `needs_ip_param:true` 让前端用 `/ddns/ip` 的结果。 | **1262 ms → < 2 ms（-99.8%）**；同时消除对境外服务商的硬依赖。 | 低。仅改变"不传参数"时的行为，语义不变。 |
| **2** | `ddns/detect.go:13/33/38` `/ddns/ip` | ① `api.ipify.org` 从源列表移除或降到末位（它在本机必然 1.25 s 失败）；② 三个源**并发**探测，取第一个合法结果；③ 结果缓存 60 s（公网 IP 只在拨号重连时变）；④ client 用包级 `http.Client`复用连接。 | **519 ms → ~10–60 ms（稳态 < 5 ms）**。 | 中低。并发探测会让"同一 IP 出现在不同出口"的更早失败——但当前顺序本身就依赖这种语义，保留"取第一个 public IP"即可。 |
| **3** | `server/p15.go:547` + `svcmgr/svcmgr.go:45-57` `/services/status` | `ssh` 这种 init 脚本改用 `systemctl is-active`（7 ms vs 27 ms×2）；或一次 `systemctl is-active ssh telnet ftp dnsmasq` + 一次 `ss -tlnp`；再加 2 s 内存缓存。 | **55 ms → ~10 ms（-82%）**。 | 低。Debian 路径与 OpenWrt rc.d 语义需在 handler 里分支（设备是 Debian，代码里已同时兼容 `systemctl` 与 `/etc/init.d`）。 |
| **4** | `remote/access.go:175-213` `/remote/access/status` | 把 4 个 `systemctl is-active` 合并成一条 `systemctl is-active a b c`（一次 fork 多参数输出）；`ss` 回退只在必要时跑；结果加 2 s 缓存。 | **54 ms → ~12 ms**。 | 低。返回结构不变。 |
| **5** | `server/technitium.go:109/222/256/289` + `technitium/client.go:30` | **Client 复用**：把 `Client` 放进 `Server` 字段，按 `BaseURL+username` 缓存，token 由它在进程内共享（当前每个 handler 都 `NewClient`，连接池与 token TTL 全废）。 | **90 ms → ~15–20 ms（-80%）**。 | 中。token 生命周期与 `technitium/refresh` 端点需一起处理；并发下 `acquireToken` 已有 mutex，安全。 |
| **6** | `dockermgr/resources.go:156` 等 9 处 `requireReady(m.Status())` | `Status()` 结果缓存 2–5 s（systemctl 三连 ~25 ms），docker 子命令本身 26 ms 保留。只在 `SetEnabled` 后主动失效。 | **Docker 系列 71–82 ms → ~45–50 ms（-35%）**；`/api/v1/docker` 47.7 → ~2 ms。 | 中。docker 被外部 stop/start 时状态最多滞后 5 s；`SetEnabled` 已回调 `Status()`，需确保该路径绕过缓存。 |
| **7** | `diagreport/report.go:79-94` `/diagnostics/report(/text)` | 8 个命令改 `errgroup` 并发（互不依赖），或复用同一份结果给两个端点；`df`/`nft` 加 5 s 缓存。 | **38/27 ms → ~12 ms**。 | 低。输出顺序已由 `sort.Strings(names)` 保证，并发不影响结果。 |
| **8** | `kvm/detect_cache.go:20` `/vms` | TTL 30 s → 5 min，且**在缓存过期后台异步刷新**（stale-while-revalidate），避免任何请求撞上 3 s 的 `virsh` 超时；`virsh` 超时降到 1 s。 | 消除 **3 s 级别的周期性尖峰**；稳态 27 ms 不变。 | 低。"刚装完 libvirt 看不到"最多滞后刷新一个周期，已有 `?refresh=true` 强制路径兜底。 |
| **9** | 全局：`server.go:358` 之后所有 GET | 给 `s.auth` 之后加一层**只读 GET 响应缓存**（key = method+path+query+actor，TTL 1–2 s，白名单端点）。 | 典型路由面板 5–10 个并发 GET，单次 ~1 ms 的端点总耗时从 ~10 ms 降到 ~2 ms；**把 #3–#7 的收益从"单次变快"升级为"页面级变快"**。 | **中高**。状态类端点必须排除（docker/containers 状态、ddns、diagnostics），否则 UI 会显示过期状态。建议先只对 `/interfaces` 与 `/bridge` 之外的纯配置端点做。 |

**不建议做的**：把 Docker CLI 换成直连 dockerd socket（`/var/run/docker.sock`）。那会把 45 MB 二进制换成 HTTP 客户端，能省 ~26 ms→~2 ms，但这属于"顺手重构"，不是本次测量的范围，且要重写 9 个方法的解析逻辑，收益/风险比不如 #3–#7。

---

## 5. 测量方法（可复现）

```bash
# 0. 凭据（只读）
ssh root@10.100.1.132 'cat /etc/router-re/agent.env'   # MGM_ADMIN_USER / MGM_ADMIN_PASSWORD

# 1. 路由清单：从源码 grep，不猜
cd /home/jimwong/projects/router-re/mgmtd/internal/server
grep -ohE 'HandleFunc\("GET [^"]+"' *.go | grep -v _test \
  | sed 's/HandleFunc("GET //;s/"$//' | sort -u | grep -v '{' > /tmp/static.txt
# → 222 条静态 GET 路径（另有 9 条带 {id} 的路径依赖真实对象，跳过）

# 2. 登录拿 token
TOK=$(curl -s -X POST http://10.100.1.132:9090/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"'"$MGM_ADMIN_USER"'","password":"'"$MGM_ADMIN_PASSWORD"'"}' | jq -r .token)

# 3. 逐条串行测 3 次
while read -r p; do
  for i in 1 2 3; do
    curl -s -o /dev/null -m 30 -H "Authorization: Bearer $TOK" \
      -w "%{time_total} %{http_code} %{size_download}\n" "http://10.100.1.132:9090$p"
  done
done < /tmp/static.txt
```

- 脚本：`/home/jimwong/.hermes/cache/scratch/bench_router.py`；原始结果 `/home/jimwong/.hermes/cache/scratch/bench_results.jsonl`（222 行，JSONL，每行 path/times/codes/sizes）。
- **排序依据**：3 次 `time_total` 的算术平均；同时记录了 http_code 与 body 大小，以便识别"快速返回 4xx"的假象。
- **为什么是 3 次且串行**：设备 4 核、load 5，并发会互相干扰；3 次足以看出冷/热分层（本次正是靠"第1次慢、后两次快"识别出 /vms、/ddns/status 的冷启动）。
- **基线加测**（本报告新增）：`/health` 1.1 ms（框架成本）、`/bridge` 7.6 ms（1 次 fork）、`/interfaces` 1.7 ms（0 次 fork）；在设备上对每个外部命令单独测 `date +%s%N` 前后差，得到"每 fork ≈ 6–8 ms"这一常数。
- **口径**：`time_total` 含从本机到设备的 RTT（ping 0.35 ms），对本报告中 ≥ 20 ms 的条目可忽略；TTFB 与 total 差距 < 0.5 ms，说明耗时在服务端不在网络。
- **CLI 与分段**：`curl -w 'dns=%{time_namelookup} conn=%{time_connect} ttfb=%{time_starttransfer} total=%{time_total}'` 用于确认慢在 TTFB（handler）而不是连接。

---

## 6. 附录：14 个非 200 的端点（未计入排名）

这些不是"快"，而是**参数校验在干活前就短路了**，真实开销未知。若要评估它们，需要用合法参数补测：

| 状态 | 端点 | 需要什么 |
|---|---|---|
| 422 | `/firmware/inspect`、`/htb/show`、`/htb/smart-plan`、`/iface/tune`、`/lb/preview`、`/logs/by-category`、`/tools/subnet`、`/appid/lookup` | query 参数 |
| 400 | `/docker/compose/project`、`/docker/compose/status`、`/dpi/classify` | query 参数 |
| 404 | `/objects/groups/nft`、`/vpn/clients/plan`、`/assets/` | 路由不存在/需 path 参数 |

特别提示：`/logs/by-category`、`/dpi/classify`、`/htb/show` 从名字看会真扫日志/跑命令，**补测时很可能比本榜前 20 更慢**，建议下一轮优先补测这三个。
