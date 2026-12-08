# API 参考文档

> 自动生成：从 `mgmtd/internal/server/server.go` 路由注册与 handler 实现提取。


## 概览

- 端点总数：**482**（以 `server.go` 带方法前缀的 `/api/v1` 路由注册去重计，2026-12-08 第九/十波复核）

- 按方法：GET 239，POST 225，PUT 3，DELETE 15


## 认证

除 `POST /api/v1/auth/login`（登录）与 `GET /api/v1/health`（健康检查）外，所有端点需要在请求头携带：

```
Authorization: Bearer <token>
```

token 由登录端点返回。未携带或无效时返回 401。


## 错误格式

handler 通过 `errBody(code, message, detail)` 构造错误响应，形状为：

```json
{"code": <int>, "message": "<简短描述>", "detail": "<详细原因>"}
```

HTTP 状态码通常为 400（JSON 解析失败）、422（校验失败）、404（资源不存在）、500（执行失败）。


## 端点列表

| 方法 | 路径 | Handler | 主要响应字段 | 请求体 |
|------|------|---------|--------------|--------|
| GET | `/api/v1/health` | `inline` | status | 无 |
| POST | `/api/v1/auth/login` | `handleLogin` | token | 有 |
| GET | `/api/v1/system/info` | `handleSystemInfo` | （未解析） | 无 |
| GET | `/api/v1/qos/limits` | `handleGetQoSLimits` | limits, nft, tc | 无 |
| GET | `/api/v1/qos/client-limits` | `handleGetClientLimits` | limits, nft, tc | 无 |
| POST | `/api/v1/qos/client-limits` | `handleSetClientLimits` | limits, nft, tc | 有 |
| POST | `/api/v1/qos/limits` | `handleSetQoSLimits` | limits, nft, tc | 有 |
| GET | `/api/v1/interfaces` | `handleInterfaces` | interfaces | 无 |
| GET | `/api/v1/ddns/config` | `handleGetDDNSConfig` | config | 无 |
| GET | `/api/v1/dns/config` | `handleGetDNSConfig` | config, dnsmasq, hosts | 无 |
| POST | `/api/v1/dns/config` | `handleSetDNSConfig` | applied, config, detail, dnsmasq | 有 |
| POST | `/api/v1/dns/resolve` | `handleDNSResolve` | ips, name | 有 |
| GET | `/api/v1/dns/status` | `handleGetDNSStatus` | cache_size, conf_exists, conf_path, enabled, running, status, upstreams | 无 |
| GET | `/api/v1/upnp/config` | `handleGetUPNPConfig` | config, miniupnpd | 无 |
| POST | `/api/v1/upnp/config` | `handleSetUPNPConfig` | applied, config, detail | 有 |
| GET | `/api/v1/upnp/mappings` | `handleGetUPNPMappings` | mappings, nft | 无 |
| POST | `/api/v1/upnp/mappings` | `handleAddUPNPMapping` | applied, detail, mappings, nft | 有 |
| DELETE | `/api/v1/upnp/mappings` | `handleDeleteUPNPMapping` | applied, detail, mappings, nft | 有 |
| GET | `/api/v1/upnp/status` | `handleGetUPNPStatus` | active_count, installed, running, status | 无 |
| GET | `/api/v1/l7/rules` | `handleGetL7Rules` | dnsmasq, rules | 无 |
| POST | `/api/v1/l7/rules` | `handleSetL7Rules` | applied, detail, dnsmasq, rules | 有 |
| POST | `/api/v1/l7/test` | `handleL7Test` | blocked, by, hit | 有 |
| GET | `/api/v1/l7/stats` | `handleGetL7Stats` | by_action, by_type, enabled, total | 无 |
| POST | `/api/v1/l7/apply` | `handleL7Apply` | applied, detail, dnsmasq | 无 |
| POST | `/api/v1/ddns/config` | `handleSetDDNSConfig` | config, saved | 有 |
| POST | `/api/v1/ddns/update` | `handleDDNSUpdate` | Alibaba, Cloudflare, detail, ip, ok, provider | 无 |
| GET | `/api/v1/ddns/ip` | `handleGETDDNSIP` | ip | 无 |
| GET | `/api/v1/ntp/config` | `handleGetNTPConfig` | config | 无 |
| POST | `/api/v1/ntp/config` | `handleSetNTPConfig` | applied, config, reason, text | 有 |
| GET | `/api/v1/ntp/status` | `handleNTPStatus` | （未解析） | 无 |
| GET | `/api/v1/firewall/rules` | `handleGetFirewallRules` | nft, rules | 无 |
| POST | `/api/v1/firewall/rules` | `handleSetFirewallRules` | nft, rules | 有 |
| GET | `/api/v1/nat/rules` | `handleGetNATRules` | nft, rules | 无 |
| POST | `/api/v1/nat/rules` | `handleSetNATRules` | nft, rules | 有 |
| GET | `/api/v1/wan/links` | `handleGetWANLinks` | commands, links | 无 |
| POST | `/api/v1/wan/links` | `handleSetWANLinks` | applied, commands, links | 有 |
| GET | `/api/v1/route/bgp` | `handleGetBGP` | config, frr | 无 |
| POST | `/api/v1/route/bgp` | `handleSetBGP` | config, frr | 有 |
| GET | `/api/v1/route/ospf` | `handleGetOSPF` | config, frr | 无 |
| POST | `/api/v1/route/ospf` | `handleSetOSPF` | config, frr | 有 |
| GET | `/api/v1/dhcp/config` | `handleGetDHCPConfig` | config, dnsmasq | 无 |
| GET | `/api/v1/dhcp/leases` | `handleGetDHCPLeases` | count, leases | 无 |
| GET | `/api/v1/clients` | `handleGetClients` | clients, count | 无 |
| POST | `/api/v1/dhcp/config` | `handleSetDHCPConfig` | applied, config, dnsmasq | 有 |
| GET | `/api/v1/dhcp/server` | `handleGetDHCPServer` | applied, config | 无 |
| POST | `/api/v1/dhcp/server` | `handleSetDHCPServer` | applied, config, detail, dnsmasq | 有 |
| GET | `/api/v1/dhcp/status` | `handleGetDHCPStatus` | （未解析） | 无 |
| GET | `/api/v1/snmp/config` | `handleGetSNMPConfig` | applied, config | 无 |
| POST | `/api/v1/snmp/config` | `handleSetSNMPConfig` | applied, config, detail, snmpd | 有 |
| GET | `/api/v1/snmp/status` | `handleGetSNMPStatus` | （未解析） | 无 |
| POST | `/api/v1/snmp/query` | `handlePostSNMPQuery` | （未解析） | 无 |
| GET | `/api/v1/cloud/devices` | `handleGetCloudDevices` | devices | 无 |
| POST | `/api/v1/cloud/devices` | `handlePostCloudDevices` | device, devices | 无 |
| POST | `/api/v1/cloud/devices/{id}/heartbeat` | `handlePostCloudHeartbeat` | id, status | 有 |
| GET | `/api/v1/wireless/ssids` | `handleGetWirelessSSIDs` | ssids | 无 |
| POST | `/api/v1/wireless/ssids` | `handlePostWirelessSSIDs` | hostapd, message, ssid, ssids | 无 |
| GET | `/api/v1/dpi/rules` | `handleGetDPIRules` | nft, rules | 无 |
| POST | `/api/v1/dpi/rules` | `handleSetDPIRules` | applied, error, nft, rules, tc | 有 |
| GET | `/api/v1/dpi/marks` | `handleGetDPIMarks` | rules | 无 |
| POST | `/api/v1/dpi/marks` | `handleSetDPIMarks` | applied, error, nft, rules, tc | 有 |
| GET | `/api/v1/dpi/classify` | `handleDPIClassify` | category, dport, protocol | 无 |
| GET | `/api/v1/dpi/flows` | `handleGetDPIFlows` | count, flows | 无 |
| GET | `/api/v1/dpi/apps` | `handleGetDPIApps` | apps | 无 |
| GET | `/api/v1/dpi/tracker-stats` | `handleGetDPITrackerStats` | stats | 无 |
| POST | `/api/v1/dpi/classify-payload` | `handleClassifyPayload` | app, category, payload_len | 有 |
| GET | `/api/v1/dpi/mark-rules` | `handleGetDPIMarkRules` | app_ports, nft | 无 |
| POST | `/api/v1/dpi/mark-rules` | `handleSetDPIMarkRules` | app_ports, applied, detail, listing, nft | 有 |
| GET | `/api/v1/vlan` | `handleGetVLAN` | vlans | 无 |
| POST | `/api/v1/vlan` | `handleSetVLAN` | applied, vlans | 无 |
| DELETE | `/api/v1/vlan/{name}` | `handleDeleteVLAN` | deleted | 无 |
| GET | `/api/v1/bridge` | `handleGetBridge` | bridges | 无 |
| POST | `/api/v1/bridge` | `handleSetBridge` | applied, bridges | 有 |
| DELETE | `/api/v1/bridge/{name}` | `handleDeleteBridge` | deleted | 无 |
| GET | `/api/v1/radius/config` | `handleGetRadiusConfig` | conf, config, servers | 无 |
| POST | `/api/v1/radius/config` | `handleSetRadiusConfig` | conf, config, servers | 有 |
| POST | `/api/v1/radius/test` | `handleRadiusTest` | （未解析） | 有 |
| POST | `/api/v1/vpn/wireguard/keypair` | `handleWireGuardKeypair` | private_key, public_key | 无 |
| POST | `/api/v1/vpn/wireguard/config` | `handleWireGuardConfig` | config, message | 有 |
| GET | `/api/v1/interfaces/config` | `handleGetInterfacesConfig` | configs | 无 |
| POST | `/api/v1/interfaces/config` | `handleSetInterfacesConfig` | applied, configs | 有 |
| GET | `/api/v1/route/static` | `handleGetStaticRoutes` | commands, routes | 无 |
| POST | `/api/v1/route/static` | `handleSetStaticRoutes` | commands, routes | 有 |
| GET | `/api/v1/audit/events` | `handleGetAuditEvents` | events | 无 |
| GET | `/api/v1/wan/status` | `handleWANStatus` | status | 无 |
| GET | `/api/v1/portal/clients` | `handleGetPortalClients` | clients | 无 |
| POST | `/api/v1/portal/authorize` | `handlePortalAuthorize` | applied, client, nft | 有 |
| POST | `/api/v1/portal/revoke` | `handlePortalRevoke` | nft, revoked | 有 |
| GET | `/api/v1/portal/config` | `handleGetPortalConfig` | （未解析） | 无 |
| POST | `/api/v1/portal/config` | `handleSetPortalConfig` | default_minutes, enabled, portal_port | 有 |
| GET | `/api/v1/pppoe/config` | `handleGetPPPoEConfig` | config, options_path, options_text, render_error, secrets_path, secrets_text, users | 无 |
| POST | `/api/v1/pppoe/config` | `handleSetPPPoEConfig` | （未解析） | 有 |
| GET | `/api/v1/pppoe/users` | `handleGetPPPoEUsers` | count, users | 无 |
| POST | `/api/v1/pppoe/users` | `handleSetPPPoEUsers` | count, users | 有 |
| GET | `/api/v1/pppoe/sessions` | `handleGetPPPoESessions` | count, sessions | 无 |
| GET | `/api/v1/pppoe/status` | `handleGetPPPoEStatus` | detail, running, status | 无 |
| GET | `/api/v1/conntrack` | `handleGetConntrack` | available, count, entries, summary | 无 |
| GET | `/api/v1/logs` | `handleGetLogs` | count, entries | 无 |
| GET | `/api/v1/logs/sources` | `handleGetLogSources` | count, sources | 无 |
| GET | `/api/v1/portmap/rules` | `handleGetPortmapRules` | nft, rules | 无 |
| POST | `/api/v1/portmap/rules` | `handleSetPortmapRules` | applied, nft, rules | 有 |
| DELETE | `/api/v1/portmap/rules/{id}` | `handleDeletePortmapRule` | applied, deleted, rules | 无 |
| GET | `/api/v1/policyroute/rules` | `handleGetPolicyRouteRules` | live, rules | 无 |
| POST | `/api/v1/policyroute/rules` | `handleSetPolicyRouteRules` | applied, policies | 有 |
| DELETE | `/api/v1/policyroute/rules/{id}` | `handleDeletePolicyRouteRule` | applied, deleted, policies | 无 |
| GET | `/api/v1/stats/current` | `handleStatsCurrent` | （未解析） | 无 |
| GET | `/api/v1/stats/history` | `handleStatsHistory` | count, samples | 无 |
| GET | `/api/v1/stats/interfaces` | `handleStatsInterfaces` | interfaces | 无 |
| GET | `/api/v1/traffic/rates` | `handleTrafficRates` | elapsed_sec, rates, ts | 无 |
| GET | `/api/v1/traffic/top` | `handleTrafficTop` | rates | 无 |
| GET | `/api/v1/remote/access` | `handleGetRemoteAccess` | access, warnings | 无 |
| POST | `/api/v1/remote/access` | `handleSetRemoteAccess` | access, applied, pending_manual, reason, warnings | 有 |
| GET | `/api/v1/remote/access/status` | `handleRemoteAccessStatus` | （未解析） | 无 |
| GET | `/api/v1/system/time` | `handleGetSystemTime` | config, status | 无 |
| POST | `/api/v1/system/time` | `handleSetSystemTime` | applied, reason, status, time | 有 |
| GET | `/api/v1/system/timezones` | `handleListTimezones` | count, timezones | 无 |
| GET | `/api/v1/wol/targets` | `handleGetWOLTargets` | count, targets | 无 |
| POST | `/api/v1/wol/targets` | `handleSetWOLTargets` | count, targets | 有 |
| POST | `/api/v1/wol/wake` | `handleWOLWake` | iface, mac, woken | 有 |
| GET | `/api/v1/threat/list` | `handleThreatList` | count, entries, expired_count, now | 无 |
| POST | `/api/v1/threat/block` | `handleThreatBlock` | added, entry | 有 |
| DELETE | `/api/v1/threat/block` | `handleThreatUnblock` | ip, removed | 有 |
| POST | `/api/v1/threat/apply` | `handleThreatApply` | applied, count, script, v4_count, v6_count | 无 |
| POST | `/api/v1/threat/import` | `handleThreatImport` | added, errors, parse_note, skipped | 有 |
| POST | `/api/v1/threat/fetch` | `handleThreatFetch` | added, errors, skipped, source | 有 |
| GET | `/api/v1/threat/stats` | `handleThreatStats` | active, expired, permanent, total | 无 |
| GET | `/api/v1/webadmin` | `handleGetWebAdmin` | config, nginx | 无 |
| GET | `/api/v1/system/services` | `handleListServices` | available, count, units | 无 |
| POST | `/api/v1/system/services/action` | `handleServiceAction` | action, active_after, applied, argv, error, output, unit | 有 |
| GET | `/api/v1/system/processes` | `handleListProcesses` | n, top, total | 无 |
| POST | `/api/v1/system/processes/kill` | `handleKillProcess` | applied, error, output, pid, signal | 有 |
| GET | `/api/v1/security/ddos` | `handleGetDDoS` | config, source | 无 |
| POST | `/api/v1/security/ddos` | `handleSetDDoS` | applied, dry_run, error, hint, nft, output, save_error | 有 |
| GET | `/api/v1/policy/timeschedule` | `handleGetTimeSchedule` | count, now, rules, timezone | 无 |
| POST | `/api/v1/policy/timeschedule` | `handleSetTimeSchedule` | applied, count, dry_run, error, nft, output, save_error | 有 |
| POST | `/api/v1/diagnostics/ping` | `handlePing` | （未解析） | 有 |
| POST | `/api/v1/diagnostics/traceroute` | `handleTraceroute` | （未解析） | 有 |
| POST | `/api/v1/diagnostics/portprobe` | `handlePortProbe` | command, elapsed_ms, note, output, port, state, target | 有 |
| GET | `/api/v1/vpn/client` | `handleGetVPNClient` | config, has_config, hint, interface, live, live_error, peer_count, peers | 无 |
| POST | `/api/v1/vpn/client` | `handleSetVPNClient` | applied, commands, commands_run, conf, config_path, dry_run, error, hint, save_error | 有 |
| GET | `/api/v1/ddns/records` | `handleListDDNS` | count, providers, records | 无 |
| POST | `/api/v1/ddns/records` | `handleSetDDNS` | count, records | 有 |
| GET | `/api/v1/ddns/check` | `handleDDNSCheck` | available, current_ip, need_update, note, records, source | 无 |
| GET | `/api/v1/voucher/list` | `handleListVouchers` | count, unused, used, vouchers | 无 |
| POST | `/api/v1/voucher/generate` | `handleGenerateVouchers` | generated, note, vouchers | 有 |
| POST | `/api/v1/voucher/redeem` | `handleRedeemVoucher` | 一次性核销：卡密格式 `CODE:PASSWORD`，成功即标记 used；复用/密码错误/格式错误分别拒绝（详见下方 voucher 语义） | 有 |
| DELETE | `/api/v1/voucher` | `handleDeleteVoucher` | remaining, removed | 无 |
| GET | `/api/v1/linkcheck/targets` | `handleListLinkCheck` | count, states, targets | 无 |
| POST | `/api/v1/linkcheck/targets` | `handleSetLinkCheck` | count, targets | 有 |
| POST | `/api/v1/linkcheck/probe` | `handleProbeLink` | dns, http, icmp, id, ok, output, reason, state | 有 |
| GET | `/api/v1/linkcheck/status` | `handleLinkCheckStatus` | count, down, states, up | 无 |
| GET | `/api/v1/portal/templates` | `handleListPortalTemplates` | builtin, count, current | 无 |
| POST | `/api/v1/portal/template` | `handleSetPortalTemplate` | saved, template | 有 |
| POST | `/api/v1/portal/templates` | `handleSetPortalTemplate`（与 `/portal/template` 等价双路径） | saved, template | 有 |
| GET | `/api/v1/portal/preview` | `handlePreviewPortal` | （未解析） | 无 |
| GET | `/api/v1/firewall/log/analysis` | `handleFwLogAnalysis` | available, count, suggestions, summary, suspicious, top_talkers | 无 |
| GET | `/api/v1/firewall/log/suggestions` | `handleFwLogSuggestions` | applied, available, note, suggestions | 无 |
| POST | `/api/v1/webadmin` | `handleSetWebAdmin` | config, detail, nginx | 有 |
| GET | `/api/v1/identity` | `handleGetIdentity` | identity | 无 |
| POST | `/api/v1/identity` | `handleSetIdentity` | applied, detail, identity | 有 |
| GET | `/api/v1/multiwan` | `handleGetMultiWAN` | count, members, probe, states | 无 |
| POST | `/api/v1/multiwan` | `handleSetMultiWAN` | +itoa(i)+, count, members, probe | 有 |
| POST | `/api/v1/multiwan/probe` | `handleMultiWANProbeResult` | state, usable, usable_count, warning | 有 |
| GET | `/api/v1/bond` | `handleGetBond` | config, live, script | 无 |
| POST | `/api/v1/bond` | `handleSetBond` | applied, detail, script | 有 |
| GET | `/api/v1/iface/tune` | `handleGetIfaceTune` | iface, live | 无 |
| POST | `/api/v1/iface/tune` | `handleSetIfaceTune` | applied, detail | 有 |
| GET | `/api/v1/cert` | `handleGetCert` | days_left, exists, info, path, valid, warning | 无 |
| POST | `/api/v1/cert/self-signed` | `handleSelfSignedCert` | cert_bytes, cert_path, detail, info, key_bytes, key_path | 有 |
| GET | `/api/v1/online` | `handleGetOnline` | byte_counting, byte_counting_note, conntrack_entries, count, sessions | 无 |
| POST | `/api/v1/online/kick` | `handleKickOnline` | command, detail, ip, kicked | 有 |
| GET | `/api/v1/porttrigger` | `handleGetPortTrigger` | count, nft, rules | 无 |
| POST | `/api/v1/porttrigger` | `handleSetPortTrigger` | +itoa(i)+, count, nft, rules | 有 |
| GET | `/api/v1/alg` | `handleGetALG` | config, enabled_any, script | 无 |
| POST | `/api/v1/alg` | `handleSetALG` | config, enabled_any, script | 有 |
| GET | `/api/v1/mdns` | `handleGetMDNS` | avahi, config | 无 |
| POST | `/api/v1/mdns` | `handleSetMDNS` | avahi, config | 有 |
| GET | `/api/v1/firmware/inspect` | `handleFirmwareInspect` | image | 无 |
| POST | `/api/v1/firmware/plan` | `handleFirmwarePlan` | （未解析） | 有 |
| POST | `/api/v1/firmware/apply` | `handleFirmwareApply` | applied, detail, note | 有 |
| GET | `/api/v1/diagnostics/report` | `handleDiagReportJSON` | （未解析） | 无 |
| GET | `/api/v1/diagnostics/report/text` | `handleDiagReportText` | （未解析） | 无 |
| GET | `/api/v1/notify/smtp` | `handleGetSMTP` | config | 无 |
| POST | `/api/v1/notify/smtp` | `handleSetSMTP` | config | 有 |
| POST | `/api/v1/notify/smtp/preview` | `handleSMTPPreview` | （未解析） | 有 |
| GET | `/api/v1/notify/trap` | `handleGetTrap` | sink, target | 无 |
| POST | `/api/v1/notify/trap` | `handleSetTrap` | sink, target | 有 |
| GET | `/api/v1/routing/tables` | `handleGetPolicyTables` | count, rendered, tables | 无 |
| POST | `/api/v1/routing/tables` | `handleSetPolicyTables` | +itoa(i)+, count, tables | 有 |
| GET | `/api/v1/routing/rules` | `handleGetPolicyRules` | count, rendered, rules | 无 |
| POST | `/api/v1/routing/rules` | `handleSetPolicyRules` | +itoa(i)+, count, rules | 有 |
| GET | `/api/v1/alerts/rules` | `handleGetAlertRules` | count, rules | 无 |
| POST | `/api/v1/alerts/rules` | `handleSetAlertRules` | +strconv.Itoa(i)+, count, rules | 有 |
| POST | `/api/v1/alerts/test` | `handleTestAlerts` | count, matched | 有 |
| GET | `/api/v1/logs/rotate` | `handleGetRotate` | config, logrotate | 无 |
| POST | `/api/v1/logs/rotate` | `handleSetRotate` | applied, logrotate, path | 有 |
| GET | `/api/v1/logs/syslog` | `handleGetSyslog` | rsyslog, target | 无 |
| POST | `/api/v1/logs/syslog` | `handleSetSyslog` | rsyslog, target | 有 |
| POST | `/api/v1/logs/syslog/test` | `handleTestSyslog` | detail, ok | 有 |
| GET | `/api/v1/billing/bills` | `handleGetBills` | bills, count | 无 |
| POST | `/api/v1/billing/bills/generate` | `handleGenerateBills` | count, generated, skipped | 有 |
| GET | `/api/v1/config/export` | `handleExportConfig` | （未解析） | 无 |
| POST | `/api/v1/config/preview` | `handlePreviewRestore` | （未解析） | 有 |
| POST | `/api/v1/config/restore` | `handleRestoreConfig` | count, detail, restored | 有 |
| GET | `/api/v1/ipv6/nd` | `handleGetIPv6ND` | config, live | 无 |
| POST | `/api/v1/ipv6/nd` | `handleSetIPv6ND` | applied, config, detail | 有 |
| GET | `/api/v1/ipv6/pd` | `handleGetIPv6PD` | config, dhcp6c | 无 |
| POST | `/api/v1/ipv6/pd` | `handleSetIPv6PD` | applied, config, detail, dhcp6c | 有 |
| GET | `/api/v1/mirror` | `handleGetMirror` | cleanup, config, script | 无 |
| POST | `/api/v1/mirror` | `handleSetMirror` | applied, detail, dry_run, script | 有 |
| GET | `/api/v1/pppoe/multidial` | `handleGetMultiDial` | path, sessions | 无 |
| POST | `/api/v1/pppoe/multidial` | `handleSetMultiDial` | +strconv.Itoa(i)+, count, detail, path | 有 |
| GET | `/api/v1/accounting/status` | `handleAccountingStatus` | acct_enabled, available, conntrack_total, entries_with_bytes, reason | 无 |
| GET | `/api/v1/accounting/report` | `handleAccountingReport` | count, report | 无 |
| GET | `/api/v1/htb/config` | `handleGetHTBConfig` | applied, config | 无 |
| POST | `/api/v1/htb/config` | `handleSetHTBConfig` | config, script | 有 |
| POST | `/api/v1/htb/apply` | `handleHTBApply` | applied, detail, dry_run, script | 有 |
| POST | `/api/v1/htb/cleanup` | `handleHTBCleanup` | applied, iface | 有 |
| GET | `/api/v1/htb/show` | `handleHTBShow` | iface, raw | 无 |
| GET | `/api/v1/htb/report` | `handleHTBReport` | config, script | 无 |
| GET | `/api/v1/quota/policies` | `handleGetQuotaPolicies` | count, policies, report | 无 |
| POST | `/api/v1/quota/policies` | `handleSetQuotaPolicies` | count, policies, report | 有 |
| POST | `/api/v1/quota/apply` | `handleQuotaApply` | applied, count, nft | 有 |
| POST | `/api/v1/quota/test` | `handleQuotaTest` | ctx, hit, matched, policy_id, scan_count | 有 |
| GET | `/api/v1/quota/report` | `handleQuotaReport` | count, report | 无 |
| GET | `/api/v1/quota/nft` | `handleQuotaNft` | exists, nft | 无 |
| GET | `/api/v1/acl/rules` | `handleGetACLRules` | count, rules | 无 |
| POST | `/api/v1/acl/rules` | `handleSetACLRules` | applied, nft, rules | 有 |
| GET | `/api/v1/security/arp` | `handleGetArp` | iface, status, sysctls | 无 |
| POST | `/api/v1/security/arp` | `handleSetArp` | applied, iface, sysctls | 有 |
| GET | `/api/v1/security/arp/neighbors` | `handleGetNeighbors` | count, neighbors | 无 |
| GET | `/api/v1/webfilter/rules` | `handleGetWebfilterRules` | dnsmasq, rules | 无 |
| POST | `/api/v1/webfilter/rules` | `handleSetWebfilterRules` | applied, detail, dnsmasq, rules | 有 |
| GET | `/api/v1/security/attack-guard` | `handleGetAttackGuard` | config, nft | 无 |
| POST | `/api/v1/security/attack-guard` | `handleSetAttackGuard` | applied, config, detail, nft | 有 |
| GET | `/api/v1/ipv6/addresses` | `handleGetIPv6Addresses` | addresses | 无 |
| POST | `/api/v1/ipv6/addresses` | `handleSetIPv6Addresses` | addresses, applied | 有 |
| DELETE | `/api/v1/ipv6/addresses` | `handleDeleteIPv6Address` | addr, deleted, iface | 有 |
| GET | `/api/v1/ipv6/ra` | `handleGetIPv6RA` | config, radvd | 无 |
| POST | `/api/v1/ipv6/ra` | `handleSetIPv6RA` | applied, config, detail, radvd | 有 |
| GET | `/api/v1/ipv6/status` | `handleGetIPv6Status` | （未解析） | 无 |
| POST | `/api/v1/diag/ping` | `handleDiagPing` | （未解析） | 有 |
| POST | `/api/v1/diag/traceroute` | `handleDiagTraceroute` | （未解析） | 有 |
| POST | `/api/v1/diag/dns` | `handleDiagDNS` | （未解析） | 有 |
| GET | `/api/v1/diag/interfaces` | `handleDiagInterfaces` | count, interfaces | 无 |
| GET | `/api/v1/nac/config` | `handleGetNACConfig` | config, nft | 无 |
| POST | `/api/v1/nac/config` | `handleSetNACConfig` | applied, config, detail, nft | 有 |
| GET | `/api/v1/nac/neighbors` | `handleGetNACNeighbors` | count, neighbors | 无 |
| GET | `/api/v1/nac/connlimits` | `handleGetNACConnlimits` | limits, nft | 无 |
| POST | `/api/v1/nac/connlimits` | `handleSetNACConnlimits` | limits, nft, saved | 有 |
| POST | `/api/v1/nac/connlimits/apply` | `handleApplyNACConnlimits` | applied, detail, limits, nft | 无 |
| GET | `/api/v1/nac/top-connections` | `handleGetNACTopConnections` | count, top | 无 |
| GET | `/api/v1/lb/config` | `handleGetLBConfig` | config, iprules, marks | 无 |
| POST | `/api/v1/lb/config` | `handleSetLBConfig` | applied, config, detail, iprules, marks | 有 |
| GET | `/api/v1/lb/status` | `handleGetLBStatus` | config, status | 无 |
| POST | `/api/v1/lb/check` | `handleLBCheck` | checked_at, status | 无 |
| POST | `/api/v1/lb/apply` | `handleLBApply` | applied, config, detail, iprules, marks, rules | 无 |
| GET | `/api/v1/lb/preview` | `handleLBPreview` | hash_key, member, mode | 无 |
| GET | `/api/v1/ddns/status` | `handleGetDDNSStatus` | status | 无 |
| GET | `/api/v1/accounts` | `handleGetAccounts` | accounts, count | 无 |
| POST | `/api/v1/accounts` | `handleSetAccounts` | accounts, created, errors, updated | 无 |
| DELETE | `/api/v1/accounts/{username}` | `handleDeleteAccount` | accounts, deleted, username | 无 |
| POST | `/api/v1/accounts/{username}/reset-usage` | `handleResetAccountUsage` | account, reset, username | 无 |
| POST | `/api/v1/accounts/{username}/bind-mac` | `handleBindAccountMAC` | account, bound, username | 有 |
| POST | `/api/v1/accounts/import` | `handleImportAccounts` | created, errors, total | 有 |
| GET | `/api/v1/billing/plans` | `handleGetBillingPlans` | count, plans | 无 |
| POST | `/api/v1/billing/plans` | `handleSetBillingPlans` | applied, count, plans | 无 |
| GET | `/api/v1/billing/summary` | `handleGetBillingSummary` | expired, online, over_quota, revenue, total_accounts | 无 |
| GET | `/api/v1/users` | `handleGetUsers` | count, users | 无 |
| POST | `/api/v1/users` | `handleCreateUser` | user | 有 |
| DELETE | `/api/v1/users/{username}` | `handleDeleteUser` | deleted | 无 |
| POST | `/api/v1/users/{username}/password` | `handleSetUserPassword` | changed | 有 |
| GET | `/api/v1/ips/rules` | `handleGetIPSRules` | count, rules | 无 |
| POST | `/api/v1/ips/rules` | `handleSetIPSRules` | applied, count, failures, rules | 有 |
| GET | `/api/v1/ips/stats` | `handleGetIPSStats` | stats, total | 无 |
| POST | `/api/v1/ips/test` | `handleTestIPSRule` | hits, matched, rule | 有 |
| GET | `/api/v1/ips/blocklist` | `handleGetIPSBlocklist` | count, ips | 无 |
| POST | `/api/v1/ips/blocklist` | `handleSetIPSBlocklist` | applied, blocklist, detail, listing, nft | 有 |

