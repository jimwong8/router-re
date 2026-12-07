import { createRouter, createWebHistory } from 'vue-router';
import Login from '../views/Login.vue';
import Dashboard from '../views/Dashboard.vue';
import MultiWan from '../views/MultiWan.vue';
import Vpn from '../views/Vpn.vue';
import MultiSite from '../views/MultiSite.vue';
import Iptv from '../views/Iptv.vue';
import Qos from '../views/Qos.vue';
import Cloud from '../views/Cloud.vue';
import Wireless from '../views/Wireless.vue';
import Clients from '../views/Clients.vue';
import Interface from '../views/Interface.vue';
import StaticRoute from '../views/StaticRoute.vue';
import Audit from '../views/Audit.vue';
import Radius from '../views/Radius.vue';
import Pppoe from '../views/Pppoe.vue';
import L2 from '../views/L2.vue';
import Vlan from '../views/Vlan.vue';
import Dpi from '../views/Dpi.vue';
import DpiFlow from '../views/DpiFlow.vue';
import LogCenter from '../views/LogCenter.vue';
import Portal from '../views/Portal.vue';
import Mesh from '../views/Mesh.vue';
import Stats from '../views/Stats.vue';
import Traffic from '../views/Traffic.vue';
import Network from '../views/Network.vue';
import Security from '../views/Security.vue';
import Services from '../views/Services.vue';
import Docker from '../views/Docker.vue';
import Ipv6 from '../views/Ipv6.vue';
import Ipv6Firewall from '../views/Ipv6Firewall.vue';
import ExitPool from '../views/ExitPool.vue';
import Technitium from '../views/Technitium.vue';
import Accounts from '../views/Accounts.vue';
import Users from '../views/Users.vue';
import Dns from '../views/Dns.vue';
import Dhcp from '../views/Dhcp.vue';
import Diag from '../views/Diag.vue';
import Nac from '../views/Nac.vue';
import Lb from '../views/Lb.vue';
import Remote from '../views/Remote.vue';
import Snmp from '../views/Snmp.vue';
import Upnp from '../views/Upnp.vue';
import L7 from '../views/L7.vue';
import Threat from '../views/Threat.vue';
import Ips from '../views/Ips.vue';
import Firmware from '../views/Firmware.vue';
import RoutingPolicy from '../views/RoutingPolicy.vue';
import ConfigSync from '../views/ConfigSync.vue';
import Diagnostics from '../views/Diagnostics.vue';
import Alerts from '../views/Alerts.vue';
import IkuaiImport from '../views/IkuaiImport.vue';
import NetworkAdvanced from '../views/NetworkAdvanced.vue';
import CertManage from '../views/CertManage.vue';
import OnlineUsers from '../views/OnlineUsers.vue';
import Terminals from '../views/Terminals.vue';
import NetworkTools from '../views/NetworkTools.vue';
import LinkCheck from '../views/LinkCheck.vue';
import VpnClient from '../views/VpnClient.vue';
import SecurityPlus from '../views/SecurityPlus.vue';
import Voucher from '../views/Voucher.vue';
import Ddns from '../views/Ddns.vue';
import Quota from '../views/Quota.vue';

import DnsMultiLine from '../views/DnsMultiLine.vue';
import DomainRoute from '../views/DomainRoute.vue';
import Behavior from '../views/Behavior.vue';
import VpnServers from '../views/VpnServers.vue';
import Storage from '../views/Storage.vue';
import Files from '../views/Files.vue';
import Sysctl from '../views/Sysctl.vue';
import FileServices from '../views/FileServices.vue';
import LogCategories from '../views/LogCategories.vue';
import Plugins from '../views/Plugins.vue';
import VMs from '../views/VMs.vue';
import L3Apps from '../views/L3Apps.vue';
import Groups from '../views/Groups.vue';
import AppIdent from '../views/AppIdent.vue';
import WanAccess from '../views/WanAccess.vue';

