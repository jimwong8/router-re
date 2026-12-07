# w11-scan-roam — 无线扫描端点 + SSID 802.11r 字段

## 任务 id
**w11-scan-roam**

## 任务概述
实现无线扫描端点 + SSID 802.11r 字段。

## 变更文件

### 1. mgmtd/internal/wireless/ssid.go
- **SSID 结构体**新增 802.11r 字段：
  - `FtEnabled bool` - 是否启用快速漫游
  - `MobilityDomain string` - 4 位十六进制（8字符）字符串
  - `FtReassociationTimeout int` - 秒数，0 表示不写入配置

- **Validate()** 新增 802.11r 校验规则：
  - ft_enabled=true 时 mobility_domain 不能为空
  - mobility_domain 必须是 4 位十六进制串（8字符）
  - ft_reassociation_timeout 不能为负数

- **RenderHostapd()** 新增 802.11r 渲染：
  - ft_enabled=true 时输出 `ieee80211r=1`
  - 输出 `mobility_domain=<hex>`
  - ft_reassociation_timeout > 0 时输出 `ft_reassociation_timeout=<seconds>`
  - wpa_supplicant 渲染保持不变（默认不需要这些字段）

### 2. mgmtd/internal/wireless/scan.go (新增文件)
- **ScanResult 结构体**：代表单个 AP 的扫描结果
  - BSSID, SSID, Channel, Signal, Encryption
  - FtEnabled, MobilityDomain, FtReassociationTimeout（802.11r 字段）

- **ParseScanOutput(output string) []ScanResult**：解析 `iw dev <iface> scan dump` 输出
  - 按 BSS 块分割
  - 解析 SSID/BSSID/信道/信号/加密方式
  - 解析 802.11r 字段（mobility_domain, ft_reassociation_timeout）
  - 按信号强度降序排序
  - 无 iw 二进制或无扫描结果返回空列表（与执行失败严格区分）

### 3. mgmtd/internal/server/scan_routes.go
- **GET /api/v1/wireless/scan?iface=<name>**：无线扫描端点
  - iface 必填，合法性校验（字母数字下划线，禁止 ../空格）
  - 执行 `iw dev <iface> scan dump`（ctx 超时 15s）
  - 用 execx 切片参数调用（不拼 shell 字符串）
  - 无 iw 二进制 → 503/13971 说明 "iw 未安装"
  - 设备不存在/非无线设备 → 422/13971 带 iw 原始错误摘要
  - 扫描无结果 → 200 空列表
  - 响应格式：
    ```json
    {
      "iface": "wlan0",
      "count": 3,
      "aps": [
        {
          "bssid": "aa:bb:cc:dd:ee:ff",
          "ssid": "MyNetwork",
          "channel": 6,
          "signal": -45,
          "encryption": "wpa2"
        }
      ]
    }
    ```

### 4. mgmtd/internal/wireless/scan_test.go (新增文件)
- TestParseScanOutput: 基础扫描输出解析
- TestParseScanOutputWithFT: 802.11r 扫描解析
- TestParseScanOutputEmpty: 空输入处理
- TestParseScanOutputNoResults: 无 BSS 块处理
- TestParseScanOutputOpenNetwork: 开放网络识别
- TestParseScanOutputWPA2Network: WPA2 网络识别

### 5. mgmtd/internal/wireless/ft_test.go (新增文件)
- TestRenderHostapdFT: FT 渲染验证
- TestRenderHostapdFTNoTimeout: 0 超时不写入
- TestValidateFTValid: 有效 FT 校验
- TestValidateFTNoMobilityDomain: 缺少 mobility_domain 校验
- TestValidateFTInvalidMobilityDomainLen: 长度校验
- TestValidateFTInvalidMobilityDomainChars: 十六进制校验
- TestValidateFTNegativeTimeout: 负数校验
- TestSSIDFTJSONTags: JSON 序列化

## 扫描响应样例结构
```json
{
  "iface": "wlan0",
  "count": 2,
  "aps": [
    {
      "bssid": "00:11:22:33:44:55",
      "ssid": "MyNetwork",
      "channel": 6,
      "signal": -45,
      "encryption": "wpa2",
      "ft_enabled": true,
      "mobility_domain": "01020304",
      "ft_reassociation_timeout": 100
    },
    {
      "bssid": "aa:bb:cc:dd:ee:ff",
      "ssid": "GuestNetwork",
      "channel": 11,
      "signal": -65,
      "encryption": "open"
    }
  ]
}
```

## 802.11r 渲染规则
hostapd 配置渲染示例：
```
interface=wlan0
ssid=RoamingNet
hw_mode=g
channel=1
wpa=2
rsn_pairwise=CCMP
wpa_key_mgmt=WPA-PSK
wpa_passphrase=secret12345
vlan_id=100
ieee80211r=1
mobility_domain=01020304
ft_reassociation_timeout=100
```

wpa_supplicant 侧：默认不需要这些字段，保持空即可。

## 测试结果
- `CGO_ENABLED=1 go build ./...`：rc=0 ✅
- `go test ./internal/wireless/ -v`：PASS ✅
  - TestParseScanOutput ✅
  - TestParseScanOutputWithFT ✅
  - TestParseScanOutputEmpty ✅
  - TestParseScanOutputNoResults ✅
  - TestParseScanOutputOpenNetwork ✅
  - TestParseScanOutputWPA2Network ✅
  - TestRenderHostapdFT ✅
  - TestRenderHostapdFTNoTimeout ✅
  - TestValidateFTValid ✅
  - TestValidateFTNoMobilityDomain ✅
  - TestValidateFTInvalidMobilityDomainLen ✅
  - TestValidateFTInvalidMobilityDomainChars ✅
  - TestValidateFTNegativeTimeout ✅
  - TestSSIDFTJSONTags ✅
- `go test ./internal/server/ -v`：PASS ✅
  - TestAllSourceRoutesAreRegistered ✅ (549 条路由全部真实注册，包含 /api/v1/wireless/scan)
  - TestWirelessClientsRouteRegistered ✅

## 路由注册
- 已在 `server.go:450` 预建 `s.registerScanRoutes(s.mux)`
- scan_routes.go 只实现 handler，不修改 server.go

## 错误码使用
- errScanFailed = 13971 (保留原占位码)
- 503: iw 未安装
- 422: 参数无效 / 扫描失败
- 200: 成功（包括空结果列表）
## 主控复核注记（2026-12-08）

主控复核：internal/wireless 测试 PASS（扫描解析+FT 渲染）；活体探针 GET /wireless/scan?iface=wlan0（本机无此设备）返回 422/13971 带 iw 原始错误摘要，诚实失败不伪造；SSID 的 ft_enabled/mobility_domain(8位十六进制校验)/ft_reassociation_timeout 与 hostapd 渲染在 ssid.go 中确认存在。
