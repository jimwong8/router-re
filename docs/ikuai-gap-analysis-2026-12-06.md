# iKuai 对比：差距清单与改进路线（2026-12-06）

对比方法：读 iKuai 固件解包源码（`~/projects/ikuai-re/work/mnt/usr/ikuai/`，13.8 万行
shell）逐行对照我们的实现。分六个功能域各出一份清单，共 78 条。

**这份文档的用途**：不是待办列表，是「哪些差距是真正的使用痛点」的判断依据。
标 P0 的是「功能看起来在、实际不通」——这类最伤用户信任，优先修。

---

## P0：看起来能用，实际不通

| 问题 | iKuai 怎么做的 | 我们的问题 | 状态 |
|---|---|---|---|
| **防火墙下发非原子** | —（它是 iptables-restore，同样有此问题） | `Apply` 先 `nft delete table inet router` 再 `nft -f`，第二步失败时旧防火墙已被删、内核为空，接口返回 500 掩盖 | **已修** 1.12.18（同一 `nft -f` 事务，真内核验证失败时旧表保留） |
| **NAT 页保存不下发** | `nat_rule.sh` 写 iptables restore 文件 | `handleSetNATRules` 只 `store.Set` + 返回渲染文本，**从不 nft -f** | **已修** 1.12.19/20（真机 POST→内核→读回；另修 `dport` 取错字段） |
| **端口映射不能新增** | `dnat.sh` 完整 CRUD | 前端 Tab 只有「加载」，无新增/保存 | **已修** 1.12.18 |
| **多拨 peers 渲染错** | `nic-$dev_ifname` + `rp_pppoe_service` + `rp_pppoe_ac` | 裸写网卡名、`nic-<AC>` 把 AC 当网卡、`service` 缺前缀 → pppd 起不来 | **已修** |
| **智能流控确认必 422** | 保存即下发 | 前端提交 `{iface, root_mbit}`，后端要 `confirm=true` | **已修** |
| **多拨保存后不启拨号** | `__set_poppe` 保存即启动 | 只写 JSON，返回「需要手动 pon」 | 待修 |
| **策略路由断线不切换** | `monitor_link_auto_switch` 翻转时重建该 WAN 的策略路由表 | 状态机只写 store，从不碰 `ip rule`/路由表 → 绑定该 WAN 的流量黑洞 | **已修** 1.12.21（只在状态翻转时下发，`iface_band` 开关） |
| **双套策略路由栈** | 单一实现 | `policyroute.Rule` 只存不下发，`portmap.Policy` 真执行，**两者写同一个 store key** | 待修 |
| **终端限速与 HTB 抢根 qdisc** | `qos.sh start` 全量重建，天然一致 | 两套各自 `tc qdisc del root`，后配的静默清空先配的；`handleSetClientLimits` 也没持 `htbMu` | 待修 |
| **配额限速单位错位** | 全链路 kbit | nft `limit rate N/second` 是**包/秒**，UI 标称 Mbit/s → 小包流量只有标称的 10~50% | **已修** 1.12.18（UI 改为「包速率 (pps)」并写明换算假设） |
| **配额 max_conns 失效** | 连接数限制独立链 | `ct state established,related accept` 在 `ct count` 之前 → 已建立连接永远不被数 | **已修** 1.12.18（accept 移到策略之后） |
| **PPPoE 会话列表永远空** | 读 accounting 脚本 | 从 `ps -eo args` 里猜 `-u` 参数，而服务端 `pppoe-server` 根本不用 `-u` | 待修 |
| **IP-MAC 绑定要手抄 MAC** | `/proc/net/arp` 与已绑定条目合并，勾选批量绑定 | `acl.StaticBindings` 只读 `ip neigh`，无写入/批量接口 | **已修** 1.12.21（真机绑定→PERMANENT→解绑已验证） |
| **多线路 DNS 的 default_line 是死字段** | 按接口绑 DNS，一个接口一条 | 字段被校验、被保存、前端能选，但渲染器从不输出 | **已修** 1.12.18（删除该字段，另修线路名换行注入） |

---

## P1：使用细节缺失（用户每周都会撞上）

### WAN / 拨号
- **「启用线路」开关缺失**：iKuai 每条 WAN 有 `enabled`，停用即不拨；我们只能清空账号，而 pppd `persist` 会继续重连。`Spec` 要加 `Enabled *bool`（指针，避免存量配置升级后被判成 false 全停）。
- **AC 名称字段缺失**：同物理口多 BRAS 时无法指定 AC。
- **MTU/MRU 不分开**：我们只有一个 MTU（576-1500），iKuai 两个字段各 512-1492，渲染时我们强行 `mru=mtu`。
- **DHCP/静态线路的状态列恒为「—」**：`StatusOf` 只认 pppd，DHCP/静态的 DNS、对端、在线时长全空。
- **链路检测与 WAN 配置分离**：配置在 WAN 页、检测在监控页，用户不知道「这条 WAN 到底有没有在检测」。
- **拨号成功没有钩子**：不刷 DDNS、不重启 IPv6（`+ipv6` 选项都没渲染）、不更新 IPTV 源地址。

