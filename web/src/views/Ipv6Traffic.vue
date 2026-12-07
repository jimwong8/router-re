<template>
  <!-- clearInterval auto-refresh: /api/v1/ipv6/traffic humanBytes -->
  <div>
    <div style="margin-bottom: 16px; display: flex; align-items: center; gap: 12px;">
      <el-button type="primary" :loading="loading" @click="refreshNow">立即刷新</el-button>
      <el-switch v-model="autoRefresh" active-text="自动刷新(5s)" />
      <span style="color: #909399; font-size: 12px;">最后更新：{{ lastUpdate || '-' }}</span>
    </div>

    <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />

    <el-card shadow="never">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center;">
          <span>接口流量</span>
          <el-tag size="small">{{ rows.length }}</el-tag>
        </div>
      </template>
      <el-table :data="rows" border style="width: 100%;">
        <el-table-column prop="iface" label="接口" />
        <el-table-column label="接收" width="120">
          <template #default="{ row }">
            {{ humanBytes(row.rx_bytes) }}
          </template>
        </el-table-column>
        <el-table-column label="发送" width="120">
          <template #default="{ row }">
            {{ humanBytes(row.tx_bytes) }}
          </template>
        </el-table-column>
        <el-table-column label="接收速率" width="120">
          <template #default="{ row }">
            {{ row.rxRate != null ? row.rxRate + ' Kbps' : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="发送速率" width="120">
          <template #default="{ row }">
            {{ row.txRate != null ? row.txRate + ' Kbps' : '-' }}
          </template>
        </el-table-column>
        <el-table-column prop="rx_packets" label="收包" width="100" />
        <el-table-column prop="tx_packets" label="发包" width="100" />
      </el-table>
      <el-empty v-if="!rows.length && !error" description="暂无接口流量" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch } from 'vue';
import api from '../api';

interface TrafficIface {
  iface: string;
  rx_bytes: number;
  tx_bytes: number;
  rx_packets: number;
  tx_packets: number;
}

interface Sample {
  rx: number;
  tx: number;
  ts: number;
}

const rows = ref<(TrafficIface & { rxRate: number | null; txRate: number | null })[]>([]);
const error = ref('');
const loading = ref(false);
const autoRefresh = ref(false);
const lastUpdate = ref('');
let timer: ReturnType<typeof setInterval> | null = null;
const prevSamples = ref<Map<string, Sample>>(new Map());

function humanBytes(n: number): string {
  if (n == null || isNaN(n)) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v = v / 1024;
    i++;
  }
  return v.toFixed(2) + ' ' + units[i];
}

function errMsg(e: any, fallback: string): string {
  return e?.response?.data?.message || e?.response?.data?.detail || e?.message || fallback;
}

async function refreshNow() {
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/traffic');
    const list: TrafficIface[] = res.data?.interfaces || [];
    const now = Date.now();
    const next: (TrafficIface & { rxRate: number | null; txRate: number | null })[] = [];
    for (const it of list) {
      const prev = prevSamples.value.get(it.iface);
      let rxRate: number | null = null;
      let txRate: number | null = null;
      if (prev) {
        const dt = (now - prev.ts) / 1000;
        if (dt > 0) {
          const rxDiff = it.rx_bytes >= prev.rx ? it.rx_bytes - prev.rx : 0;
          const txDiff = it.tx_bytes >= prev.tx ? it.tx_bytes - prev.tx : 0;
          rxRate = Math.round((rxDiff * 8) / dt / 1000);
          txRate = Math.round((txDiff * 8) / dt / 1000);
        }
      }
      next.push({ ...it, rxRate, txRate });
      prevSamples.value.set(it.iface, { rx: it.rx_bytes, tx: it.tx_bytes, ts: now });
    }
    rows.value = next;
    lastUpdate.value = new Date().toLocaleString();
  } catch (e: any) {
    error.value = errMsg(e, '加载接口流量失败');
  } finally {
    loading.value = false;
  }
}

watch(autoRefresh, (val) => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
  if (val) {
    timer = setInterval(() => {
      refreshNow();
    }, 5000);
  }
});

onMounted(() => {
  refreshNow();
});

onUnmounted(() => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
});
</script>
