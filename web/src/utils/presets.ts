import type { PresetOption } from '../components/PresetInput.vue';

export type Preset = string | PresetOption;

export const IFACES: Preset[] = [
  { value: 'eth0', label: '第一张网卡' },
  { value: 'eth1', label: '第二张网卡' },
  { value: 'eth2', label: '第三张网卡' },
  { value: 'eth3', label: '第四张网卡' },
  { value: 'ens18', label: '虚拟网卡' },
  { value: 'br-lan', label: 'LAN 网桥' },
  { value: 'br-wan', label: 'WAN 网桥' },
  { value: 'lan', label: 'LAN 逻辑接口' },
  { value: 'wan', label: 'WAN 逻辑接口' },
  { value: 'pppoe-wan', label: 'PPPoE WAN' },
  { value: 'bond0', label: 'Bond 主接口' },
  { value: 'wg0', label: 'WireGuard' },
];

export const DNS_SERVERS: Preset[] = [
  { value: '223.5.5.5', label: '阿里 DNS' },
  { value: '223.6.6.6', label: '阿里 DNS 备用' },
  { value: '119.29.29.29', label: '腾讯 DNS' },
  { value: '180.76.76.76', label: '百度 DNS' },
  { value: '114.114.114.114', label: '114 DNS' },
  { value: '1.1.1.1', label: 'Cloudflare' },
  { value: '1.0.0.1', label: 'Cloudflare 备用' },
  { value: '8.8.8.8', label: 'Google' },
  { value: '8.8.4.4', label: 'Google 备用' },
  { value: '9.9.9.9', label: 'Quad9' },
];

export const DNS_LINES: Preset[] = [
  { value: '223.5.5.5,114.114.114.114', label: '国内双栈' },
  { value: '223.5.5.5,119.29.29.29', label: '阿里+腾讯' },
  { value: '1.1.1.1,8.8.8.8', label: '国际双栈' },
  { value: '223.5.5.5', label: '仅阿里' },
  { value: '114.114.114.114', label: '仅 114' },
];

export const CIDRS: Preset[] = [
  { value: '0.0.0.0/0', label: '全部 IPv4' },
  { value: 'default', label: '默认路由' },
  { value: '10.0.0.0/8', label: 'A 类私网' },
  { value: '172.16.0.0/12', label: 'B 类私网' },
  { value: '192.168.0.0/16', label: 'C 类私网' },
  { value: '192.168.1.0/24', label: '常用 LAN /24' },
  { value: '192.168.0.0/24', label: '备用 LAN /24' },
  { value: '100.64.0.0/10', label: '运营商 CGNAT' },
  { value: '224.0.0.0/4', label: '组播' },
];

export const IP_OR_CIDR: Preset[] = [
  { value: '192.168.1.0/24', label: '常用 LAN' },
  { value: '192.168.0.0/16', label: 'C 类私网' },
  { value: '10.0.0.0/8', label: 'A 类私网' },
  { value: '172.16.0.0/12', label: 'B 类私网' },
  { value: '192.168.1.100', label: '单机 .100' },
  { value: '192.168.1.50', label: '单机 .50' },
  { value: '0.0.0.0/0', label: '全部' },
];

export const SUBNET_BASES: Preset[] = [
  { value: '192.168.20.0', label: '192.168.20.0/24' },
  { value: '192.168.1.0', label: '192.168.1.0/24' },
  { value: '10.8.0.0', label: '10.8.0.0/24' },
  { value: '10.144.0.0', label: '10.144.0.0/24' },
  { value: '172.16.0.0', label: '172.16.0.0/24' },
];

export const HOSTS: Preset[] = [
  { value: '223.5.5.5', label: '阿里 DNS' },
  { value: '114.114.114.114', label: '114 DNS' },
  { value: '1.1.1.1', label: 'Cloudflare' },
  { value: '8.8.8.8', label: 'Google DNS' },
  { value: 'baidu.com', label: '百度' },
  { value: 'qq.com', label: '腾讯' },
  { value: 'github.com', label: 'GitHub' },
];

export const URLS: Preset[] = [
  { value: 'https://www.baidu.com', label: '百度' },
  { value: 'https://www.qq.com', label: '腾讯' },
  { value: 'https://github.com', label: 'GitHub' },
  { value: 'https://www.cloudflare.com/cdn-cgi/trace', label: 'Cloudflare trace' },
  { value: 'http://connect.rom.miui.com/generate_204', label: '小米 204' },
];

