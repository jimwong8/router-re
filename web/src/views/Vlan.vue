<template>
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>VLAN 配置</template>
      <el-alert v-if="vlanError" :title="vlanError" type="error" show-icon :closable="false" style="margin-bottom: 12px;" />

      <el-form :model="form" inline @submit.prevent="saveVlan">
        <el-form-item label="绑定接口" required>
          <el-input v-model="form.parent" placeholder="eth0" style="width: 120px;" />
        </el-form-item>
        <el-form-item label="VLAN ID" required>
          <el-input-number v-model="form.vid" :min="1" :max="4094" />
        </el-form-item>
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="eth0.100" style="width: 140px;" />
        </el-form-item>
        <el-form-item label="IP/掩码">
          <el-input v-model="form.address" placeholder="10.0.0.1/24" style="width: 160px;" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="saving" @click="saveVlan">保存</el-button>
          <el-button @click="loadVlans" :loading="loading">刷新</el-button>
        </el-form-item>
      </el-form>

      <el-table :data="vlans" border style="width: 100%; margin-top: 8px;" v-loading="loading">
        <el-table-column prop="vid" label="ID" width="80" />
        <el-table-column prop="name" label="名称" width="140" />
        <el-table-column prop="parent" label="绑定接口" width="120" />
        <el-table-column prop="address" label="成员端口" />
      <el-table-column label="操作" width="160">
        <template #default="{ row }">
          <el-button type="primary" size="small" link @click="editVlan(row)">编辑</el-button>
          <el-button type="danger" size="small" @click="delVlan(row.name)">删除</el-button>
        </template>
      </el-table-column>
      </el-table>
      <el-empty v-if="!loading && !vlans.length" description="暂无 VLAN" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface Vlan {
  parent: string;
  vid: number;
  name: string;
  address?: string;
}

const vlans = ref<Vlan[]>([]);
const loading = ref(false);
const saving = ref(false);
const vlanError = ref('');

const editing = ref(false);

const form = ref<Vlan>({ parent: '', vid: 1, name: '', address: '' });

async function loadVlans() {
  loading.value = true;
  vlanError.value = '';
  try {
    const res = await api.get('/api/v1/vlan');
    vlans.value = res.data?.vlans || [];
  } catch (e: any) {
    const msg = e?.response?.data?.message || e?.response?.data?.detail || e.message;
    vlanError.value = msg;
    ElMessage.error(msg);
  } finally {
    loading.value = false;
  }
}

function validateForm(): string | null {
  if (!form.value.parent.trim()) return '绑定接口不能为空';
  if (!form.value.name.trim()) return '名称不能为空';
  if (form.value.vid < 1 || form.value.vid > 4094) return 'VLAN ID 必须在 1-4094';
  return null;
}

async function saveVlan() {
  const err = validateForm();
  if (err) { ElMessage.warning(err); return; }
  saving.value = true;
  vlanError.value = '';
  try {
    await api.post('/api/v1/vlan', form.value);
    ElMessage.success('保存成功');
    await loadVlans();
    form.value = { parent: '', vid: 1, name: '', address: '' };
    editing.value = false;
  } catch (e: any) {
    const msg = e?.response?.data?.message || e?.response?.data?.detail || e.message;
    vlanError.value = msg;
    ElMessage.error(msg);
  } finally {
    saving.value = false;
  }
}

function editVlan(row: Vlan) {
  form.value = { parent: row.parent, vid: row.vid, name: row.name, address: row.address || '' };
  editing.value = true;
}

async function delVlan(name: string) {
  try {
    await ElMessageBox.confirm(`确认删除 VLAN ${name}？`, '删除确认', { type: 'warning' });
  } catch {
    return;
  }
  try {
    await api.delete(`/api/v1/vlan/${encodeURIComponent(name)}`);
    ElMessage.success('已删除');
    await loadVlans();
  } catch (e: any) {
    const msg = e?.response?.data?.message || e?.response?.data?.detail || e.message;
    vlanError.value = msg;
    ElMessage.error(msg);
  }
}

onMounted(() => {
  loadVlans();
});
</script>