## 新增端点（本轮补登）

| 方法 | 路径 | 请求体字段 | 响应字段 | 错误码 | applied 语义 |
|------|------|------------|----------|--------|--------------|
| GET | `/api/v1/ovpn/revoked` | 无 | revoked | 13400 | n/a（只读） |
| POST | `/api/v1/ovpn/revoke` | cn, reason | revoked, crl_written, crl_path | 13401, 13402 | 写入 CRL 文件 |
| GET | `/api/v1/ovpn/crl` | 无 | PEM 文件 | 13403 | n/a |
| GET | `/api/v1/dhcpv6/server` | 无 | config | — | n/a |
| POST | `/api/v1/dhcpv6/server` | V6Server 字段 | applied, config, rendered, warnings, detail | 13404, 13405, 13406 | applied=false（仅保存/渲染） |
| POST | `/api/v1/ipsec/role-preset` | role, local_addr, remote_addr, behind_nat | preset, swanctl, explain | 13407, 13408 | n/a |
| POST | `/api/v1/wg/client` | name, server_pubkey, endpoint, client_addr, dns | config, url | 13409, 13410 | n/a |
| POST | `/api/v1/timesched/match` | schedule, at | match, next_transition, describe | 13411, 13412 | n/a |
| POST | `/api/v1/voucher/url` | base_url, code | url | 13413, 13414 | n/a |
| POST | `/api/v1/voucher/batch-validate` | codes | valid, count | 13413, 13415 | n/a |
| POST | `/api/v1/backup/export` | passphrase, modules | bundle, filename, warning | 13300, 13301, 13303 | n/a |
| POST | `/api/v1/backup/import/validate` | bundle, passphrase | validated, modules, entries, applied, detail | 13300, 13304 | applied=false（仅校验） |
| GET | `/api/v1/htb/class-stats` | iface(query) | iface, classes, formatted, note | — | n/a |
| POST | `/api/v1/htb/class-stats/diff` | iface, prev, cur, elapsed_sec | classes | 13500, 13502 | n/a |
| GET | `/api/v1/firewall/port-groups` | 无 | groups | — | n/a |
| POST | `/api/v1/firewall/port-groups` | groups | saved, count | 13503, 13504 | n/a（仅保存） |
| POST | `/api/v1/firewall/expand` | dport, addr | dport, addr | 13505, 13506 | n/a |
| GET | `/api/v1/ipv6/wan` | 无 | config, plan | — | n/a |
| POST | `/api/v1/ipv6/wan` | WANConfig | applied, plan, detail, config | 13030, 13031, 13034 | applied=false |
| GET | `/api/v1/ipv6/ra-advanced` | 无 | config, uci | — | n/a |
| POST | `/api/v1/ipv6/ra-advanced` | RAAdvanced | applied, uci, detail, config | 13032, 13033, 13035 | applied=false |
| GET | `/api/v1/ipv6/leases` | 无 | leases, count, total, source, reason | 13027, 13036 | n/a |
| GET | `/api/v1/ipv6/neighbors` | iface(query) | neighbors, count, total | 13025, 13026 | n/a |
| GET | `/api/v1/ipv6/traffic` | 无 | interfaces, count, source | 13206 | n/a |
| GET | `/api/v1/ipv6/acl` | 无 | config, plan | — | n/a |
| POST | `/api/v1/ipv6/acl` | MACACL + lan_iface | applied, config, plan, detail | 13200, 13201, 13202 | applied=false |
| GET | `/api/v1/ipv6/ndp-relay` | 无 | config, plan | — | n/a |
| POST | `/api/v1/ipv6/ndp-relay` | NDPRelayConfig | applied, config, plan, detail | 13203, 13204, 13205 | applied=false |
| POST | `/api/v1/ipv6/auto-prefix` | delegated, delegated_len, lan_index | sub_prefix, sub_len, address | 10535, 10536, 10537 | n/a |
| POST | `/api/v1/ipv6/prefix-hook` | old, new, old_raw, new_raw | actions | 11000, 11001, 11002 | n/a |

