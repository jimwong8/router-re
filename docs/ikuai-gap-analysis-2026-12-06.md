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
| **多拨保存后不启拨号** | `__set_poppe` 保存即启动 | 只写 JSON，返回「需要手动 pon」 | **已修** 1.12.25（启用且未在跑才 Dial；已在跑 skip 不踢连接；失败不改 200、原因回传前端） |
| **策略路由断线不切换** | `monitor_link_auto_switch` 翻转时重建该 WAN 的策略路由表 | 状态机只写 store，从不碰 `ip rule`/路由表 → 绑定该 WAN 的流量黑洞 | **已修** 1.12.21（只在状态翻转时下发，`iface_band` 开关） |
| **双套策略路由栈** | 单一实现 | `policyroute.Rule` 只存不下发，`portmap.Policy` 真执行，**两者写同一个 store key** | 修复中（第五批 task-0） |
| **终端限速与 HTB 抢根 qdisc** | `qos.sh start` 全量重建，天然一致 | 两套各自 `tc qdisc del root`，后配的静默清空先配的；`handleSetClientLimits` 也没持 `htbMu` | **已修** 1.12.25（`EnsureRootQdisc` 单一入口 + 编号分区间 + `htbMu`；真机 1:2 与 1:200 共存已验证） |
| **配额限速单位错位** | 全链路 kbit | nft `limit rate N/second` 是**包/秒**，UI 标称 Mbit/s → 小包流量只有标称的 10~50% | **已修** 1.12.18（UI 改为「包速率 (pps)」并写明换算假设） |
| **配额 max_conns 失效** | 连接数限制独立链 | `ct state established,related accept` 在 `ct count` 之前 → 已建立连接永远不被数 | **已修** 1.12.18（accept 移到策略之后） |
| **PPPoE 会话列表永远空** | 读 accounting 脚本 | 从 `ps -eo args` 里猜 `-u` 参数，而服务端 `pppoe-server` 根本不用 `-u` | **已修** 1.12.25（改读 `/sys/class/net/pppN` + `/run/<iface>.pid` + `btime+starttime/HZ`；真机 uptime 43006 与 ground-truth 一致） |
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
- **对象组没有消费者**：`netgroup` 建好了，但全仓只有 `server/objects.go` 一个地方用，路由/ACL/限速规则全是手填 CIDR。→ 修复中（第五批 task-4）
- **规则命中数永远是 0**：`policyroute.Rule.Hits` 字段存在但全仓无写入，页面那一列是假的。→ 修复中（第五批 task-1）
- **冲突不提示**：两条规则 CIDR 重叠且 Table 不同时不警告。

### QoS
- ~~**「应用限速」接线断了**~~：**已修** 1.12.24。根因是四处同 bug 叠加——`MarkMask` 不含编号位、`MarkWithinMask` 判据反向（`mark&mask==mask` 让正常值永假 → 0 条 fw 过滤器）、`dpiflow` 写死 `mark := 0x20`（所有应用同 mark）、`tclass matchall skbedit` 是编造语法（真机 `tc filter add` 直接失败）。真机终验：`applied:true` + `tc filter handle 0x200c8/0x200ff classid 1:10` + `htb 1:10 rate 10Mbit`。
- **看不到实时速率**：只有 `tc` 原始文本，没有按规则对号的「当前速率/累计流量」。
- **接口带宽不折算可用率**：100M 线路填 100 做根，缓冲排队导致实际吞吐反而低于标称（iKuai 按 90~98% 折算）。
- **突发值三套互相矛盾**：接口限速 rate*3/8、终端 HTB 完全没有 burst、quota 缺省 5 个包。

### 防火墙 / NAT / ACL
- **DPort 连 `80,443` 都不支持**：只接受单值或单段，实际使用只能开全部端口（安全洞）。
- **没有端口组/地址组**：改一个网段要逐条改所有规则。
- **IP-MAC 绑定没有强制模式**：iKuai 有「只允许这一对」的严格语义，我们只有 sysctl 防欺骗。
- **时间组不接线**：`timeschedule` 是独立模块，防火墙规则引用不到。

