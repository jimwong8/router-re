<template>
  <div class="technitium">
    <el-card shadow="never">
      <template #header>
        <div class="header">
          <span>Technitium DNS Server</span>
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
        :title="'连不上 Technitium：' + (status.error || '未知错误')"
        type="warning" show-icon :closable="false" style="margin-bottom: 12px;"
      />

      <el-row :gutter="12" style="margin-bottom: 12px;">
        <el-col :span="6">
          <div class="stat-box">
            <div class="stat-title">状态</div>
            <div class="stat-value">
              <el-tag :type="status.reachable ? 'success' : 'info'" size="small">
                {{ status.reachable ? '在线' : (cfg.enabled ? '离线' : '未启用') }}
              </el-tag>
            </div>
          </div>
        </el-col>
        <el-col :span="6">
          <el-statistic title="版本" :value="status.version || '-'" />
        </el-col>
        <el-col :span="6">
          <el-statistic title="权威区数量" :value="status.zone_count ?? 0" />
        </el-col>
        <el-col :span="6">
          <el-statistic title="实例域名" :value="status.server_domain || '-'" />
        </el-col>
      </el-row>

      <el-form :model="cfg" label-width="120px" size="small">
        <el-form-item label="启用">
          <el-switch v-model="cfg.enabled" />
        </el-form-item>
        <el-form-item label="API 地址">
          <el-input v-model="cfg.base_url" placeholder="http://111.230.148.230:16888" />
        </el-form-item>
        <el-form-item label="用户名">
          <el-input v-model="cfg.username" placeholder="admin" />
        </el-form-item>
        <el-form-item label="密码">
          <el-input
            v-model="password" type="password" show-password
            :placeholder="cfg.password_set ? '已设置（留空保持不变）' : '输入密码'"
          />
        </el-form-item>
        <el-form-item label="超时(秒)">
          <el-input-number v-model="cfg.timeout_sec" :min="3" :max="60" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" size="small" :loading="saving" @click="save">保存并探测</el-button>
        </el-form-item>
      </el-form>

      <el-divider>权威区</el-divider>
      <el-table :data="zones" border size="small" style="width: 100%;" empty-text="暂无权威区（纯递归实例属正常）">
        <el-table-column prop="name" label="区名" min-width="180" />
        <el-table-column prop="type" label="类型" width="110" />
        <el-table-column prop="recordCount" label="记录数" width="90" align="center" />
        <el-table-column label="DNSSEC" width="90" align="center">
          <template #default="{ row }">
            <el-tag :type="row.dnssecSigned ? 'success' : 'info'" size="small">
              {{ row.dnssecSigned ? '已签' : '未签' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90" align="center">
          <template #default="{ row }">
            <el-tag :type="row.disabled ? 'info' : 'success'" size="small">
              {{ row.disabled ? '停用' : '启用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="lastModified" label="最后修改" min-width="160" />
      </el-table>

      <div v-if="lastFetch" class="foot">上次拉取：{{ lastFetch }}</div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue';
import api from '../api';

interface TechnitiumStatus {
  reachable: boolean;
  version?: string;
  zone_count?: number;
  server_domain?: string;
  error?: string;
}
interface Zone {
  name: string;
  type: string;
  recordCount: number;
  dnssecSigned: boolean;
  disabled: boolean;
  lastModified: string;
}

const loading = ref(false);
const refreshing = ref(false);
const saving = ref(false);
const error = ref('');
const lastFetch = ref('');
const password = ref('');

const cfg = reactive({
  enabled: false,
  base_url: '',
  username: '',
  password_set: false,
  timeout_sec: 8,
});
const status = reactive<TechnitiumStatus>({ reachable: false, zone_count: 0 });
const zones = ref<Zone[]>([]);

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/technitium');
    const data = res.data || res;
    Object.assign(cfg, {
      enabled: data.config?.enabled ?? false,
      base_url: data.config?.base_url ?? '',
      username: data.config?.username ?? '',
      timeout_sec: data.config?.timeout_sec ?? 8,
      password_set: !!(data.config?.username && data.config?.base_url),
    });
    Object.assign(status, data.status || { reachable: false });
    if (cfg.enabled && status.reachable) {
      await loadZones();
    } else {
      zones.value = [];
    }
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) {
    error.value = '加载失败：' + (e?.message || e);
  } finally {
    loading.value = false;
  }
}

async function loadZones() {
  try {
    const res = await api.get('/api/v1/technitium/zones');
    const data = res.data || res;
    zones.value = data.zones || [];
  } catch (e: any) {
    zones.value = [];
    error.value = '区列表加载失败：' + (e?.message || e);
  }
}

async function refresh() {
  refreshing.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/technitium/refresh');
    const data = res.data || res;
    Object.assign(status, data.status || {});
    if (status.reachable) await loadZones();
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) {
    error.value = '探测失败：' + (e?.message || e);
  } finally {
    refreshing.value = false;
  }
}

async function save() {
  saving.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/technitium/config', {
      enabled: cfg.enabled,
      base_url: cfg.base_url,
      username: cfg.username,
      password: password.value,
      timeout_sec: cfg.timeout_sec,
    });
    const data = res.data || res;
    Object.assign(status, data.status || {});
    if (data.config) {
      cfg.password_set = !!(data.config.username && data.config.base_url);
    }
    password.value = '';
    if (status.reachable) await loadZones();
    lastFetch.value = new Date().toLocaleString();
  } catch (e: any) {
    error.value = '保存失败：' + (e?.message || e);
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<style scoped>
.technitium .header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.technitium .actions {
  display: flex;
  gap: 8px;
}
.technitium .foot {
  margin-top: 12px;
  color: #888;
  font-size: 12px;
}
.technitium .stat-box {
  display: flex;
  flex-direction: column;
}
.technitium .stat-title {
  color: var(--el-text-color-secondary);
  font-size: 14px;
  margin-bottom: 6px;
}
.technitium .stat-value {
  font-size: 22px;
  line-height: 1.2;
}
</style>
