<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>告警规则</span>
          <div style="display:flex; gap:8px; align-items:center; flex-wrap:wrap">
            <el-select v-model="exportLevel" size="small" placeholder="等级" style="width:110px" :disabled="exporting">
              <el-option label="全部" value="" />
              <el-option label="严重" value="critical" />
              <el-option label="警告" value="warning" />
              <el-option label="信息" value="info" />
            </el-select>
            <el-button size="small" :disabled="exporting" :loading="exporting" @click="exportAlerts('csv')">导出 CSV</el-button>
            <el-button size="small" :disabled="exporting" :loading="exporting" @click="exportAlerts('jsonl')">导出 JSONL</el-button>
            <el-button size="small" :loading="loading" @click="load">刷新</el-button>
            <el-button type="primary" size="small" @click="openNew">新增规则</el-button>
          </div>
        </div>
      </template>

      <el-table :data="rules" v-loading="loading" size="small" style="width:100%" empty-text="还没有告警规则">
        <el-table-column prop="name" label="规则名" min-width="140" />
        <el-table-column prop="pattern" label="匹配内容" min-width="180" show-overflow-tooltip />
        <el-table-column label="正则" width="70">
          <template #default="{ row }">{{ row.is_regex ? '是' : '否' }}</template>
        </el-table-column>
        <el-table-column label="限定服务" min-width="140">
          <template #default="{ row }">
            {{ (row.units && row.units.length) ? row.units.join(', ') : '全部' }}
          </template>
        </el-table-column>
        <el-table-column label="级别" width="90">
          <template #default="{ row }">
            <el-tag :type="severityType(row.severity)" size="small">{{ row.severity }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="cooldown" label="冷却(秒)" width="90" />
        <el-table-column label="启用" width="70">
          <template #default="{ row }"><el-switch v-model="row.enabled" size="small" /></template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ $index }">
            <el-button link type="danger" size="small" @click="removeRule($index)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>

      <div style="margin-top:12px; color:#909399; font-size:12px">
        共 {{ rules.length }} 条规则。同一规则在冷却时间内重复命中只会记一次，避免告警风暴。
      </div>
      <div style="margin-top:12px; text-align:right">
        <el-button type="primary" :loading="saving" @click="saveAll('已保存')">保存</el-button>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>测试匹配</span></template>
      <el-form :inline="true" size="small">
        <el-form-item label="服务名">
          <PresetInput v-model="testUnit" :presets="LOG_UNITS" placeholder="如 sshd.service" style="width:180px" />
        </el-form-item>
        <el-form-item label="日志内容">
          <PresetInput v-model="testMessage" :presets="ALERT_PATTERNS" placeholder="如 Failed password for root" style="width:320px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="testing" @click="runTest">测试</el-button>
        </el-form-item>
      </el-form>

      <div v-if="tested">
        <el-alert v-if="matched.length === 0" type="info" :closable="false" show-icon
          title="没有任何规则命中这段日志" />
        <div v-else>
          <div style="margin-bottom:8px; font-size:13px">命中 {{ matched.length }} 条规则：</div>
          <el-tag v-for="m in matched" :key="m.id" :type="severityType(m.severity)"
            style="margin-right:8px">{{ m.name }}（{{ m.severity }}）</el-tag>
        </div>
      </div>
    </el-card>

    <!-- SMTP 邮件通知 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>SMTP 邮件通知</span></template>
      <el-form :model="smtp" label-width="100px" size="small">
        <el-form-item label="服务器">
          <PresetInput v-model="smtp.config.host" :presets="SMTP_HOSTS" placeholder="smtp.example.com" style="width:240px" />
        </el-form-item>
        <el-form-item label="端口">
          <el-input-number v-model="smtp.config.port" :min="1" :max="65535" style="width:140px" />
        </el-form-item>
        <el-form-item label="TLS">
          <el-select v-model="smtp.config.tls" style="width:140px">
            <el-option label="不加密 (none)" value="none" />
            <el-option label="STARTTLS" value="starttls" />
            <el-option label="SSL/TLS" value="ssl" />
          </el-select>
        </el-form-item>
        <el-form-item label="用户名">
          <el-input v-model="smtp.config.username" placeholder="SMTP 用户名" style="width:240px" />
        </el-form-item>
        <el-form-item label="密码">
          <el-input v-model="smtp.config.password" type="password" show-password placeholder="SMTP 密码" style="width:240px" />
        </el-form-item>
        <el-form-item label="发件人">
          <el-input v-model="smtp.config.from" placeholder="alert@router.local" style="width:240px" />
        </el-form-item>
        <el-form-item label="收件人">
          <el-select
            v-model="smtp.config.to"
            multiple
            filterable
            allow-create
            default-first-option
            placeholder="输入邮箱后回车添加"
            style="width:100%"
          />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="smtp.config.enabled" />
        </el-form-item>
      </el-form>
      <el-alert
        v-if="smtpLoadFailed"
        type="error"
        :closable="false"
        show-icon
        style="margin-bottom:10px"
        title="配置未能加载，保存已被禁用"
        description="现在表单里是空的默认值，不是真实配置。直接保存会把已有配置覆盖掉。请先刷新页面或检查接口。"
      />
      <div style="display:flex; gap:8px; flex-wrap:wrap">
        <el-button
          type="primary"
          size="small"
          :loading="smtpSaving"
          :disabled="smtpLoadFailed"
          @click="saveSmtp"
        >保存 SMTP 配置</el-button>
        <el-button size="small" :loading="smtpPreviewing" @click="previewSmtp">生成预览</el-button>
      </div>
      <pre v-if="smtpPreview" class="smtp-preview">{{ smtpPreview }}</pre>
      <el-alert
        v-if="smtpMsg"
        :title="smtpMsg"
        :type="smtpMsgOk ? 'success' : 'error'"
        :closable="false"
        show-icon
        style="margin-top:10px"
      />
    </el-card>

    <!-- SNMP Trap 通知 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>SNMP Trap 通知</span></template>
      <el-form :model="trap" label-width="100px" size="small">
        <el-form-item label="目标主机">
          <PresetInput v-model="trap.target.host" :presets="PRIVATE_IPS" placeholder="10.0.0.100" style="width:200px" />
        </el-form-item>
        <el-form-item label="端口">
          <el-input-number v-model="trap.target.port" :min="1" :max="65535" style="width:120px" />
        </el-form-item>
        <el-form-item label="版本">
          <el-select v-model="trap.target.version" style="width:100px">
            <el-option label="v1" value="v1" />
            <el-option label="v2c" value="v2c" />
          </el-select>
        </el-form-item>
        <el-form-item label="Community">
          <el-input v-model="trap.target.community" placeholder="public" style="width:200px" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="trap.target.enabled" />
        </el-form-item>
      </el-form>
      <el-descriptions :column="1" size="small" style="margin-top:8px" v-if="trap.sink">
        <el-descriptions-item label="Sink">{{ trap.sink }}</el-descriptions-item>
      </el-descriptions>
      <el-alert
        v-if="trapLoadFailed"
        type="error"
        :closable="false"
        show-icon
        style="margin-top:10px"
        title="配置未能加载，保存已被禁用"
        description="表单里是空的默认值，不是真实配置。直接保存会覆盖已有配置。"
      />
      <div style="margin-top:10px">
        <el-button
          type="primary"
          size="small"
          :loading="trapSaving"
          :disabled="trapLoadFailed"
          @click="saveTrap"
        >保存 Trap 配置</el-button>
      </div>
      <el-alert
        v-if="trapMsg"
        :title="trapMsg"
        :type="trapMsgOk ? 'success' : 'error'"
        :closable="false"
        show-icon
        style="margin-top:10px"
      />
    </el-card>

    <el-dialog v-model="dialog" title="新增告警规则" width="560px">
      <el-form :model="form" label-width="100px" size="small">
        <el-form-item label="规则名">
          <el-input v-model="form.name" placeholder="如 SSH 暴力破解" />
        </el-form-item>
        <el-form-item label="匹配内容">
          <PresetInput v-model="form.pattern" :presets="ALERT_PATTERNS" placeholder="关键字，或正则表达式" />
        </el-form-item>
        <el-form-item label="按正则匹配">
          <el-switch v-model="form.is_regex" />
          <span style="margin-left:8px; color:#909399; font-size:12px">
            开启后 pattern 按正则解析，写错会在保存时报错并给出编译信息
          </span>
        </el-form-item>
        <el-form-item label="限定服务">
          <PresetInput v-model="form.unitsText" :presets="LOG_UNITS" placeholder="逗号分隔，留空表示全部服务" />
        </el-form-item>
        <el-form-item label="级别">
          <el-select v-model="form.severity" style="width:100%">
            <el-option label="info（提示）" value="info" />
            <el-option label="warning（警告）" value="warning" />
            <el-option label="critical（严重）" value="critical" />
          </el-select>
        </el-form-item>
        <el-form-item label="冷却时间">
          <el-input-number v-model="form.cooldown" :min="0" :max="86400" />
          <span style="margin-left:8px; color:#909399; font-size:12px">秒</span>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button size="small" @click="dialog = false">取消</el-button>
        <el-button type="primary" size="small" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import PresetInput from '../components/PresetInput.vue';
import { ALERT_PATTERNS, LOG_UNITS, PRIVATE_IPS, SMTP_HOSTS } from '../utils/presets';
import { ref, onMounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

interface Rule {
  id: string; name: string; pattern: string; is_regex: boolean;
  units: string[]; severity: string; cooldown: number; enabled: boolean;
}
interface Matched { id: string; name: string; severity: string }

const loading = ref(false);
const saving = ref(false);
const testing = ref(false);
const tested = ref(false);
const rules = ref<Rule[]>([]);
const matched = ref<Matched[]>([]);
const exportLevel = ref('');
const exporting = ref(false);

function exportFileName(format: 'csv' | 'jsonl'): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  const stamp = `${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}`;
  return `alerts-${stamp}.${format === 'csv' ? 'csv' : 'jsonl'}`;
}

async function exportErrorDetail(e: any): Promise<string> {
  const d = e?.response?.data;
  if (d instanceof Blob) {
    try {
      const body = JSON.parse(await d.text());
      return body.detail || body.message || '导出失败';
    } catch {
      return '导出失败';
    }
  }
  return d?.message || d?.detail || e?.message || '导出失败';
}

async function exportAlerts(format: 'csv' | 'jsonl') {
  exporting.value = true;
  try {
    const res = await api.get('/api/v1/alerts/export', {
      params: { format, level: exportLevel.value || undefined },
      responseType: 'blob',
    });
    const blob = res.data as Blob;
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = exportFileName(format);
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  } catch (e: any) {
    ElMessage.error(await exportErrorDetail(e));
  } finally {
    exporting.value = false;
  }
}

// 后端错误格式是 {code, message, detail}；detail 往往才是真正的原因
// （比如正则编译失败会带出编译器的原文），必须一起显示，不能只弹 message。
function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  if (d?.detail) {
    ElMessage.error(d.detail);
  } else if (d?.message) {
    ElMessage.error(d.message);
  } else {
    ElMessage.error(fallback);
  }
}

