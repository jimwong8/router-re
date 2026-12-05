# 与 iKuai 的行为对齐记录

这份文档回答一个问题：**我们的 WAN 相关功能和 iKuai 原厂有哪些一样、
哪些故意不一样、为什么。**

写法上刻意保留"当初以为是什么"和"实际是什么"，因为后者都是从
`/etc/ppp/ip-up`、`usr/ikuai/include/monitor_link.sh` 里读出来的，
不是猜的。以后再改这些地方，先看这页，别凭字段名重新猜一遍。

源码位置统一记作 `$IKUAI` = `~/projects/ikuai-re/work/mnt`。

---

## 1. 错误 IP 自动重拨

### iKuai 的真实实现

在 `$IKUAI/etc/ppp/ip-up` 的 `__check_ip_err()`：

```bash
ass_check_errip_list="${ass_check_errip_list//,/.|}"   # 逗号 -> ".|"
ass_check_errip_list="${ass_check_errip_list}."        # 尾部补一个点
ass_check_errip_list="${ass_check_errip_list//./\\.}"  # 点转义成 \.
if [[ "${IPLOCAL}" =~ ^($ass_check_errip_list) ]] ; then
    kill -1 <pppd pid>                                 # 触发重拨
fi
```

配置字段：`pppoe_check_errip_switch` / `pppoe_check_errip_list`
（辅助多拨是 `ass_check_errip_switch` / `ass_check_errip_list`）。

### 一致的部分

**格式是 IP 前缀段，不是 CIDR。** 用户填 `10.248.130`，意思是
"10.248.130.* 全算错误地址"。这个必须认，否则从 iKuai 迁配置过来
会被我们的校验拒绝。

我们三种写法都接受：

| 写法 | 含义 |
|---|---|
| `10.248.130` | 前缀段（等同 iKuai 的语义） |
| `10.248.130.0/24` | CIDR（我们额外支持） |
| `10.248.130.77` | 精确地址 |

段边界要用 `HasPrefix(addr, prefix + ".")`，不能裸 `HasPrefix`——
`"10.248.1300.5"` 会被 `"10.248.130"` 误命中。

### 故意不同的部分

**重拨次数默认不限。** iKuai 一命中就重拨，没有上限，拿到好地址才停。
我们原来默认 5 次，等于比原厂更早放弃——用户会觉得"怎么不重拨了"。

现在 `error_ip_max_retry` 默认 0 = 不限，和应用 iKuai 一致；
设上限是额外提供的能力（运营商一直给同段地址时可能触发风控）。

注意实现细节：`maxRetry == 0` 表示不限，判断要写
`maxRetry > 0 && attempts >= maxRetry`。直接写 `attempts >= maxRetry`
会让 0 变成"一次都不重拨"，比设上限还糟。

### 实测

```
配置 ["10.248"] + max_retry=1（当前 IP 10.248.146.216）

13:40:47 net1 拨到 10.248.146.216 命中错误网段 10.248，第 1/1 次重拨
13:41:07 net1 连续 1 次拨到 10.248.173.26（命中 10.248），已达上限，停止
```

前缀命中、真的重拨了（IP 变了）、同段新地址不重置计数、按上限停，四点都对。

---

## 2. 定时重拨

### iKuai 的真实实现

`cycle_rst_time` 直接乘 60 传给 pppd：

```bash
Append l2tp_config "$LINE_N" "maxconnect $((cycle_rst_time*60))"
```

`maxconnect` 是 pppd 的参数，单位是**秒**。所以 `cycle_rst_time`
的单位是**分钟**，而且计时是 pppd 从拨号成功那一刻起算，不是整点对齐。

### 一致的部分

我们改成 `cycle_minutes`（分钟），上限 43200（30 天）。

原来用 `cycle_hours`，用户填 60 想表达"一小时"实际会变成 60 小时。
**旧配置必须迁移**：读 `cycle_hours` × 60 转成 `cycle_minutes`，
否则用户之前设的"24 小时"会变成 0 = 周期重拨被关掉。

### 实测

```
提交 {"enabled":true,"cycle_minutes":1440}  → 回读一致
```

---

## 3. 链路检测

### 两个东西不要搞混

| | 位置 | 是什么 |
|---|---|---|
| WAN 线路连通性 | `monitor_link.sh` 的 `check_link_mode` | 6 种预设探测组合，判断哪条线在线 |
| 链路检测（监控中心） | 独立 target 管理 | icmp / dns / http 任意目标 + 迟滞 |

我们做的是后者。两者语义不同，不要拿前者的特性去要求后者。

### iKuai 的 check_link_mode（参考但不照搬）

```bash
case ${check_mode:-0} in
    1) http $check_host ... || ping $gateway ... ;;
    2) ping $gateway ... || ping $check_host ... ;;
    3) http ... || ping $gateway ... || ping $check_host ... ;;
    ...
esac
```

默认 `check_host=captive.apple.com`，用的是 `ikcheck ping -c 5`（5 个包）。

### 一致的部分

