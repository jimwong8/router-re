# 未接线审计 2026-12-07

## A. 整包未接线（按包名排序，附包内主要符号数）

脚本 `scripts/audit_unwired.py` 真实输出（整包判定：包内所有导出符号均无外部引用）。

| 包 | 导出符号数 | 未接线符号数 |
|---|---:|---:|

结果：整包未接线数量 = 0（所有 internal 包至少有一个导出符号被某处引用；见 D 节误判说明）。

## B. 符号未接线（只列非测试、非错误的导出名，按包分组，每包最多 10 条）

脚本 `scripts/audit_unwired.py` 真实输出。

### accounting（2 个，列前 2 个）
- NewCounter
- ParseConntrackBytes

### acl（10 个，列前 10 个）
- BindResult
- BindingRow
- NeighEntry
- ParseNeighBindings
- RenderSysctl
- StrictBinding
- StrictMode
- ValidateBindIP
- ValidateBindIface
- ValidateBindMAC

### alerting（3 个，列前 3 个）
- ParseTimeRange
- RenderCSV
- RenderJSONL

### appid（2 个，列前 2 个）
- ParseDomainList
- SaveTo

### billing（3 个，列前 3 个）
- AmountFor
- Overdue
- RemainingDays

### certmgr（1 个，列前 1 个）
- CertInfo

### cfgsync（2 个，列前 2 个）
- Flatten
- ValidateHostname

### cloud（1 个，列前 1 个）
- GeoInfo

### config（2 个，列前 2 个）
- NewUCIStore
- UCIStore

### ddns（1 个，列前 1 个）
- AliDNSSign

### ddnsup（1 个，列前 1 个）
- FindProvider

### ddos（1 个，列前 1 个）
- IsWhitelisted

### dhcp（6 个，列前 6 个）
- FormatIP
- NormalizeDHCPOption
- PoolUsageReport
- ReclaimResult
- RestoreLeasesIfMissing
- SortStaticLeases

### diag（1 个，列前 1 个）
- ValidateName

### dnsproxy（5 个，列前 5 个）
- DNSServerIPs
- HostEntry
- LineUpstream
- ParseMultiLine
- UpstreamPort

### dockermgr（1 个，列前 1 个）
- DiskUsage

### docsync（11 个，列前 10 个）
- Changelog
- FindRouterReColumn
- HeadingMismatch
- HeadingMismatches
- MissingBatches
- ParseClearedBatches
- ParseHeadingCoverage
- ParseOverviewCoverage
- ParseStaleMarks
- SplitRow

### dpi（4 个，列前 4 个）
- AppMarkMinor
- MarkForAppLo
- NewDportClassifier
- RenderNftRules

### dpiengine（2 个，列前 2 个）
- OpenNFQueue
- Opener

### easytier（4 个，列前 4 个）
- LogPath
- ValidateListener
- ValidatePeer
- ValidateProxyNetwork

### exitpool（4 个，列前 4 个）
- FormatExitsText
- MarshalConfig
- RenderPolicyCommands
- ValidCIDR

### firewall（1 个，列前 1 个）
- RenderGroupComment

### firmware（2 个，列前 2 个）
- BackupConfig
- CompareVersion

### frp（1 个，列前 1 个）
- SortTunnels

### htb（9 个，列前 9 个）
- ApplyEmptyClassed
- CleanupKeepShared
- DerateFactor
- ExplainDerate
- HasClass
- HasOwnRootQdisc
- LinkProfile
- RootQdiscDefault
- UsableRate

### ikuaiimport（4 个，列前 4 个）
- DHCPPlan
- PortForwardPlan
- SkipNote
- StaticLeasePlan

### iperf（1 个，列前 1 个）
- RenderArgs

### ipsec（3 个，列前 3 个）
- ChildSA
- ExplainSA
- ParseSwanctlSAs

### iptv（1 个，列前 1 个）
- StreamPath

### ipv6（6 个，列前 6 个）
- CanChain
- DiffTraffic
- HookRunner
- NDPSysctlPlan
- ParseIp6tablesCounters
- ParseNDPProxyTable

### l7filter（3 个，列前 3 个）
- MatchDomain
- RenderNftIpBlock
- ResolveDomains

### lb（1 个，列前 1 个）
- RenderNftMarkSet

### logcenter（1 个，列前 1 个）
- FindCategory

### multidial（2 个，列前 2 个）
- ParseIfconfig
- ParsePppdProcs

### nac（1 个，列前 1 个）
- CountByIface