const dialog = ref(false);
const testUnit = ref('sshd.service');
const testMessage = ref('Failed password for root');

const form = ref({
  id: '', name: '', pattern: '', is_regex: false,
  unitsText: '', severity: 'warning', cooldown: 300, enabled: true,
});

function severityType(s: string) {
  if (s === 'critical') return 'danger';
  if (s === 'warning') return 'warning';
  return 'info';
}

async function load() {
  loading.value = true;
  try {
    const res = await api.get('/api/v1/alerts/rules');
    rules.value = res.data?.rules || [];
  } catch (e: any) {
    showError(e, '加载告警规则失败');
  } finally {
    loading.value = false;
  }
}

function openNew() {
  form.value = {
    id: 'r' + Date.now(), name: '', pattern: '', is_regex: false,
    unitsText: '', severity: 'warning', cooldown: 300, enabled: true,
  };
  dialog.value = true;
}

function removeRule(idx: number) {
  rules.value.splice(idx, 1);
  saveAll('已删除（记得保存生效）');
}

async function save() {
  if (!form.value.name.trim() || !form.value.pattern.trim()) {
    ElMessage.warning('规则名和匹配内容都不能为空');
    return;
  }
  const units = form.value.unitsText
    .split(',').map(s => s.trim()).filter(Boolean);
  rules.value.push({
    id: form.value.id,
    name: form.value.name.trim(),
    pattern: form.value.pattern,
    is_regex: form.value.is_regex,
    units,
    severity: form.value.severity,
    cooldown: form.value.cooldown,
    enabled: form.value.enabled,
  });
  dialog.value = false;
  await saveAll('已保存');
}