export const NETMASKS: Preset[] = [
  { value: '255.255.255.0', label: '/24' },
  { value: '255.255.0.0', label: '/16' },
  { value: '255.0.0.0', label: '/8' },
  { value: '255.255.255.128', label: '/25' },
  { value: '255.255.255.192', label: '/26' },
  { value: '255.255.255.252', label: '/30' },
];

export const LEASE_TIMES: Preset[] = [
  { value: '30m', label: '30 分钟' },
  { value: '1h', label: '1 小时' },
  { value: '6h', label: '6 小时' },
  { value: '12h', label: '12 小时' },
  { value: '24h', label: '1 天' },
  { value: '7d', label: '7 天' },
];

export const PORTS: Preset[] = [
  { value: '80', label: 'HTTP' },
  { value: '443', label: 'HTTPS' },
  { value: '22', label: 'SSH' },
  { value: '53', label: 'DNS' },
  { value: '8080', label: 'HTTP 备选' },
  { value: '8443', label: 'HTTPS 备选' },
  { value: '3000', label: 'Node/面板' },
  { value: '3389', label: 'RDP' },
  { value: '51820', label: 'WireGuard' },
  { value: '1194', label: 'OpenVPN' },
  { value: '6881', label: 'BT' },
  { value: 'any', label: '任意' },
];

export const PORT_LISTS: Preset[] = [
  { value: '80,443', label: 'HTTP/HTTPS' },
  { value: '80,443,8080', label: 'Web 常用' },
  { value: '22,80,443', label: '运维常用' },
  { value: '6881,6882,51413', label: 'BT' },
  { value: '53', label: 'DNS' },
  { value: 'any', label: '任意' },
];

export const PROTOCOLS: Preset[] = [
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
  { value: 'icmp', label: 'ICMP' },
  { value: 'all', label: '全部' },
];

export const MTU_SIZES: Preset[] = [
  { value: '1500', label: '以太网标准' },
  { value: '1492', label: 'PPPoE' },
  { value: '1480', label: 'PPPoE 保守' },
  { value: '1400', label: '隧道/VPN' },
  { value: '9000', label: 'Jumbo Frame' },
];

export const LINK_SPEEDS: Preset[] = [
  { value: '10', label: '10 Mbps' },
  { value: '100', label: '100 Mbps' },
  { value: '500', label: '500 Mbps' },
  { value: '1000', label: '1 Gbps' },
  { value: '2500', label: '2.5 Gbps' },
  { value: '10000', label: '10 Gbps' },
];

export const AS_NUMBERS: Preset[] = [
  { value: '65001', label: '私有 AS 65001' },
  { value: '65002', label: '私有 AS 65002' },
  { value: '64512', label: '私有 AS 64512' },
  { value: '64513', label: '私有 AS 64513' },
];

export const OSPF_AREAS: Preset[] = [
  { value: '0.0.0.0', label: '骨干区域 0' },
  { value: '0.0.0.1', label: '区域 1' },
  { value: '0.0.0.2', label: '区域 2' },
];

export const DDNS_SUBDOMAINS: Preset[] = [
  { value: '@', label: '根域名' },
  { value: 'www', label: 'www' },
  { value: 'home', label: 'home' },
  { value: 'router', label: 'router' },
  { value: 'nas', label: 'nas' },
  { value: 'vpn', label: 'vpn' },
];

export const DDNS_PROVIDERS: Preset[] = [
  { value: 'cloudflare', label: 'Cloudflare' },
  { value: 'alidns', label: '阿里云 DNS' },
  { value: 'dnspod', label: 'DNSPod' },
  { value: 'duckdns', label: 'DuckDNS' },
  { value: 'noip', label: 'No-IP' },
];

export const SMTP_HOSTS: Preset[] = [
  { value: 'smtp.qq.com', label: 'QQ 邮箱' },
  { value: 'smtp.163.com', label: '163 邮箱' },
  { value: 'smtp.126.com', label: '126 邮箱' },
  { value: 'smtp.gmail.com', label: 'Gmail' },
  { value: 'smtp.office365.com', label: 'Office 365' },
  { value: 'smtp.mailgun.org', label: 'Mailgun' },
];

