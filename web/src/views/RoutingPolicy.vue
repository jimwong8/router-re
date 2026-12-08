<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>策略路由</span>
          <el-button type="primary" size="small" :loading="loading" @click="loadAll">刷新</el-button>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="true" @close="error=''" style="margin-bottom:12px" />
      <el-alert v-if="renderError" :title="renderError" type="warning" show-icon :closable="false" style="margin-bottom:12px" />

      <!-- 区块一：路由表 -->
      <el-card shadow="hover" style="margin-bottom:16px">
        <template #header>
          <div style="display:flex; justify-content:space-between; align-items:center">
            <span>路由表</span>
            <el-button type="primary" size="small" @click="openTableDialog">新增表</el-button>
          </div>
        </template>
        <el-table :data="tables" border style="width:100%">
          <el-table-column prop="id" label="表ID" width="90" />
          <el-table-column prop="name" label="表名" />
          <el-table-column label="路由数" width="100">
            <template #default="{ row }">{{ (row.routes || []).length }}</template>
          </el-table-column>
        </el-table>
      </el-card>

      <!-- 区块二：策略规则 -->
      <el-card shadow="hover" style="margin-bottom:16px">
        <template #header>
          <div style="display:flex; justify-content:space-between; align-items:center">
            <span>策略规则</span>
            <el-button type="primary" size="small" @click="openRuleDialog">新增规则</el-button>
          </div>
        </template>
        <el-table :data="rules" border style="width:100%">
          <el-table-column prop="priority" label="优先级" width="90" />
          <el-table-column prop="from" label="源(from)">
            <template #default="{ row }">
              <span class="mono">{{ fmtSide(row.from, row.from_groups) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="to" label="目的(to)">
            <template #default="{ row }">
              <span class="mono">{{ fmtSide(row.to, row.to_groups) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="fwmark" label="fwmark" width="90" />
          <el-table-column prop="table" label="目标表" width="90" />
          <el-table-column prop="iif" label="入接口(iif)" />
          <el-table-column prop="hits" label="命中数" width="110">
          <template #default="{ row }">
            <!-- -1 = 读不到计数（规则未下发 / 内核没开 counter），显示「—」并给原因；
                 绝不用 0 冒充，0 是"确实没命中"，两者含义完全不同。 -->
            <span v-if="row.hits === -1" :title="row.hits_reason || '内核未提供计数'">—</span>
            <span v-else>{{ row.hits }}</span>
          </template>
        </el-table-column>
          <el-table-column label="操作" width="100">
            <template #default="{ $index, row }">
              <el-button link size="small" type="danger" @click="removeRule($index, row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <!-- 区块三：生成的命令 -->
      <el-card shadow="hover">
        <template #header><span>生成的命令</span></template>
        <pre style="background:#f5f7fa; padding:12px; border-radius:4px; overflow:auto; max-height:400px; margin:0">{{ renderedText }}</pre>
      </el-card>
    </el-card>

    <!-- 新增表弹窗 -->
    <el-dialog v-model="tableDialog" title="新增路由表" width="720px">
      <el-form label-width="90px">
        <el-form-item label="表ID">
          <el-input-number v-model="newTable.id" :min="1" :max="252" />
          <div style="color:#909399; font-size:12px; margin-top:4px">范围 1-252；253(default)/254(main)/255(local) 是内核保留表，会被后端拒绝</div>
        </el-form-item>
        <el-form-item label="表名">
          <el-input v-model="newTable.name" placeholder="如 wan1table" />
        </el-form-item>
        <el-form-item label="路由">
          <div v-for="(r, idx) in newTable.routes" :key="idx" style="display:flex; gap:8px; margin-bottom:8px; align-items:center">
            <PresetInput v-model="r.dst" :presets="CIDRS" placeholder="dst (如 10.0.0.0/8 或 default)" style="width:200px" />
            <PresetInput v-model="r.via" :presets="PRIVATE_IPS" placeholder="via (网关IP)" style="width:160px" />
            <PresetInput v-model="r.dev" :presets="IFACES" placeholder="dev (接口)" style="width:120px" />
            <el-input-number v-model="r.metric" :min="0" placeholder="metric" style="width:100px" />
            <el-button type="danger" size="small" @click="removeRoute(Number(idx))">删</el-button>
          </div>
          <el-button size="small" @click="addRoute">+ 添加路由</el-button>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="tableDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTable">保存</el-button>
      </template>
    </el-dialog>

    <!-- 新增规则弹窗 -->
    <el-dialog v-model="ruleDialog" title="新增策略规则" width="600px">
      <el-form label-width="90px">
        <el-form-item label="优先级">
          <el-input-number v-model="newRule.priority" :min="1" />
        </el-form-item>
        <el-form-item label="源(from)">
          <div style="display:flex; flex-direction:column; gap:6px; width:100%">
            <el-select
              v-model="newRule.fromGroups"
              multiple
              filterable
              clearable
              collapse-tags
              collapse-tags-tooltip
              placeholder="选择 IP 分组（可多选，可留空）"
              style="width:100%"
              no-data-text="还没有 IP 分组，请到「对象管理 · 分组」新建"
            >
              <el-option v-for="g in ipGroups" :key="g.id" :label="`${g.name}（${g.items.length} 项）`" :value="g.name" />
            </el-select>
            <AddrInput v-model="newRule.from" placeholder="IPv4/IPv6 CIDR，或模式 fd00:200:*、@iface-prefix:<接口>、@device:<MAC>" />
            <div class="hint">分组与手填 CIDR 会取并集；规则里存的是分组名，改组内容后重新下发即生效。模式表达式按当前真实地址下发，动态前缀变化后看守器自动重下发。</div>
          </div>
        </el-form-item>
        <el-form-item label="目的(to)">
          <div style="display:flex; flex-direction:column; gap:6px; width:100%">
            <el-select
              v-model="newRule.toGroups"
              multiple
              filterable
              clearable
              collapse-tags
              collapse-tags-tooltip
              placeholder="选择 IP 分组（可多选，可留空）"
              style="width:100%"
              no-data-text="还没有 IP 分组，请到「对象管理 · 分组」新建"
            >
              <el-option v-for="g in ipGroups" :key="g.id" :label="`${g.name}（${g.items.length} 项）`" :value="g.name" />
            </el-select>
            <AddrInput v-model="newRule.to" placeholder="IPv4/IPv6 CIDR，或模式 fd00:200:*、@iface-prefix:<接口>、@device:<MAC>" />
          </div>
        </el-form-item>
        <el-form-item label="fwmark">
          <el-input-number v-model="newRule.fwmark" :min="0" />
        </el-form-item>
        <el-form-item label="目标表">
          <el-input-number v-model="newRule.table" :min="1" :max="252" />
        </el-form-item>
        <el-form-item label="入接口(iif)">
          <PresetInput v-model="newRule.iif" :presets="IFACES" placeholder="如 eth0" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="ruleDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveRule">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import PresetInput from '../components/PresetInput.vue';
import AddrInput from '../components/AddrInput.vue';
import { CIDRS, IFACES, PRIVATE_IPS } from '../utils/presets';
import { ref, computed, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

const loading = ref(false);
const saving = ref(false);
const error = ref('');
const renderError = ref('');

// IP 分组下拉的数据源（分组下拉只列 ip 类型：分流要的是地址集合，
// MAC / 终端分组在这里展开不出前缀）。
const ipGroups = ref<any[]>([]);
const tables = ref<any[]>([]);
const rules = ref<any[]>([]);
const renderedTables = ref<Record<string, string[]>>({});
const renderedRules = ref<string[]>([]);

const tableDialog = ref(false);
const ruleDialog = ref(false);

const newTable = ref<any>({ id: 100, name: '', routes: [{ dst: '', via: '', dev: '', metric: 0 }] });
const newRule = ref<any>({ priority: 10, from: '', to: '', fromGroups: [], toGroups: [], fwmark: 0, table: 100, iif: '' });

// fmtSide 把「分组引用 + 手填 CIDR」渲染成一栏文本。
function fmtSide(cidr: string, groups: string[] | undefined) {
  const parts: string[] = [];
  if (groups && groups.length) parts.push(`组: ${groups.join('、')}`);
  if (cidr) parts.push(cidr);
  return parts.join(' + ') || '—';
}

const renderedText = computed(() => {
  const lines: string[] = [];
  // tables rendered: {id: [commands]}
  for (const t of tables.value) {
    const cmds = renderedTables.value[String(t.id)] || renderedTables.value[t.id] || [];
    for (const c of cmds) lines.push(c);
  }
  for (const c of renderedRules.value) lines.push(c);
  return lines.join('\n');
});

function showError(e: any) {
  const d = e?.response?.data || {};
  const msg = d.message || d.detail || e?.message || '请求失败';
  const detail = d.detail;
  const full = detail && detail !== msg ? `${msg}：${detail}` : msg;
  error.value = full;
  ElMessage.error(full);
}

async function loadTables() {
  try {
    const res = await api.get('/api/v1/routing/tables');
    tables.value = res.data?.tables || [];
    renderedTables.value = res.data?.rendered || {};
  } catch (e: any) {
    showError(e);
  }
}

async function loadGroups() {
  try {
    const res = await api.get('/api/v1/objects/groups');
    ipGroups.value = (res.data?.groups || []).filter((g: any) => g.kind === 'ip');
  } catch (e: any) {
    // 分组加载失败不应该把整个页面搞崩：下拉为空，仍可手填 CIDR。
    ipGroups.value = [];
  }
}

async function loadRules() {
  try {
    const res = await api.get('/api/v1/routing/rules');
    rules.value = res.data?.rules || [];
    renderedRules.value = res.data?.rendered || [];
    renderError.value = res.data?.render_error || '';
    // fetch hits
    try {
      const hres = await api.get('/api/v1/policyroute/hits');
      // 命中数必须读 present + packets，不能读 h.hits。
      //
      // h.hits 是 Rule.Hits 的镜像，那个字段全仓无写入、恒为 0；真实计数
      // 在内核 ip rule 的 counter 里，后端读出来放在 packets 上，并用
      // present 标记「这条到底有没有计数」。读 h.hits 会让界面永远显示 0，
      // 而且看起来像"规则没命中"，而不是"读不到计数"。
      //
      // present=false 时保留 -1，表格显示「—」并把 evidence（原因）放进提示，
      // 绝不显示 0 —— 0 是一个具体结论，读不到不是 0。
      const hitsMap: Record<string, number> = {};
      const whyMap: Record<string, string> = {};
      for (const h of (hres.data?.hits || [])) {
        const key = String(h?.rule?.priority ?? h?.rule?.id ?? '');
        hitsMap[key] = h?.present ? (h?.packets ?? 0) : -1;
        if (!h?.present && h?.evidence) whyMap[key] = h.evidence;
      }
      rules.value = rules.value.map((r: any) => {
        const k = String(r.priority ?? r.id);
        const hv = hitsMap[k];
        return {
          ...r,
          hits: hv === undefined ? -1 : hv,
          hits_reason: whyMap[k] || '',
        };
      });
    } catch (_) {}
  } catch (e: any) {
    showError(e);
  }
}

async function loadAll() {
  loading.value = true;
  error.value = '';
  await Promise.all([loadTables(), loadRules(), loadGroups()]);
  loading.value = false;
}

function openTableDialog() {
  newTable.value = { id: 100, name: '', routes: [{ dst: '', via: '', dev: '', metric: 0 }] };
  tableDialog.value = true;
}

function addRoute() {
  newTable.value.routes.push({ dst: '', via: '', dev: '', metric: 0 });
}

function removeRoute(idx: number) {
  newTable.value.routes.splice(idx, 1);
}

async function saveTable() {
  saving.value = true;
  error.value = '';
  try {
    const payload = { tables: [...tables.value, {
      id: newTable.value.id,
      name: newTable.value.name,
      routes: newTable.value.routes,
    }] };
    const res = await api.post('/api/v1/routing/tables', payload);
    if (res.data) {
      ElMessage.success('保存成功');
      tableDialog.value = false;
      await loadTables();
    }
  } catch (e: any) {
    showError(e);
  } finally {
    saving.value = false;
  }
}

function openRuleDialog() {
  newRule.value = { priority: 10, from: '', to: '', fromGroups: [], toGroups: [], fwmark: 0, table: 100, iif: '' };
  ruleDialog.value = true;
}

async function saveRule() {
  const r = newRule.value;
  // 与服务端 ValidateRule 对齐：全条件为空等于匹配所有流量、劫持默认路由。
  if (!r.from && !r.to && !r.fromGroups.length && !r.toGroups.length && !r.fwmark && !r.iif) {
    ElMessage.warning('至少需要填写源/目的（可选用分组）或 fwmark / 入接口之一');
    return;
  }
  saving.value = true;
  error.value = '';
  try {
    const payload = { rules: [...rules.value, { ...r }] };
    const res = await api.post('/api/v1/routing/rules', payload);
    if (res.data) {
      if (res.data.applied === false && res.data.error) {
        // 落盘成功但内核没变：必须让用户看到，不能只弹"保存成功"。
        ElMessage.warning(res.data.error);
      } else {
        ElMessage.success('保存成功');
      }
      ruleDialog.value = false;
      await loadRules();
    }
  } catch (e: any) {
    showError(e);
  } finally {
    saving.value = false;
  }
}

async function removeRule(idx: number, row: any) {
  try {
    await ElMessageBox.confirm(`确认删除优先级 ${row.priority} 的策略规则？`, '确认删除', {
      confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning',
    });
  } catch {
    return;
  }
  try {
    const res = await api.delete(`/api/v1/policyroute/rules/${encodeURIComponent(String(row.id ?? row.priority))}`);
    const d = res.data || {};
    if (d.deleted) {
      ElMessage.success('规则已删除');
      await loadRules();
    } else {
      ElMessage.warning('规则不存在，可能已被删除');
    }
  } catch (e: any) {
    showError(e);
  }
}

onMounted(loadAll);
</script>

<style scoped>
pre { font-family: ui-monospace, SFMono-Regular, "Courier New", monospace; white-space: pre-wrap; word-break: break-all; }
.hint { color: #909399; font-size: 12px; }
.mono { font-family: ui-monospace, SFMono-Regular, "Courier New", monospace; }
</style>