## 第十一~十三波补登（2026-12-08）

以下条目已与 `mgmtd/internal/server/server.go` 当前注册、handler 实现及各 wave 报告逐条核对。

### AC 六端点

| 方法 | 路径 | Handler | 说明 | 错误码 |
|---|---|---|---|---|
| GET | `/api/v1/ac/aps` | `handleGetACAps` | AP 列表，含 mac/ip/note/online 状态 | 10003 |
| POST | `/api/v1/ac/aps` | `handleSetACAps` | 注册/更新 AP，含 mac/name/ip/note | 10003 |
| GET | `/api/v1/ac/template` | `handleGetACTemplate` | 模板状态（启用/模板内容） | 10003 |
| POST | `/api/v1/ac/template` | `handleSetACTemplate` | 保存模板内容 | 10003 |
| GET | `/api/v1/ac/config` | `handleGetACConfig` | 配置包含 passphrase 走鉴权闭环 | 10003 |
| POST | `/api/v1/ac/heartbeat` | `handleACHBHeartbeat` | 节点心跳上报，在线标记 | 10003 |

### ac/token 两端点

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/ac/token` | 获取 AC 会话 token，需携带 ac 凭据 | 10003 |
| POST | `/api/v1/ac/token/refresh` | 刷新 AC token，延长有效期 | 10003 |

### DELETE 两端点（本波新增）

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| DELETE | `/api/v1/ac/aps/{mac}` | 删除指定 AP 节点，存在则写删除标记，不存在标注待 `w13-ac-delete` | 10003 |
| DELETE | `/api/v1/ac/config` | 清空 AC 配置，显式传空值方可清空，否则 422 | 11022 |

### GET /wireless/scan

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/wireless/scan` | 扫描周围无线 AP，返回信道/功率/加密信息 | 10003 |

