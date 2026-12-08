# w15-voucher-live — Portal 卡密认证全链活体（eth0 别名 IP）

任务 id：`w15-voucher-live`
结论：**链路打通并已完整清理**；同时实测出 4 个与设计预期不符的真实行为（第 6 节）。
未改任何代码，无 git commit。

## 1. 环境偏差（先说明，不隐瞒）

任务书写的是 `eth0`。本机（10.100.1.18，VM）**没有 eth0**：

```
$ ip -br -4 addr
ens18            UP   10.100.1.18/16
tailscale0       UNKNOWN 100.111.28.64/32
wg1              UNKNOWN 10.200.0.80/24
...
```

物理网卡是 `ens18`（10.100.1.18/16，默认路由 `default via 10.100.1.110 dev ens18`）。
按任务意图（同一 LAN 网段内的别名 IP + 静态邻居条目）在 **ens18** 上执行，操作内容一致；
**全程未触碰 lo**，未改默认路由，未动任何其他接口。

## 2. 步骤 1：别名 IP + 静态邻居

```
$ ping -c1 -W1 10.100.1.250        # 先确认空闲（无应答）
$ sudo ip addr add 10.100.1.250/32 dev ens18
$ sudo ip neigh replace 10.100.1.250 lladdr 02:00:00:00:99:01 nud permanent dev ens18
```

验证：

```
    inet 10.100.1.18/16 brd 10.100.255.255 scope global noprefixroute ens18
    inet 10.100.1.250/32 scope global ens18
10.100.1.250 dev ens18 lladdr 02:00:00:00:99:01 PERMANENT
local 10.100.1.250 dev lo table local src 10.100.1.250 uid 1000
```

`ip route get` 显示本地路由的 `src 10.100.1.250`，因此从本机连该地址时
`RemoteAddr` 就是 `10.100.1.250` —— 正好命中我们注入的邻居条目，portal 的
`macOfIP()` 才能反查出 `02:00:00:00:99:01`。

## 3. 步骤 2：临时实例

```
CGO_ENABLED=1 go build ./...        # rc=0
CGO_ENABLED=1 go build -o /tmp/w15/mgmtd ./cmd/mgmtd
sudo env MGM_ADDR=:9437 \
         MGM_CONFIG_FILE=/tmp/w15/config.json \
         MGM_USER_FILE=/tmp/w15/users.json \
         MGM_AUDIT_LOG=/tmp/w15/audit.jsonl \
         MGM_SESSION_SECRET=<临时> MGM_ADMIN_PASSWORD=admin123 \
         MGM_ALLOW_EPHEMERAL_STORE=1 /tmp/w15/mgmtd
```

- 管理口 `:9437`，配置/账号/审计全部指向 `/tmp/w15`（不碰 `/var/lib/router-re`）。
- `GET /api/v1/health` → `{"status":"ok","version":"dev"}`。
- 登录 `POST /api/v1/auth/login` admin/admin123 → 拿到 Bearer token（157 字节）。
- `POST /api/v1/portal/config {"enabled":true,"portal_port":18091,"auth_method":"voucher","default_minutes":30}`
  → `{"applied":true,...,"portal_port":18091,"auth_method":"voucher"}`；`ss -ltn` 确认 `*:18091` 在听。
- 生成卡密 `POST /api/v1/voucher/generate {"count":1,"code_len":10,"minutes":30,...}`
  → `2K3ZXS5LMU` / `MWP22B8UT5`（明文只此一次）。

## 4. 步骤 3：四种凭据的真实响应

> 第一次跑时 4 种全部回 **401「本网关未配置认证密码」** —— 原因见第 6 节 F1：
> 只设 `auth_method=voucher` 不生效，实际判据是模板的 `kind`。补
> `POST /api/v1/portal/template`（**单数**）写入 voucher 模板后，才进入卡密分支。

| # | 提交 | 状态 | 页面文案（原文摘录） |
|---|---|---|---|
| A | `2K3ZXS5LMU:WRONGPASS`（错密码） | `401 Unauthorized` | 认证失败 —「卡号或卡密错误」 |
| B | `2K3ZXS5LMU`（无冒号） | `401 Unauthorized` | 认证失败 —「卡密格式不正确：请输入「卡号:密码」，中间用英文冒号分隔」 |
| C | `2K3ZXS5LMU:MWP22B8UT5`（正确） | `303 See Other`，`Location: /` | 成功（核销并授权，无正文） |
| D | 同一张卡再次使用 | `303 See Other` | **仍成功** —— 见 F2 |
| E | 第二张卡（`minutes=0`）首次使用 | `303 See Other` | 成功 |
| F | 第二张卡再次使用 | `303 See Other` | **仍成功** —— 见 F2 |

网关侧同时出现 nft 表，证明"认证 → 授权 → 规则生效"这最后一段是真的：

```
$ sudo nft list table inet portal
table inet portal {
	set authorized {
		type ether_addr
		elements = { 02:00:00:00:99:01 }
	}
	chain forward {
		type filter hook forward priority filter; policy accept;
		ether saddr @authorized accept
		udp dport 53 accept
		tcp dport 18091 accept
		ip protocol icmp accept
		drop
	}
}
```

审计日志（`/tmp/w15/audit.jsonl`）记录到的动作：

