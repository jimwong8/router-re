<template>
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <span>IPv6 WAN 接入</span>
      </template>
      <el-form :model="form" label-width="120px">
        <el-form-item label="接口名">
          <el-input v-model="form.iface" placeholder="如 eth0" />
        </el-form-item>
        <el-form-item label="模式">
          <el-select v-model="form.mode" style="width: 100%;">
            <el-option label="静态" value="static" />
            <el-option label="自动(SLAAC+PD)" value="dhcp" />
            <el-option label="中继(NDP代理)" value="relay" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-form-item label="metric">
          <el-input-number v-model="form.metric" :min="1" :max="9999" />
        </el-form-item>
        <el-form-item label="MTU">
          <el-input-number v-model="form.mtu" :min="0" :max="65535" />
        </el-form-item>

        <template v-if="form.mode === 'static'">
          <el-form-item label="静态地址">
            <el-input v-model="form.static_addr" placeholder="如 2001:db8::2" />
          </el-form-item>
          <el-form-item label="前缀长度">
            <el-input-number v-model="form.prefix_len" :min="1" :max="128" />
          </el-form-item>
          <el-form-item label="静态网关">
            <el-input v-model="form.static_gw" placeholder="如 2001:db8::1" />
          </el-form-item>
        </template>

        <template v-else-if="form.mode === 'dhcp'">
          <el-form-item label="申请 PD">
            <el-switch v-model="form.pd" />
          </el-form-item>
          <el-form-item label="PD 前缀长度">
            <el-select v-model="form.pd_prefix" style="width: 100%;">
              <el-option v-for="n in [32,40,48,52,56,60,64]" :key="n" :label="n" :value="n" />
            </el-select>
          </el-form-item>
        </template>

        <template v-else-if="form.mode === 'relay'">
          <el-form-item label="上游接口">
            <el-input v-model="form.upstream_iface" placeholder="如 eth1" />
          </el-form-item>
        </template>

        <el-form-item v-if="formError" label="">
          <el-alert :title="formError" type="error" show-icon :closable="false" />
        </el-form-item>

        <el-form-item>
          <el-button type="primary" :loading="saving" @click="savePlan">保存并生成计划</el-button>
          <el-button :loading="loading" @click="loadConfig">重新加载</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <span>下发计划</span>
      </template>
      <el-tag type="warning" style="margin-bottom: 12px;">未下发</el-tag>
      <el-alert title="当前仅保存配置并生成计划，未实际下发（需系统安装 odhcpd/ndppd）" type="info" show-icon :closable="false" style="margin-bottom: 12px;" />
      <pre style="white-space: pre-wrap; word-break: break-all; background: #f5f7fa; padding: 12px; border-radius: 4px;">{{ planText }}</pre>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const loading = ref(false);
const saving = ref(false);
const formError = ref('');
const planText = ref('');
const applied = ref(false);

const form = ref<any>({
  iface: '',
  mode: 'dhcp',
  enabled: true,
  metric: 1024,
  mtu: 0,
  static_addr: '',
  prefix_len: 64,
  static_gw: '',
  pd: true,
  pd_prefix: 56,
  upstream_iface: '',
});

function errMsg(e: any): string {
  return e?.response?.data?.detail || e?.response?.data?.message || e?.message || '请求失败';
}

async function loadConfig() {
  loading.value = true;
  formError.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/wan');
    if (res.data) {
      Object.assign(form.value, res.data.config || res.data);
      planText.value = res.data.plan ? JSON.stringify(res.data.plan, null, 2) : '';
    }
  } catch (e: any) {
    ElMessage.error(errMsg(e));
    formError.value = errMsg(e);
  } finally {
    loading.value = false;
  }
}

async function savePlan() {
  saving.value = true;
  formError.value = '';
  try {
    const res = await api.post('/api/v1/ipv6/wan', form.value);
    planText.value = res.data?.plan ? JSON.stringify(res.data.plan, null, 2) : JSON.stringify(res.data || {}, null, 2);
    applied.value = res.data?.applied === true;
    ElMessage.success('已保存并生成计划');
  } catch (e: any) {
    const detail = errMsg(e);
    ElMessage.error(detail);
    formError.value = detail;
  } finally {
    saving.value = false;
  }
}

onMounted(() => {
  loadConfig();
});
</script>