### 分流 / 策略路由
- **匹配维度只有源/目的 CIDR**：iKuai 一条规则能组合源目地址、源目端口、协议、时间、地区码。要补得走 nft fwmark 打标（`ip rule` 本身不支持端口）。
- **对象组没有消费者**：`netgroup` 建好了，但全仓只有 `server/objects.go` 一个地方用，路由/ACL/限速规则全是手填 CIDR。
- **规则命中数永远是 0**：`policyroute.Rule.Hits` 字段存在但全仓无写入，页面那一列是假的。
- **冲突不提示**：两条规则 CIDR 重叠且 Table 不同时不警告。

### QoS
- **「应用限速」接线断了**：DPI 打的 mark 与 HTB 的 `handle N fw` 不匹配（缺 `$mark/0x20000` 掩码），配了不限速。
- **看不到实时速率**：只有 `tc` 原始文本，没有按规则对号的「当前速率/累计流量」。
- **接口带宽不折算可用率**：100M 线路填 100 做根，缓冲排队导致实际吞吐反而低于标称（iKuai 按 90~98% 折算）。
- **突发值三套互相矛盾**：接口限速 rate*3/8、终端 HTB 完全没有 burst、quota 缺省 5 个包。

### 防火墙 / NAT / ACL
- **DPort 连 `80,443` 都不支持**：只接受单值或单段，实际使用只能开全部端口（安全洞）。
- **没有端口组/地址组**：改一个网段要逐条改所有规则。
- **IP-MAC 绑定没有强制模式**：iKuai 有「只允许这一对」的严格语义，我们只有 sysctl 防欺骗。
- **时间组不接线**：`timeschedule` 是独立模块，防火墙规则引用不到。

### DHCP / DNS
- **租约列表缺列**：没有「剩余租期」「分配方式（静态/动态）」「一键回收」。
- **静态分配不能从租约一键加入**：MAC 要手抄。
- **地址池用量不可见**：池快满了用户毫无感知。
- **租约不持久化**：重启后租约全丢（iKuai 有 sqlite + 定时备份）。
- **上游 DNS 校验太松**：组播地址、`0.0.0.0`、回环都能存进去，存进去后所有解析超时。
- **没有强制 DNS 代理**：客户端硬设 8.8.8.8 就绕过了本地域名映射。
- **自定义 DHCP 选项缺失**：Option 60/43（IPTV 机顶盒）、66/67（PXE）、121（多子网）全部配不了。

### VPN
- **IPsec 状态是原始 `swanctl` 文本**：用户看到一大段英文，不知道该改哪一端。
- **没有中心/分支角色**：每行手填，`%any` 要用户自己知道，填错被静默跳过。
- **客户端证书不能吊销**：`pki.go` 只有 `IssueClient`/`List`，没有 `Revoke`/CRL。
- **WireGuard 不能生成对端配置**：手机接入要自己拼 `[Interface]/[Peer]`。

### 备份
- **没有整机备份文件**：只能导出明文 JSON（含 DDNS token、VPN 私钥），没有加密、没有一键下载、没有恢复后自动存档。
- **不能按模块导出**：iKuai 78 个脚本都有单独的 EXPORT/IMPORT。

---

## 我们做得比 iKuai 好的（不用改）

- **配置写前校验**：Go 正则 + `net.Parse*` + `nft -c -f` 三重，iKuai 只有 Lua DSL 单层。
- **注入防护**：每个字段白名单 + 渲染层二次校验，nft 脚本注入路径已封死。
- **错误 IP 网段匹配**：按段边界匹配，不用裸 `HasPrefix`。
- **pppd 生命周期托管在 systemd**：iKuai 是裸 `&` 启动，登录会话结束会被 SIGTERM。
- **MAC 过滤加 `ct state established`**：保存时不会切断已建立连接。
- **配置恢复有 preview/diff**：iKuai 是直接覆盖。
- **OpenVPN 按人签发独立证书**：iKuai 所有客户端共用服务端证书。
- **端口触发 / ALG**：iKuai 没有真正的 port triggering。
- **WireGuard**：iKuai 没有。

---

## 修复优先级建议

