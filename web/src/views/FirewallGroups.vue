<template>
  <div class="fw-groups">
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px">
          <span>端口组</span>
          <div style="display:flex;gap:8px">
            <el-button size="small" :loading="loading" @click="load">刷新</el-button>
            <el-button size="small" type="primary" @click="openAdd('port')">新增组</el-button>
            <el-button size="small" type="success" :loading="saving" @click="save">保存</el-button>
          </div>
        </div>
      </template>
      <el-table :data="portRows" size="small" empty-text="暂无端口组">
        <el-table-column prop="name" label="组名" min-width="140" />
        <el-table-column label="成员" min-width="280">
          <template #default="{ row }">
            <el-tag
              v-for="(m, i) in row.members"
              :key="i"
              size="small"
              closable
              style="margin:2px"
              @close="removeMember(row.name, m)"
            >{{ m }}</el-tag>
            <span v-if="!row.members.length" style="color:#999">（空）</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px">
          <span>地址组</span>
          <div style="display:flex;gap:8px">
            <el-button size="small" type="primary" @click="openAdd('addr')">新增组</el-button>
          </div>
        </div>
      </template>
      <el-table :data="addrRows" size="small" empty-text="暂无地址组">
        <el-table-column prop="name" label="组名" min-width="140" />
        <el-table-column label="成员 (CIDR)" min-width="280">
          <template #default="{ row }">
            <el-tag
              v-for="(m, i) in row.members"
              :key="i"
              size="small"
              closable
              style="margin:2px"
              @close="removeMember(row.name, m)"
            >{{ m }}</el-tag>
            <span v-if="!row.members.length" style="color:#999">（空）</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <span>展开预览</span>
      </template>
      <div style="display:flex;flex-direction:column;gap:12px">
        <el-input v-model="expandDport" placeholder="dport，支持 @组名，如 80,@web" />
        <el-input v-model="expandAddr" placeholder="addr，支持 @组名，如 10.0.0.0/8,@office" />
        <div>
          <el-button type="primary" :loading="expanding" @click="doExpand">展开</el-button>
        </div>
        <el-alert v-if="expandError" type="error" :closable="false" :title="expandError" />
        <div v-else-if="expandResult">
          <div style="margin-bottom:8px">
            <strong>dport：</strong>
            <span class="mono">{{ expandResult.dport }}</span>
          </div>
          <div>
            <strong>addr：</strong>
            <div class="mono" style="white-space:pre-wrap">{{ (expandResult.addr || []).join('\n') }}</div>
          </div>
        </div>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <span>规则引用预览</span>
      </template>
      <div style="display:flex;flex-direction:column;gap:12px">
        <el-input v-model="ruleCommentIds" placeholder="规则 ID，逗号分隔，如 r1,r2" />
        <el-input v-model="ruleCommentGroups" placeholder="组名，逗号分隔，如 web,office" />
        <div>
          <el-button type="primary" :disabled="!canQueryRuleComments" :loading="ruleCommentLoading" @click="loadRuleComments">查询</el-button>
        </div>
        <el-alert v-if="ruleCommentError" type="error" :closable="false" :title="ruleCommentError" />
        <el-table v-else-if="ruleComments.length" :data="ruleComments" size="small" empty-text="暂无结果">
          <el-table-column prop="rule_id" label="规则 ID" min-width="140" />
          <el-table-column prop="comment" label="组注释" min-width="280" />
        </el-table>
        <div v-else style="color:#999">输入规则 ID 后查询</div>
      </div>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="dialogTitle" width="480px">
      <el-form label-width="80px">
        <el-form-item label="组名">
          <el-input v-model="formName" placeholder="^[A-Za-z0-9_.-]{1,32}$" />
        </el-form-item>
        <el-form-item label="成员">
          <el-input
            v-model="formMembers"
            type="textarea"
            :rows="5"
            placeholder="逗号或换行分隔"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitAdd">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const groupNameRe = /^[A-Za-z0-9_.-]{1,32}$/;
const cidrRe = /^[0-9a-fA-F:./]+$/;

const loading = ref(false);
const saving = ref(false);
const groups = ref<Record<string, string[]>>({});

const portRows = computed(() =>
  Object.keys(groups.value)
    .filter((n) => (groups.value[n] || []).every((m) => !String(m).includes('/')))
    .map((n) => ({ name: n, members: groups.value[n] || [] }))
);

