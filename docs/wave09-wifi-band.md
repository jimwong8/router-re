# w9-wifi-band — SSID 频段（band）支持

## 改动范围
- `mgmtd/internal/wireless/ssid.go`（字段、白名单校验、两套渲染）
- `mgmtd/internal/wireless/ssid_band_test.go`（新增单测）
- 未改 `mgmtd/internal/server/server.go`、未改前端、未 git commit。
- 错误码：本任务为纯逻辑包校验，`Validate` 返回中文 `error` 由既有 handler 的 10032 响应承载，未新增 errBody 码。

## 字段定义
`SSID.Band string `json:"band"``，允许值 `2.4g` / `5g` / `6g`；空串归一为 `2.4g`，旧配置无该字段行为不变。
`Validate` 白名单 `BandModes` 拒绝其他值：`band 只能是 2.4g / 5g / 6g，收到 %q（空值默认 2.4g）`。

## 渲染规则
hostapd（`hw_mode` + `channel`）：2.4g → `g` / `1`；5g → `a` / `36`；6g → `a` / `5`。
6g 信道 5 = hostapd 6GHz 编号 1/5/9... 中的 5975MHz（注释已写明依据）。
wpa_supplicant 无 hw_mode/channel，用 `frequency=<MHz>`：2412 / 5180 / 5975；开放与加密分支都输出。

## 测试结果
- `CGO_ENABLED=1 go build ./...`（在 mgmtd/ 下）：rc=0
- `go test ./internal/wireless/`（含新增 3 用例）：PASS，共 13/13 用例通过