async function saveAll(okMsg: string) {
  saving.value = true;
  try {
    // 后端要的是 {rules:[...]}，不是裸数组
    await api.post('/api/v1/alerts/rules', { rules: rules.value, confirm: rules.value.length === 0 });
    ElMessage.success(okMsg);
    await load();
  } catch (e: any) {
    showError(e, '保存失败');
    await load();
  } finally {
    saving.value = false;
  }
}

async function runTest() {
  if (!testUnit.value.trim() || !testMessage.value.trim()) {
    ElMessage.warning('服务名和日志内容都要填');
    return;
  }
  testing.value = true;
  try {
    const res = await api.post('/api/v1/alerts/test', {
      unit: testUnit.value.trim(),
      message: testMessage.value.trim(),
    });
    matched.value = res.data?.matched || [];
    tested.value = true;
  } catch (e: any) {
    showError(e, '测试失败');
  } finally {
    testing.value = false;
  }
}

// ── SMTP ──
const smtp = ref({
  config: {
    host: '', port: 587, tls: 'starttls',
    username: '', password: '',
    from: '', to: [] as string[],
    enabled: true,
  },
});
// 加载失败时不能装作"没配置过"：表单是空的，用户一保存就会把
// 已有配置覆盖成空。所以记下失败，并在界面上挡住保存。
const smtpLoadFailed = ref(false);
const trapLoadFailed = ref(false);
const smtpSaving = ref(false);
const smtpPreviewing = ref(false);
const smtpMsg = ref('');
const smtpMsgOk = ref(false);
const smtpPreview = ref('');