const addrRows = computed(() =>
  Object.keys(groups.value)
    .filter((n) => (groups.value[n] || []).some((m) => String(m).includes('/')))
    .map((n) => ({ name: n, members: groups.value[n] || [] }))
);

async function load() {
  loading.value = true;
  try {
    const res = await api.get('/api/v1/firewall/port-groups');
    groups.value = res.data?.groups || {};
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.detail || e?.response?.data?.message || e?.message || '加载失败');
  } finally {
    loading.value = false;
  }
}

async function save() {
  saving.value = true;
  try {
    const res = await api.post('/api/v1/firewall/port-groups', { groups: groups.value });
    ElMessage.success(`已保存 ${res.data?.count ?? Object.keys(groups.value).length} 个组`);
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.detail || e?.response?.data?.message || e?.message || '保存失败');
  } finally {
    saving.value = false;
  }
}

function removeMember(name: string, member: string) {
  const arr = groups.value[name];
  if (!arr) return;
  groups.value[name] = arr.filter((m) => m !== member);
  if (groups.value[name].length === 0) {
    delete groups.value[name];
  }
  groups.value = { ...groups.value };
}

const dialogVisible = ref(false);
const dialogKind = ref<'port' | 'addr'>('port');
const formName = ref('');
const formMembers = ref('');

const dialogTitle = computed(() => (dialogKind.value === 'port' ? '新增端口组' : '新增地址组'));

function openAdd(kind: 'port' | 'addr') {
  dialogKind.value = kind;
  formName.value = '';
  formMembers.value = '';
  dialogVisible.value = true;
}

function splitMembers(text: string): string[] {
  return text
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter((s) => s !== '');
}

function submitAdd() {
  const name = formName.value.trim();
  if (!groupNameRe.test(name)) {
    ElMessage.error('组名非法：仅允许字母数字与 _.-，1-32 字符');
    return;
  }
  const members = splitMembers(formMembers.value);
  if (dialogKind.value === 'addr') {
    for (const m of members) {
      if (!m.includes('/') || !cidrRe.test(m)) {
        ElMessage.error(`地址成员非法：${m}（需含 / 且仅含十六进制/./:）`);
        return;
      }
    }
  }
  const next = { ...groups.value };
  next[name] = members;
  groups.value = next;
  dialogVisible.value = false;
  ElMessage.success('已添加，记得保存');
}

const expandDport = ref('');
const expandAddr = ref('');
const expanding = ref(false);
const expandError = ref('');
const expandResult = ref<{ dport: string; addr: string[] } | null>(null);

async function doExpand() {
  expanding.value = true;
  expandError.value = '';
  expandResult.value = null;
  try {
    const res = await api.post('/api/v1/firewall/expand', {
      dport: expandDport.value,
      addr: expandAddr.value,
    });
    expandResult.value = { dport: res.data?.dport, addr: res.data?.addr || [] };
  } catch (e: any) {
    expandError.value = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '展开失败';
  } finally {
    expanding.value = false;
  }
}

const ruleCommentIds = ref('');
const ruleCommentGroups = ref('');
const ruleCommentLoading = ref(false);
const ruleCommentError = ref('');
const ruleComments = ref<{ rule_id: string; comment: string }[]>([]);

const canQueryRuleComments = computed(() =>
  ruleCommentIds.value
    .split(',')
    .map((s) => s.trim())
    .some((s) => s !== '')
);

async function loadRuleComments() {
  const ids = ruleCommentIds.value
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '');
  if (ids.length === 0) return;
  const groups = ruleCommentGroups.value
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '');
  ruleCommentLoading.value = true;
  ruleCommentError.value = '';
  ruleComments.value = [];
  try {
    const params = new URLSearchParams();
    ids.forEach((id) => params.append('id', id));
    groups.forEach((g) => params.append('group', g));
    const res = await api.get('/api/v1/firewall/rule-comments?' + params.toString());
    const data = res.data || {};
    if (Array.isArray(data.comments)) {
      ruleComments.value = data.comments;
    } else if (data.rule_id) {
      ruleComments.value = [{ rule_id: data.rule_id, comment: data.comment }];
    }
  } catch (e: any) {
    ruleCommentError.value = e?.response?.data?.detail || e?.response?.data?.message || e?.message || '查询失败';
  } finally {
    ruleCommentLoading.value = false;
  }
}

load();
</script>

<style scoped>
.mono { font-family: monospace; }
</style>
