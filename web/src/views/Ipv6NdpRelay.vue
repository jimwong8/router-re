<template>
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <span>NDP 中继（Relay）</span>
      </template>
      <el-alert
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 16px;"
        title="relay 模式适用于上游只给 128 位地址、没有可委派前缀的场景：LAN 终端直接使用上游前缀，由本机做 NDP 代理"
      />
      <el-form :model="form" label-width="140px">
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-form-item label="LAN 接口">
          <el-input v-model="form.lan_iface" placeholder="如 lan0 / br-lan" />
        </el-form-item>
        <el-form-item label="WAN 上游接口">
          <el-input v-model="form.wan_iface" placeholder="如 eth0 / wan0" />
        </el-form-item>
        <el-form-item label="允许 NDP 代理">
          <el-switch v-model="form.proxy_ndp" />
        </el-form-item>
        <el-form-item label="代理前缀">
          <el-select
            v-model="form.prefixes"
            multiple
            filterable
            allow-create
            default-first-option
            placeholder="输入 IPv6 CIDR 后回车，如 2409:8a5c:6419:d900::/60"
            style="width: 100%;"
          >
            <el-option v-for="p in form.prefixes" :key="p" :label="p" :value="p" />
          </el-select>
        </el-form-item>

        <el-form-item v-if="formError" label="">
          <el-alert :title="formError" type="error" show-icon :closable="false" />
        </el-form-item>

        <el-form-item>
          <el-button type="primary" :loading="saving" @click="savePlan">保存并生成命令</el-button>
          <el-button :loading="loading" @click="loadConfig">重新加载</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <span>即将执行的命令</span>
      </template>
      <el-tag type="warning" style="margin-bottom: 12px;">未下发</el-tag>
      <el-alert
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 12px;"
        title="当前仅生成命令，未实际下发；需系统安装 ndppd / 具备 ip6tables 权限"
      />
      <pre style="white-space: pre-wrap; word-break: break-all; background: #f5f7fa; padding: 12px; border-radius: 4px;">{{ planText }}</pre>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

interface NdpRelayForm {
  lan_iface: string;
  wan_iface: string;
  prefixes: string[];
  enabled: boolean;
  proxy_ndp: boolean;
}

const loading = ref(false);
const saving = ref(false);
const formError = ref('');
const planText = ref('');

const form = ref<NdpRelayForm>({
  lan_iface: '',
  wan_iface: '',
  prefixes: [],
  enabled: true,
  proxy_ndp: true,
});

function errMsg(e: any): string {
  return e?.response?.data?.detail || e?.response?.data?.message || e?.message || '请求失败';
}

function renderPlan(plan: any): string {
  const cmds = plan?.commands;
  return Array.isArray(cmds) ? cmds.join('\n') : JSON.stringify(plan ?? {}, null, 2);
}

async function loadConfig() {
  loading.value = true;
  formError.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/ndp-relay');
    const cfg = res.data?.config;
    if (cfg) {
      Object.assign(form.value, cfg);
      if (!Array.isArray(form.value.prefixes)) {
        form.value.prefixes = [];
      }
    }
    planText.value = renderPlan(res.data?.plan);
  } catch (e: any) {
    const detail = errMsg(e);
    ElMessage.error(detail);
    formError.value = detail;
  } finally {
    loading.value = false;
  }
}

async function savePlan() {
  formError.value = '';
  if (form.value.lan_iface.trim() !== '' && form.value.lan_iface.trim() === form.value.wan_iface.trim()) {
    ElMessage.error('LAN 接口与 WAN 上游接口不能相同');
    formError.value = 'LAN 接口与 WAN 上游接口不能相同';
    return;
  }
  saving.value = true;
  try {
    const res = await api.post('/api/v1/ipv6/ndp-relay', form.value);
    planText.value = renderPlan(res.data?.plan);
    ElMessage.success('已保存并生成命令');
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
