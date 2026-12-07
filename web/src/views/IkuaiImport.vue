<template>
  <div class="ikuai-import">
    <el-alert type="warning" :closable="false" show-icon style="margin-bottom:12px"
      title="仅预览，不会修改本机配置" />

    <el-card shadow="never" style="margin-bottom:12px">
      <template #header>
        <span>粘贴 iKuai 配置</span>
      </template>
      <el-input v-model="content" type="textarea" :rows="12" placeholder="粘贴 iKuai 备份/导出文本或 JSON..." />
      <div style="margin-top:8px; display:flex; gap:8px; align-items:center; flex-wrap:wrap">
        <el-button type="primary" :loading="loading" @click="preview">解析预览</el-button>
        <el-upload :auto-upload="false" :show-file-list="false" accept=".txt,.json"
          :on-change="onFile">
          <el-button>选择文件</el-button>
        </el-upload>
        <el-button :disabled="!result" @click="copyJson">复制 JSON</el-button>
      </div>
    </el-card>

    <el-card v-if="result" shadow="never">
      <template #header>
        <span>预览结果</span>
      </template>

      <div v-if="warnings.length" style="margin-bottom:12px">
        <el-alert v-for="(w, i) in warnings" :key="i" type="warning" :closable="false" show-icon
          :title="w" style="margin-bottom:6px" />
      </div>

      <div style="display:flex; gap:12px; flex-wrap:wrap; margin-bottom:12px">
        <el-card shadow="never" v-for="(v, k) in counts" :key="k" style="min-width:120px">
          <div style="font-size:12px; color:#909399">{{ k }}</div>
          <div style="font-size:20px; font-weight:600">{{ v }}</div>
        </el-card>
      </div>

      <el-table :data="steps" size="small" border>
        <el-table-column prop="kind" label="kind" min-width="120" />
        <el-table-column prop="target" label="target" min-width="160" />
        <el-table-column prop="action" label="action" min-width="120" />
        <el-table-column prop="note" label="note" min-width="240" />
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const content = ref('');
const loading = ref(false);
const result = ref<any>(null);
const warnings = ref<string[]>([]);
const counts = ref<Record<string, number>>({});
const steps = ref<any[]>([]);

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  ElMessage.error(d?.message || d?.detail || fallback);
}

function onFile(file: any) {
  const reader = new FileReader();
  reader.onload = () => { content.value = String(reader.result || ''); };
  reader.readAsText(file.raw || file);
}

async function preview() {
  if (!content.value.trim()) return;
  loading.value = true;
  result.value = null;
  warnings.value = [];
  counts.value = {};
  steps.value = [];
  try {
    const res = await api.post('/api/v1/ikuai/import/preview', { content: content.value });
    result.value = res.data;
    warnings.value = res.data?.warnings || [];
    counts.value = res.data?.counts || {};
    steps.value = res.data?.plan?.steps || [];
  } catch (e: any) {
    showError(e, '解析失败');
  } finally {
    loading.value = false;
  }
}

async function copyJson() {
  if (!result.value) return;
  try {
    await navigator.clipboard.writeText(JSON.stringify(result.value, null, 2));
    ElMessage.success('已复制');
  } catch {
    ElMessage.error('复制失败');
  }
}
</script>
EOF
echo written