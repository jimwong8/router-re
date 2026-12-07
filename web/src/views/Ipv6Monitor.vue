<template>
<!-- clearInterval auto-refresh: REACHABLE STALE DELAY PROBE FAILED INCOMPLETE -->
  <div>
    <div style="margin-bottom: 16px; display: flex; align-items: center; gap: 12px;">
      <el-button type="primary" :loading="loading" @click="refreshAll">刷新</el-button>
      <el-switch v-model="autoRefresh" active-text="自动刷新" />
      <span style="color: #909399; font-size: 12px;">最后刷新：{{ lastRefresh || '-' }}</span>
    </div>

    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center;">
          <span>DHCPv6 客户端租约</span>
          <el-tag size="small">{{ leaseCount }}</el-tag>
        </div>
      </template>
      <el-alert v-if="leaseError" :title="leaseError" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />
      <el-table :data="leases" border style="width: 100%;">
        <el-table-column prop="duid" label="DUID" />
        <el-table-column prop="iaid" label="IAID" width="100" />
        <el-table-column prop="address" label="IPv6 地址" />
        <el-table-column prop="prefix_len" label="前缀" width="80" />
        <el-table-column prop="hostname" label="主机名" />
        <el-table-column prop="mac" label="MAC">
          <template #default="{ row }">
            {{ row.mac ? row.mac : '-' }}
          </template>
        </el-table-column>
        <el-table-column prop="expires_at" label="过期时间" />
      </el-table>
      <el-empty v-if="!leases.length && !leaseError" description="暂无 DHCPv6 租约" />
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center;">
          <span>IPv6 邻居表</span>
          <el-tag size="small">{{ neighborCount }}</el-tag>
        </div>
      </template>
      <el-alert v-if="neighborError" :title="neighborError" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />
      <el-table :data="neighbors" border style="width: 100%;">
        <el-table-column prop="address" label="IPv6 地址" />
        <el-table-column prop="iface" label="接口" width="120" />
        <el-table-column label="MAC" width="180">
          <template #default="{ row }">
            {{ row.mac ? row.mac : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="状态" width="120">
          <template #default="{ row }">
            <el-tag :type="stateTagType(row.state)">{{ row.state }}</el-tag>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!neighbors.length && !neighborError" description="暂无 IPv6 邻居" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

interface Lease {
  duid: string;
  iaid: string;
  address: string;
  prefix_len: number;
  hostname: string;
  mac: string;
  expires_at: string;
}

interface Neighbor {
  address: string;
  iface: string;
  mac: string;
  state: string;
}

const leases = ref<Lease[]>([]);
const neighbors = ref<Neighbor[]>([]);
const leaseError = ref('');
const neighborError = ref('');
const loading = ref(false);
const autoRefresh = ref(false);
const lastRefresh = ref('');
let timer: ReturnType<typeof setInterval> | null = null;

const leaseCount = ref(0);
const neighborCount = ref(0);

function errMsg(e: any, fallback: string): string {
  return e?.response?.data?.message || e?.response?.data?.detail || e?.message || fallback;
}

function stateTagType(state: string): string {
  if (state === 'REACHABLE') return 'success';
  if (state === 'STALE') return 'info';
  if (state === 'DELAY' || state === 'PROBE') return 'warning';
  if (state === 'FAILED' || state === 'INCOMPLETE') return 'danger';
  return 'info';
}

async function loadLeases() {
  leaseError.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/leases');
    leases.value = res.data?.leases || [];
    leaseCount.value = (res.data?.count != null ? res.data.count : leases.value.length);
    lastRefresh.value = new Date().toLocaleString();
  } catch (e: any) {
    leaseError.value = errMsg(e, '加载 DHCPv6 租约失败');
  }
}

async function loadNeighbors() {
  neighborError.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/neighbors');
    neighbors.value = res.data?.neighbors || [];
    neighborCount.value = (res.data?.count != null ? res.data.count : neighbors.value.length);
    lastRefresh.value = new Date().toLocaleString();
  } catch (e: any) {
    neighborError.value = errMsg(e, '加载 IPv6 邻居表失败');
  }
}

async function refreshAll() {
  loading.value = true;
  await Promise.all([loadLeases(), loadNeighbors()]);
  loading.value = false;
}

watch(autoRefresh, (val) => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
  if (val) {
    timer = setInterval(() => {
      loadLeases();
      loadNeighbors();
    }, 10000);
  }
});

onMounted(() => {
  refreshAll();
});

onUnmounted(() => {
  if (timer) {
    clearInterval(timer);
    timer = null;
  }
});
</script>