export const ALERT_PATTERNS: Preset[] = [
  { value: 'Failed password', label: 'SSH 密码失败' },
  { value: 'Invalid user', label: 'SSH 非法用户' },
  { value: 'Accepted publickey', label: 'SSH 公钥登录' },
  { value: 'authentication failure', label: '认证失败' },
  { value: 'Out of memory', label: 'OOM' },
  { value: 'segfault', label: '段错误' },
  { value: 'error', label: '通用错误' },
];

export const LOG_UNITS: Preset[] = [
  { value: 'sshd.service', label: 'SSH' },
  { value: 'nginx.service', label: 'Nginx' },
  { value: 'docker.service', label: 'Docker' },
  { value: 'router-re-mgmtd.service', label: 'router-re' },
  { value: 'systemd-resolved.service', label: 'DNS' },
  { value: 'dnsmasq.service', label: 'dnsmasq' },
];

export const APP_NAMES: Preset[] = [
  { value: 'netflix', label: 'Netflix' },
  { value: 'youtube', label: 'YouTube' },
  { value: 'tiktok', label: 'TikTok' },
  { value: 'bilibili', label: 'Bilibili' },
  { value: 'steam', label: 'Steam' },
  { value: 'bt', label: 'BT/PT' },
  { value: 'zoom', label: 'Zoom' },
  { value: 'telegram', label: 'Telegram' },
];

export const BLOCKLIST_URLS: Preset[] = [
  { value: 'https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt', label: 'AdGuard DNS filter' },
  { value: 'https://adguardteam.github.io/HostlistsRegistry/assets/filter_2.txt', label: 'AdAway' },
  { value: 'https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts', label: 'StevenBlack hosts' },
  { value: 'https://anti-ad.net/easylist.txt', label: 'anti-AD' },
  { value: 'https://o0.pages.dev/Lite/hosts.txt', label: '217heidai Lite' },
];

export const BPF_FILTERS: Preset[] = [
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
  { value: 'icmp', label: 'ICMP' },
  { value: 'port 80', label: 'HTTP' },
  { value: 'port 443', label: 'HTTPS' },
  { value: 'port 53', label: 'DNS' },
  { value: 'host 192.168.1.1', label: '指定主机' },
  { value: 'net 192.168.1.0/24', label: '指定网段' },
];

export const TIMEZONES: Preset[] = [
  { value: 'Asia/Shanghai', label: '中国标准时间' },
  { value: 'Asia/Hong_Kong', label: '香港' },
  { value: 'Asia/Tokyo', label: '东京' },
  { value: 'UTC', label: 'UTC' },
];

export const VPN_PORTS: Preset[] = [
  { value: '51820', label: 'WireGuard' },
  { value: '1194', label: 'OpenVPN' },
  { value: '443', label: 'OpenVPN over 443' },
  { value: '500', label: 'IKEv2' },
  { value: '4500', label: 'IPSec NAT-T' },
];

export const VPN_CIPHERS: Preset[] = [
  { value: 'aes-256-gcm', label: 'AES-256-GCM' },
  { value: 'aes-128-gcm', label: 'AES-128-GCM' },
  { value: 'chacha20-poly1305', label: 'ChaCha20-Poly1305' },
];

export const PRIVATE_IPS: Preset[] = [
  { value: '192.168.1.1', label: '常用网关 .1' },
  { value: '192.168.1.100', label: '常用主机 .100' },
  { value: '192.168.1.50', label: 'DHCP 预留 .50' },
  { value: '10.0.0.1', label: '10 段网关' },
  { value: '10.0.0.100', label: '10 段主机' },
  { value: '172.16.0.1', label: '172 段网关' },
];

export const BROADCASTS: Preset[] = [
  { value: '192.168.1.255', label: '192.168.1.0/24' },
  { value: '192.168.0.255', label: '192.168.0.0/24' },
  { value: '10.0.0.255', label: '10.0.0.0/24' },
  { value: '255.255.255.255', label: '全局广播' },
];

export const IPV6_PREFIXES: Preset[] = [
  { value: '64', label: '/64 标准 LAN' },
  { value: '56', label: '/56 站点' },
  { value: '48', label: '/48 分支机构' },
  { value: '128', label: '/128 单机' },
];