1. **先把「静默失败」清零**（P0 表里前 5 条）：防火墙原子化、NAT 真下发、端口映射可增删、多拨 peers、智能流控 confirm。
2. **再修「配了不生效」**（P0 中段）：单位错位、max_conns、策略路由切换、双套栈合并。
3. **然后补最高频的使用细节**：IP-MAC 一键绑定、租约列表、对象组接进规则、线路启用开关。
4. **最后做可观测性**：规则命中数、实时速率、IPsec 状态结构化、DHCP 池用量。

---

## 进展（截至 1.12.21）

### 已完成（11 项）

**第一批 · 静默失败清零**
1. 防火墙下发原子化 — 同一 `nft -f` 事务，失败时旧规则完整保留
2. NAT 保存真下发 — 真机 POST → 内核 → 读回全通；顺带修了 `dport` 取错字段、`Validate` 放行无端口 dnat（会把所有进站流量转发到内网一台机器）
3. 端口映射前端可增删改
4. quota 限速单位（UI 改「包速率 (pps)」）+ max_conns 链序
5. 多拨 `RenderPeer` 三个参数前缀
6. 智能流控 `confirm` 必 422
7. 多线路 DNS 死字段删除 + 线路名注入

**第二批 · 缺入口**
8. IP-MAC 一键批量绑定（真机验证 PERMANENT）
9. DHCP 租约列表（剩余租期 / 静态标记 / 主机名 / 一键加入静态分配）
10. 断线切换策略路由 + `iface_band`
11. 线路启用/停用（`*bool` 升级安全）+ 对象组接进分流规则

### 修复过程中自己抓出的 4 个问题（子代理自测都通过了）

| 问题 | 后果 |
|---|---|
| NAT `portforward` 的 `dport` 取自 `SrcPort` | 渲染出非法 nft 语法，整份事务被拒 |
| `Validate` 放行无外部端口的 `portforward` | **把全部进站流量转发到内网一台机器**，nft 会接受 |
| `/routing/rules` 下发传空 `table_ifaces` | `ip rule` 加了但表里没默认路由，**命中流量全丢包**，界面显示成功 |
| `New()` 里 `go reconcileDPIEngine()` 异步 | 与测试的清理抢同一个 Engine，5% 概率假失败 |

**共同点**：都跨模块（渲染器⨯校验器、下发器⨯配置持久化、构造函数⨯测试时序），
子代理自测只覆盖自己写的代码路径。所以每批收工后必须自己过 diff + 真机验证。

### 未做（按优先级）

- **P0 剩余**：双套策略路由栈（`policyroute.Rule` 与 `portmap.Policy` 写同一个 store key）、
  终端限速与 HTB 抢根 qdisc、多拨保存后不启拨号、PPPoE 会话列表永远空
- **P1**：防火墙端口列表 `80,443`、对象组接进 ACL/限速、QoS「应用限速」接线、
  上游 DNS 校验、地址池用量、DHCP 自定义选项、IPsec 状态结构化、整机备份文件

---

## 第三批之后新发现的（待修）

真机验证 fwmark 修复时又撞到两个，都属于「界面上做不了」：

1. **`POST /dpi/rules` 拒绝空规则**（`10043 rules must contain at least one entry`）
   → 用户在界面上**无法撤销**应用限速。`/nat/rules` 和 `/firewall/rules` 都支持
   空数组清空，只有这个不支持。应当允许空 = 清空 nft 表和 tc 树。

2. **`/htb` 不接受 POST 重置**（`405 Method Not Allowed`）
   → 终端限速的根 qdisc 同样无法从界面撤销。

## fwmark 位域（一条链路上要改四处的教训）

修「应用限速不生效」这条需求时，同一个 bug 在四个地方各出现一次，每处都得单独改：

| 位置 | 错法 |
|---|---|
| `dpi.MarkMask` | `0x20100` 不含编号位 → `mark & mask` 把编号抹掉 |
| `dpi.MarkWithinMask` | 判据写成 `mark&mask == mask`（要求 mark 等于掩码）→ 正常值全部判越界跳过 |
| `dpiflow/render.go` | 写死 `mark := 0x20`，所有应用同一个值，且不含 base |
| `htb` 的 tc 脚本 | 追加编造的 `tclass matchall ... skbedit priority`，真机直接报错 |

共同点：**都是"写的时候看起来合理，没有一处会在单测里失败"**——除了第四条，
它连单测都没覆盖（测试断言的是"有几条 tclass"，而不是"tc 能不能接受"）。

教训：涉及内核参数（nft/tc）的渲染，**必须有真机 `nft -c -f` / `tc filter add`
的验证**，纯字符串断言挡不住编造的语法。
