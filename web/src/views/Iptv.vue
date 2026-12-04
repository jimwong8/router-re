<template>
  <div class="page">
    <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px">
      把运营商的 IPTV 组播频道转成普通 HTTP 流，手机、电视盒子、电脑播放器都能直接打开。
      没人观看时不会占用组播订阅，多个观众共享同一条流。
    </el-alert>

    <el-card shadow="never">
      <template #header>
        <div class="card-head">
          <span>频道配置</span>
          <div>
            <el-button size="small" :loading="statusLoading" @click="loadStatus">刷新状态</el-button>
            <el-button size="small" type="primary" :loading="saveLoading" @click="saveConfig">保存并生效</el-button>
          </div>
        </div>
      </template>

      <el-form inline size="small" label-width="90px">
        <el-form-item label="HTTP 监听">
          <el-input v-model="cfg.listen" placeholder="0.0.0.0:7088" style="width: 180px" />
        </el-form-item>
        <el-form-item label="空闲超时">
          <el-input-number v-model="cfg.idleTimeout" :min="10" :max="3600" :step="10" controls-position="right" style="width: 130px" />
          <span class="hint">秒（最后一个观众离开后多久释放组播）</span>
        </el-form-item>
      </el-form>

      <el-table :data="cfg.channels" size="small" border style="margin-top: 8px">
        <el-table-column label="频道标识" width="150">
          <template #default="{ row }">
            <el-input v-model="row.name" size="small" placeholder="cctv1" />
          </template>
        </el-table-column>
        <el-table-column label="组播地址" width="210">
          <template #default="{ row }">
            <el-input v-model="row.group" size="small" placeholder="239.1.1.1:5000" />
          </template>
        </el-table-column>
        <el-table-column label="接收网卡" width="140">
          <template #default="{ row }">
            <el-input v-model="row.iface" size="small" placeholder="留空=默认路由" />
          </template>
        </el-table-column>
        <el-table-column label="启用" width="80">
          <template #default="{ row }">
            <el-switch v-model="row.enabled" size="small" />
          </template>
        </el-table-column>
        <el-table-column label="播放地址" show-overflow-tooltip>
          <template #default="{ row }">
            <code v-if="row.name">{{ streamUrl(row.name) }}</code>
            <span v-else class="hint">先填频道标识</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ $index }">
            <el-button link type="danger" size="small" @click="cfg.channels.splice($index, 1)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-button size="small" style="margin-top: 8px" @click="addChannel">+ 添加频道</el-button>
    </el-card>

    <el-card shadow="never" style="margin-top: 12px">
      <template #header>
        <div class="card-head">
          <span>运行状态</span>
          <span class="hint">共 {{ status.total_clients || 0 }} 个观众</span>
        </div>
      </template>
      <el-table :data="status.relays || []" size="small" border>
        <el-table-column prop="channel" label="频道" width="140" />
        <el-table-column prop="group" label="组播" width="200" />
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.running ? 'success' : 'info'" size="small">
              {{ row.running ? '转发中' : '空闲' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="clients" label="观众" width="80" />
        <el-table-column prop="packets" label="包数" width="110" />
        <el-table-column label="流量" width="110">
          <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
        </el-table-column>
        <el-table-column prop="dropped" label="丢包" width="90" />
        <el-table-column prop="last_error" label="最近错误" show-overflow-tooltip />
      </el-table>
      <el-empty v-if="!(status.relays || []).length" description="还没有频道在转发" :image-size="60" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const cfg = reactive<any>({
  listen: '0.0.0.0:7088',
  idleTimeout: 60,
  channels: [] as any[],
});
const status = reactive<any>({ relays: [], total_clients: 0 });
const saveLoading = ref(false);
const statusLoading = ref(false);

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  ElMessage.error(d?.message || d?.detail || e?.message || fallback);
}

function addChannel() {
  cfg.channels.push({ name: '', group: '', iface: '', enabled: true });
}

function streamUrl(name: string) {
  const host = window.location.hostname || 'router';
  const port = (cfg.listen || '').split(':').pop() || '7088';
  return `http://${host}:${port}/api/v1/iptv/stream/${name}`;
}

function formatBytes(n: number) {
  if (!n) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(1)} ${units[i]}`;
}

async function loadConfig() {
  try {
    const res = await api.get('/api/v1/iptv/config');
    const c = res.data?.config || {};
    cfg.listen = c.listen || '0.0.0.0:7088';
    cfg.idleTimeout = c.idle_timeout_sec || 60;
    // The server stores the Go field names; the form uses camelCase for
    // readability, so map explicitly rather than spreading the payload.
    cfg.channels = (c.channels || []).map((ch: any) => ({
      name: ch.name,
      group: ch.group,
      iface: ch.iface || '',
      enabled: !!ch.enabled,
    }));
  } catch (e: any) {
    showError(e, '加载频道配置失败');
  }
}

async function loadStatus() {
  statusLoading.value = true;
  try {
    const res = await api.get('/api/v1/iptv/status');
    status.relays = res.data?.relays || [];
    status.total_clients = res.data?.total_clients || 0;
  } catch (e: any) {
    showError(e, '加载状态失败');
  } finally {
    statusLoading.value = false;
  }
}

async function saveConfig() {
  saveLoading.value = true;
  try {
    const body = {
      listen: (cfg.listen || '').trim(),
      idle_timeout_sec: Number(cfg.idleTimeout) || 60,
      channels: cfg.channels
        .filter((c: any) => (c.name || '').trim() && (c.group || '').trim())
        .map((c: any) => ({
          name: (c.name || '').trim(),
          group: (c.group || '').trim(),
          iface: (c.iface || '').trim(),
          enabled: !!c.enabled,
        })),
    };
    await api.post('/api/v1/iptv/config', body);
    ElMessage.success(`已保存 ${body.channels.length} 个频道`);
    await Promise.all([loadConfig(), loadStatus()]);
  } catch (e: any) {
    showError(e, '保存失败');
  } finally {
    saveLoading.value = false;
  }
}

onMounted(async () => {
  await loadConfig();
  await loadStatus();
});
</script>

<style scoped>
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.hint {
  color: #909399;
  font-size: 12px;
  margin-left: 6px;
}
code {
  font-size: 12px;
  color: #606266;
}
</style>
