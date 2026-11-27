<template>
  <div class="exitpool">
    <el-card shadow="never">
      <template #header>
        <div class="header">
          <span>多出口 IP 池（Exit Pool）</span>
          <div class="actions">
            <el-button size="small" :loading="loading" @click="load">刷新</el-button>
            <el-button size="small" type="primary" :loading="refreshing" @click="refresh">从 vgpool 拉取</el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />

      <el-row :gutter="12" style="margin-bottom: 12px;">
        <el-col :span="6">
          <el-statistic title="出口总数" :value="exits.length" />
        </el-col>
        <el-col :span="6">
          <el-statistic title="IPv4" :value="ipv4Count" />
        </el-col>
        <el-col :span="6">
          <el-statistic title="IPv6" :value="ipv6Count" />
        </el-col>
        <el-col :span="6">
            <el-statistic title="数据源" :value="config.source_url || '-'" />
          </el-col>
      </el-row>

      <el-tabs v-model="activeTab">
        <el-tab-pane label="全部" name="all" />
        <el-tab-pane label="IPv4" name="ipv4" />
        <el-tab-pane label="IPv6" name="ipv6" />
      </el-tabs>

      <el-table :data="filteredExits" border size="small" style="width: 100%; margin-top: 8px;">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="exit_ip" label="出口 IP" min-width="160" />
        <el-table-column prop="family" label="地址族" width="80" />
        <el-table-column prop="kind" label="类型" width="90" />
        <el-table-column prop="country" label="国家" width="80" />
        <el-table-column prop="isp" label="ISP" min-width="120" />
        <el-table-column prop="source" label="来源" min-width="120" />
        <el-table-column prop="health" label="健康" width="80" align="center">
          <template #default="{ row }">
            <el-tag :type="row.health === 'ok' ? 'success' : row.health === 'fail' ? 'danger' : 'info'" size="small">
              {{ row.health }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="latency_ms" label="延迟(ms)" width="90" align="center" />
      </el-table>

      <el-divider>策略路由命令（预览）</el-divider>
      <pre v-if="cmdText" class="cmd-output">{{ cmdText }}</pre>
      <el-empty v-else description="暂无出口" />

      <el-divider>配置</el-divider>
      <el-form :model="config" label-width="120px" size="small">
        <el-form-item label="启用">
          <el-switch v-model="config.enabled" />
        </el-form-item>
        <el-form-item label="出口池 API 地址">
          <el-input v-model="config.source_url" placeholder="http://10.100.1.18:18082" />
        </el-form-item>
        <el-form-item label="刷新间隔(秒)">
          <el-input-number v-model="config.refresh_sec" :min="0" :max="3600" />
        </el-form-item>
        <el-form-item label="启用 IPv6 出口">
          <el-switch v-model="config.ipv6_enabled" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="saving" @click="saveConfig">保存配置</el-button>
        </el-form-item>
      </el-form>

      <el-divider>最近更新</el-divider>
      <div class="meta">最后拉取：{{ lastFetch || '-' }}　{{ lastError ? '错误：' + lastError : '' }}</div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue';
import api from '../api';

const loading = ref(false);
const refreshing = ref(false);
const saving = ref(false);
const error = ref('');
const exits = ref<any[]>([]);
const config = ref<any>({ enabled: true, source_url: 'http://10.100.1.18:18082', refresh_sec: 60, ipv6_enabled: true });
const lastFetch = ref('');
const lastError = ref('');
const activeTab = ref('all');

const ipv4Count = computed(() => exits.value.filter((e: any) => e.family === 'ipv4').length);
const ipv6Count = computed(() => exits.value.filter((e: any) => e.family === 'ipv6').length);

const filteredExits = computed(() => {
  if (activeTab.value === 'ipv4') return exits.value.filter((e: any) => e.family === 'ipv4');
  if (activeTab.value === 'ipv6') return exits.value.filter((e: any) => e.family === 'ipv6');
  return exits.value;
});

const cmdText = computed(() => {
  if (!exits.value.length) return '';
  const lines: string[] = ['# exitpool 策略路由命令预览 (仅渲染，不下发)'];
  for (const e of exits.value) {
    lines.push(`# ${e.name} [${e.family}] exit_ip=${e.exit_ip} via ${e.address} (${e.kind})`);
  }
  lines.push('# apply: ip rule add from <src> lookup 100');
  return lines.join('\n');
});

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/exitpool');
    exits.value = res.data.exits || [];
    config.value = res.data.config || config.value;
    lastFetch.value = res.data.last_fetch || '';
    lastError.value = res.data.last_error || '';
  } catch (e: any) {
    error.value = e?.response?.data?.message || e.message || '加载失败';
  } finally {
    loading.value = false;
  }
}

async function refresh() {
  refreshing.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/exitpool/refresh');
    exits.value = res.data.exits || exits.value;
    lastFetch.value = res.data.last_fetch || lastFetch.value;
    lastError.value = res.data.last_error || '';
  } catch (e: any) {
    error.value = e?.response?.data?.message || e.message || '刷新失败';
  } finally {
    refreshing.value = false;
  }
}

async function saveConfig() {
  saving.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/exitpool/config', config.value);
    config.value = res.data.config || config.value;
    exits.value = res.data.exits || exits.value;
    lastFetch.value = res.data.last_fetch || lastFetch.value;
    lastError.value = res.data.last_error || '';
  } catch (e: any) {
    error.value = e?.response?.data?.message || e.message || '保存失败';
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<style scoped>
.exitpool { padding: 4px; }
.header { display: flex; justify-content: space-between; align-items: center; }
.actions { display: flex; gap: 8px; }
.cmd-output { background: #0d1117; color: #c9d1d9; padding: 12px; border-radius: 6px; font-size: 12px; overflow-x: auto; white-space: pre; }
.meta { color: #8b949e; font-size: 12px; }
</style>
