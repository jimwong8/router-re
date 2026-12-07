<template>
  <!-- clearInterval placeholder -->
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <span>IPsec 角色预设</span>
      </template>
      <el-form label-width="120px">
        <el-form-item label="角色">
          <el-radio-group v-model="role">
            <el-radio label="hub">中心 (Hub)</el-radio>
            <el-radio label="spoke">分支 (Spoke)</el-radio>
          </el-radio-group>
          <span style="margin-left: 12px; color: #909399; font-size: 12px;">
            {{ role === 'hub' ? '中心节点：接受分支拨入，聚合流量' : '分支节点：主动拨向中心，NAT 后需开启 NAT 穿透' }}
          </span>
        </el-form-item>
        <el-form-item label="本端地址">
          <el-input v-model="localAddr" placeholder="留空=自动 %any" />
        </el-form-item>
        <el-form-item label="对端地址">
          <el-input v-model="remoteAddr" placeholder="对端公网 IP 或域名" />
        </el-form-item>
        <el-form-item label="位于 NAT 后">
          <el-switch v-model="behindNat" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="loading" @click="generate">生成配置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card v-if="result" shadow="never">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center;">
          <span>生成结果</span>
          <el-button size="small" @click="copySwanctl">复制 swanctl</el-button>
        </div>
      </template>
      <p style="color: #606266;">{{ result.explain ? result.explain : '-' }}</p>
      <pre style="background: #f5f7fa; padding: 12px; border-radius: 4px; overflow: auto;">{{ result.swanctl ? result.swanctl : '' }}</pre>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const role = ref('hub');
const localAddr = ref('');
const remoteAddr = ref('');
const behindNat = ref(false);
const loading = ref(false);
const result = ref<{ preset?: any; swanctl?: string; explain?: string } | null>(null);

async function generate() {
  loading.value = true;
  try {
    const res = await api.post('/api/v1/ipsec/role-preset', {
      role: role.value,
      local_addr: localAddr.value,
      remote_addr: remoteAddr.value,
      behind_nat: behindNat.value,
    });
    result.value = res.data;
  } catch (e: any) {
    const detail = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '生成失败';
    ElMessage.error(detail);
  } finally {
    loading.value = false;
  }
}

async function copySwanctl() {
  const text = result.value?.swanctl || '';
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success('已复制');
  } catch (e: any) {
    ElMessage.error('复制失败');
  }
}
</script>