const routes = [
  { path: '/', component: Dashboard, meta: { requiresAuth: true } },
  { path: '/wan-access', component: WanAccess, meta: { requiresAuth: true } },
  { path: '/multi-wan', component: MultiWan, meta: { requiresAuth: true } },
  { path: '/vpn', component: Vpn, meta: { requiresAuth: true } },
  { path: '/multi-site', component: MultiSite, meta: { requiresAuth: true } },
  { path: '/iptv', component: Iptv, meta: { requiresAuth: true } },
  { path: '/qos', component: Qos, meta: { requiresAuth: true } },
  { path: '/cloud', component: Cloud, meta: { requiresAuth: true } },
  { path: '/wireless', component: Wireless, meta: { requiresAuth: true } },
  { path: '/ac', component: () => import('../views/Ac.vue'), meta: { requiresAuth: true } },
  { path: '/clients', component: Clients, meta: { requiresAuth: true } },
  { path: '/interfaces', component: Interface, meta: { requiresAuth: true } },
  { path: '/static-route', component: StaticRoute, meta: { requiresAuth: true } },
  { path: '/audit', component: Audit, meta: { requiresAuth: true } },
  { path: '/radius', component: Radius, meta: { requiresAuth: true } },
  { path: '/pppoe', component: Pppoe, meta: { requiresAuth: true } },
  { path: '/l2', component: L2, meta: { requiresAuth: true } },
  { path: '/vlan', component: Vlan, meta: { requiresAuth: true } },
  { path: '/dpi', component: Dpi, meta: { requiresAuth: true } },
  { path: '/dpi-flow', component: DpiFlow, meta: { requiresAuth: true } },
  { path: '/logs', component: LogCenter, meta: { requiresAuth: true } },
  { path: '/portal', component: Portal, meta: { requiresAuth: true } },
  { path: '/mesh', component: Mesh, meta: { requiresAuth: true } },
  { path: '/services', component: Services, meta: { requiresAuth: true } },
  { path: '/docker', component: Docker, meta: { requiresAuth: true } },
  { path: '/ipv6', component: Ipv6, meta: { requiresAuth: true } },
  { path: '/ipv6/wan', component: () => import('../views/Ipv6Wan.vue'), meta: { requiresAuth: true } },
  { path: '/ipv6/monitor', component: () => import('../views/Ipv6Monitor.vue'), meta: { requiresAuth: true } },
  { path: '/ipv6/acl', component: () => import('../views/Ipv6Acl.vue'), meta: { requiresAuth: true } },
  { path: '/ipv6/traffic', component: () => import('../views/Ipv6Traffic.vue'), meta: { requiresAuth: true } },
  { path: '/ipv6/ndp-relay', component: () => import('../views/Ipv6NdpRelay.vue'), meta: { requiresAuth: true } },
  { path: '/ipv6/firewall', component: Ipv6Firewall, meta: { requiresAuth: true } },
  { path: '/ipsec/role', component: () => import('../views/IpsecRole.vue'), meta: { requiresAuth: true } },
  { path: '/wg/client', component: () => import('../views/WireGuardClient.vue'), meta: { requiresAuth: true } },
  { path: '/backup', component: () => import('../views/BackupRestore.vue'), meta: { requiresAuth: true } },
  { path: '/qos/live-rate', component: () => import('../views/QosLiveRate.vue'), meta: { requiresAuth: true } },
  { path: '/firewall/groups', component: () => import('../views/FirewallGroups.vue'), meta: { requiresAuth: true } },
  { path: '/acl/strict', component: () => import('../views/AclStrict.vue'), meta: { requiresAuth: true } },
  { path: '/exit-pool', component: ExitPool, meta: { requiresAuth: true } },
  { path: '/technitium', component: Technitium, meta: { requiresAuth: true } },
  { path: '/stats', component: Stats, meta: { requiresAuth: true } },
  { path: '/traffic', component: Traffic, meta: { requiresAuth: true } },
  { path: '/network', component: Network, meta: { requiresAuth: true } },
  { path: '/security', component: Security, meta: { requiresAuth: true } },
  { path: '/accounts', component: Accounts, meta: { requiresAuth: true } },
  { path: '/users', component: Users, meta: { requiresAuth: true } },
  { path: '/dns', component: Dns, meta: { requiresAuth: true } },
  { path: "/dhcp", component: Dhcp, meta: { requiresAuth: true } },
  { path: "/nac", component: Nac, meta: { requiresAuth: true } },
  { path: "/lb", component: Lb, meta: { requiresAuth: true } },
  { path: '/diag', component: Diag, meta: { requiresAuth: true } },
  { path: '/remote', component: Remote, meta: { requiresAuth: true } },
  { path: '/snmp', component: Snmp, meta: { requiresAuth: true } },
  { path: '/upnp', component: Upnp, meta: { requiresAuth: true } },
  { path: '/l7', component: L7, meta: { requiresAuth: true } },
  { path: '/threat', component: Threat, meta: { requiresAuth: true } },
  { path: '/ips', component: Ips, meta: { requiresAuth: true } },
  { path: '/firmware', component: Firmware, meta: { requiresAuth: true } },
  { path: '/routing-policy', component: RoutingPolicy, meta: { requiresAuth: true } },
  { path: '/config-sync', component: ConfigSync, meta: { requiresAuth: true } },
  { path: '/diagnostics', component: Diagnostics, meta: { requiresAuth: true } },
  { path: '/alerts', component: Alerts, meta: { requiresAuth: true } },
  { path: '/ikuai-import', component: IkuaiImport, meta: { requiresAuth: true } },
  { path: '/network-advanced', component: NetworkAdvanced, meta: { requiresAuth: true } },
  { path: '/cert', component: CertManage, meta: { requiresAuth: true } },
  { path: '/online-users', component: OnlineUsers, meta: { requiresAuth: true } },
  { path: '/terminals', component: Terminals, meta: { requiresAuth: true } },
  { path: '/network-tools', component: NetworkTools, meta: { requiresAuth: true } },
  // LinkCheck.vue 之前没有路由：组件和后端接口(/api/v1/linkcheck/*)都在，
  // 但用户点不到——功能等于不存在。
  { path: '/linkcheck', component: LinkCheck, meta: { requiresAuth: true } },
  { path: '/vpn-client', component: VpnClient, meta: { requiresAuth: true } },
  { path: '/security-plus', component: SecurityPlus, meta: { requiresAuth: true } },
  { path: '/voucher', component: Voucher, meta: { requiresAuth: true } },
  { path: '/ddns', component: Ddns, meta: { requiresAuth: true } },
  { path: '/quota', component: Quota, meta: { requiresAuth: true } },
  { path: '/objects', redirect: '/groups' },
  { path: '/dns-multiline', component: DnsMultiLine, meta: { requiresAuth: true } },
  { path: '/domain-route', component: DomainRoute, meta: { requiresAuth: true } },
  { path: '/behavior', component: Behavior, meta: { requiresAuth: true } },
  { path: '/vpn-servers', component: VpnServers, meta: { requiresAuth: true } },
  { path: '/storage', component: Storage, meta: { requiresAuth: true } },
  { path: '/files', component: Files, meta: { requiresAuth: true } },
  { path: '/sysctl', component: Sysctl, meta: { requiresAuth: true } },
  { path: '/file-services', component: FileServices, meta: { requiresAuth: true } },
  { path: '/log-categories', component: LogCategories, meta: { requiresAuth: true } },
  { path: '/plugins', component: Plugins, meta: { requiresAuth: true } },
  { path: '/vms', component: VMs, meta: { requiresAuth: true } },
  { path: '/l3-apps', component: L3Apps, meta: { requiresAuth: true } },
  { path: '/groups', component: Groups, meta: { requiresAuth: true } },
  { path: '/app-ident', component: AppIdent, meta: { requiresAuth: true } },
  { path: '/login', component: Login },
  { path: '/:pathMatch(.*)*', redirect: '/login' },
];

const router = createRouter({
  history: createWebHistory(),
  routes,
});

// 云端托管模式：设备被中心管理时，界面由中心代理打开。
// 此时设备身份由 router-agent 在转发时注入（它会覆盖 Authorization 头），
// 前端不需要也不应该持有设备令牌——用户不该为了看一台设备再输一次设备密码。
// 判定靠云代理注入的 window.__CLOUD_MANAGED__，普通直连访问时它不存在。
function cloudManaged(): boolean {
  return (window as any).__CLOUD_MANAGED__ === true;
}

router.beforeEach((to, from, next) => {
  const managed = cloudManaged();
  const token = localStorage.getItem('router_token');
  if (to.meta.requiresAuth && !token && !managed) {
    next('/login');
  } else if (to.path === '/login' && token) {
    next('/');
  } else if (to.path === '/login' && managed) {
    // 托管模式下不进登录页：agent 注入的是设备服务账号的凭据，
    // 在这里输密码既没必要也登不进（登录接口校验的是 body 里的密码）。
    next('/');
  } else {
    next();
  }
});

export default router;
