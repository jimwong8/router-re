# 多站点组网（Mesh / GRE / IPsec）

把几个分散的办公点连成一张网：每个站点一台 router-re，站点之间自动建隧道，
各自的局域网互相可达。

## 三层结构

```
        站点定义（Mesh）              ← 人写这个：有几个站、各自地址段
              │
              ▼
       Plan(localName)               ← 算出「本机」该建哪些隧道
              │
     ┌────────┴────────┐
     ▼                 ▼
  GRE 隧道          IPsec 隧道        ← 实际动内核/strongSwan
  + 静态路由
```

**为什么要有 Plan 这一层**：Mesh 是全局拓扑，但每台路由器只该应用自己那一半。
同一份 Mesh 文档原样发到每个站点，`Plan("hq")` 生成 hq 到其他站的隧道，
`Plan("branch-a")` 生成 branch-a 到其他站的隧道。区别只在传进去的名字。

**这才是 iKuai 4.0 真正的东西**。它的 OSPF、GRE、IPsec 单独看都很普通；
让「多站点组网」好用的是「描述站点，隧道自己出来」。GRE 和 IPsec 本身对
“谁跟谁连”没有意见，那是编排层的事。

## GRE 还是 IPsec

| | GRE | IPsec |
|---|---|---|
| 加密 | 无 | 有 |
| 对端要求 | 双方都能建 GRE | 双方支持 IKE |
| 跨 NAT | 困难 | 容易 |
| 抓包 | 明文，好排查 | 加密，要解密才能看 |
| 适合 | 受信任的内网互联、调试期 | 走公网、有合规要求 |

不确定时用 IPsec。GRE 的优势完全在“出问题能抓包看”这一条。

## API

```
GET  /api/v1/sdwan/mesh        读拓扑
POST /api/v1/sdwan/mesh        保存拓扑 {mesh, local}
GET  /api/v1/sdwan/plan        预览本机将生成的隧道和路由
POST /api/v1/sdwan/apply       按拓扑建隧道

GET  /api/v1/tunnel/gre            GRE 定义
POST /api/v1/tunnel/gre
POST /api/v1/tunnel/gre/apply
GET  /api/v1/tunnel/gre/status

GET  /api/v1/tunnel/ipsec          IPsec 连接（PSK 打码）
POST /api/v1/tunnel/ipsec
POST /api/v1/tunnel/ipsec/apply
GET  /api/v1/tunnel/ipsec/status
```

### 拓扑示例

```json
{
  "local": "hq",
  "mesh": {
    "name": "wan",
    "transport": "gre",
    "sites": [
      { "name": "hq",       "public_ip": "203.0.113.1",  "subnets": ["10.1.0.0/24"],              "tunnel_ip": "10.255.0.1" },
      { "name": "branch-a", "public_ip": "198.51.100.2", "subnets": ["10.2.0.0/24"],              "tunnel_ip": "10.255.0.2" },
      { "name": "branch-b", "public_ip": "192.0.2.3",    "subnets": ["10.3.0.0/24", "10.3.1.0/24"], "tunnel_ip": "10.255.0.3" }
    ]
  }
}
```

`local` 是「这台路由器是哪一站」。把 `local` 换成 `branch-a` 发给 branch-a 那台，
其余内容一个字不改。

IPsec 模式下去掉 `tunnel_ip`，加 `"psk": "至少八位"`。

### 预览输出

```json
{
  "ok": true,
  "plan": {
    "local": "hq",
    "gre": [
      { "name": "gre-hqbra-5884", "local": "203.0.113.1", "remote": "198.51.100.2", "address": "10.255.0.1/32" },
      { "name": "gre-hqbra-5d3d", "local": "203.0.113.1", "remote": "192.0.2.3",    "address": "10.255.0.1/32" }
    ],
    "routes": [
      { "destination": "10.2.0.0/24", "device": "gre-hqbra-5884" },
      { "destination": "10.3.0.0/24", "device": "gre-hqbra-5d3d" },
      { "destination": "10.3.1.0/24", "device": "gre-hqbra-5d3d" }
    ]
  }
}
```

