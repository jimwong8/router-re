<template>
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <span>WireGuard 客户端配置生成</span>
      </template>
      <el-form label-width="120px">
        <el-form-item label="名称">
          <el-input v-model="name" />
        </el-form-item>
        <el-form-item label="服务端公钥">
          <el-input v-model="serverPubkey" />
        </el-form-item>
        <el-form-item label="Endpoint">
          <el-input v-model="endpoint" placeholder="host:port" />
        </el-form-item>
        <el-form-item label="客户端地址">
          <el-input v-model="clientAddr" placeholder="10.0.0.2/32" />
        </el-form-item>
        <el-form-item label="DNS">
          <el-input v-model="dnsText" placeholder="逗号分隔，如 1.1.1.1,8.8.8.8" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="loading" @click="generate">生成</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card v-if="result" shadow="never">
      <template #header>
        <span>生成结果</span>
      </template>
      <el-alert title="私钥只在本次生成中出现，请立即保存" type="warning" show-icon :closable="false" style="margin-bottom: 12px;" />
      <p style="color: #606266;">用 WireGuard App 扫描或导入此配置</p>
      <pre style="background: #f5f7fa; padding: 12px; border-radius: 4px; overflow: auto;">{{ result.config ? result.config : '' }}</pre>
      <el-input :model-value="result.url ? result.url : ''" readonly style="margin-top: 12px;">
        <template #append>
          <el-button @click="copyUrl">复制</el-button>
        </template>
      </el-input>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const name = ref('');
const serverPubkey = ref('');
const endpoint = ref('');
const clientAddr = ref('');
const dnsText = ref('');
const loading = ref(false);
const result = ref<{ config?: string; url?: string } | null>(null);

async function generate() {
  loading.value = true;
  try {
    const dns = dnsText.value.split(',').map((s) => s.trim()).filter((s) => s);
    const res = await api.post('/api/v1/wg/client', {
      name: name.value,
      server_pubkey: serverPubkey.value,
      endpoint: endpoint.value,
      client_addr: clientAddr.value,
      dns: dns,
    });
    result.value = res.data;
  } catch (e: any) {
    const detail = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '生成失败';
    ElMessage.error(detail);
  } finally {
    loading.value = false;
  }
}

async function copyUrl() {
  const text = result.value?.url || '';
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success('已复制');
  } catch (e: any) {
    ElMessage.error('复制失败');
  }
}
</script>
