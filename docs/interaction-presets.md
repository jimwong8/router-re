# 交互预设选项（PresetInput）

## 目标
把全站高频自由文本输入改为“可输入 + 可下拉选择”的预设输入，减少手输 IP、CIDR、接口名、端口、DNS、租期等错误。

## 组件
- `web/src/components/PresetInput.vue`
- 基于 `el-autocomplete`：保留自由输入，聚焦即展示建议，支持模糊过滤、键盘上下选择、回车回填。
- 预设库：`web/src/utils/presets.ts`

## 覆盖范围
| 页面 | 预设字段 |
| --- | --- |
| DHCP | 接口、地址池起止、子网掩码、租期、DNS、静态租约 IP |
| 多线负载 | 接口、网关、探测目标 |
| PPPoE | 接口、服务端地址、地址池、DNS |
| 分流策略 | 目的/来源 CIDR、网关、接口 |
| 智能流控/QoS | 接口、匹配端口、目的网段 |
| 应用识别/DPI | 应用名、端口列表 |
| 链路检测 | 接口、目标主机、探测 URL |
| UPnP | 内外接口、允许网段、内网 IP |
| 多线负载/LB | 成员接口、网关、健康检查目标 |
| 网络/端口映射 | 内网 IP、源/目的 CIDR |
| 高级网络 | 接口、OSPF Area、镜像接口 |
| IPS | 目的端口、封禁 IP |
| 远程唤醒 | 接口、广播地址、隧道本地 IP |
| 告警 | 服务单元、日志关键字、SMTP 主机、SNMP 目标 |
| Technitium | 上游 DNS、拦截列表 URL |
| VPN 服务端 | 服务端地址、DNS、客户端网段、掩码、EasyTier/Tailscale 路由 |
| 安全增强 | 白名单 IP/CIDR、源/目的、端口、接口、域名 |
| IPv6 | 接口 |
| 网络工具 | Ping/Traceroute/端口目标、抓包接口、BPF、iperf 主机、子网 |
| DDNS | 子域名常用值 |

## 验证
- `npm run build` 通过。
- 132 生产页面：`/dhcp` 接口下拉展示 `eth0`、`eth1`、`ens18`、`br-lan` 等，选中后回填 `eth0`。
- `/linkcheck` 新增目标弹窗出现接口/主机建议。
- 批量页面检查：21 个相关页面均渲染 `el-autocomplete` 或按需在弹窗中渲染。
- Qwen3-VL 截图验收 PASS。
