<template>
  <div class="ipv6fw">
    <el-alert
      type="warning"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    >
      仅生成规则文本，不会下发到内核
    </el-alert>

    <el-card shadow="never" style="margin-bottom: 16px">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>IPv6 防火墙规则渲染预览</span>
          <div style="display: flex; gap: 8px">
            <el-button type="primary" size="small" :loading="loading" @click="loadPlan">渲染预览</el-button>
            <el-button size="small" :disabled="exporting" :loading="exporting" @click="exportFile('nft')">导出 nft</el-button>
            <el-button size="small" :disabled="exporting" :loading="exporting" @click="exportFile('json')">导出 JSON</el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom: 12px" />

      <el-empty v-if="loaded && !loading && rules.length === 0 && !error" description="本机没有 IPv6 防火墙规则" />

      <el-table v-if="rules.length" :data="rules" border size="small" style="width: 100%; margin-bottom: 12px">
        <el-table-column prop="chain" label="chain" width="100" />
        <el-table-column prop="proto" label="proto" width="80" />
        <el-table-column prop="src" label="src" min-width="140" />
        <el-table-column prop="dst" label="dst" min-width="140" />
        <el-table-column prop="port" label="port" width="100" />
        <el-table-column prop="action" label="action" width="90" />
        <el-table-column prop="comment" label="comment" min-width="140" />
      </el-table>

      <div v-if="nft" style="margin-top: 8px">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px">
          <span style="font-weight: bold">nft 文本</span>
          <el-button size="small" link type="primary" @click="copyNft">复制</el-button>
        </div>
        <el-input
          type="textarea"
          :model-value="nft"
          readonly
          :rows="14"
          style="font-family: ui-monospace, SFMono-Regular, 'Courier New', monospace"
        />
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const loading = ref(false);
const exporting = ref(false);
const loaded = ref(false);
const error = ref('');
const rules = ref<any[]>([]);
const nft = ref('');

async function loadPlan() {
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/firewall/plan');
    const d = res.data || {};
    rules.value = Array.isArray(d.rules) ? d.rules : [];
    nft.value = d.nft || '';
    loaded.value = true;
    if (rules.value.length === 0) {
      // 后端在无规则时通常直接 404；这里兜底处理空数组。
    }
  } catch (e: any) {
    const msg = e?.response?.data?.message || e?.message || '加载失败';
    // 404 = 本机没有 IPv6 防火墙规则：走空态，不报错
    if (e?.response?.status === 404) {
      rules.value = [];
      nft.value = '';
      error.value = '';
      loaded.value = true;
    } else {
      error.value = msg;
      loaded.value = true;
    }
  } finally {
    loading.value = false;
  }
}

async function exportErrorDetail(e: any): Promise<string> {
  const d = e?.response?.data;
  if (d instanceof Blob) {
    try {
      const text = await d.text();
      const j = JSON.parse(text);
      return j.detail || j.message || text || '导出失败';
    } catch {
      return '导出失败';
    }
  }
  return d?.detail || d?.message || e?.message || '导出失败';
}

async function exportFile(format: 'nft' | 'json') {
  exporting.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/ipv6/firewall/export', { format }, { responseType: 'blob' });
    const blob = res.data as Blob;
    const now = new Date();
    const p = (n: number) => String(n).padStart(2, '0');
    const stamp = `${now.getFullYear()}${p(now.getMonth() + 1)}${p(now.getDate())}-${p(now.getHours())}${p(now.getMinutes())}`;
    const url = window.URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = format === 'json' ? `ipv6-firewall-${stamp}.json` : `ipv6-firewall-${stamp}.nft`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.URL.revokeObjectURL(url);
  } catch (e: any) {
    error.value = await exportErrorDetail(e);
  } finally {
    exporting.value = false;
  }
}

async function copyNft() {
  try {
    await navigator.clipboard.writeText(nft.value);
    ElMessage.success('已复制');
  } catch {
    ElMessage.warning('浏览器不允许自动复制，请手动选中');
  }
}

onMounted(() => {
  loadPlan();
});
</script>

<style scoped>
.ipv6fw { padding: 4px; }
</style>
