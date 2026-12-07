<template>
  <div style="position:relative">
    <!-- 不能 position:fixed：会压在顶栏「修改密码」按钮上（视觉验收实测重叠）。
         放在内容流首行，随页面滚动，不遮挡任何顶栏控件。 -->
    <el-alert type="warning" :closable="false" show-icon style="margin-bottom:12px"
      title="仅校验，不会写入配置" description="导入只做结构与口令校验；恢复配置需要人工确认后再执行。" />
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>导出备份</span></template>
      <el-form label-width="100px" size="small">
        <el-form-item label="模块">
          <el-checkbox-group v-model="modules">
            <el-checkbox v-for="m in moduleList" :key="m" :label="m" />
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="口令">
          <el-input v-model="passphrase" type="password" show-password placeholder="可留空" style="width:320px" />
        </el-form-item>
      </el-form>
      <el-alert v-if="!passphrase" type="warning" :closable="false" show-icon title="不加密的备份包含 token 与私钥" style="margin-bottom:10px" />
      <el-button type="primary" :loading="exporting" @click="doExport">导出</el-button>
      <el-alert v-if="exportWarning" type="warning" :closable="false" show-icon :title="exportWarning" style="margin-top:10px" />
    </el-card>

    <el-card shadow="never">
      <template #header><span>导入校验</span></template>
      <el-upload :before-upload="beforeUpload" :show-file-list="false" accept=".json">
        <el-button size="small">选择 JSON 文件</el-button>
      </el-upload>
      <el-input v-model="parsedText" type="textarea" :rows="8" style="margin-top:10px" readonly />
      <el-form label-width="100px" size="small" style="margin-top:10px">
        <el-form-item label="口令">
          <el-input v-model="importPass" type="password" show-password style="width:320px" />
        </el-form-item>
      </el-form>
      <el-button type="primary" :loading="validating" @click="doValidate">校验</el-button>
      <div v-if="result" style="margin-top:10px">
        <div>validated: {{ result.validated }}</div>
        <div>modules: {{ (result.modules || []).join(', ') }}</div>
        <div>entries: {{ result.entries }}</div>
        <div v-if="result.applied === false">仅校验，不会写入配置</div>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const moduleList = ['dhcp', 'firewall', 'pppoe', 'acl', 'lb', 'ipv6', 'qos', 'vpn'];
const modules = ref<string[]>([...moduleList]);
const passphrase = ref('');
const exporting = ref(false);
const exportWarning = ref('');

const parsedText = ref('');
const parsedBundle = ref<any>(null);
const importPass = ref('');
const validating = ref(false);
const result = ref<any>(null);

async function doExport() {
  exporting.value = true;
  exportWarning.value = '';
  try {
    const res = await api.post('/api/v1/backup/export', { passphrase: passphrase.value, modules: modules.value });
    const data = res.data || {};
    const bundle = data.bundle;
    const filename = data.filename || 'backup.json';
    const blob = new Blob([JSON.stringify(bundle)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
    if (data.warning) exportWarning.value = data.warning;
  } catch (e: any) {
    const d = e?.response?.data;
    ElMessage.error(d?.detail ? `${d?.message || '导出失败'}：${d.detail}` : (d?.message || '导出失败'));
  } finally {
    exporting.value = false;
  }
}

function beforeUpload(file: File) {
  const reader = new FileReader();
  reader.onload = () => {
    try {
      const text = String(reader.result || '');
      parsedText.value = text;
      parsedBundle.value = JSON.parse(text);
    } catch (err: any) {
      ElMessage.error('JSON 解析失败');
    }
  };
  reader.readAsText(file);
  return false;
}

async function doValidate() {
  validating.value = true;
  result.value = null;
  try {
    const res = await api.post('/api/v1/backup/import/validate', { bundle: parsedBundle.value, passphrase: importPass.value });
    result.value = res.data || {};
  } catch (e: any) {
    const d = e?.response?.data;
    ElMessage.error(d?.detail ? `${d?.message || '校验失败'}：${d.detail}` : (d?.message || '校验失败'));
  } finally {
    validating.value = false;
  }
}
</script>