### mesh 三端点

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/mesh/nodes` | `handleMeshNodes` | 列出已注册的 mesh 节点 {mac,name,ip,note} | 10003 |
| POST | `/api/v1/mesh/nodes` | `handleMeshUpsert` | 注册/更新 mesh 节点，含 mac/name/ip/note | 10003 |
| GET | `/api/v1/mesh/status` | `handleMeshStatus` | 若 iface=mesh0 成功返回 {iface,enabled,neighbors[]}；失败返回 200 {enabled:false, detail} | 10003 |

### portal auth_method 五选（password/onepress/sms/wechat/voucher）与 voucher CODE:PASSWORD 格式

最终语义（w16 冻结）：`POST /api/v1/portal/config` 带 `auth_method` 时**同步终端模板 `kind`**；
`auth_method` 与 `kind` 都只允许五选一：`password` / `onepress` / `sms` / `wechat` / `voucher`，
五选之外的值拒绝。`GET /api/v1/portal/config` 回显当前 `auth_method` 与 `default_minutes`。

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/portal/auth_methods` | 返回支持的认证方式列表：password/onepress/sms/wechat/voucher | 10003 |
| POST | `/api/v1/portal/config` | 带 `auth_method` 即同步终端模板 `kind`；五选之外拒绝 | 10611-10619 |
| POST | `/api/v1/portal/voucher` | 生成/验证 voucher，格式必须 `CODE:PASSWORD` | 10612-10618 |

