<template>
  <div class="ipv6fw">
    <el-alert
      type="warning"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    >
      本页读写中央防火墙规则库（与「安全增强 → 防火墙规则」同一份数据）；只改规则库，不在本页下发 nft。需要生效请到「安全增强 → 防火墙规则」点保存（该页会整体下发到内核 table inet router）。
    </el-alert>

    <el-card shadow="never" style="margin-bottom: 16px">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>IPv6 防火墙规则（规则库管理）</span>
          <div style="display: flex; gap: 8px">
            <el-button size="small" :loading="listLoading" @click="loadRules">刷新规则</el-button>
            <el-button
              type="success"
              size="small"
              @click="addRule"
            >
              新增规则
            </el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="listError" :title="listError" type="error" show-icon :closable="false" style="margin-bottom: 12px" />

      <el-table v-if="rules.length > 0" :data="rules" border size="small" style="width: 100%; margin-bottom: 12px">
        <el-table-column prop="id" label="ID" width="60" />
        <el-table-column prop="chain" label="chain" width="90" />
        <el-table-column prop="proto" label="proto" width="70" />
        <el-table-column prop="src" label="src" min-width="150" />
        <el-table-column prop="dst" label="dst" min-width="150" />
        <el-table-column prop="port" label="port" width="90" />
        <el-table-column prop="action" label="action" width="80" />
        <el-table-column prop="comment" label="备注" min-width="120" />
        <el-table-column fixed="right" width="90">
          <template #default="{ row }">
            <el-button
              type="danger"
              size="small"
              @click="deleteRule(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-empty v-if="rules.length === 0 && !listLoading" description="规则库中没有 IPv6 防火墙规则，点「新增规则」添加" />

      <!-- 新增规则抽屉 -->
      <el-drawer
        v-model="ruleDrawerVisible"
        title="新增 IPv6 防火墙规则"
        size="560px"
      >
        <el-form :model="ruleForm" label-width="130px" class="form-space">
          <el-form-item label="Chain">
            <el-select v-model="ruleForm.chain" placeholder="选择链" style="width: 100%">
              <el-option label="input（入站）" value="input" />
              <el-option label="forward（转发）" value="forward" />
              <el-option label="output（出站）" value="output" />
            </el-select>
          </el-form-item>
          <el-form-item label="协议">
            <el-select v-model="ruleForm.proto" placeholder="留空为全部协议" style="width: 100%">
              <el-option label="全部（留空）" value="" />
              <el-option label="tcp" value="tcp" />
              <el-option label="udp" value="udp" />
            </el-select>
          </el-form-item>
          <el-form-item label="源地址">
            <AddrInput v-model="ruleForm.src" placeholder="IPv6 CIDR/地址，或模式 fd00:200:*、@iface-prefix:<接口>、@device:<MAC>；留空为全部" />
          </el-form-item>
          <el-form-item label="目的地址">
            <AddrInput v-model="ruleForm.dst" placeholder="IPv6 CIDR/地址，或模式 fd00:200:*、@iface-prefix:<接口>、@device:<MAC>；留空为全部" />
          </el-form-item>
          <el-form-item label="目的端口">
            <el-input v-model="ruleForm.dport" placeholder="如 22，或留空" />
          </el-form-item>
          <el-form-item label="动作">
            <el-select v-model="ruleForm.action" placeholder="选择动作" style="width: 100%">
              <el-option label="accept（放行）" value="accept" />
              <el-option label="drop（丢弃）" value="drop" />
              <el-option label="reject（拒绝）" value="reject" />
              <el-option label="jump（跳转链）" value="jump" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="ruleForm.action === 'jump'" label="跳转目标链">
            <el-input v-model="ruleForm.jump" placeholder="自定义链名" />
          </el-form-item>
          <el-form-item label="备注">
            <el-input v-model="ruleForm.comment" placeholder="选填" />
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="ruleDrawerVisible = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="saveRule">保存到规则库</el-button>
        </template>
      </el-drawer>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>IPv6 规则渲染预览（nft 文本，只生成不下发）</span>
          <div style="display: flex; gap: 8px">
            <el-button
              type="primary"
              size="small"
              :loading="planLoading"
              @click="loadPlan"
            >
              渲染预览
            </el-button>
            <el-button
              size="small"
              :disabled="exporting"
              @click="exportFile('nft')"
            >
              导出 nft
            </el-button>
            <el-button
              size="small"
              :disabled="exporting"
              @click="exportFile('json')"
            >
              导出 JSON
            </el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="planError" :title="planError" type="error" show-icon :closable="false" style="margin-bottom: 12px" />
      <el-alert v-if="planNote" :title="planNote" type="info" :closable="false" style="margin-bottom: 12px" />

      <el-table v-if="planRules.length > 0" :data="planRules" border size="small" style="width: 100%; margin-bottom: 12px">
        <el-table-column prop="chain" label="chain" width="90" />
        <el-table-column prop="proto" label="proto" width="70" />
        <el-table-column prop="src" label="src" min-width="140" />
        <el-table-column prop="dst" label="dst" min-width="140" />
        <el-table-column prop="port" label="port" width="90" />
        <el-table-column prop="action" label="action" width="80" />
        <el-table-column prop="comment" label="备注" min-width="120" />
      </el-table>
      <el-empty v-if="planRules.length === 0 && planLoaded" description="中央规则库中没有可渲染的 IPv6 条目" />

      <el-collapse v-if="nft">
        <el-collapse-item title="nft 规则文本" name="nft">
          <pre class="nft-pre">{{ nft }}</pre>
        </el-collapse-item>
      </el-collapse>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';