先看预览再应用——应用会断开正在跑的隧道，预览不会。

## GRE 为什么还要生成路由

GRE 链路本身不携带路由信息。建完隧道，你知道对端的公网地址，但不知道
对端内网有多少网段。所以 `Plan` 会为每个对端 subnet 生成一条
`ip route ... dev gre-xxx`。

没有这些路由的现象很特别：隧道是 up 的，`ping` 对端隧道地址通，
但 `ping` 对端**内网**不通。看起来像“VPN 建好了但对面不回”，实际是路由没写。

路由带 `proto static`，`ip route` 能看出是我们建的，清理时不用猜。

## 名字为什么要带哈希

GRE 接口名上限 15 字符。第一版是截断生成的，结果 `branch-a` 和 `branch-b`
都截成 `branch`，第二条隧道静默覆盖第一条——三个站点只连上两个，没有任何报错。

现在格式是 `gre-` + 可读前缀 + 4 位哈希：`gre-hqbra-5884`。
哈希按站点对计算，稳定且唯一。

## IPsec 的关键细节

**PSK 不出进程**。`GET /api/v1/tunnel/ipsec` 返回的 `psk` 是 `********`。
如果原样把这份数据再 `POST` 回来，后端会认出这是打码值，保留原来存的密钥，
而不是把 `********` 当成新密钥存下来。

**配置文件权限 0600**。生成的文件里有明文预共享密钥。

**禁用的连接不写进文件**。`swanctl --load-all` 会把文件里没有的连接卸载掉，
所以「禁用」在 IPsec 上是真的卸载，不是留着不走流量。

## 验证到哪一步了

GRE：**也在真实数据路径上跑通了**（对端是网络命名空间里的内核对端）

```
✅ 创建、查询、删除都对真实内核生效
   gre-e2e@NONE: <POINTOPOINT,UP,LOWER_UP> mtu 1476
   link/gre 10.99.1.2 peer 10.99.1.1   inet 10.30.1.1/30
✅ 隧道内地址互通
   ping 10.30.1.1 → 10.30.1.2  2/2, 0% 丢包
✅ 跨私有网段双向流量
   ping 10.40.1.1 → 10.40.2.1  3/3, 0% 丢包
   ping 10.40.2.1 → 10.40.1.1  3/3, 0% 丢包
✅ tcpdump 抓到实际封装
   IP 10.99.1.2 > 10.99.1.1: GREv0, length 72
✅ 计数器增长  RX 728 bytes/9 pkts · TX 1928 bytes/20 pkts
✅ 三站点 mesh 一条命令建出 2 条隧道 + 3 条路由
```

复现脚本：`scripts/gre-e2e.sh`（需要 root）。用 netns 做对端是可行的，因为 GRE
不像 IPsec 需要两端都跑守护进程——内核原生支持，netns 有完整路由表，是个忠实对端。
这样就不用改生产路由器。

### 建隧道时踩到的两个真 bug

**省略 `enabled` 等于禁用**。`Tunnel.Enabled` 是普通 bool，JSON 里没有这个字段就
解码成 false，`Commands()` 于是返回 `ip link del`——想建隧道，实际执行的是删链路。
传个名字和対端地址（最自然的写法）什么都建不出来，而且没有任何报错。

修法是在 API 入口用 `json.RawMessage` 二次解析，把"字段缺失"和"显式 false"区分开：
缺失视为启用，显式 false 仍然保留（那是停用隧道的方式，不能不认）。

**`applied` 计数撒谎**。`applied++` 无条件递增，disabled 的隧道走的是删链路分支，
一条接口没建也计入。于是 `{"applied":1}` 回答的是"我走了几条定义"而不是"现在有几条
隧道是 up 的"——而这两个数在出问题时恰好不一样。

修成 applied / disabled 分开报。判据也不一样了：`applied` 要等于启用数，
`disabled` 要等于你明确停用的数。