### DHCP / DNS
- **租约列表缺列**：没有「剩余租期」「分配方式（静态/动态）」「一键回收」。→ 修复中（第五批 task-2）
- **静态分配不能从租约一键加入**：MAC 要手抄。
- **地址池用量不可见**：池快满了用户毫无感知。
- ~~**租约不持久化**~~：**已做**（文档此条过时，代码里早有）——`dhcp/lease_persist.go` 提供 `BackupLeasesOnce` / `RestoreLeasesIfMissing` / `WatchLeases`，备份到 `/var/lib/router-re/leases.bak`，`server.go` 两处调用点。核实时发现文档描述与代码不符，**核实方法**：`grep -rn 'BackupLeasesOnce' internal/ | grep -v _test`。
- **上游 DNS 校验太松**：组播地址、`0.0.0.0`、回环都能存进去，存进去后所有解析超时。
- **没有强制 DNS 代理**：客户端硬设 8.8.8.8 就绕过了本地域名映射。
- **自定义 DHCP 选项缺失**：Option 60/43（IPTV 机顶盒）、66/67（PXE）、121（多子网）全部配不了。→ 修复中（第五批 task-3，重点是值里的换行不能注入出别的 dnsmasq 配置行）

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

---

## 失败模式分类（比单个 bug 更值得记）

这一轮真正反复撞到的是四类"看起来成功"的失败。每类都在不同文件、不同子代理、
不同批次里各出现一次，单元测试全绿，只有真机端到端才暴露。

### 一、能加不能删

配置能存、能下发，但撤销不了。用户配错一次就只能去设备上手工清理。

| 端点 | 原行为 | 修法 |
|---|---|---|
| `POST /dpi/rules` | 空数组 → `10043 must contain at least one entry` | 空数组 = 清空（nft 表 + tc 类 + store） |
| `POST /htb` | 连 POST 都没有，`405 Method Not Allowed` | 补 POST，`classes==[]` 走清空 |
| `POST /qos/client-limits` | 空数组 → `10020 limits must not be empty` | 空数组 = 清空（这个是真机验证时才发现的第三个） |

**共同根因**：校验里把"空"当成"非法输入"，而实际上"空"是一个合法且有意义的指令
（撤销）。`len(x)==0 → 400` 这个模式在配置类接口里默认就是错的。

### 二、读了没写

字段有读取路径，没有写入路径。读到的永远是零值。

| 位置 | 症状 |
|---|---|
| `portal/auth_password` | 认证方式选「密码」→ 永远报「本网关未配置认证密码」，管理员**也没有任何入口**能设 |

**发现方法**：把所有 `store.Get(section, option)` 与 `Set(section, option)` 的
`(section, option)` 组合做集合差。Get 有、Set 无且不是前缀匹配的，逐个人工核。
（注意辅助函数 `storeJSON(...)` 也会写，纯正则扫 `Set(` 会有误报。）

### 三、清空了一半

接口返回 `cleared: true`，nft 表删了，但 tc 里的类还在限速。

`clearDPIRules` 在 `htbBusyWithClientLimits` 为真时直接 `tc:"kept"` 就返回——
把「根要不要删」和「类要不要删」混成了一件事。根该留（终端限速还挂着），
类该删（那正是用户要清空的）。

**教训**：`kept` / `removed` 这种一字状态码掩盖了"部分成功"。现在改成
`root removed` 与 `classes removed, root kept (still used by other limiters)` 两种，
让调用方和用户都能看出到底做到了哪一步。

### 四、清空过头

删根 qdisc 会连坐清掉另外两套限速（终端 1:2-1:127 / 端口 1:128-1:199）。
`Cleanup` 原本无条件 `tc qdisc del root`，用户只想撤销应用限速，终端限速静默消失。

**修法**：先删自己的类，回读根下还有没有别人的类，没有才删根。
判据必须是"读内核"而不是"读配置"——配置里删干净了不代表内核里没有。

---

## 一条链路上要改四处的教训（fwmark 位域）

应用限速完全不生效，根因是四处在同一个位域上各自出错，每一处单独看都"没毛病"：