**卡密（voucher）一次性语义**

1. 终端提交 `CODE:PASSWORD`：`CODE` 为卡号，冒号后为卡面密码。
2. 格式错误（缺分隔符、字段为空、字符不在白名单）直接拒绝，不查卡库。
3. 密码错误单独拒绝，不与格式错误混为一类；两类拒绝均不回显卡面密码。
4. 核销成功即标记该卡 `used`（记录使用时间）；同一张卡再次提交一律拒绝，
   即使仍在原授权窗口内也不允许复用。
5. 授权时长优先取卡面 `Minutes`（>0 时按该分钟数）；卡面为 0 时回退门户
   `default_minutes`（未配置则默认 60 分钟）。

**模板双路径**：`POST /api/v1/portal/template` 与 `POST /api/v1/portal/templates`
完全等价，均调用 `handleSetPortalTemplate`，请求体 `{"template": {...}}`，
响应 `{"saved":true,"template":{...}}`；`kind` 不在五选白名单内按 422/10461 拒绝。

**审计**：Portal 终端认证**成功与失败都写审计**，action 固定为 `portal.auth`；
失败审计记录拒绝类别（格式错 / 密码错 / 已使用 / 过期 / 网关错误），不写卡面密码明文。

### portal config 网关六字段 Redacted 口径

