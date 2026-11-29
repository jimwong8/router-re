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
