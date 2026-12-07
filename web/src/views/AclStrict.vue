<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>IP-MAC 严格模式</span></template>
      <el-form label-width="120px" size="small">
        <el-form-item label="启用">
          <el-switch v-model="config.enabled" />
        </el-form-item>
        <el-form-item label="接口">
          <el-input v-model="config.iface" placeholder="br-lan" style="width:240px" />
        </el-form-item>
        <el-form-item label="允许未知终端">
          <el-switch v-model="config.allow_unknown" />
          <el-tooltip content="开启后只防冒用，不阻断新增终端" placement="right">
            <el-icon style="margin-left:8px;cursor:help"><QuestionFilled /></el-icon>
          </el-tooltip>
        </el-form-item>
      </el-form>

      <el-divider content-position="left">绑定表</el-divider>
      <el-table :data="bindings" style="width:100%" size="small">
        <el-table-column label="IP" min-width="160">
          <template #default="{ row }">
            <el-input v-model="row.ip" size="small" />
          </template>
        </el-table-column>
        <el-table-column label="MAC" min-width="200">
          <template #default="{ row }">
            <el-input v-model="row.mac" size="small" />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="100">
          <template #default="{ $index }">
            <el-button link type="danger" size="small" @click="removeRow($index)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div style="margin-top:10px">
        <el-button size="small" @click="addRow">添加绑定</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </div>

      <el-alert v-if="warnings.length" type="warning" :closable="false" show-icon style="margin-top:10px">
        <template #title>警告</template>
        <div v-for="(w, i) in warnings" :key="i">{{ w }}</div>
      </el-alert>
      <el-alert v-if="detail" type="error" :closable="false" show-icon :title="detail" style="margin-top:10px" />
    </el-card>

    <el-card shadow="never">
      <template #header>
        <span>nft 规则预览</span>
        <el-tag type="warning" style="margin-left:10px">未下发</el-tag>
        <span style="margin-left:8px;color:#909399;font-size:12px">需 root 与 nftables 才能真正下发</span>
      </template>
      <pre style="background:#f5f7fa;padding:12px;border-radius:4px;overflow:auto;max-height:400px">{{ planText }}</pre>
      <div style="margin-top:8px;color:#909399;font-size:12px">未下发：当前仅保存配置并生成计划，需 root 权限与 nftables 才能应用。</div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue';
import { ElMessage } from 'element-plus';
import { QuestionFilled } from '@element-plus/icons-vue';
import api from '../api';

const config = ref<any>({ enabled: false, iface: 'br-lan', allow_unknown: false });
const bindings = ref<any[]>([]);
const warnings = ref<string[]>([]);
const detail = ref('');
const plan = ref<any[]>([]);
const saving = ref(false);

const planText = computed(() => {
  return (plan.value || []).map((p: any) => {
    const head = p.Kind === 'set' ? '# set' : '';
    return `${head} ${p.Table || ''} ${p.Chain || ''} ${p.Expr || ''}`.trim();
  }).join('\n');
});

function addRow() {
  bindings.value.push({ ip: '', mac: '' });
}

function removeRow(i: number) {
  bindings.value.splice(i, 1);
}

function validIp(ip: string) {
  return ip.includes(':') || ip.includes('.');
}

const macRe = /^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$/;

async function save() {
  detail.value = '';
  warnings.value = [];
  // 前端校验
  for (const b of bindings.value) {
    if (!validIp(b.ip)) {
      ElMessage.error('IP 格式不正确');
      return;
    }
    if (!macRe.test(b.mac)) {
      ElMessage.error('MAC 格式不正确');
      return;
    }
  }
  saving.value = true;
  try {
    const res = await api.post('/api/v1/acl/strict', {
      enabled: config.value.enabled,
      iface: config.value.iface,
      allow_unknown: config.value.allow_unknown,
      bound: bindings.value.map((b) => ({ ip: b.ip, mac: b.mac })),
    });
    const data = res.data || {};
    config.value = data.config || config.value;
    plan.value = data.plan || [];
    warnings.value = data.warnings || [];
    if (data.detail) detail.value = '';
  } catch (e: any) {
    const d = e?.response?.data;
    detail.value = d?.detail || d?.message || '保存失败';
  } finally {
    saving.value = false;
  }
}

// 初始加载
(async () => {
  try {
    const res = await api.get('/api/v1/acl/strict');
    const data = res.data || {};
    if (data.config) config.value = data.config;
    if (Array.isArray(data.plan)) plan.value = data.plan;
    if (Array.isArray(data.warnings)) warnings.value = data.warnings;
  } catch (e) {
    // ignore
  }
})();
</script>
EOF
echo "written"