**探测用多包，不是单包。** 我们用 `-c 3 -i 0.5 -W <timeout>`，
iKuai 用 `-c 5 -t 2 -i 0.5`。理由一样：单包对瞬时丢包太敏感。

关键实测：**包数不影响最坏耗时**，耗时由 `-W` 控制。

```
全丢场景    -c 1 -W 3        → 3005ms
            -c 3 -i 0.5 -W 2 → 3010ms
```

收到包时反而更快（3 包 0.5 秒间隔，1 秒返回）。

### 故意不同的部分

**一、有迟滞，iKuai 没有。** iKuai 一次探测失败就切线路；我们用
`fail_threshold` / `recover_threshold` 要求连续 N 次才改状态。

保留迟滞的理由：单次探测（哪怕 3 包）仍然会被上游短时抖动影响，
无迟滞会导致状态反复跳变，界面上看起来像抽风。

代价是判 Down 变慢。当前默认 `threshold=2 × interval=15s = 30 秒`。
觉得慢可以把 threshold 调到 1（15 秒）。

**二、不做"流量兜底"。** iKuai 在全部探测失败后会读接口流量，
下行 ≥ 50K 仍判正常——因为探测目标可能被墙，线路其实是好的。

看着合理，实测不成立：

```
net1 完全空闲 15 秒        +10215 字节   ← PPPoE 帧开销 + 广播
ppp0 完全空闲 15 秒        +2930 字节
一次普通网页请求(ppp0)     +3631 字节    ← 信号比噪声还小
```

15 秒探测间隔下：阈值定 50K 永远达不到（兜底等于没写），
定 8K 空闲就满足（等于永不 DOWN）。**噪声和信号量级重叠，
这个间隔下不存在可用的阈值。**

iKuai 那个 50K 是按它几分钟的检测周期定的，换到秒级就不成立。

替代方案：让用户配多个 target 覆盖不同探测手段（icmp / dns / http 各一个），
比猜一个流量阈值可靠。我们本来就支持任意多 target。

**三、HTTP 探针把 4xx/5xx 算"链路通"。** 只要拿到响应就算通，
因为"服务器有问题"和"链路断了"是两件事。这是链路检测的语义，
不要"修正"成必须 2xx。

---

## 4. 探测必须绑定 WAN 自己的地址

这一条不是和 iKuai 对齐，是我们自己发现的 bug。

原来 `ProbeArgs(t)` 只用 Host/Timeout，**完全忽略 t.Iface**，
所有探测都走默认路由。单 WAN 时是对的，多 WAN 时全错：
探测 net2 的目标，包却从 net1 出去，net1 通就报 net2 通——
**一条已经断掉的线，会被另一条线的好结果背书。**

### 不能用接口名做 -I

PPPoE 场景下配置里的 iface 是物理口，包要从 ppp 走：

```
ping -I net1 223.5.5.5              → 3/3 失败
ping -I ppp0 223.5.5.5              → 3/3 成功
ping -I <ppp0 的 IP>                → 3/3 成功
```

`wanaccess.StatusOf(iface)` 本来就返回 `PPPIFace` 和 `IP`，直接用 IP：

```go
st := wanaccess.StatusOf(tgt.Iface)
if !st.Running {
    ok = false   // 不退回默认路由！否则会拿别的线的好结果替这条线背书
} else {
    args, _ := linkcheck.ProbeArgsOn(tgt, st.IP)
}
```

### 验证方法

配一个 iface 指向不存在接口的 target，应直接判 Down：

```
t-ghost(iface=net9): up=False ok=0 fail=2
t-net1:              up=True  ok=580
```

修复前它会走默认路由 ping 通而假报 Up。

**边界**：单 WAN 环境下默认路由和源 IP 结果相同，无法端到端区分
`-I` 是否生效——必须用不存在的接口做对照。多 WAN 场景无法在本机复现。

---

## 5. 其他 iKuai 字段语义备忘

| 字段 | 真实含义 | 易错点 |
|---|---|---|
| `ass_rst_disc_num` | **辅助多拨**的掉线数阈值 | 不是错误 IP 的重拨上限。见 `monitor_link.sh` |
| `cycle_rst_time` | 周期重拨间隔，**分钟** | 乘 60 传给 pppd 的 maxconnect |
| `check_link_mode` | WAN 线路检测的 6 种预设模式 | 不是"链路检测"页的探测类型 |
| `pppoe_check_errip_list` | 错误 IP 前缀段，逗号分隔 | 不是 CIDR |

---

## 附：确认这些结论用到的命令

```bash
# 错误 IP 的真实匹配逻辑
grep -n 'errip' -B8 -A25 $IKUAI/etc/ppp/ip-up

# 周期重拨的单位
grep -rn 'cycle_rst_time' --include='*.sh' $IKUAI | grep -v sql_param

# 线路检测的模式与流量兜底
sed -n '629,700p' $IKUAI/usr/ikuai/include/monitor_link.sh

# ass_rst_disc_num 的真实用途
grep -n 'ass_rst_disc_num' -B6 -A18 $IKUAI/usr/ikuai/include/monitor_link.sh
```