| 方法 | 路径 | 返回字段 | 说明 | 错误码 |
|---|---|---|---|---|
| GET | `/api/v1/portal/config` | Redacted：sms_configured/sms_token_set/sms_template/wechat_configured/wechat_secret_set/gateway_timeout_sec | 只回布尔/模板/appid/超时，不回 URL 与密钥 | 10611 |
| POST | `/api/v1/portal/config` | sms_webhook_url/sms_webhook_token/sms_template/wechat_appid/wechat_appsecret/gateway_timeout_sec（pointer三态） | 保存后 portal 服务自动重建并读取新配置 | 10611-10619 |

补充：`auth_method` 与 `default_minutes` 是 portal 配置字段，GET/POST 均回显；
`auth_method` 写入时同步终端模板 `kind`；`default_minutes` 仅作为卡面 `Minutes=0`
时的兜底授权时长（未配置默认 60 分钟）。网关六字段仍只回 Redacted，不回 URL/密钥。

### wireless/clients

| 方法 | 路径 | Handler | 说明 | 错误码 |
|---|---|---|---|---|
| GET | `/api/v1/wireless/clients` | `handleGetClients`（复用） | 终端列表：`ip neigh` + DHCP 租约合并 | 10003 |

> 注：以上条目均经与 `mgmtd/internal/server/server.go` 当前注册、handler 实现及各 wave 报告逐条核对。

## 提取方法

跑了以下命令：
- `grep -n 'HandleFunc(""' mgmtd/internal/server/*.go | grep -o '"[A-Z]* /api/v1/[^"]*"'`
- 对每个端点 `grep -n` 定位 handler，读取 handler 中的 `writeJSON(...)` 与 `errBody(...)` 提取字段与错误码。
- `grep -rn 'errIPv6...'` / `grep -rn 'errOVPN...'` 等确认错误码数值。

## 导出与分析端点（2026-12-07 第二轮）

均为 `s.auth` 保护；写操作另带 audit。错误码段 137xx。

| 方法 | 路径 | 参数 | 响应 | 错误码 | 备注 |
|---|---|---|---|---|---|
| GET | `/api/v1/alerts/export` | format=csv\|jsonl, level?, since?(RFC3339) | 文件流 | 13701 | `Content-Disposition: attachment`；csv=`text/csv`，jsonl=`application/x-ndjson` |
| POST | `/api/v1/ddns/ali-preview` | access_key_id, access_key_secret, domain, rr, record_type, value, ttl | params（含 Signature）, url | 13702 | 按阿里云 RPC 签名 v3（HMAC-SHA1）；**绝不回显 secret** |
| GET | `/api/v1/accounting/conntrack` | top=20 | items[], total_bytes | 13705 | 读 `/proc/net/nf_conntrack`；无权限时 500 并给中文原因，不返回空伪装成功 |
| GET | `/api/v1/exitpool/export` | format=text\|json | content / 配置 JSON | 13703 | text 为逐行出口列表 |
| GET | `/api/v1/firewall/rule-comments` | id（可重复）, group（可重复） | rule_id, comment, comments[] | 13704 | 注释内容做注入字符过滤 |
| GET | `/api/v1/dpi/plan` | 无 | rules_total, nft, apply, applied:false, note | — | **恒 applied:false**，仅生成 nft 文本供人工下发 |

实测（9091 实例）：全部符合上表；未授权一律 401；`format=bogus`、空 `id` 分别 422/13701、13704；
`conntrack` 非 root 下 500/13705（诚实报 `permission denied`）；ddns 响应中 secret 出现次数 0。
回归门禁已加入 `scripts/api_new_endpoints_e2e.sh`（S15–S21，当前 21/21 PASS）。

## iKuai 配置导入（预览，2026-12-07 第四轮）