import AddrInput from '../components/AddrInput.vue';

// ---------- 规则库 CRUD（GET/POST/DELETE /api/v1/ipv6/firewall/rules） ----------
const listLoading = ref(false);
const listError = ref('');
const saving = ref(false);
const rules = ref<any[]>([]);

const ruleDrawerVisible = ref(false);
const ruleForm = reactive({
  chain: '',
  proto: '',
  src: '',
  dst: '',
  dport: '',
  action: '',
  jump: '',
  comment: '',
});

onMounted(() => {
  loadRules();
});

async function loadRules() {
  listLoading.value = true;
  listError.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/firewall/rules');
    const d = res.data || {};
    rules.value = Array.isArray(d.rules) ? d.rules : [];
  } catch (e: any) {
    listError.value = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '加载规则失败';
  } finally {
    listLoading.value = false;
  }
}

function addRule() {
  ruleForm.chain = '';
  ruleForm.proto = '';
  ruleForm.src = '';
  ruleForm.dst = '';
  ruleForm.dport = '';
  ruleForm.action = '';
  ruleForm.jump = '';
  ruleForm.comment = '';
  ruleDrawerVisible.value = true;
}

async function saveRule() {
  if (!ruleForm.chain) { ElMessage.warning('请选择链'); return; }
  if (!ruleForm.action) { ElMessage.warning('请选择动作'); return; }
  if (ruleForm.action === 'jump' && !ruleForm.jump.trim()) { ElMessage.warning('action=jump 时必须填写跳转目标链'); return; }
  saving.value = true;
  try {
    await api.post('/api/v1/ipv6/firewall/rules', {
      chain: ruleForm.chain,
      proto: ruleForm.proto,
      src: ruleForm.src.trim(),
      dst: ruleForm.dst.trim(),
      dport: ruleForm.dport.trim(),
      action: ruleForm.action,
      jump: ruleForm.jump.trim(),
      comment: ruleForm.comment.trim(),
    });
    ElMessage.success('已写入规则库；下发请到「安全增强 → 防火墙规则」保存');
    ruleDrawerVisible.value = false;
    loadRules();
  } catch (e: any) {
    const d = e?.response?.data;
    ElMessage.error(`保存失败: ${d?.detail || d?.message || e?.message || '未知错误'}`);
  } finally {
    saving.value = false;
  }
}

async function deleteRule(row: any) {
  try {
    await ElMessageBox.confirm(`确定删除 ID ${row.id} 的规则（${row.chain} ${row.src || '全部'} → ${row.action}）？`, '删除规则', { type: 'warning' });
  } catch {
    return;
  }
  try {
    await api.delete(`/api/v1/ipv6/firewall/rules/${row.id}`);
    ElMessage.success('规则已删除');
    loadRules();
  } catch (e: any) {
    const d = e?.response?.data;
    ElMessage.error(`删除失败: ${d?.detail || d?.message || e?.message || '未知错误'}`);
  }
}

// ---------- 渲染预览（GET plan + POST export，只生成不下发） ----------
const planLoading = ref(false);
const exporting = ref(false);
const planLoaded = ref(false);
const planError = ref('');
const planNote = ref('');
const planRules = ref<any[]>([]);
const nft = ref('');

async function loadPlan() {
  planLoading.value = true;
  planError.value = '';
  planNote.value = '';
  try {
    const res = await api.get('/api/v1/ipv6/firewall/plan');
    const d = res.data || {};
    planRules.value = Array.isArray(d.rules) ? d.rules : [];
    nft.value = d.nft || '';
    planNote.value = d.note || '';
    planLoaded.value = true;
  } catch (e: any) {
    // 404 = 中央规则库没有 IPv6 条目：走空态，不报错
    if (e?.response?.status === 404) {
      planRules.value = [];
      nft.value = '';
      planLoaded.value = true;
    } else {
      planError.value = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '渲染预览失败';
    }
  } finally {
    planLoading.value = false;
  }
}

async function exportErrorDetail(e: any): Promise<string> {
  const d = e?.response?.data;
  if (d instanceof Blob) {
    try {
      const text = await d.text();
      const j = JSON.parse(text);
      return j.detail || j.message || text || '导出失败';
    } catch {
      return '导出失败';
    }
  }
  return d?.detail || d?.message || e?.message || '导出失败';
}

async function exportFile(format: 'nft' | 'json') {
  exporting.value = true;
  planError.value = '';
  try {
    const res = await api.post('/api/v1/ipv6/firewall/export', { format }, { responseType: 'blob' });
    const blob = res.data as Blob;
    const now = new Date();
    const p = (n: number) => String(n).padStart(2, '0');
    const stamp = `${now.getFullYear()}${p(now.getMonth() + 1)}${p(now.getDate())}-${p(now.getHours())}${p(now.getMinutes())}`;
    const url = window.URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = format === 'json' ? `ipv6-firewall-${stamp}.json` : `ipv6-firewall-${stamp}.nft`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.URL.revokeObjectURL(url);
  } catch (e: any) {
    planError.value = await exportErrorDetail(e);
  } finally {
    exporting.value = false;
  }
}
</script>

<style scoped>
.ipv6fw { padding: 4px; }
.form-space { margin-bottom: 12px; }
.nft-pre {
  background: #0d1117;
  color: #c9d1d9;
  padding: 12px;
  border-radius: 6px;
  overflow: auto;
  max-height: 420px;
  font-family: ui-monospace, SFMono-Regular, 'Courier New', monospace;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 12px;
  margin: 0;
}
</style>
