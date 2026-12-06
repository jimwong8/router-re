<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>DHCP 租约</span>
          <el-button type="primary" link size="small" @click="loadLeases(true)">刷新</el-button>
        </div>
      </template>
      <el-alert v-if="leaseError" :title="leaseError" type="error" :closable="false" style="margin-bottom:8px" />
      <el-table :data="leases" size="small" border empty-text="暂无租约（dnsmasq 尚无客户端分配记录）">
        <el-table-column prop="hostname" label="主机名" min-width="120">
          <template #default="{ row }">{{ row.hostname || '—' }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="130" />
        <el-table-column prop="mac" label="MAC" width="150" />
        <el-table-column label="接口" width="90">
          <template #default="{ row }">{{ row.interface || '—' }}</template>
        </el-table-column>
        <el-table-column label="分配方式" width="90">
          <template #default="{ row }">
            <el-tag :type="row.is_static ? 'success' : 'info'" size="small">{{ row.is_static ? '静态' : '动态' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="剩余租期" min-width="150">
          <template #default="{ row }">{{ formatLeaseRemaining(row) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="200">
          <template #default="{ row }">
            <el-button v-if="!row.is_static" type="primary" link size="small" :loading="row._adding" @click="oneClickAddStatic(row)">加入静态</el-button>
            <span v-else style="color:#909399;font-size:12px">已绑定</span>
            <el-button type="danger" link size="small" :loading="row._reclaiming" @click="reclaimLease(row)">强制断开</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>地址池用量</span>
          <el-button type="primary" link size="small" :loading="poolLoading" @click="loadPoolUsage">刷新</el-button>
        </div>
      </template>
      <el-alert v-if="poolError" :title="poolError" type="error" :closable="false" style="margin-bottom:8px" />
      <el-alert v-if="poolNote" :title="poolNote" type="warning" :closable="false" style="margin-bottom:8px" />
      <div v-for="(p, i) in pools" :key="i" style="margin-bottom:14px">
        <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:4px">
          <span>
            <b>{{ p.start }} - {{ p.end }}</b>
            <span v-if="p.interface" style="color:#909399; font-size:12px; margin-left:6px">接口 {{ p.interface }}</span>
          </span>
          <span v-if="p.valid" style="font-size:12px; color:#606266">
            已分配 {{ p.used }} / 总容量 {{ p.total }} / 剩余 {{ p.free }}
            <b :style="{ color: poolColor(p.used_pct), marginLeft: '8px' }">{{ p.used_pct }}%</b>
          </span>
        </div>
        <el-progress
          v-if="p.valid"
          :percentage="Math.min(100, p.used_pct)"
          :color="poolColor(p.used_pct)"
          :stroke-width="16"
          :format="() => ''"
        />
        <div v-if="p.used_pct >= 95 && p.valid" style="color:#f56c6c; font-size:13px; font-weight:600; margin-top:4px">
          地址即将耗尽（剩余 {{ p.free }} 个）
        </div>
        <el-alert
          v-for="(e, j) in p.errors || []"
          :key="j"
          :title="e"
          :type="p.valid ? 'warning' : 'error'"
          :closable="false"
          style="margin-top:6px"
          show-icon
        />
        <div v-if="p.valid" style="color:#909399; font-size:12px; margin-top:4px">
          静态租约 {{ staticLeaseCount }} 条（池内 {{ p.static_in_pool }} 条）· 池外租约 {{ p.out_of_pool }} 条 · 读取租约 {{ p.leases }} 条
          <template v-if="poolLeaseSource">· 来源 {{ poolLeaseSource }}</template>
        </div>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>DHCP 服务端</span>
          <el-button type="primary" size="small" :loading="saving" @click="apply">保存下发</el-button>
        </div>
      </template>

      <el-form :model="form" label-width="110px">
        <el-form-item label="接口"><PresetInput v-model="form.interface" :presets="IFACES" placeholder="如 lan" /></el-form-item>
        <el-form-item label="地址池"><PresetInput v-model="form.range_start" :presets="PRIVATE_IPS" placeholder="起始" style="width:38%" />
          <PresetInput v-model="form.range_end" :presets="PRIVATE_IPS" placeholder="结束" style="width:38%; margin-left:8px" /></el-form-item>
        <el-form-item label="子网掩码"><PresetInput v-model="form.netmask" :presets="NETMASKS" placeholder="如 255.255.255.0" /></el-form-item>
        <el-form-item label="租期"><PresetInput v-model="form.lease_time" :presets="LEASE_TIMES" placeholder="如 12h / 30m" />
          <span class="el-form-item__error" v-if="false"></span>
          <span style="color:#909399; font-size:12px">格式: 数字+单位(s/m/h/d)</span>
        </el-form-item>
        <el-form-item label="网关"><el-input v-model="form.gateway" /></el-form-item>
        <el-form-item label="DNS（逗号分隔）"><PresetInput v-model="form.dns" :presets="DNS_LINES" placeholder="如 223.5.5.5,114.114.114.114" /></el-form-item>
        <el-form-item label="域名"><el-input v-model="form.domain" placeholder="如 router.local" /></el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>

      <div style="margin-top:12px">
        <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:6px">
          <span>静态租约</span>
          <el-button type="primary" link size="small" @click="addLease">添加</el-button>
        </div>
        <table style="width:100%; border-collapse:collapse">
          <thead>
            <tr>
              <th style="text-align:left;padding:4px">MAC</th>
              <th style="text-align:left;padding:4px">IP</th>
              <th style="text-align:left;padding:4px">主机名</th>
              <th style="text-align:left;padding:4px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(l, i) in form.static_leases" :key="i">
              <td><el-input v-model="l.mac" size="small" placeholder="aa:bb:cc:dd:ee:ff" /></td>
              <td><PresetInput v-model="l.ip" :presets="PRIVATE_IPS" size="small" placeholder="192.168.1.50" /></td>
              <td><el-input v-model="l.hostname" size="small" /></td>
              <td><el-button type="danger" link size="small" @click="form.static_leases.splice(i,1)">删除</el-button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </el-card>


    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>DHCP 配置（/api/v1/dhcp/config）</span>
          <el-button type="primary" size="small" :loading="configSaving" @click="saveDhcpConfig">保存下发</el-button>
        </div>
      </template>
      <el-form :model="configForm" label-width="110px">
        <el-form-item label="接口"><PresetInput v-model="configForm.interface" :presets="IFACES" placeholder="如 lan" /></el-form-item>
        <el-form-item label="地址池"><PresetInput v-model="configForm.range_start" :presets="PRIVATE_IPS" placeholder="起始" style="width:38%" />
          <PresetInput v-model="configForm.range_end" :presets="PRIVATE_IPS" placeholder="结束" style="width:38%; margin-left:8px" /></el-form-item>
        <el-form-item label="子网掩码"><PresetInput v-model="configForm.netmask" :presets="NETMASKS" placeholder="如 255.255.255.0" /></el-form-item>
        <el-form-item label="租期"><PresetInput v-model="configForm.lease_time" :presets="LEASE_TIMES" placeholder="如 12h / 30m" />
          <span style="color:#909399; font-size:12px; margin-left:8px">格式: 数字+单位(s/m/h/d)</span></el-form-item>
        <el-form-item label="网关"><el-input v-model="configForm.gateway" /></el-form-item>
        <el-form-item label="DNS（逗号分隔）"><PresetInput v-model="configForm.dns" :presets="DNS_LINES" placeholder="如 223.5.5.5,114.114.114.114" /></el-form-item>
        <el-form-item label="域名"><el-input v-model="configForm.domain" placeholder="如 router.local" /></el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="configForm.enabled" />
        </el-form-item>
      </el-form>
      <div v-if="configDnsmasq" style="margin-top:12px">
        <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:6px">
          <span>生成的 dnsmasq 配置</span>
          <el-button type="primary" link size="small" @click="copyConfigText(configDnsmasq)">复制</el-button>
        </div>
        <pre style="background:#1e1e1e; color:#d4d4d4; padding:12px; border-radius:4px; min-height:80px; white-space:pre-wrap; word-break:break-all">{{ configDnsmasq }}</pre>
      </div>
      <el-alert v-if="configError" :title="configError" type="error" :closable="false" style="margin:12px 0" />
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>DHCPv6 服务端</span>
          <el-button type="primary" size="small" :loading="dhcpV6Saving" @click="saveDhcpV6">保存下发</el-button>
        </div>
      </template>
      <el-form :model="dhcpV6Form" label-width="110px">
        <el-form-item label="v6 起始"><el-input v-model="dhcpV6Form.v6_range_start" placeholder="2001:db8::10" /></el-form-item>
        <el-form-item label="v6 结束"><el-input v-model="dhcpV6Form.v6_range_end" placeholder="2001:db8::ff" /></el-form-item>
        <el-form-item label="前缀长度"><el-input v-model.number="dhcpV6Form.v6_prefix_len" placeholder="64" /></el-form-item>
        <el-form-item label="启用 RA"><el-switch v-model="dhcpV6Form.enable_ra" /></el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>运行状态</span>
          <el-button type="primary" link size="small" @click="loadStatus">刷新</el-button>
        </div>
      </template>
      <el-descriptions :data="status" border style="width:100%">
        <el-descriptions-item label="running">{{ status.running ?? '—' }}</el-descriptions-item>
        <el-descriptions-item label="config_exists">{{ status.config_exists ?? '—' }}</el-descriptions-item>
        <el-descriptions-item label="detail">{{ status.detail ?? '—' }}</el-descriptions-item>
      </el-descriptions>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>生成的 dnsmasq 配置</span>
          <el-button type="primary" link size="small" :loading="copying" @click="copyConfig">复制</el-button>
        </div>
      </template>
      <pre style="background:#1e1e1e; color:#d4d4d4; padding:12px; border-radius:4px; min-height:80px; white-space:pre-wrap; word-break:break-all">{{ dnsmasqText }}</pre>
    </el-card>

    <el-dialog v-model="bindVisible" title="加入静态分配" width="460px">
      <el-form label-width="90px">
        <el-form-item label="名称"><el-input v-model="bindForm.name" placeholder="如 客厅电视，用作主机名" /></el-form-item>
        <el-form-item label="MAC"><el-input v-model="bindForm.mac" disabled /></el-form-item>
        <el-form-item label="IP">
          <PresetInput v-model="bindForm.ip" :presets="PRIVATE_IPS" placeholder="静态 IP" />
          <div v-if="bindIpWarning" style="color:#e6a23c;font-size:12px;line-height:1.4;margin-top:4px">{{ bindIpWarning }}</div>
        </el-form-item>
        <el-form-item label="主机名"><el-input v-model="bindForm.hostname" placeholder="留空则沿用租约主机名" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="bindVisible = false">取消</el-button>
        <el-button type="primary" :loading="bindSaving" @click="saveBindFromLease">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import PresetInput from '../components/PresetInput.vue';
import { DNS_LINES, IFACES, LEASE_TIMES, NETMASKS, PRIVATE_IPS } from '../utils/presets';
import { ref, computed, onMounted, onUnmounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface StaticLease { mac: string; ip: string; hostname: string }

// Lease 与后端 dhcp.Lease 的 JSON 字段一一对应。
// remaining_sec / state / is_static / interface 是 Leases() 的派生字段。
interface Lease {
  expiry: number;
  mac: string;
  ip: string;
  hostname: string;
  client_id: string;
  remaining_sec: number;
  state: string; // active | expired | infinite
  is_static: boolean;
  interface: string;
  // 前端本地状态：请求进行中的 loading 标记（不来自后端）。
  _reclaiming?: boolean;
  _adding?: boolean;
}

interface ServerCfg {
  interface: string;
  range_start: string;
  range_end: string;
  netmask: string;
  lease_time: string;
  gateway: string;
  dns: string;
  domain: string;
  static_leases: StaticLease[];
  enabled: boolean;
}

const form = ref<ServerCfg>({
  interface: 'lan',
  range_start: '',
  range_end: '',
  netmask: '255.255.255.0',
  lease_time: '12h',
  gateway: '',
  dns: '',
  domain: '',
  static_leases: [],
  enabled: false,
});
const status = ref<Record<string, string>>({});
const dhcpV6Saving = ref(false);
const dhcpV6Form = ref({ v6_range_start: "", v6_range_end: "", v6_prefix_len: 64, enable_ra: false });
const dnsmasqText = ref('');
const saving = ref(false);
const copying = ref(false);
const configSaving = ref(false);
const configDnsmasq = ref('');
const configError = ref('');
const configForm = ref<ServerCfg>({
  interface: 'lan',
  range_start: '',
  range_end: '',
  netmask: '255.255.255.0',
  lease_time: '12h',
  gateway: '',
  dns: '',
  domain: '',
  static_leases: [],
  enabled: false,
});

function toDnsArray(dns: string): string[] {
  return dns ? dns.split(',').map((s) => s.trim()).filter(Boolean) : [];
}

function buildPayload(): Record<string, any> {
  const c = form.value;
  return {
    interface: c.interface,
    range_start: c.range_start,
    range_end: c.range_end,
    netmask: c.netmask,
    lease_time: c.lease_time,
    gateway: c.gateway,
    dns: toDnsArray(c.dns),
    domain: c.domain,
    static_leases: c.static_leases,
    enabled: c.enabled,
  };
}

async function loadDhcpConfig() {
  configError.value = '';
  try {
    const res = await api.get('/api/v1/dhcp/config');
    const cfg = res.data?.config;
    if (cfg) {
      configForm.value = {
        interface: cfg.interface || '',
        range_start: cfg.range_start || '',
        range_end: cfg.range_end || '',
        netmask: cfg.netmask || '',
        lease_time: cfg.lease_time || '',
        gateway: cfg.gateway || '',
        dns: (cfg.dns || []).join(','),
        domain: cfg.domain || '',
        static_leases: cfg.static_leases || [],
        enabled: !!cfg.enabled,
      };
      configDnsmasq.value = res.data?.dnsmasq || '';
    }
  } catch (e: any) {
    configError.value = e?.response?.data?.detail || e?.response?.data?.message || e.message;
    ElMessage.error(configError.value);
  }
}

async function saveDhcpConfig() {
  configSaving.value = true;
  configError.value = '';
  try {
    const c = configForm.value;
    const payload = {
      interface: c.interface,
      range_start: c.range_start,
      range_end: c.range_end,
      netmask: c.netmask,
      lease_time: c.lease_time,
      gateway: c.gateway,
      dns: toDnsArray(c.dns),
      domain: c.domain,
      static_leases: c.static_leases,
      enabled: c.enabled,
    };
    const res = await api.post('/api/v1/dhcp/config', payload);
    const d = res.data || {};
    configDnsmasq.value = d.dnsmasq || '';
    if (d.applied) {
      ElMessage.success('下发成功');
    } else {
      ElMessage.error(d.detail || '下发失败');
    }
  } catch (e: any) {
    configError.value = e?.response?.data?.detail || e?.response?.data?.message || e.message;
    ElMessage.error(configError.value);
  } finally {
    configSaving.value = false;
  }
}

function copyConfigText(text: string) {
  navigator.clipboard.writeText(text || '').then(() => {
    ElMessage.success('已复制到剪贴板');
  }).catch(() => {
    ElMessage.error('复制失败');
  });
}
async function loadConfig() {
  try {
    const res = await api.get('/api/v1/dhcp/server');
    const cfg = res.data?.config;
    if (cfg) {
      form.value = {
        interface: cfg.interface || '',
        range_start: cfg.range_start || '',
        range_end: cfg.range_end || '',
        netmask: cfg.netmask || '',
        lease_time: cfg.lease_time || '',
        gateway: cfg.gateway || '',
        dns: (cfg.dns || []).join(','),
        domain: cfg.domain || '',
        static_leases: cfg.static_leases || [],
        enabled: !!cfg.enabled,
      };
      dnsmasqText.value = res.data?.dnsmasq || '';
    }
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

async function apply() {
  saving.value = true;
  try {
    const res = await api.post('/api/v1/dhcp/server', buildPayload());
    const d = res.data || {};
    dnsmasqText.value = d.dnsmasq || '';
    if (d.applied) {
      ElMessage.success('下发成功');
    } else {
      dnsmasqText.value = d.dnsmasq || dnsmasqText.value;
      ElMessage.error(d.detail || '下发失败');
    }
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    saving.value = false;
  }
}

async function loadDhcpV6() {
  try {
    const res = await api.get('/api/v1/dhcp/v6');
    const cfg = res.data?.config || res.data || {};
    dhcpV6Form.value = {
      v6_range_start: cfg.v6_range_start || '',
      v6_range_end: cfg.v6_range_end || '',
      v6_prefix_len: cfg.v6_prefix_len || 64,
      enable_ra: !!cfg.enable_ra,
    };
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

async function saveDhcpV6() {
  dhcpV6Saving.value = true;
  try {
    await api.post('/api/v1/dhcp/v6', dhcpV6Form.value);
    ElMessage.success('DHCPv6 下发成功');
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    dhcpV6Saving.value = false;
  }
}

async function loadStatus() {
  try {
    const res = await api.get('/api/v1/dhcp/status');
    status.value = res.data || {};
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

// ---------- 地址池用量 ----------

// 与后端 dhcp.PoolUsage / dhcp.PoolUsageReport 的 JSON 字段一一对应。
interface PoolUsage {
  interface: string;
  start: string;
  end: string;
  netmask: string;
  valid: boolean;
  total: number;
  used: number;
  free: number;
  used_pct: number;
  static_in_pool: number;
  out_of_pool: number;
  leases: number;
  errors: string[] | null;
}

const pools = ref<PoolUsage[]>([]);
const poolError = ref('');
const poolNote = ref('');
const poolLoading = ref(false);
const staticLeaseCount = ref(0);
const poolLeaseSource = ref('');

// 阈值与 iKuai 一致：>=80% 黄、>=95% 红。颜色只由后端给的 used_pct 决定，
// 前端不自己重算占用率。
function poolColor(pct: number): string {
  if (pct >= 95) return '#f56c6c';
  if (pct >= 80) return '#e6a23c';
  return '#67c23a';
}

async function loadPoolUsage() {
  if (poolLoading.value) return;
  poolLoading.value = true;
  try {
    const res = await api.get('/api/v1/dhcp/pool-usage');
    const d = res.data || {};
    pools.value = Array.isArray(d.pools) ? d.pools : [];
    staticLeaseCount.value = Number(d.static_leases) || 0;
    poolLeaseSource.value = d.lease_source || '';
    poolNote.value = d.note || '';
    poolError.value = '';
  } catch (e: any) {
    poolError.value = e?.response?.data?.message || e?.response?.data?.detail || e.message || '读取地址池用量失败';
  } finally {
    poolLoading.value = false;
  }
}

// ---------- 租约列表 ----------

const leases = ref<Lease[]>([]);
const leaseError = ref('');
const leaseLoading = ref(false);
let leaseTimer: number | undefined;

// 剩余租期格式化：>1 天用「N天H小时」，否则 HH:MM:SS。
// 后端已把过期归零，所以 0 直接是「已过期」，不在这里再比时间——
// 前端时钟与路由器的偏差不该改变后端给出的结论。
function formatRemaining(sec: number): string {
  const s = Math.max(0, Math.floor(Number(sec) || 0));
  if (s <= 0) return '已过期';
  if (s >= 86400) {
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    return `${d}天${h}小时`;
  }
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = s % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(h)}:${pad(m)}:${pad(ss)}`;
}

// 三态展示：后端 state 区分「无限期」与「已过期」，两者 remaining_sec 都是 0。
// 只按 remaining_sec 展示会把无限期租约误报成「已过期」。
function formatLeaseRemaining(row: Lease): string {
  if (row.state === 'infinite') return '无限期';
  if (row.state === 'expired') return '已过期';
  return formatRemaining(row.remaining_sec);
}

async function loadLeases(showError = false) {
  if (leaseLoading.value) return;
  leaseLoading.value = true;
  try {
    const res = await api.get('/api/v1/dhcp/leases');
    leases.value = Array.isArray(res.data?.leases) ? res.data.leases : [];
    leaseError.value = '';
  } catch (e: any) {
    leaseError.value = e?.response?.data?.message || e?.response?.data?.detail || e.message || '读取租约失败';
    if (showError) ElMessage.error(leaseError.value);
  } finally {
    leaseLoading.value = false;
  }
}

// 一键加入静态：直接拿租约行的 MAC/IP/主机名 POST /dhcp/leases/static，
// 后端从这条租约生成 dhcp-host 并下发，用户不用手抄 MAC。
async function oneClickAddStatic(row: Lease) {
  if (row._adding) return;
  row._adding = true;
  try {
    const res = await api.post('/api/v1/dhcp/leases/static', {
      mac: row.mac,
      ip: row.ip,
      hostname: row.hostname || '',
    });
    const d = res.data || {};
    if (d.appended === false && d.detail) {
      ElMessage.info(d.detail);
    } else {
      ElMessage.success(`已将 ${row.mac} 加入静态分配（${row.ip}）`);
    }
    loadLeases();
  } catch (e: any) {
    ElMessage.error(
      e?.response?.data?.message || e?.response?.data?.detail || e.message || '加入静态失败',
    );
  } finally {
    row._adding = false;
  }
}

// 一键回收（强制断开）：删租约行 + ip neigh del。dnsmasq 不支持 DHCPFORCERENEW，
// 客户端不会立即掉线，会在下次续租时拿新地址——后端 result.note 会如实说明。
async function reclaimLease(row: Lease) {
  try {
    await ElMessageBox.confirm(
      `强制断开 ${row.hostname || row.mac}（${row.ip}）？\n` +
        '将从租约文件删除该记录并清除邻居表项。注意：dnsmasq 不支持向客户端下发强制续租报文，' +
        '客户端会在下次续租时才拿到新地址，期间可能仍以旧 IP 通信。',
      '强制断开租约',
      { type: 'warning', confirmButtonText: '断开', cancelButtonText: '取消' },
    );
  } catch {
    return; // 用户取消
  }
  row._reclaiming = true;
  try {
    const res = await api.post('/api/v1/dhcp/leases/reclaim', { mac: row.mac, ip: row.ip });
    const r = res.data?.result || {};
    if (r.lease_removed) {
      ElMessage.success(r.note || '已回收租约');
    } else {
      ElMessage.warning(r.note || '未找到该租约，可能已过期或被释放');
    }
    loadLeases();
  } catch (e: any) {
    ElMessage.error(
      e?.response?.data?.message || e?.response?.data?.detail || e.message || '回收失败',
    );
  } finally {
    row._reclaiming = false;
  }
}

// ---------- 从租约一键加入静态分配 ----------

const bindVisible = ref(false);
const bindSaving = ref(false);
const bindSource = ref<Lease | null>(null);
const bindForm = ref({ name: '', mac: '', ip: '', hostname: '' });

// dnsmasq 要求 dhcp-host 的 IP 不落在动态地址池内，否则 ValidateConfig 会 422。
// 这里提前提示，免得用户点完保存才看到错误。
const bindIpWarning = computed(() => {
  const f = form.value;
  const ip = bindForm.value.ip.trim();
  if (!ip || !f.range_start || !f.range_end) return '';
  if (ipToNum(ip) === null) return 'IP 格式不正确';
  const s = ipToNum(f.range_start);
  const e = ipToNum(f.range_end);
  const v = ipToNum(ip);
  if (s !== null && e !== null && v !== null && v >= s && v <= e) {
    return `该 IP 在动态地址池 ${f.range_start}-${f.range_end} 内，dnsmasq 不允许静态绑定，请改到池外地址`;
  }
  return '';
});

function ipToNum(ip: string): number | null {
  const parts = ip.split('.');
  if (parts.length !== 4) return null;
  let n = 0;
  for (const p of parts) {
    if (!/^\d+$/.test(p)) return null;
    const b = Number(p);
    if (b > 255) return null;
    n = n * 256 + b;
  }
  return n;
}

// 主机名里 dnsmasq/后端只接受字母数字和 -._；中文名不能直接当主机名。
function sanitizeHostname(name: string): string {
  return name.replace(/[^A-Za-z0-9._-]/g, '').replace(/^-+/, '').replace(/-+$/, '');
}

function openBindFromLease(row: Lease) {
  bindSource.value = row;
  // 名称先给个可用的默认值：租约主机名（能当主机名的话）或 IP，
  // 用户只要改个自己看得懂的名字即可。
  const guess = row.hostname && sanitizeHostname(row.hostname) === row.hostname ? row.hostname : row.ip;
  bindForm.value = {
    name: guess,
    mac: row.mac,
    // 默认用租约当前 IP：用户给它绑的 IP 通常就是它现在用的那个。
    ip: row.ip,
    hostname: row.hostname || '',
  };
  bindVisible.value = true;
}

async function saveBindFromLease() {
  const src = bindSource.value;
  if (!src) return;
  const f = bindForm.value;
  if (!f.mac) {
    ElMessage.error('缺少 MAC，无法绑定');
    return;
  }
  if (!f.ip.trim() || ipToNum(f.ip.trim()) === null) {
    ElMessage.error('请填写有效的 IP');
    return;
  }
  if (bindIpWarning.value) {
    ElMessage.error(bindIpWarning.value);
    return;
  }
  // 名称是给人看的，也是 dhcp-host 的 hostname 字段：清洗成合法主机名。
  const hostname = sanitizeHostname(f.name.trim()) || sanitizeHostname(f.hostname) || '';
  if (f.name.trim() && !sanitizeHostname(f.name.trim())) {
    ElMessage.warning('名称含中文或特殊字符，dnsmasq 主机名只支持字母数字和 -._，已不写入主机名');
  }
  const current = form.value.static_leases || [];
  const macKey = f.mac.toLowerCase();
  if (current.some((l) => (l.mac || '').toLowerCase() === macKey && l.mac)) {
    ElMessage.error('该 MAC 已在静态租约列表中');
    return;
  }
  // 与现有静态租约的 IP 冲突：后端 ValidateConfig 不会拦跨 MAC 的 IP 重复，
  // 重复的 dhcp-host 会让 dnsmasq 行为不确定，这里先挡。
  if (current.some((l) => (l.ip || '').trim() === f.ip.trim())) {
    ElMessage.error(`IP ${f.ip.trim()} 已被其他静态租约占用`);
    return;
  }
  if (!form.value.static_leases) form.value.static_leases = [];
  form.value.static_leases.push({ mac: f.mac, ip: f.ip.trim(), hostname });

  bindSaving.value = true;
  try {
    // 复用已有静态租约接口：POST /api/v1/dhcp/server 提交整份配置
    // （含 static_leases），后端校验后下发 dnsmasq 并持久化。
    const res = await api.post('/api/v1/dhcp/server', buildPayload());
    const d = res.data || {};
    dnsmasqText.value = d.dnsmasq || dnsmasqText.value;
    if (d.applied === false) {
      throw new Error(d.detail || '下发失败');
    }
    ElMessage.success(`已将 ${src.mac} 绑定到 ${f.ip.trim()}`);
    bindVisible.value = false;
    loadLeases();
  } catch (e: any) {
    // 后端 apply 失败会回滚 store；前端把刚 push 的那行也撤掉，
    // 否则界面会显示一条实际没生效的静态租约。
    const idx = form.value.static_leases.findIndex((l) => l.mac === f.mac && l.ip === f.ip.trim());
    if (idx >= 0) form.value.static_leases.splice(idx, 1);
    ElMessage.error(e?.response?.data?.message || e.message || '保存失败');
  } finally {
    bindSaving.value = false;
  }
}

function addLease() {
  form.value.static_leases.push({ mac: '', ip: '', hostname: '' });
}

async function copyConfig() {
  copying.value = true;
  try {
    await navigator.clipboard.writeText(dnsmasqText.value || '');
    ElMessage.success('已复制到剪贴板');
  } catch {
    ElMessage.error('复制失败');
  } finally {
    copying.value = false;
  }
}

onMounted(() => {
  loadConfig(); loadDhcpV6(); loadStatus(); loadDhcpConfig(); loadLeases(); loadPoolUsage();
  // 剩余租期按秒变化，切页手动刷新很难看出来，60 秒轮询一次。
  // 接口只读一个文件，开销可忽略；卸载时清掉，避免定时器越积越多。
  // 池用量跟租约同源，用同一个节拍刷新，否则「租约表新增一条、进度条不动」。
  leaseTimer = window.setInterval(() => { loadLeases(); loadPoolUsage(); }, 60000);
});
onUnmounted(() => {
  if (leaseTimer !== undefined) { window.clearInterval(leaseTimer); leaseTimer = undefined; }
});
</script>

<style scoped>
pre { font-family: ui-monospace, SFMono-Regular, "Courier New", monospace; }
</style>
