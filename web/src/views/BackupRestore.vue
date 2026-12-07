<template>
  <div style="position:relative">
    <!-- 不能 position:fixed：会压在顶栏「修改密码」按钮上（视觉验收实测重叠）。
         放在内容流首行，随页面滚动，不遮挡任何顶栏控件。 -->
    <el-alert type="warning" :closable="false" show-icon style="margin-bottom:12px"
      title="先校验，再确认恢复" description="两步：校验只看结构与口令、不写配置；确认恢复会真正覆盖当前配置（恢复前服务端自动打快照，失败回滚）。" />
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
      <template #header><span>导入与恢复</span></template>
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
        <div v-if="result.applied === false">仅校验，未写入配置。确认无误后点「确认恢复」真正写入。</div>
        <div v-else-if="result.applied === true" style="color:#3fb950">已恢复：{{ result.detail }}</div>
      </div>
      <div v-if="result && result.validated && result.applied === false" style="margin-top:12px">
        <el-button type="danger" :loading="applying" @click="doApply">确认恢复（覆盖当前配置）</el-button>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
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
const applying = ref(false);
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
      const j = JSON.parse(text);
      // 兼容两种文件：页面下载的是纯 bundle；但用户也可能直接保存导出接口的
      // 整份响应（含 bundle/filename/warning 外壳）。外壳存在时自动拆掉，免得校验莫名失败。
      parsedBundle.value = (j && typeof j === 'object' && j.bundle && j.bundle.manifest) ? j.bundle : j;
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

// 第二步：真正写入。必须先有一次成功的校验（result.validated），
// 再弹确认框；服务端也会再验一次 confirm 与完整性。
async function doApply() {
  if (!result.value?.validated) {
    ElMessage.warning('请先点「校验」通过后再恢复');
    return;
  }
  try {
    await ElMessageBox.confirm(
      `将用这份备份覆盖当前配置（模块：${(result.value.modules || []).join(', ') || '无'}，条目：${result.value.entries ?? '?'}）。服务端会先打快照，写入失败自动回滚。确定继续？`,
      '确认恢复',
      { confirmButtonText: '确认恢复', cancelButtonText: '取消', type: 'warning' }
    );
  } catch {
    return; // 用户取消
  }
  applying.value = true;
  try {
    const res = await api.post('/api/v1/backup/import/apply', {
      bundle: parsedBundle.value,
      passphrase: importPass.value,
      confirm: true,
    });
    result.value = res.data || {};
    ElMessage.success('恢复完成');
  } catch (e: any) {
    const d = e?.response?.data;
    ElMessage.error(d?.detail ? `${d?.message || '恢复失败'}：${d.detail}` : (d?.message || '恢复失败'));
  } finally {
    applying.value = false;
  }
}
</script>