两个 bug 都有回归测试：`internal/server/tunnel_enabled_default_test.go`。

### netns 测试环境的坑

**Tailscale 抢路由**。`ip route get 10.40.2.1 from 10.40.1.1` 返回
`dev tailscale0 table 52`——Tailscale 的 ip rule 把若干私有网段指向 table 52，
优先级高于 main。测试网段落进去，包从 tailscale0 走了，现象是"隧道建好、隧道内
地址能 ping、私有网段不通"，看起来像 GRE 路由有问题。

修法：`ip rule add to 10.40.2.0/24 lookup main priority 5`。
先查 `ip route get`，别先怀疑隧道。

IPsec：**已在两台真机上跑通全程**（10.100.1.18 ↔ 10.100.1.15）

```
✅ 生成的 swanctl 配置被 strongSwan 6.0.1 真实解析并加载
✅ 两端真实 IKEv2 协商，SA 建立
   e2e: #3, ESTABLISHED, IKEv2, 1e4d3b3791423a2f_i* 0d5f92d76aa2b7c9_r
     AES_CBC-256/HMAC_SHA2_256_128/PRF_HMAC_SHA2_256/MODP_2048
   e2e: #2, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256
✅ 双向流量通过隧道
   in  c1c48234, 420 bytes, 5 packets
   out c7c7f020, 420 bytes, 5 packets
   ping 10.20.1.1 → 10.20.2.1  3/3 回包 0% 丢包
   ping 10.20.2.1 → 10.20.1.1  3/3 回包 0% 丢包
✅ 两端 SPI 镜像、计数器对齐
```

复现脚本：`scripts/ipsec-e2e.sh <peer-ip>`。它用两个 mgmtd 实例、走产品自己的 API
配置两端，然后检查 SA、xfrm 计数和穿隧道 ping——三步都成立才算通。

判据写死在脚本末尾：第 7 步要有 `ESTABLISHED` + `INSTALLED`，第 9/10 步要有回包，
第 11 步字节数要大于第 8 步。

### 这套环境踩到的坑（下次直接跳过）

**陈旧 vici socket**。`ls /var/run/charon.vici` 有文件、`ss -xl` 也显示 LISTEN，
但 `swanctl` 报 `Connection refused`。根因是 inode 对不上：文件是 225760，
进程 listen 的是 113478943——socket 被删过重建，或者 charon 重启后文件残留。
判据：`stat -c %i /var/run/charon.vici` 与 `ss -xlp` 里的 inode 比较，不一致就重启
`strongswan-starter`。

**swanctl 连不上 vici 时打的是 usage**。输出里出现 `loaded plugins: test-vectors ldap
pkcs11 ...` 加一串 `swanctl --xxx` 用法行，那不是参数错误，是连接失败。别读那段，
直接查 socket。

**mgmtd 二进制是动态链接的**。传到别的机器上要先确认 `ldd | grep "not found"` 为空。
依赖 `libndpi.so.4.2`，Debian 12 上 `apt install libndpi-dev` 能补齐（版本是 4.2）。
从 Debian 13 往 Debian 12 拷 `.so` 不行——那个库要 `GLIBC_2.38`，Debian 12 只有 2.36。

**`POST /api/v1/tunnel/ipsec` 收裸数组**，不是 `{"conns": [...]}`。包成对象会返回
`cannot unmarshal object into Go value of type []ipsec.Conn`。

**macOS/Linux 的 `start_action = trap` 需要流量触发**。第一次 ping 会丢一两包（那时
才开始协商）。脚本里先 ping 再核对，别拿第一包的成功率当结论。

### 还没做的

没有剩下的了。GRE 和 IPsec 都在真实数据路径上验证过，mesh 编排层有内核证据和浏览器证据。

真机联调（把一条隧道连到实体的第二台路由器上）还没做，但那验证的是
"对端怎么配"，不是"我们生成得对不对"——两个复现脚本已经把后者钉住了。