```
auth.login        ok   admin
portal.config.set ok   /api/v1/portal/config   HTTP 200
voucher.generate  ok   /api/v1/voucher/generate HTTP 200
portal.template.set ok /api/v1/portal/template HTTP 200
voucher.generate  ok   /api/v1/voucher/generate HTTP 200
```

注意：**portal 侧的认证/核销事件一条都不在审计里** —— 见 F4。

## 5. 步骤 4：清理与残留确认

先删 nft 表（进程被杀不会自动摘表），再删地址/邻居/进程/临时目录：

```
sudo nft delete table inet portal        → NFT_DELETED
sudo kill <tmp mgmtd pid>                → 进程退出
sudo ip addr del 10.100.1.250/32 dev ens18   → ADDR_DEL
sudo ip neigh del 10.100.1.250 dev ens18     → NEIGH_DEL
sudo rm -rf /tmp/w15                     → TMP_RM
```

清理后复核（本轮实际输出）：

```
$ ip -4 addr show ens18
    inet 10.100.1.18/16 brd 10.100.255.255 scope global noprefixroute ens18
    (仅主地址，别名已消失)

$ ip neigh show 10.100.1.250
    (无输出 —— 连 FAILED 残留行也已清掉)

$ sudo nft list tables | grep -c portal
0            (只剩原有的 ip filter / ip nat / ip6 filter / ip6 nat /
              inet xrdp_guard / inet ts_split / lxc×3 / inet router)

$ ss -ltn | grep -E ':(9437|18091)'
    (无输出)

$ pgrep -af 'mgmtd.*9437'
    (无输出)

$ ls -d /tmp/w15
    (不存在)
```

## 6. 实测出的真实行为（与任务预期不符，未修，只报）

### F1 `auth_method=voucher` 单独设置不生效，模板 `kind` 才是判据（中）
- `handleSetPortalConfig`（`server.go:3249`）只把 `auth_method` 写进 store，
  供管理页回显；真正的凭据分支看 `loadPortalTemplate().Kind`
  （`portal_server.go:229` 的 `switch t.Kind`，模板读 `portal/template`，`p18b.go:14`）。
- 因此只设 `auth_method=voucher` 时，页面仍用内置 `builtin[0]`（password），
  所有卡密提交都落到 password 分支 → 回「本网关未配置认证密码」。实测四次全中。
- 另：`POST /api/v1/portal/templates`（复数）**没有注册**（只有
  `GET /api/v1/portal/templates`，`server.go:747`）；写入端点是
  `POST /api/v1/portal/template`（单数，`server.go:748`）。复数 POST 返回
  `405 Method Not Allowed`。复数/单数不一致，很容易踩。

### F2 卡密不是"一次性"，是"按分钟消耗"（中）
`voucher.Redeem`（`internal/voucher/voucher.go:120-143`）的判据是
`if v.Used && v.Minutes > 0 && RemainingMinutes(*v, now) <= 0` → 只有**时长耗尽**才拒。
所以：
- 同卡在有效期内可反复认证（案例 D，303）；
- `minutes=0` 表示"不限时"，永远不过期、永远可复用（案例 E/F，303）。

任务预期的"同一卡再次使用被拒"在当前实现下**不成立**。真要一次性，得用
`used_at != 0 && device_limit==1` 之类的另一套语义（代码里 `DeviceLimit` 在
portal 链路上也没被消费）。

### F3 卡密自带的 `minutes` 在 portal 链路上被忽略（中）
`handleAuth` 授权用的是 `s.portalDefaultDuration()`（`portal_server.go:192`），
它读 `portal/default_minutes`（`portal_server.go:468-475`），不是被核销那张卡的
`Minutes`。实测：`minutes=0`（不限时）的卡，同样拿到 `default_minutes=30` 的授权；
反之，`minutes=1440` 的日卡也只能拿到 30 分钟（直到会话过期被重新认证）。
`checkCredential` 把 `redeemVoucherLocked` 返回的 `mins/mb` 丢掉了。

### F4 portal 认证/核销事件不进审计（中，与 w14 F2 同源）
`audit.jsonl` 里只有 `voucher.generate`，**没有任何 `portal.auth` 记录**；
`handleAuth` 只在成功时 `log.Printf`（`portal_server.go:207`），失败走 `ps.fail` 不落审计。
卡密核销是计费动作，事后追查"这张卡被谁用掉"目前只能靠 journal 文本，且不含来源 MAC/IP 的结构化字段。

### F5 nft 表不会随进程退出自动摘除（低，运维注意）
`portal.Remove`（`internal/portal/apply.go:112`）只在"关闭 portal"时调用；
进程被 kill / 崩溃后 `table inet portal` 仍在，而该表 forward 链尾是无条件 `drop`——
在真机上等于**未授权终端继续断网**，但 portal 已不在，用户打不开认证页只能进控制台。
本次是手动 `nft delete table inet portal` 清理的。

## 7. 判定与限制

- 别名 IP 与邻居条目都是**真实内核态**，不是 mock：nft 表里出现
  `02:00:00:00:99:01` 只能由 `macOfIP()` 命中静态邻居 + `Authorize()` 成功产生。
- 全部请求走真实 HTTP（`curl --interface ens18`），未使用测试桩。
- 未改任何代码；`CGO_ENABLED=1 go build ./...` rc=0（构建两次，均通过）。
- 未触碰 lo、未改默认路由、未动 `/var/lib/router-re`（临时实例用独立 store）。
- 清理后无残留（第 5 节实测输出）。
