<template>
  <div class="technitium">
    <el-card shadow="never">
      <template #header>
        <div class="header">
          <span>Technitium DNS（本机 DNS 服务）</span>
          <div class="actions">
            <el-button size="small" :loading="loading" @click="load">刷新</el-button>
            <el-button size="small" type="primary" :loading="refreshing" :disabled="!cfg.enabled" @click="refresh">
              重新探测
            </el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />
      <el-alert
        v-else-if="cfg.enabled && !status.reachable"
        :title="'连不上本机 Technitium：' + (status.error || '未知错误') + '（确认 dns 服务在跑）'"
        type="warning" show-icon :closable="false" style="margin-bottom: 12px;"
      />

      <el-row :gutter="12" style="margin-bottom: 12px;">
        <el-col :span="6">
          <div class="stat-box">
            <div class="stat-title">状态</div>
            <div class="stat-value state-line">
              <span class="dot" :class="status.reachable ? 'dot-ok' : 'dot-off'"></span>
              <span :class="status.reachable ? 'txt-ok' : 'txt-off'">
                {{ status.reachable ? '在线' : (cfg.enabled ? '离线' : '未启用') }}
              </span>
            </div>
          </div>
        </el-col>
        <el-col :span="6"><el-statistic title="版本" :value="status.version || '-'" /></el-col>
        <el-col :span="6"><el-statistic title="权威区数量" :value="status.zone_count ?? 0" /></el-col>
        <el-col :span="6">
          <div style="display: flex; gap: 8px; align-items: center; justify-content: flex-end">
            <span style="font-size: 12px; color: #909399;">Technitium 服务</span>
            <el-switch
              :model-value="cfg.enabled"
              :loading="toggling"
              :disabled="!cfg.base_url"
              @change="toggleService"
            />
          </div>
          <div style="font-size: 11px; color: #909399; margin-top: 4px;">
            开启=启动本机 dns.service 并启用模块；关闭=停用模块并停止 dns.service
          </div>
        </el-col>
      </el-row>

      <el-tabs v-model="activeTab">
        <!-- 系统主 DNS：独立显式开关，默认关闭 -->
        <el-tab-pane label="系统主 DNS" name="system">
          <el-alert
            type="warning" show-icon :closable="false" style="margin-bottom: 14px;"
            title="手动接管后，router-re 本机所有域名解析都将交给 127.0.0.1:53 的 Technitium；原系统 DNS 会备份，可随时一键恢复。"
          />
          <el-form label-width="170px" size="small" style="max-width: 760px;">
            <el-form-item label="接管系统主 DNS">
              <el-switch
                :model-value="systemDNS.enabled"
                :loading="savingSystemDNS"
                :disabled="!cfg.enabled || !status.reachable"
                @change="changeSystemDNS"
              />
              <span class="takeover-state" :class="systemDNS.enabled ? 'is-on' : ''">
                {{ systemDNS.enabled ? '已接管' : '未接管（默认关闭）' }}
              </span>
            </el-form-item>
            <el-form-item v-if="!cfg.enabled || !status.reachable" label="前置条件">
              <span class="muted">请先确认 Technitium 模块启用且状态在线，才能接管。</span>
            </el-form-item>
          </el-form>

          <el-descriptions :column="1" border size="small" style="max-width: 760px; margin-top: 8px;">
            <el-descriptions-item label="真实运行态">
              <span :class="systemDNS.status.active ? 'txt-ok' : 'txt-off'">
                {{ systemDNS.status.active ? '系统 DNS 已指向 Technitium' : '系统 DNS 未接管' }}
              </span>
            </el-descriptions-item>
            <el-descriptions-item label="解析器模式">{{ resolverModeText(systemDNS.status.mode) }}</el-descriptions-item>
            <el-descriptions-item label="当前 nameserver">
              {{ (systemDNS.status.nameservers && systemDNS.status.nameservers.join(', ')) || '未知' }}
            </el-descriptions-item>
            <el-descriptions-item label="原配置备份">
              {{ systemDNS.status.original_available ? '已备份，可安全恢复' : '尚未备份（开启时会自动备份）' }}
            </el-descriptions-item>
            <el-descriptions-item v-if="systemDNS.status.message" label="状态说明">{{ systemDNS.status.message }}</el-descriptions-item>
          </el-descriptions>

          <el-alert
            v-if="systemDNS.status.drift"
            type="error" show-icon :closable="false" style="max-width: 760px; margin-top: 14px;"
            title="检测到配置与真实系统不一致：请重新操作开关，让 router-re 恢复一致状态。"
          />
        </el-tab-pane>

        <!-- DNS 参数：直接设置即生效 -->
        <el-tab-pane label="DNS 参数" name="settings">
          <el-form :model="settings" label-width="150px" size="small" style="max-width: 780px;">
            <el-divider content-position="left">上游转发器（留空=内置递归）</el-divider>
            <el-form-item label="转发器">
              <div class="fwd-list">
                <div v-for="(f, i) in settings.forwarders" :key="i" class="fwd-row">
                  <PresetInput v-model="settings.forwarders[i]" :presets="DNS_SERVERS" placeholder="1.1.1.1 或 1.1.1.1:53" style="width: 260px;" />
                  <el-button size="small" type="danger" @click="settings.forwarders.splice(i, 1)">删除</el-button>
                </div>
                <el-button size="small" @click="settings.forwarders.push('')">添加转发器</el-button>
              </div>
            </el-form-item>
            <el-form-item label="转发协议">
              <el-select v-model="settings.forwarder_protocol" style="width: 200px;">
                <el-option label="UDP" value="Udp" />
                <el-option label="TCP" value="Tcp" />
                <el-option label="TLS (DoT)" value="Tls" />
                <el-option label="HTTPS (DoH)" value="Https" />
                <el-option label="QUIC (DoQ)" value="Quic" />
              </el-select>
            </el-form-item>

            <el-divider content-position="left">缓存与校验</el-divider>
            <el-form-item label="缓存最大条目">
              <el-input-number v-model="settings.cache_maximum_entries" :min="0" :max="1000000" :step="1000" />
            </el-form-item>
            <el-form-item label="缓存最小 TTL(秒)">
              <el-input-number v-model="settings.cache_minimum_record_ttl" :min="0" :max="86400" />
            </el-form-item>
            <el-form-item label="缓存最大 TTL(秒)">
              <el-input-number v-model="settings.cache_maximum_record_ttl" :min="60" :max="604800" :step="3600" />
            </el-form-item>
            <el-form-item label="DNSSEC 校验"><el-switch v-model="settings.dnssec_validation" /></el-form-item>
            <el-form-item label="允许递归查询"><el-switch v-model="settings.recursion_desired" /></el-form-item>
            <el-form-item label="过期缓存兜底(serve-stale)"><el-switch v-model="settings.serve_stale" /></el-form-item>

            <el-divider content-position="left">广告 / 域名拦截</el-divider>
            <el-form-item label="启用拦截"><el-switch v-model="settings.enable_blocking" /></el-form-item>
            <el-form-item label="拦截列表 URL">
              <div class="fwd-list">
                <div v-for="(u, i) in settings.block_list_urls" :key="i" class="fwd-row">
                  <PresetInput v-model="settings.block_list_urls[i]" :presets="BLOCKLIST_URLS" placeholder="https:&#47;&#47;.../hosts.txt" style="width: 520px;" />
                  <el-button size="small" type="danger" @click="settings.block_list_urls.splice(i, 1)">删除</el-button>
                </div>
                <el-button size="small" @click="settings.block_list_urls.push('')">添加列表</el-button>
              </div>
            </el-form-item>
            <el-form-item label="列表更新间隔(小时)">
              <el-input-number v-model="settings.block_list_update_interval_hrs" :min="1" :max="168" />
            </el-form-item>

            <el-form-item>
              <el-button type="primary" :loading="savingSettings" @click="saveSettings">保存 DNS 参数并生效</el-button>
              <span class="hint">保存后立即作用于本机 53 端口的 DNS 服务</span>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- 连接配置 -->
        <el-tab-pane label="连接配置" name="conn">
          <el-form :model="cfg" label-width="120px" size="small" style="max-width: 620px;">
            <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px;"
              title="默认管理本机实例（127.0.0.1:5380）。仅当 Technitium 跑在别处时才改地址。" />
            <el-form-item label="启用模块"><el-switch v-model="cfg.enabled" /></el-form-item>
            <el-form-item label="API 地址"><el-input v-model="cfg.base_url" placeholder="http:&#47;&#47;127.0.0.1:5380" /></el-form-item>
            <el-form-item label="用户名"><el-input v-model="cfg.username" placeholder="admin" /></el-form-item>
            <el-form-item label="密码">
              <el-input v-model="password" type="password" show-password
                :placeholder="cfg.password_set ? '已设置（留空保持不变）' : '输入密码（首次安装默认 admin）'" />
            </el-form-item>
            <el-form-item label="超时(秒)"><el-input-number v-model="cfg.timeout_sec" :min="3" :max="60" /></el-form-item>
            <el-form-item>
              <el-button type="primary" :loading="saving" @click="save">保存并探测</el-button>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- 权威区 -->
        <el-tab-pane label="权威区" name="zones">
          <el-table :data="zones" border size="small" style="width: 100%;" empty-text="暂无权威区（纯递归实例属正常）">
            <el-table-column prop="name" label="区名" min-width="180" />
            <el-table-column prop="type" label="类型" width="110" />
            <el-table-column prop="recordCount" label="记录数" width="90" align="center" />
            <el-table-column label="DNSSEC" width="90" align="center">
              <template #default="{ row }">
                <el-tag :type="row.dnssecSigned ? 'success' : 'info'" size="small">{{ row.dnssecSigned ? '已签' : '未签' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="90" align="center">
              <template #default="{ row }">
                <el-tag :type="row.disabled ? 'info' : 'success'" size="small">{{ row.disabled ? '停用' : '启用' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="lastModified" label="最后修改" min-width="160" />
          </el-table>
        </el-tab-pane>
      </el-tabs>

      <div v-if="lastFetch" class="foot">上次拉取：{{ lastFetch }}</div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import PresetInput from '../components/PresetInput.vue';
import { BLOCKLIST_URLS, DNS_SERVERS } from '../utils/presets';
import { ref, reactive, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface TechnitiumStatus { reachable: boolean; version?: string; zone_count?: number; server_domain?: string; error?: string; }
interface SystemDNSState {
  enabled: boolean;
  status: {
    active: boolean;
    mode: string;
    nameservers: string[];
    original_available: boolean;
    drift: boolean;
    message?: string;
  };
}
interface Zone { name: string; type: string; recordCount: number; dnssecSigned: boolean; disabled: boolean; lastModified: string; }

const loading = ref(false);
const refreshing = ref(false);
const saving = ref(false);
const savingSettings = ref(false);
const savingSystemDNS = ref(false);
const toggling = ref(false);
const error = ref('');
const lastFetch = ref('');
const password = ref('');
const activeTab = ref('system');

const cfg = reactive({ enabled: false, base_url: 'http://127.0.0.1:5380', username: 'admin', password_set: false, timeout_sec: 8 });
const status = reactive<TechnitiumStatus>({ reachable: false, zone_count: 0 });
const systemDNS = reactive<SystemDNSState>({
  enabled: false,
  status: { active: false, mode: 'file', nameservers: [], original_available: false, drift: false },
});
const zones = ref<Zone[]>([]);
const settings = reactive({
  forwarders: [] as string[],
  forwarder_protocol: 'Udp',
  dnssec_validation: true,
  recursion_desired: true,
  cache_maximum_entries: 10000,
  cache_minimum_record_ttl: 0,
  cache_maximum_record_ttl: 604800,
  serve_stale: true,
  enable_blocking: false,
  block_list_urls: [] as string[],
  block_list_update_interval_hrs: 24,
  local_endpoints: [] as string[],
});

async function load() {
  loading.value = true; error.value = '';
  try {
    const res = await api.get('/api/v1/technitium');
    const data = res.data || res;
    Object.assign(cfg, {
      enabled: data.config?.enabled ?? false,
      base_url: data.config?.base_url || 'http://127.0.0.1:5380',
      username: data.config?.username || 'admin',
      timeout_sec: data.config?.timeout_sec ?? 8,
      password_set: !!(data.config?.username && data.config?.base_url),
    });
    Object.assign(status, data.status || { reachable: false });
    await loadSystemDNS();
    if (cfg.enabled && status.reachable) {
      await Promise.all([loadSettings(), loadZones()]);
    }
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) {
    error.value = '加载失败：' + (e?.message || e);
  } finally { loading.value = false; }
}

function resolverModeText(mode?: string) {
  if (mode === 'systemd-resolved') return 'systemd-resolved';
  if (mode === 'unsupported') return '不支持的解析器模式';
  return '/etc/resolv.conf 文件';
}

function applySystemDNS(data: any) {
  systemDNS.enabled = !!data?.enabled;
  if (data?.status) {
    Object.assign(systemDNS.status, data.status);
    systemDNS.status.nameservers = Array.isArray(data.status.nameservers) ? data.status.nameservers : [];
  }
}

async function loadSystemDNS() {
  try {
    const res = await api.get('/api/v1/technitium/system-dns');
    applySystemDNS(res.data || res);
  } catch (e: any) {
    error.value = '读取系统 DNS 接管状态失败：' + (e?.response?.data?.message || e?.response?.data?.detail || e?.message || e);
  }
}

async function changeSystemDNS(val: boolean) {
  if (val && (!cfg.enabled || !status.reachable)) return;
  const action = val ? '接管 router-re 系统主 DNS' : '恢复原系统 DNS';
  const impact = val
    ? '开启后，本机所有域名解析将交给 Technitium（127.0.0.1:53）。原配置会自动备份，可随时关闭恢复。'
    : '关闭后，router-re 将恢复接管前的系统 DNS 配置。';
  try {
    await ElMessageBox.confirm(impact, action, { type: 'warning', confirmButtonText: '确认', cancelButtonText: '取消' });
  } catch {
    return;
  }
  savingSystemDNS.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/technitium/system-dns', { enabled: val, confirm: true });
    applySystemDNS(res.data || res);
    ElMessage.success(val ? '已接管系统主 DNS' : '已恢复原系统 DNS');
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) {
    const msg = e?.response?.data?.message || e?.response?.data?.detail || e?.message || e;
    ElMessage.error(action + '失败：' + msg);
    await loadSystemDNS();
  } finally {
    savingSystemDNS.value = false;
  }
}

async function loadSettings() {
  try {
    const res = await api.get('/api/v1/technitium/settings');
    const s = (res.data || res).settings;
    if (s) {
      Object.assign(settings, {
        forwarders: s.forwarders || [],
        forwarder_protocol: s.forwarder_protocol || 'Udp',
        dnssec_validation: !!s.dnssec_validation,
        recursion_desired: s.recursion_desired !== false,
        cache_maximum_entries: s.cache_maximum_entries ?? 10000,
        cache_minimum_record_ttl: s.cache_minimum_record_ttl ?? 0,
        cache_maximum_record_ttl: s.cache_maximum_record_ttl ?? 604800,
        serve_stale: s.serve_stale !== false,
        enable_blocking: !!s.enable_blocking,
        block_list_urls: s.block_list_urls || [],
        block_list_update_interval_hrs: s.block_list_update_interval_hrs ?? 24,
        local_endpoints: s.local_endpoints || [],
      });
    }
  } catch (e: any) { error.value = '读取 DNS 参数失败：' + (e?.message || e); }
}

async function loadZones() {
  try { zones.value = ((await api.get('/api/v1/technitium/zones')).data || {}).zones || []; }
  catch { zones.value = []; }
}

async function refresh() {
  refreshing.value = true; error.value = '';
  try {
    const res = await api.post('/api/v1/technitium/refresh');
    Object.assign(status, (res.data || res).status || {});
    await loadSystemDNS();
    if (status.reachable) await Promise.all([loadSettings(), loadZones()]);
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) { error.value = '探测失败：' + (e?.message || e); }
  finally { refreshing.value = false; }
}

async function saveSettings() {
  savingSettings.value = true; error.value = '';
  try {
    const payload = {
      ...settings,
      forwarders: settings.forwarders.filter((f) => f.trim() !== ''),
      block_list_urls: settings.block_list_urls.filter((u) => u.trim() !== ''),
      set_forwarders: true,
      set_blocking: true,
    };
    const res = await api.post('/api/v1/technitium/settings', payload);
    const data = res.data || res;
    if (data.verify_error) ElMessage.warning('参数已写入，但回读验证失败：' + data.verify_error);
    await loadSettings();
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) { error.value = '保存 DNS 参数失败：' + (e?.message || e); }
  finally { savingSettings.value = false; }
}

async function save() {
  saving.value = true; error.value = '';
  try {
    const res = await api.post('/api/v1/technitium/config', {
      enabled: cfg.enabled, base_url: cfg.base_url, username: cfg.username,
      password: password.value, timeout_sec: cfg.timeout_sec,
    });
    const data = res.data || res;
    Object.assign(status, data.status || {});
    if (data.config) cfg.password_set = !!(data.config.username && data.config.base_url);
    password.value = '';
    await loadSystemDNS();
    if (status.reachable) await Promise.all([loadSettings(), loadZones()]);
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) { error.value = '保存失败：' + (e?.message || e); }
  finally { saving.value = false; }
}

async function toggleService(enabled: boolean) {
  if (!cfg.base_url) {
    ElMessage.warning('请先在下方连接配置填写后端地址并保存');
    return;
  }
  toggling.value = true; error.value = '';
  try {
    // 打开流程：先 start 服务
    if (enabled) {
      try {
        const svcRes = await api.post('/api/v1/system/services/action', {
          unit: 'dns.service',
          action: 'start'
        });
        if (svcRes.data?.applied === false || svcRes.status !== 200) {
          ElMessage.warning('服务启动未成功，但继续启用模块');
        }
      } catch (e: any) {
        ElMessage.warning('服务启动失败: ' + (e?.response?.data?.message || e?.message || '未知错误'));
      }
      // 保存配置
      const res = await api.post('/api/v1/technitium/config', {
        enabled: true, base_url: cfg.base_url, username: cfg.username,
        timeout_sec: cfg.timeout_sec, password: ''
      });
      const data = res.data || res;
      Object.assign(status, data.status || {});
      cfg.enabled = true;
      await load();
      lastFetch.value = new Date().toLocaleString();
      ElMessage.success('已启用 Technitium 模块');
    } else {
      // 关闭流程：先保存配置
      try {
        const res = await api.post('/api/v1/technitium/config', {
          enabled: false, base_url: cfg.base_url, username: cfg.username,
          timeout_sec: cfg.timeout_sec, password: ''
        });
        if (res.status === 409) {
          const errMsg = res.data?.message || res.data?.detail || '系统 DNS 接管激活，无法关闭';
          ElMessage.error(errMsg);
          return;
        }
        Object.assign(status, (res.data || res).status || {});
      } catch (e: any) {
        if (e?.response?.status === 409) {
          const errMsg = e.response.data?.message || e.response.data?.detail || '系统 DNS 接管激活，无法关闭';
          ElMessage.error(errMsg);
          return;
        }
        ElMessage.error('保存配置失败: ' + (e?.response?.data?.message || e?.message || e));
        return;
      }
      // 再 stop 服务
      try {
        const svcRes = await api.post('/api/v1/system/services/action', {
          unit: 'dns.service',
          action: 'stop',
          confirm: true
        });
        if (svcRes.data?.applied === false || svcRes.status !== 200) {
          ElMessage.warning('服务停止未成功');
        }
      } catch (e: any) {
        ElMessage.warning('服务停止失败: ' + (e?.response?.data?.message || e?.message || '未知错误'));
      }
      cfg.enabled = false;
      await load();
      lastFetch.value = new Date().toLocaleString();
      ElMessage.success('已停用 Technitium 模块');
    }
  } catch (e: any) {
    ElMessage.error(enabled ? '启用失败：' + (e?.message || e) : '关闭失败：' + (e?.message || e));
  } finally {
    toggling.value = false;
  }
}

onMounted(load);
</script>

<style scoped>
.technitium .header { display: flex; justify-content: space-between; align-items: center; }
.technitium .actions { display: flex; gap: 8px; }
.technitium .foot { margin-top: 12px; color: #888; font-size: 12px; }
.technitium .stat-box { display: flex; flex-direction: column; }
.technitium .stat-title { color: var(--el-text-color-secondary); font-size: 14px; margin-bottom: 6px; }
.technitium .stat-value { font-size: 22px; line-height: 1.2; }
.technitium .state-line { display: flex; align-items: center; gap: 8px; font-size: 20px; font-weight: 600; }
.technitium .dot { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
.technitium .dot-ok { background: #67c23a; box-shadow: 0 0 0 3px rgba(103, 194, 58, 0.2); }
.technitium .dot-off { background: #c0c4cc; }
.technitium .txt-ok { color: #529b2e; }
.technitium .txt-off { color: #909399; }
.technitium .fwd-list { display: flex; flex-direction: column; gap: 6px; }
.technitium .fwd-row { display: flex; gap: 8px; align-items: center; }
.technitium .hint { margin-left: 12px; color: #909399; font-size: 12px; }
.technitium .takeover-state { margin-left: 12px; color: #909399; }
.technitium .takeover-state.is-on { color: #529b2e; font-weight: 600; }
.technitium .muted { color: #909399; }
</style>
