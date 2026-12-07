<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center; gap:12px; flex-wrap:wrap">
          <span>应用限速实时速率</span>
          <div style="display:flex; align-items:center; gap:10px; flex-wrap:wrap">
            <span style="font-size:13px; color:#606266">接口</span>
            <el-input v-model="iface" size="small" style="width:130px" placeholder="eth0" @keyup.enter="load" />
            <el-switch v-model="autoRefresh" size="small" active-text="自动刷新(5s)" />
            <el-button size="small" type="primary" :loading="loading" @click="load">立即刷新</el-button>
            <el-button size="small" :loading="diffLoading" @click="diffFromPrev">按差值计算</el-button>
            <span style="color:#909399; font-size:12px">最后更新：{{ lastUpdate || '-' }}</span>
          </div>
        </div>
      </template>

      <el-alert v-if="error" type="warning" :closable="false" show-icon style="margin-bottom:12px"
        title="后端接口未就绪或失败" :description="error" />

      <el-empty v-if="!error && classes.length === 0" :description="note || '当前接口没有 HTB 限速 class'" />

      <el-table v-else :data="classes" v-loading="loading" size="small" style="width:100%">
        <el-table-column prop="class_id" label="class_id" min-width="110" />
        <el-table-column label="限速" min-width="120">
          <template #default="{ row }">{{ rateText(row.rate_mbit) }} Mbit</template>
        </el-table-column>
        <el-table-column label="已发送" min-width="140">
          <template #default="{ row }">
            <span :title="String(row.sent_bytes) + ' B'">{{ humanBytes(row.sent_bytes) }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="sent_packets" label="已发包" min-width="110" />
        <el-table-column label="实时速率" min-width="200">
          <template #default="{ row }">
            <span v-if="formatted[row.class_id]">{{ formatted[row.class_id] }}</span>
            <span v-else>
              {{ computedRate(row) }}
              <el-tag size="small" type="info">计算值</el-tag>
            </span>
          </template>
        </el-table-column>
      </el-table>

      <div style="margin-top:12px; color:#909399; font-size:12px">
        速率优先取后端 formatted；后端未给出时用 bytes_per_sec × 8 / 1e6 换算并标注「计算值」。
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

interface ClassStat {
  class_id: string;
  rate_mbit: number;
  sent_bytes: number;
  sent_packets: number;
  bytes_per_sec: number;
}

const iface = ref('eth0');
const autoRefresh = ref(false);
const loading = ref(false);
const diffLoading = ref(false);
const lastUpdate = ref('');
const classes = ref<ClassStat[]>([]);
const formatted = ref<Record<string, string>>({});
const note = ref('');
const error = ref('');

let timer: ReturnType<typeof setInterval> | null = null;
let lastSampleTs = 0;
const prevSnapshot = ref<ClassStat[]>([]);

function humanBytes(n: number): string {
  const v = Number(n);
  if (!Number.isFinite(v) || v < 0) return '0.00 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let x = v;
  while (x >= 1024 && i < units.length - 1) {
    x = x / 1024;
    i++;
  }
  return x.toFixed(2) + ' ' + units[i];
}

function rateText(v: number): string {
  const x = Number(v);
  return Number.isFinite(x) ? x.toFixed(2) : '0.00';
}

function computedRate(row: ClassStat): string {
  const bps = Number(row.bytes_per_sec);
  const mbit = Number.isFinite(bps) && bps > 0 ? (bps * 8) / 1e6 : 0;
  return mbit.toFixed(2) + ' Mbit/s';
}

function errDetail(e: any): string {
  const d = e?.response?.data;
  const status = e?.response?.status ? 'HTTP ' + String(e.response.status) + '：' : '';
  const text = d?.detail || d?.message || e?.message || '未知错误';
  return status + String(text);
}

async function load(): Promise<void> {
  const name = iface.value.trim();
  if (!name) {
    error.value = '请填写接口名';
    return;
  }
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/htb/class-stats', { params: { iface: name } });
    const d: any = res.data || {};
    const list: ClassStat[] = Array.isArray(d.classes) ? d.classes : [];
    prevSnapshot.value = list.map((c) => ({ ...c }));
    lastSampleTs = Date.now();
    classes.value = list;
    formatted.value = d.formatted && typeof d.formatted === 'object' ? d.formatted : {};
    note.value = typeof d.note === 'string' ? d.note : '';
    lastUpdate.value = new Date().toLocaleTimeString('zh-CN', { hour12: false });
  } catch (e: any) {
    classes.value = [];
    formatted.value = {};
    note.value = '';
    error.value = errDetail(e);
  } finally {
    loading.value = false;
  }
}

async function diffFromPrev(): Promise<void> {
  if (prevSnapshot.value.length === 0) {
    ElMessage.warning('请先刷新一次以建立基准快照');
    return;
  }
  const elapsedSec = lastSampleTs > 0 ? (Date.now() - lastSampleTs) / 1000 : 0;
  if (elapsedSec <= 0) {
    ElMessage.warning('采样间隔过短，请稍后再试');
    return;
  }
  diffLoading.value = true;
  error.value = '';
  try {
    const res = await api.post('/api/v1/htb/class-stats/diff', {
      iface: iface.value.trim(),
      prev: prevSnapshot.value,
      cur: classes.value,
      elapsed_sec: elapsedSec,
    });
    const d: any = res.data || {};
    if (Array.isArray(d.classes)) classes.value = d.classes;
    lastUpdate.value = new Date().toLocaleTimeString('zh-CN', { hour12: false });
  } catch (e: any) {
    error.value = errDetail(e);
  } finally {
    diffLoading.value = false;
  }
}

watch(autoRefresh, (val) => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
  if (val) {
    timer = setInterval(() => { void load(); }, 5000);
  }
});

onMounted(() => { void load(); });

onUnmounted(() => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
});
</script>