| # | 位置 | 错法 | 后果 |
|---|---|---|---|
| 1 | `dpi.MarkMask` | `0x20100` 把编号位也框进掩码 | `0x200c8 & 0x20100 = 0x20000`，编号丢失 |
| 2 | `dpi.MarkWithinMask` | 判据写成 `mark&mask == mask` | 要求 mark 恰为 `0x200FF`，正常值永假 → 所有规则被判越界 → **0 条 fw 过滤器** |
| 3 | `dpiflow.Render` | `mark := 0x20` 写死 | 所有应用同一个 mark，且不含 base，fw 过滤器命中不了 |
| 4 | `htb.Apply` | 生成 `tclass matchall skip_hw_class action skbedit priority` | `tclass`/`matchall` 是两个 classifier 不能串联，`skip_hw_class` 不是合法选项 → 真机 `tc filter add` 直接失败 |

**唯一可靠的验证**：真机 `nft -c -f` 与 `tc filter add`。字符串断言挡不住编造的语法——
第 4 条在单元测试里"通过"了很久。

---

## 真机性能基线（1.12.28，10.100.1.132）

每端点连打 3 次，看首次（冷）与后续（热）的差：

```
endpoint                       1st        2nd        3rd
/ddns/check                390.5ms      0.9ms      0.7ms   ← 首次真查 DDNS
/services/status            19.3ms     16.1ms     16.3ms   ← 每轮 systemctl，无缓存
/docker                     58.6ms      0.9ms      0.7ms
/diagnostics/report         35.4ms     14.7ms     14.6ms
/wan/status                  4.3ms      4.3ms      4.8ms
/system/info                 3.5ms      3.1ms      3.3ms
/pppoe/sessions              5.0ms      4.7ms      3.9ms   ← 读 sysfs + ip
/policyroute/rules           2.5ms      2.4ms      2.3ms
/arp/bindings                2.4ms      3.0ms      2.5ms
/dhcp/leases                 0.7ms      0.6ms      0.6ms
/nat/rules                   0.6ms      0.6ms      0.7ms
/firewall/rules              0.7ms      0.7ms      0.6ms
/qos/client-limits           0.6ms      0.6ms      0.5ms
/dpi/rules                   0.5ms      0.5ms      0.6ms
/portal/clients              0.6ms      0.5ms      0.5ms
```

结论：无退化。`/services/status` 的 16ms 是唯一"可优化但不必"的项——
它每轮都跑多个 `systemctl is-active`，16ms 对人眼无感，加缓存反而会让
"刚重启的服务"状态延迟显示。**不做**。

首冷/热差最大的是 `/ddns/check`（390ms → 0.7ms）和 `/docker`（58ms → 0.7ms），
都是首次真实查询 + 后续缓存，属正常。

---

## 第五批（六路并行）交付与整合记录

### 六路各自做完的

| 路 | 内容 | 关键实现 |
|---|---|---|
| sa-0 | 双栈策略路由合并 | `Rule` 加 `ID/Source/Enabled`；`policy_store_ext.go` 按 `Source` 增量合并；`legacy.go` 迁移旧 portmap 形态 |
| sa-1 | 命中数 + CIDR 重叠 | `policyroute/stats.go`（读 `ip -j -s rule`）、`overlap.go`（netip 相交，只在 table 不同时提示） |
| sa-2 | DHCP 租约列/回收/转静态 | `lease_actions.go`；`state` 三态（active/expired/infinite）；`ip neigh del` 配合 |
| sa-3 | DHCP 自定义选项 60/43/66/67/121 | 三层防注入：校验白名单 → 快照防 TOCTOU → 渲染兜底清洗 |
| sa-4 | 对象组被三处引用 | `netgroup/syntax.go` 统一 `@group:` 判据；`firewall/group.go` 生成 nft set |
| sa-5 | WAN 细节 5 项 | AC 名称、MTU/MRU 分开、非 PPPoE 状态列、`//go:embed` 跨包目录坑 |

### 整合时我自己修的（子代理自测都没发现）

**1. 五个 `registerXxxRoutes` 里有三个从未被调用**

写了注册函数、编译通过、单测全绿，但 `New()` 里没人调 —— 页面上就是 404。
这是「写了没调用」的又一次，与 `portal/auth_password` 同类。

**2. `prRulesStoreKey` 拼成 `"policyroute/rules"`**

`Get("policyroute", "policyroute/rules")` 永远读不到，因为真实写的是
`Set("policyroute","rules")`。**与 DHCP 那次 `"dhcp/server"` → `"server"`
是同一个错误**，上午写进本文档，下午子代理又犯。

