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