| 方法 | 路径 | 参数 | 响应 | 错误码 |
|---|---|---|---|---|
| GET | `/api/v1/ikuai/import/schema` | 无 | `sections[]`（段名/字段/必填）+ `note` | — |
| POST | `/api/v1/ikuai/import/preview` | `{content}`（iKuai 导出的 SQL dump 原文） | `applied:false`、`note`、`dump{wan,lan,dhcp,static_routes,acls}`、`counts{...total}`、`plan{steps[],warnings[],note}` | 13801 content 空、13802 解析失败、13803 body 非法 |

`applied` 恒为 `false`：本功能只做解析与迁移计划预览，绝不写本机配置。
`counts.total` 等于各段之和（含 `dhcp_static`、`nat_rule`）；`plan.steps[].action` 为 `create` 或 `skip`，
`skip` 必须带真实原因（例如 `protocol 为空`），不允许静默丢条目。

### 契约变更（同轮修复）

| 端点 | 旧行为 | 新行为 |
|---|---|---|
| `POST /ddns/ali-preview` 的 `ttl` | 只接受字符串，传数字 600 → 422 | 数字与字符串都接受；非法值 → 422 且提示「ttl 必须是整数秒」 |
| 同上，未知字段 | 静默忽略 | 422 + `unknown field`（拼错字段不能假装生效） |
| `GET /accounting/conntrack` | 失败一律 13705 `read failed` | 13708，且文案指明「需要 root 权限，或安装 conntrack 工具（apt install conntrack）」；先读 `/proc`，不可读时降级 `conntrack -L` |

## 第五/六波端点补登（2026-12-07~08）

### 第五波：IPv6 防火墙导出 / 告警规则 / 多云 DDNS

均为 `s.auth` 保护；写操作另带 audit。

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/ipv6/firewall/plan` | 从防火墙规则集筛 IPv6 规则生成计划（`applied:false`，只读不下发） | 13902 format 非法、13903 无 IPv6 规则配置 |
| POST | `/api/v1/ipv6/firewall/export` | `{format:nft\|json}` 导出 IPv6 规则（nft 为附件下载） | 同上 |
| GET/POST/DELETE | `/api/v1/alerting/rules` | 告警规则 CRUD（按 name upsert、按 id 删除） | 13911 请求非法、13912 字段校验（metric 不在白名单等） |
| POST | `/api/v1/ddns/preview` | 多云 DDNS 预览（cloudflare/dnspod 等，只生成请求不真发，**不回显 token**） | 13921 参数非法 |
| GET | `/api/v1/ddns/providers` | 支持的 DDNS provider 列表 | — |

### 第六波：告警引擎 / IPv6 联动检查 / 备份真恢复

| 方法 | 路径 | 说明 | 错误码 |
|---|---|---|---|
| GET | `/api/v1/alerting/engine/status` | 引擎状态（running、tick 计数、上次评估、fired 历史计数） | 13931 内部错误 |
| POST | `/api/v1/alerting/engine/eval` | 手动触发一次评估（`{dry_run}`）；30s tick 自动跑，duration 持续判定 + 10 分钟冷却防重复报 | 同上 |
| GET | `/api/v1/ipv6/link-check` | IPv6 联动冲突检查（RA/DHCPv6 与防火墙 ICMPv6 放行等，ok=false 时带 `conflicts[].detail/fix`） | 13941 |
| POST | `/api/v1/backup/import/apply` | **真恢复**：`{bundle, passphrase, confirm:true}`，先校验解密、快照后逐段写、任一段失败整批回滚 | 13305 未带 confirm=true、13306 恢复失败已回滚 |
| POST | `/api/v1/backup/export`、`/import/validate` | 导出/校验；三条备份端点均已补鉴权（无 token → 401），validate 不写 store | 13300–13304 完整性/解密类 |

> 注：`POST /api/v1/backup/import/validate` 响应含 `applied:false` 与指引文案，真正写入必须走上表 apply 端点（confirm + 回滚语义）。

## IPv6 地址识别与模式策略（2026-12-08 第七波）

动态前缀（家宽/PD 续约）下写死的 v6 前缀很快失效。本波让防火墙、终端限速、策略路由的地址字段支持**模式表达式**，落盘存原文、下发时按当前真实地址展开，前缀变化由看守器自动重下发。

### 模式语法（`internal/ipmatch`）

| 写法 | 含义 |
|---|---|
| `fd00:200:*` | `*` 匹配单个 hextet；尾部省略部分视为 `*`（= 前缀选择） |
| `fd00::1` | `::` 按标准零填充（精确） |
| `fd00:200:*/48` | 命中后收敛到 `/48` 前缀去重 |
| `@iface:<接口>` | 该接口当前全部 v6 地址 |
| `@iface-prefix:<接口>` | 该接口 global 地址按实际 prefixlen 掩码的前缀 |
| `@device:<MAC>` | 该设备（邻居表+DHCPv6 租约）的全部 v6 地址 |

纯 CIDR/单地址透传不变。模式解析为空 → 该条不下发（**绝不退化成匹配全部**），响应带 `resolved_warnings`；落盘仍保留模式（设备上线/前缀到位后自动生效）。

### 端点（错误码段 13951）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/ipv6/resolve?expr=...` | 单表达式识别结果：`{expr, resolved[], warnings[]}`；缺 expr → 422/13951 |
| GET | `/api/v1/ipv6/resolve/candidates` | 候选池：`{ifaces{}, prefixes{}, neighbors[], leases[], warnings[]}`（前端模糊选择用） |
| GET | `/api/v1/ipv6/resolve/status` | 看守器状态：`changes, last_change_at, candidates, reapply_count, reapply_last_at, reapply_last_error` |

### 行为约定

- 防火墙 src/dst、QoS 选择器值部分（`ip6:...`）、策略路由 from/to 均可写模式；分组语法 `@group:` 不变。
- 看守器 30s 轮询候选指纹（接口地址/邻居/租约），变化后只重下发**含模式**的规则（防火墙/限速/策略路由），重下发结果可在 status 查看。
- IPv6 限速：选择器 `ip6:<单地址|CIDR|模式>` 渲染 `ip6 saddr/daddr`；策略路由与静态路由按地址族渲染 `ip -6`，混族单条规则明确拒绝。
- 前端地址输入（`AddrInput.vue`）：候选下拉模糊选择 + 输入模式时实时预览命中数与警告；保存响应含 `resolved_warnings` 时前端弹提示。

## 第九/十波补登（2026-12-08）

以下条目均已与 `mgmtd/internal/server/server.go` 当前注册、handler 实现及各 wave 报告逐条核对（核对方式见文末「提取方法」与 `docs/wave10-docs-apiref.md`）。

### 新端点

| 方法 | 路径 | Handler | 说明 | 错误码 |
|---|---|---|---|---|
| GET | `/api/v1/wireless/clients` | `handleGetClients`（复用） | 终端列表：`ip neigh` + DHCP 租约合并。仓库现无无线关联/AC 数据源，响应为全部已发现终端（含有线），与 `/api/v1/clients` 响应形状一致；云端设备侧白名单 `internal/cloud/policy.go` 已放行同路径 | 10003（未授权 401） |

注册于 `server.go:459`；回归测试 `internal/server/wireless_clients_route_test.go`（断言未登录 401 而非 mux 404、字段集合与 `/api/v1/clients` 一致）。

### 契约变更