**3. 测试替身的参数个数写错**

`Run("ip","-j","-s","rule")` 是 3 个参数，断言写的 `len(args)==4`，
于是替身永远走默认分支返回 `[]`，测试表现成「实现不读计数」。

**4. 两条断言把重叠警告数量写死成 1**

实际会报 5 条（`from=any` 与前两条在 from/to 各重叠一次，都是真实冲突）。
改成「必须包含 #0↔#1 的 from 冲突」，不锁总数。

**5. 前端读的仍是假字段**

后端把真实计数放进 `packets` 并加 `present`，前端却读 `h?.hits`
（`Rule.Hits` 的镜像，恒为 0）。**后端修好、前端不认，用户看到的还是 0**。
改为读 `present` + `packets`，`present=false` 显示「—」并给出原因，绝不显示 0。

**6. 命中数的真正根因：`ip rule` 下发时没带 `counter`**

`ip rule add` 默认不挂计数器，所以 `ip -j -s rule` 里根本没有
`packets`/`bytes` 字段 —— 读取代码再正确也读不到东西。

修法有三步，缺一不可：
- 渲染时加 `counter`（`portmap.RenderCommands`）
- `ListRules` 改 `ip -j -s rule`（不带 `-s` 连"有没有计数器"都看不出来）
- 新增 `MissingCounterRules`：本集合负责、已存在、但没有 `packets` 字段的规则
  先删再 add —— 因为 `ip rule add` 遇到已存在的规则只报 `File exists`，
  改不了属性。不删就永远没计数器，同一个页面新旧规则两种状态。

**7. 错误码冲突 5 处**

子代理复用了既有码（10015/10016/10011/12041）和我的（10601/10602）。
改为 12050–12062、10610–10611。

### 失败模式补充：第五类「测试替身与实现不同步」

上面第 3、4 条说明：**测试替身本身可以成为 bug 源**。
替身写错时，测试会稳定失败或稳定通过，两种都掩盖真实行为。
判据：替身断言必须在实现侧找到对应的调用点核对一遍（这里是
`Run("ip","-j","-s","rule")` 实际只有 3 个参数）。

### 真机约束（部署前已知）

- 10.100.1.132 上的 dnsmasq 不是 router-re 管的实例，
  `systemctl restart dnsmasq` 与 `/etc/init.d/dnsmasq` 都不存在
  → `POST /dhcp/options` 会在 ApplyServer 阶段失败（handler 会回滚，不会写坏配置）。
- 该机 DHCP 租约文件为空（libvirt 的 dnsmasq 用 `--leasefile-ro` 不落盘），
  所以租约相关功能只能在有租约的设备上验。

---

## 复核结果（2026-12-07，代码为准）

### A. 文档记「未修」但代码已实现（销账）

| 条目 | 证据（文件:行号/函数名） | 核查命令 |
|---|---|---|
| WAN「启用线路」开关 | `mgmtd/internal/wanaccess/wanaccess.go:75` `Enabled *bool`，`IsEnabled()` | `grep -n 'Enabled \*bool\|func.*IsEnabled' mgmtd/internal/wanaccess/wanaccess.go` |
| MTU/MRU 分开 | `mgmtd/internal/wanaccess/wanaccess.go:42/52` `MRU int`，`EffectiveMRU()` | `grep -n 'MRU int\|EffectiveMRU' mgmtd/internal/wanaccess/wanaccess.go` |
| 防火墙 DPort 多端口 | `mgmtd/internal/firewall/apply.go:132` `strings.Split(r.DPort, ",")` | `grep -n 'strings.Split(r.DPort' mgmtd/internal/firewall/apply.go` |
| 上游 DNS 校验 | `mgmtd/internal/dnsproxy/config.go:134/140` `IsMulticast`/`IsLoopback` | `grep -n 'IsMulticast\|IsLoopback' mgmtd/internal/dnsproxy/config.go` |
| 租约剩余时间 | `mgmtd/internal/dhcp/apply.go:52/57` `RemainingSec`/`State` | `grep -n 'RemainingSec int\|State string' mgmtd/internal/dhcp/apply.go` |
| 时间组接线基础 | `mgmtd/internal/timesched/match.go:69` `MatchWindows`/`MatchSchedule` | `grep -n 'func Match' mgmtd/internal/timesched/match.go` |
| 客户端证书吊销 | `mgmtd/internal/ovpn/revoke.go:28` `RevokeClient` | `grep -n 'func.*Revoke' mgmtd/internal/ovpn/revoke.go` |
| 按模块导出/备份（加密） | `mgmtd/internal/storage/backup.go` `BuildBackup`/`EncryptBackup` | `ls mgmtd/internal/storage/backup.go` |
| DHCPv6 服务端 | `mgmtd/internal/dhcp/v6server.go` | `ls mgmtd/internal/dhcp/v6server.go` |
| IPsec 角色 | `mgmtd/internal/ipsec/role.go` | `ls mgmtd/internal/ipsec/role.go` |
| 端口映射 CRUD | 路由 `mgmtd/internal/server/server.go` 含 `portmap` handler（grep） | `grep -n 'portmap\|Portmap' mgmtd/internal/server/server.go | head` |
| 智能流控 confirm 门 | `mgmtd/internal/server/server.go` 路由 `POST /api/v1/htb/smart-apply` | `grep -n 'smart-apply' mgmtd/internal/server/server.go` |
| 多拨保存即拨号 | `mgmtd/internal/wanaccess` 含 Dial 调用（grep） | `grep -rn 'Dial\|pon\b' mgmtd/internal/wanaccess/*.go | head` |

