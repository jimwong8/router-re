# Changelog

本文件记录 router-re 的波次级变更。格式参考
[Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [Semantic Versioning](https://semver.org/lang/zh-CN/)。
更细的批次清单见 `docs/CHANGELOG-20261029.md` 与 `docs/api-reference.md`。

## [Unreleased]

### Added

- **wave13（2026-12-08）** 覆盖清零收尾：AC 设备删除端点、前端导航审计（`docs/wave13-*.md`）；
  云端管理中心双入口（`cloud.html` + `cloud-main.ts`）完整性核查，确认独立 chunk、
  go:embed 产物与 `/cloud/v1/*` 15 个调用逐条对应。
- **wave12（2026-12-08）** Portal 卡密认证（`CODE:PASSWORD`，核销锁内持久化）、
  AC AP 侧设备 Token（`POST/GET /api/v1/ac/token` + `X-AC-Token` 常量时间鉴权，
  未设 token 时只认管理员）、扫描与 Mesh 前端页面、覆盖复审 97.7%。
- **wave11（2026-12-08）** 轻量 AC（AP 注册表 / 模板 / 配置拉取 / 心跳）、
  无线扫描与 802.11r 漫游、Mesh 核心与页面、Portal 网关前端。
- **wave10（2026-12-08）** 覆盖清零剩余 83 个端点；Portal 短信 / 微信网关全链路接线。
- **wave09（2026-12-08）** 修复五个真实缺口 + 三组端点覆盖补齐；
  云控制台修复批次（设备退出地理、跨设备批量 API 调用、设备页返回入口）。
- **第七波（2026-12-08）** IPv6 地址 `*` 模糊模式与动态前缀策略自动跟随（`AddrInput` 组件）。
- **2026-12-07** IPv6 防火墙 / 告警规则 / 多云 DDNS；告警引擎 + IPv6 联动；
  备份「真恢复」（修复备份无鉴权、VLAN 空槽、恢复只校验不落地）。
- **2026-12-07** iKuai 配置导入接线、conntrack 降级、端点契约修正。
- **2026-12-06** 端口列表 / 分组接入 ACL 与限速、DNS 强制代理、地址池用量。
- **2026-12-05** 云控制台：设备实际出口地区解析、跨设备批量执行、设备页返回入口；
  agent 独立账号（改密不再切断隧道）。

### Changed

- **2026-12-08** 文档一致性守护 `internal/docsync` + `GET /api/v1/docs/consistency`
  （已清零批次覆盖、过期 ❌ 白名单、CHANGELOG 批次、逐节项数一致性）。
- **2026-11-29** 无线 AC 取消固化为永久设计约束（不再计为缺口）。

### Fixed

- **2026-12-06** HTB 吞错收窄；MAC 白名单不再切断已建立连接；fwmark 位域修正。
- **2026-12-05** 窄屏汉堡菜单真实打开侧边栏。

## [0.1.0] - 2026-10-27 至 2026-12-06（内部开发版，未打 tag）

初始骨架到功能全覆盖：

- **基础（2026-10-27）** 项目骨架 + health、argon2id + JWT 鉴权、UCI 配置存储、
  nftables 防火墙渲染、REST API 整合、Vue3 前端骨架。
- **p99–p124 功能批次（26 批）** VLAN、DHCPv6/RA、DHCP 静态绑定与自定义选项、
  DNS 设置、静态/策略路由（双栈合并 + 真实命中数 + 对账）、DDNS（5 服务商）、
  VPN 客户端、连接数限制、ARP/MAC 黑白名单、网址过滤、流量审计、iPerf、
  WOL、tcpdump 抓包、SNMP v2c/v3、frp、路由器重启（confirm 门禁）、子网换算、
  FTP、任务队列、双机热备、SMS 网关、端口镜像/多线负载/端口触发/ALG/mDNS 中继。
- **质量** 错误码去重（conflicts=0）、168 用例模糊测试无 500/panic、
  文档收口与逐项对照表翻案。
- 批次明细：`docs/CHANGELOG-20261029.md`；接口清单：`docs/api-reference.md`。

> 版本约定：`web/package.json` 为 `0.1.0`；二进制版本由
> `-ldflags "-X main.Version=x.y.z"` 注入，未注入时为 `dev`，
> 经 `GET /api/v1/health` 的 `version` 字段暴露。