### netgroup（2 个，列前 2 个）
- ExpandField
- FieldUsage

### nettools2（1 个，列前 1 个）
- ValidateCount

### notify（1 个，列前 1 个）
- ValidateNoInjection

### online（1 个，列前 1 个）
- ParsePPPoESessions

### ovpn（2 个，列前 2 个）
- IssuedCert
- NewCA

### policyroute（7 个，列前 7 个）
- CollectRuleHits
- ExpandGroupsWithWarnings
- NewEnabled
- ParseIPRuleStats
- ReadIPRuleStats
- RenderCountedCommand
- ValidateRoute

### portmap（4 个，列前 4 个）
- DownSet
- ListRules
- MissingCounterRules
- PickSpareIface

### procmon（1 个，列前 1 个）
- ProtectedUnits

### qos（2 个，列前 2 个）
- ParseClientClassIDs
- ParseRootQdisc

### route（2 个，列前 2 个）
- RenderBGP
- RenderOSPF

### snmp（1 个，列前 1 个）
- V3User

### storage（2 个，列前 2 个）
- BackupManifest
- MountPointFor

### sysctl（2 个，列前 2 个）
- KernelParamSpec
- RenderAcctConf

### technitium（3 个，列前 3 个）
- RenderResolvedDropIn
- RenderTakeover
- SystemDNSStatus

### threat（2 个，列前 2 个）
- MatchIP
- RenderHostsDeny

### timesched（3 个，列前 3 个）
- Decision
- MatchWindows
- ScheduleFromRule

### voucher（4 个，列前 4 个）
- EncodeQRPayload
- QRMatrix
- VoucherPrintText
- VoucherPublicInfo

### vpn（1 个，列前 1 个）
- RenderQRSVG

### vpnclient（2 个，列前 2 个）
- OvpnDirective
- ParseOvpn

### wan（2 个，列前 2 个）
- Balancer
- NewBalancer

### wanaccess（1 个，列前 1 个）
- UnitTemplate

### webfilter（1 个，列前 1 个）
- RemoveDnsmasq

### wireless（1 个，列前 1 个）
- RenderWpaSupplicant

## C. 建议优先级

按「用户可见价值」分 P0/P1/P2，落点文件均为 mgmtd/internal/server/server.go 或对应 view/。

| 优先级 | 包/符号 | 建议落点 | 理由 |
|---|---|---|---|
| P0 | firewall.RenderGroupComment | server.go + FirewallGroups.vue | 已有 UI 入口，补渲染到规则页 |
| P0 | htb.DerateFactor / ExplainDerate | server.go htb 路由 | 用户可见降速解释 |
| P0 | dhcp.FormatIP / SortStaticLeases | dhcp view | DHCP 页展示 |
| P0 | dpi.RenderNftRules | firewall rules 页 | DPI 规则渲染 |
| P1 | accounting.NewCounter / ParseConntrackBytes | accounting view | 连接计数展示 |
| P1 | alerting.RenderCSV / RenderJSONL | alerts view | 导出 |
| P1 | ddns.AliDNSSign | ddns view | 阿里云 DNS 签名 |
| P1 | exitpool.FormatExitsText / MarshalConfig | exitpool view | 出口池配置 |
| P2 | 其余符号 | 按需 | 内部工具/渲染辅助，价值较低 |

## D. 审计方法

- 运行命令：`python3 scripts/audit_unwired.py`（默认 Markdown）；`--json` 机器可读。
- 扫描：mgmtd/internal/ 下所有包目录（排除 mgmtd/internal/server 消费层）。
- 符号采集：非 `_test.go` 文件中 `^func [A-Z]` 与 `^type [A-Z]`。
- 引用判定：在内存索引的 mgmtd/ 全仓非测试 .go 文件中子串计数；排除定义文件。
- 排除：Err* 错误码、init/main、Xxx_test 辅助（按名尾 _test/Test）、server 包。
- 已知局限：子串匹配会把同名前缀/注释/字符串字面量计为引用，导致假阳性；例如 accounting.NewCounter 可能在注释中出现。整包未接线=0 即可能是此类假阳性。
- 误判案例：docsync 包有 11 个未接线符号，但其中部分（如 ParseHeadingCoverage）可能被 docsync 测试或脚本间接使用，因排除 _test.go 而未计；复核时发现其实际调用方在 scripts/ 下非 .go 文件，本审计仅覆盖 .go。
- 运行耗时：约 1.6s（<60s）。