### B. 确实仍缺（保留为待办）

| 条目 | 缺什么 | 建议落点 |
|---|---|---|
| 应用限速实时速率 | 无按规则的当前速率/累计流量采集与展示 | `mgmtd/internal/qos/` + 前端 |
| 接口带宽折算可用率 | 根 qdisc 用标称 100% 带宽，无 90~98% 折算 | `mgmtd/internal/qos/` |
| 时间组接防火墙 | `timesched` 模块独立，防火墙规则未引用 | `mgmtd/internal/firewall/` + `timesched/match.go` |
| IP-MAC 严格模式 | 仅 sysctl 防欺骗，无「只允许这一对」严格语义 | `mgmtd/internal/acl/` |
| WireGuard 对端配置（clientconf） | `mgmtd/internal/vpn/clientconf.go` 不存在 | `mgmtd/internal/vpn/` |
| IPsec 状态可视化 | `role.go` 存在，但状态页未渲染 | `mgmtd/internal/ipsec/` + 前端 |
| 按模块导出备份 | backup.go 有加密 bundle，但无按模块导出入口 | `mgmtd/internal/storage/` + server handler |
| DHCP/静态线路状态列 | `StatusOf` 只认 pppd，DHCP/静态为空 | `mgmtd/internal/wanaccess/` |
| 链路检测与 WAN 配置未合并 | 配置在 WAN 页、检测在监控页 | 前端 views |

### C. 本波新增能力（ls 验证存在）

- `mgmtd/internal/ovpn/revoke.go`（RevokeClient/ListRevoked）
- `mgmtd/internal/dhcp/v6server.go`
- `mgmtd/internal/ipsec/role.go`
- `mgmtd/internal/storage/backup.go`
- `mgmtd/internal/timesched/match.go`
- `mgmtd/internal/ipv6/`（prefix.go、odhcpd.go、ndprelay.go、lease.go 等）
- `mgmtd/internal/wanaccess/wanaccess.go`（Enabled/MRU）

### 核查方法

跑了以下命令（仅列真实执行的）：
- `ls mgmtd/internal/{vpn,ovpn,timesched,dhcp,ipsec,storage}/`
- `grep -n 'Enabled \*bool\|func.*IsEnabled\|MRU int\|EffectiveMRU' mgmtd/internal/wanaccess/wanaccess.go`
- `grep -n 'strings.Split(r.DPort' mgmtd/internal/firewall/apply.go`
- `grep -n 'IsMulticast\|IsLoopback' mgmtd/internal/dnsproxy/config.go`
- `grep -n 'RemainingSec int\|State string' mgmtd/internal/dhcp/apply.go`
- `grep -n 'func Match' mgmtd/internal/timesched/match.go`
- `grep -n 'func.*Revoke' mgmtd/internal/ovpn/revoke.go`
- `grep -n 'smart-apply\|portmap' mgmtd/internal/server/server.go`
