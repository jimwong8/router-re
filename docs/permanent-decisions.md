# 永久设计决定

## 无线 AC / Mesh / 信道扫描 / 干扰分析：永久取消

决定日期：2026-11-29
状态：永久取消（不可恢复，除非另立项目）

### 原因
- 管理下联 AP/瘦 AP 需要 CAPWAP/厂商私有协议与真实 AP 硬件才能验证。
- 本项目只做本机 SSID/hostapd 配置渲染（`mgmtd/internal/wireless/ssid.go`）。
- 之前保留的空壳端点曾造成“看起来能做 AC”的错觉，现彻底删除。

### 明确取消的能力
- AC 控制器（Access Controller）
- AP 分组 / 批量配置
- AP 固件升级
- Mesh / 快速漫游 / 漫游灵敏度
- 信道扫描 / 干扰分析 / 无线网优
- MLO（WiFi 7）

### 永久防护
- `scripts/check_no_wireless_ac.py` 与 `quality_gate.sh` 会阻止：
  - `mgmtd/internal/ac`、`mgmtd/cmd/ac`
  - `web/src/views/APManage.vue`、`WirelessAC.vue`、`Mesh.vue`、`WirelessOptimize.vue`
  - `mgmtd/internal/wireless/ac*.go`
  - 从 `server.go` 注册 `/api/v1/wireless/ac*`、`/api/v1/ac*`、`/api/v1/ap*`
- 如未来确实需要 AC，请新建独立项目，不要在本仓库恢复。

## 写端点收到空 JSON 对象 `{}` 一律拒绝（422）

决定日期：2026-12-06
状态：生效中，有测试守卫

### 原因

对 156 个写端点各发一次 `{}`，29 个返回 2xx，其中 12 个会把已有配置**整份覆盖成空**：

```
POST /objects/groups        {} → {"groups":[],"saved":true}      所有对象分组被清空
POST /behavior/exempt       {} → {"exempts":[],"saved":true}     豁免列表被清空
POST /policy/domain-rules   {} → 域名分流规则被清空
POST /dns/multiline         {} → lines:null 多线路 DNS 被清空
POST /l3-apps               {} → enabled:false 关掉 L3 应用识别
POST /alg                   {} → 全部 false 关掉所有 ALG
POST /portal/config         {} → enabled:false 关掉认证门户
POST /technitium/config、/exitpool/config、/auth/wechat/config 同理
POST /ha/config             {} → {"status":"ok"} 什么都没做却报成功
```

根因是统一的：handler 用 `json.Decode` 解进结构体，`{}` 解码成功、所有字段是零值，
校验逻辑看"0 个分组"也合法，于是整份覆盖写成空。前端只要误调用一次，配置就没了，
而且界面显示"已保存"。

### 判据

判的是**有没有字段**，不是"列表是不是空"：

| 请求体 | 处理 | 理由 |
|---|---|---|
| `{}` / `null` / 空串 | **422** | 没有任何字段，不可能是有人意的配置请求 |
| `{"groups":[]}` | 放行 | 显式提交空数组 = 用户主动清空，合法 |
| 动作型端点（apply/stop/refresh/check/…） | 放行 | 参数来自已存配置，body 本来就是空的 |

### 实现

`mgmtd/internal/server/empty_body_guard.go`，挂在 `s.auth()` 中间件里
（鉴权之后、handler 之前——未授权请求不该从 422/401 的差异里探出端点行为）。

覆盖 207 个写端点中的 206 个（唯一例外是 login，它本来就该接受未授权请求）。

### 为什么不逐个改 handler

12 个危险端点的缺陷是**同一个**，逐个改一定会漏；而且以后新加的端点还会踩。
守卫对新端点默认生效（fail-closed），白名单显式声明"这个端点允许空 body"，
本身也是一份文档。

### 永久防护

- `empty_body_guard_test.go`：16 个用例，覆盖 `{}`/`null`/空白/显式空数组/
  白名单/GET/DELETE/数组/非法 JSON/PUT，并验证**放行时 body 必须完整**
  （守卫为判空读了一遍 body，没拼回去会让所有写端点的参数静默丢失）。
- 白名单分两层：精确路径 map（动作型端点）+ 后缀列表（`/stop`、`/apply` 等，
  兜住 `/tools/capture/{id}/stop` 这种资源标识在路径里的端点）。
- **新增配置型端点时不要加进白名单**——它就该拒绝空 body。

## 审计中发现、评估后明确「不改」的四项

决定日期：2026-12-06
状态：已知边界，不是遗漏

### 1. `acl.RenderNft` 链尾的无条件 `accept`

审计说它"silently defeats drop rules"。实际上它等价于 `policy accept`：
nft 顺序匹配，用户配的 drop 规则在它之前，照常生效；只有**没有命中任何规则**的
包才走到它。改成默认拒绝会让用户在页面上删错一条规则就把自己锁在门外。

真正需要"默认拒绝"的场景，应该给 ACL 增加显式的 policy 字段，而不是把链尾
改成 `drop`——那是把"防锁死"换成"随时锁死"。保留现状。

### 2. `portal` 的 `tcp dport <门户端口> accept` 在 forward 链

审计说门户端口应该在 input 链（门户服务在路由器自己身上）。这个判断是对的，
但**在当前架构下改不了**：input 上如果用户的防火墙规则先 drop 了 8080，
portal 表里再 accept 也没用（nft 的 accept 不是终态，前序链 drop 就结束了）。
要真正解决，需要 firewall 渲染时知道门户端口并主动放行，而不是 portal 包
自己加一条 input 规则。

保留现状，因为它对透明转发/DNAT 拓扑仍然有效，删掉反而会坏。

### 3. htb 根 qdisc 的 `del` + `add` 之间有毫秒级限速空窗

`tc qdisc replace` 在 htb 根上第二次调用会报 `Change operation not supported`
（已实测），所以只能 del + add。要消除空窗得改成 `qdisc change` + 逐 class
增删，复杂度高、收益是"调限速时少闪断几毫秒"。

保留现状。注意：nft 侧（quota / portal / webfilter）的空窗已经用单事务消除了，
tc 侧做不到。

### 4. `firewall` 应用失败后用 `sudo -n` 重试

审计说这依赖"重启即消失的运行时表"。这是**故意的救急路径**：nft 失败时
防火墙可能处于半应用状态，sudo 重试让最后一次尝试更有机会成功。
失败仍然如实返回错误，不吞。

### 附：限速单位仍分三处

quota 用 packet-rate（1500 字节满包折算）、client-limit 用 kbit 直译、
qos 用 mbit。三处换算**都已核对正确**（quota 的 1900 包/Mbit 错值已改成
83 包/Mbit），只是表述方式不同。统一成同一套需要改前端文案和已有配置的语义，
收益是"看起来整齐"，不动。