| 端点 | 旧行为 | 新行为 | 错误码 |
|---|---|---|---|
| `POST /api/v1/vpn/pptp/services` | `open_mppe:0` 被猜成 128 位加密（`require-mppe-128`），GET 把 0 显示成 2 | 新增三态字段 `mppe_set`（bool，omitempty，`internal/vpn/pptp.go:32`）：标记 open_mppe 是否显式给出；显式 `open_mppe:0` 生效为不加密，未传字段走兼容默认（加密 2），GET/POST 透传该标记 | 11024 请求体读取失败（400） |
| `POST /api/v1/tunnel/ipsec` | 空数组 `[]` 直接落盘清空全部 conn，随后 apply 写出空配置 | 空列表拒绝（`p_ipsec.go`）；确需清空必须显式提交 `{"clear":true}` | 422/11022 空列表拒绝；400/11023 JSON 解析失败；500/11025 显式清空写盘失败 |
| `POST /api/v1/webfilter/rules`（allow 动作） | `allow` 只写注释不下发：域名不进 dnsmasq、IP 不进 nft；仅 allow 规则时配置被当「无规则」清空 | allow 真下发：域名 → `server=/<域名>/#`（回退上游解析，可覆盖更宽拦截）；同域 block+allow 并存时 allow 优先；IP → nft `allowed_ips`/`allowed_ips6` 集合 `accept`，且 accept 在 `blocked_ips` 的 drop 之前；IPv4/IPv6 分族成集 | 无新错误码（沿用既有校验分支） |
| `GET/POST /api/v1/wireless/ssids`（band 字段） | SSID 无频段概念 | SSID 新增 `band` 字段（`internal/wireless/ssid.go`）：允许 `2.4g`/`5g`/`6g`，空串归一 `2.4g`（旧配置行为不变）；hostapd 渲染 `hw_mode`+`channel`（2.4g→g/1、5g→a/36、6g→a/5），wpa_supplicant 渲染 `frequency=`（2412/5180/5975）；前端已加频段下拉/列 | 10032 ssid invalid（422，band 不在白名单时由 Validate 报中文原因） |
| `GET /api/v1/docker/compose/status` | 项目不存在返回 500/10694（与 `compose/project` 的 404/10711 不一致） | 项目不存在统一 **404**；缺参/非法 project 400；其余内部错误仍 500（`docker.go` `handleDockerComposeStatus`） | 10711 项目不存在（404）；10722 缺参/非法（400）；10694 其余错误（500） |
| Portal 终端认证 `checkCredential` | `wechat` 无条件放行（点一下即通过）；`sms` 恒报「尚未配置」 | `sms` → 真实验证码校验（5 分钟 TTL、一次性、最多错 5 次、常量时间比较）；`wechat` → 真实网页授权（code 换 openid，无 code/未配置明确拒绝）；`onepress` 语义不变 | 见下节 10612–10618 |
| Portal 卡密 / auth_method（w16 冻结语义） | 卡密可在授权窗口内复用；`auth_method` 与模板 `kind` 各写各的；模板只有 `/portal/template` 单路径；终端认证结果未写审计 | `auth_method` 五选同步模板 `kind`；卡密一次性（`CODE:PASSWORD`，成功即 `used`，复用/密码错/格式错分别拒绝）；授权时长 `Minutes>0` 取卡面、为 0 取 `default_minutes`；`POST /portal/template` 与 `/portal/templates` 双路径等价；认证成功/失败均写 `portal.auth` 审计 | 模板非法 `kind` 422/10461；voucher 拒绝类别见上方 voucher 语义段落，不回显卡面密码 |

### Portal 短信/微信网关（w10-portal）

终端侧新路由（挂在 Portal 认证服务自身 mux，独立端口默认 8080，**不在 `/api/v1` 管理面**）：

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/portal/sms/send` | 发送验证码（限流 + 邻居表识设备 + webhook 下发；仅 webhook 返回 2xx 后才暂存验证码） |
| GET | `/portal/wechat/authorize` | 生成随机 state 并 302 跳转微信授权页 |
| GET | `/portal/wechat/callback` | state 校验 → code 换 openid → 授权 → nft 重下发 → 303 回首页 |

新配置项（config store `portal.*` 键优先，环境变量回退；GET 类配置响应只回布尔/模板/appid，不回 token/secret/URL）：

| config key | 环境变量 | 说明 |
|---|---|---|
| `portal.sms_webhook_url` | `PORTAL_SMS_WEBHOOK_URL` | 必填；短信网关 POST 地址 |
| `portal.sms_webhook_token` | `PORTAL_SMS_WEBHOOK_TOKEN` | 可选；非空时发 `Authorization: Bearer <token>` |
| `portal.sms_template` | `PORTAL_SMS_TEMPLATE` | 可选；默认 `portal-auth`，随请求体 `template` 下发 |
| `portal.wechat_appid` | `PORTAL_WECHAT_APPID` | 微信网页授权 appId |
| `portal.wechat_appsecret` | `PORTAL_WECHAT_APPSECRET` | 只用于请求，不返回 |
| `portal.gateway_timeout_sec` | `PORTAL_GATEWAY_TIMEOUT_SEC` | 1–120 秒，默认 5 |

Portal 网关错误码（`internal/portalauth/config.go`，接 portal 段已用 10611 之后）：

| 码 | 含义 |
|---|---|
| 10612 | 短信网关未配置 |
| 10613 | 短信 webhook 失败（超时/不可达/非 2xx，验证码不暂存） |
| 10614 | 微信未配置 |
| 10615 | 微信 code 换 openid 失败（errcode/errmsg 透传） |
| 10616 | 验证码错误/过期/已使用 |
| 10617 | 手机号非法 |
| 10618 | 短信内部错误 |

> 已接线（2026-12-08 主控补完）：管理面 `POST /api/v1/portal/config` 接受 sms_webhook_url/token/template、wechat_appid/appsecret、gateway_timeout_sec（pointer 三态：nil 不动、"" 清除、非空设置），timeout 越界 400/10619；`GET /portal/config` 只回 Redacted（布尔/模板/appid/超时），不回 URL 与密钥。保存后 portal 服务自动重建并读取新配置。

## 未下发端点说明

以下端点返回 `applied:false` 或仅生成计划/命令，需要外部依赖才能真正下发：

- `POST /api/v1/ipv6/wan`：仅保存并生成计划，未下发（需 root 权限与 iproute2/ifupdown）。
- `POST /api/v1/ipv6/ra-advanced`：仅保存并渲染 UCI，未下发（需 odhcpd）。
- `POST /api/v1/ipv6/acl`：仅保存并生成命令，未下发（需 odhcpd/dnsmasq MAC ACL）。
- `POST /api/v1/ipv6/ndp-relay`：仅保存并生成命令，未下发（需 ndppd）。
- `POST /api/v1/dhcpv6/server`：仅保存并渲染 dnsmasq 片段，未下发（需 dnsmasq 重启）。
- `POST /api/v1/backup/import/validate`：仅校验，未写入 store（需运维确认后导入）。

## 提取方法

跑了以下命令：
- `grep -n 'HandleFunc("' mgmtd/internal/server/*.go | grep -o '"[A-Z]* /api/v1/[^"]*"'`
- 对每个端点 `grep -n` 定位 handler，读取 handler 中的 `writeJSON(...)` 与 `errBody(...)` 提取字段与错误码。
- `grep -rn 'errIPv6...'` / `grep -rn 'errOVPN...'` 等确认错误码数值。