async function loadSmtp() {
  try {
    const res = await api.get('/api/v1/notify/smtp');
    if (res.data?.config) smtp.value.config = { ...smtp.value.config, ...res.data.config };
    smtpLoadFailed.value = false;
  } catch {
    smtpLoadFailed.value = true;
  }
}

async function saveSmtp() {
  smtpSaving.value = true;
  smtpMsg.value = '';
  smtpMsgOk.value = false;
  try {
    await api.post('/api/v1/notify/smtp', smtp.value.config);
    smtpMsg.value = 'SMTP 配置已保存';
    smtpMsgOk.value = true;
  } catch (e: any) {
    smtpMsg.value = errText(e, 'SMTP 保存失败');
    smtpMsgOk.value = false;
  } finally {
    smtpSaving.value = false;
  }
}

async function previewSmtp() {
  smtpPreviewing.value = true;
  smtpMsg.value = '';
  smtpMsgOk.value = false;
  try {
    const res = await api.post('/api/v1/notify/smtp/preview', {
      subject: 'Router 告警测试',
      body: '这是一封由 router-re 生成的告警预览邮件。',
    });
    smtpPreview.value = String(res.data || '');
    smtpMsg.value = '预览内容已生成（不会发信）';
    smtpMsgOk.value = true;
  } catch (e: any) {
    smtpMsg.value = errText(e, '预览生成失败');
    smtpMsgOk.value = false;
  } finally {
    smtpPreviewing.value = false;
  }
}

// ── SNMP Trap ──
const trap = ref({
  target: { host: '', port: 162, version: 'v2c', community: 'public', enabled: true },
  sink: '',
});
const trapSaving = ref(false);
const trapMsg = ref('');
const trapMsgOk = ref(false);

async function loadTrap() {
  try {
    const res = await api.get('/api/v1/notify/trap');
    if (res.data?.target) trap.value.target = { ...trap.value.target, ...res.data.target };
    trap.value.sink = res.data?.sink || '';
    trapLoadFailed.value = false;
  } catch {
    trapLoadFailed.value = true;
  }
}

async function saveTrap() {
  trapSaving.value = true;
  trapMsg.value = '';
  trapMsgOk.value = false;
  try {
    await api.post('/api/v1/notify/trap', trap.value.target);
    trapMsg.value = 'SNMP Trap 配置已保存';
    trapMsgOk.value = true;
    loadTrap();
  } catch (e: any) {
    trapMsg.value = errText(e, 'Trap 保存失败');
    trapMsgOk.value = false;
  } finally {
    trapSaving.value = false;
  }
}

// 辅助：从 axios error 提取 {code, message, detail}
function errText(e: any, fallback: string): string {
  const d = e?.response?.data;
  if (!d) return fallback;
  const parts: string[] = [];
  if (d.code) parts.push(`[${d.code}]`);
  if (d.message) parts.push(d.message);
  if (d.detail) parts.push(String(d.detail));
  return parts.length ? parts.join(' ') : fallback;
}

onMounted(() => {
  load();
  loadSmtp();
  loadTrap();
});
</script>

<style scoped>
.smtp-preview {
  margin-top: 10px;
  padding: 10px 12px;
  background: #f5f7fa;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 12px;
  max-height: 260px;
  overflow: auto;
}
</style>
