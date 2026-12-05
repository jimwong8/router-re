<template>
  <div class="page">
    <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px">
      多站点组网：只需描述站点，隧道由系统生成。同一份拓扑可以原样复制到每台路由器，
      各自只会应用与自己相关的那一半。
    </el-alert>

    <el-tabs v-model="tab">
      <!-- ── 站点拓扑 ─────────────────────────────────────────── -->
      <el-tab-pane label="站点拓扑" name="mesh">
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <span>拓扑定义</span>
              <div>
                <el-button size="small" :loading="planLoading" @click="loadPlan">预览计划</el-button>
                <el-button size="small" type="primary" :loading="applyLoading" @click="applyMesh">应用</el-button>
                <el-button size="small" @click="saveMesh" :loading="saveLoading">保存</el-button>
              </div>
            </div>
          </template>

          <el-form inline size="small" label-width="90px">
            <el-form-item label="本机站点">
              <el-select v-model="localSite" placeholder="选择本机是哪一站" style="width: 180px">
                <el-option v-for="s in mesh.sites" :key="s.name" :label="s.name" :value="s.name" />
              </el-select>
            </el-form-item>
            <el-form-item label="组网方式">
              <el-select v-model="mesh.transport" style="width: 140px">
                <el-option label="GRE 隧道" value="gre" />
                <el-option label="IPsec 隧道" value="ipsec" />
              </el-select>
            </el-form-item>
            <el-form-item label="拓扑名称">
              <el-input v-model="mesh.name" placeholder="wan" style="width: 140px" />
            </el-form-item>
            <el-form-item v-if="mesh.transport === 'ipsec'" label="预共享密钥">
              <el-input v-model="mesh.psk" type="password" show-password placeholder="至少 8 位" style="width: 220px" />
            </el-form-item>
          </el-form>

          <el-table :data="mesh.sites" size="small" border style="margin-top: 8px">
            <el-table-column label="站点名" width="140">
              <template #default="{ row }">
                <el-input v-model="row.name" size="small" placeholder="hq" />
              </template>
            </el-table-column>
            <el-table-column label="公网地址" width="170">
              <template #default="{ row }">
                <el-input v-model="row.public_ip" size="small" placeholder="203.0.113.1" />
              </template>
            </el-table-column>
            <el-table-column label="内网网段（逗号分隔）">
              <template #default="{ row }">
                <el-input v-model="row.subnetsText" size="small" placeholder="10.1.0.0/24, 10.1.1.0/24" />
              </template>
            </el-table-column>
            <el-table-column v-if="mesh.transport === 'gre'" label="隧道地址" width="150">
              <template #default="{ row }">
                <el-input v-model="row.tunnel_ip" size="small" placeholder="10.255.0.1" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="80">
              <template #default="{ $index }">
                <el-button link type="danger" size="small" @click="mesh.sites.splice($index, 1)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-button size="small" style="margin-top: 8px" @click="addSite">+ 添加站点</el-button>

          <el-divider style="margin: 16px 0">计划预览</el-divider>
          <el-alert v-if="planError" type="error" :title="planError" :closable="false" show-icon />
          <template v-else-if="plan">
            <el-alert
              v-if="(plan.skipped || []).length"
              type="warning"
              :closable="false"
              show-icon
              style="margin-bottom: 8px"
              title="以下对端未能规划，隧道不会建立"
            >
              <div v-for="s in plan.skipped" :key="s" class="skip-line">{{ s }}</div>
            </el-alert>
            <el-descriptions :column="3" size="small" border>
              <el-descriptions-item label="本机站点">{{ plan.local }}</el-descriptions-item>
              <el-descriptions-item label="隧道数">{{ (plan.gre || []).length + (plan.ipsec || []).length }}</el-descriptions-item>
              <el-descriptions-item label="路由数">{{ (plan.routes || []).length }}</el-descriptions-item>
            </el-descriptions>
            <el-table v-if="(plan.gre || []).length" :data="plan.gre" size="small" border style="margin-top: 8px">
              <el-table-column prop="name" label="GRE 接口" width="170" />
              <el-table-column prop="local" label="本端" width="150" />
              <el-table-column prop="remote" label="对端" width="150" />
              <el-table-column prop="address" label="隧道地址" width="140" />
            </el-table>
            <el-table v-if="(plan.ipsec || []).length" :data="plan.ipsec" size="small" border style="margin-top: 8px">
              <el-table-column prop="name" label="连接名" width="170" />
              <el-table-column prop="local" label="本端" width="150" />
              <el-table-column prop="remote" label="对端" width="150" />
              <el-table-column label="本端子网">
                <template #default="{ row }">{{ (row.local_ts || []).join(', ') }}</template>
              </el-table-column>
              <el-table-column label="对端子网">
                <template #default="{ row }">{{ (row.remote_ts || []).join(', ') }}</template>
              </el-table-column>
            </el-table>
            <el-table v-if="(plan.routes || []).length" :data="plan.routes" size="small" border style="margin-top: 8px">
              <el-table-column prop="destination" label="目标网段" />
              <el-table-column prop="device" label="出口接口" />
            </el-table>
          </template>
          <el-empty v-else description="点击「预览计划」查看将生成的隧道" :image-size="60" />
        </el-card>
      </el-tab-pane>

      <!-- ── GRE ─────────────────────────────────────────────── -->
      <el-tab-pane label="GRE 隧道" name="gre">
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <span>隧道定义</span>
              <div>
                <el-button size="small" :loading="greLoading" @click="loadGre">刷新</el-button>
                <el-button size="small" :loading="greSaveLoading" @click="saveGre">保存</el-button>
                <el-button size="small" type="primary" :loading="greApplyLoading" @click="applyGre">应用</el-button>
              </div>
            </div>
          </template>
          <el-table :data="greDefs" size="small" border>
            <el-table-column label="接口名" width="150">
              <template #default="{ row }">
                <el-input v-model="row.name" size="small" placeholder="gre-office" />
              </template>
            </el-table-column>
            <el-table-column label="本端地址" width="150">
              <template #default="{ row }">
                <el-input v-model="row.local" size="small" placeholder="留空由内核选" />
              </template>
            </el-table-column>
            <el-table-column label="对端地址" width="150">
              <template #default="{ row }">
                <el-input v-model="row.remote" size="small" placeholder="203.0.113.2" />
              </template>
            </el-table-column>
            <el-table-column label="隧道地址" width="150">
              <template #default="{ row }">
                <el-input v-model="row.address" size="small" placeholder="10.10.0.1/30" />
              </template>
            </el-table-column>
            <el-table-column label="TTL" width="90">
              <template #default="{ row }">
                <el-input-number v-model="row.ttl" :min="0" :max="255" size="small" controls-position="right" style="width: 80px" />
              </template>
            </el-table-column>
            <el-table-column label="启用" width="70">
              <template #default="{ row }">
                <el-switch v-model="row.enabled" size="small" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="70">
              <template #default="{ $index }">
                <el-button link type="danger" size="small" @click="greDefs.splice($index, 1)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-button size="small" style="margin-top: 8px" @click="addGre">+ 添加隧道</el-button>
          <el-alert
            type="info"
            :closable="false"
            show-icon
            style="margin-top: 8px"
            title="保存只改定义，不会动内核；应用才会建链或删链。"
          />
        </el-card>

        <el-card shadow="never" style="margin-top: 12px">
          <template #header>
            <div class="card-head">
              <span>运行状态</span>
              <span class="hint">来自内核，不是配置</span>
            </div>
          </template>
          <el-table :data="greStatus" size="small" border>
            <el-table-column prop="name" label="接口" width="170" />
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="row.exists && row.up ? 'success' : 'info'" size="small">
                  {{ row.exists ? (row.up ? '运行中' : '未启用') : '未创建' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="detail" label="内核信息" show-overflow-tooltip />
          </el-table>
          <el-empty v-if="!greStatus.length" description="还没有 GRE 隧道，先定义并应用" :image-size="60" />
        </el-card>
      </el-tab-pane>

      <!-- ── IPsec ───────────────────────────────────────────── -->
      <el-tab-pane label="IPsec 隧道" name="ipsec">
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <span>连接定义</span>
              <div>
                <el-button size="small" :loading="ipsecLoading" @click="loadIpsec">刷新</el-button>
                <el-button size="small" :loading="ipsecSaveLoading" @click="saveIpsec">保存</el-button>
                <el-button size="small" type="primary" :loading="ipsecApplyLoading" @click="applyIpsec">应用</el-button>
              </div>
            </div>
          </template>
          <el-table :data="ipsecDefs" size="small" border>
            <el-table-column label="连接名" width="140">
              <template #default="{ row }">
                <el-input v-model="row.name" size="small" placeholder="site-b" />
              </template>
            </el-table-column>
            <el-table-column label="本端地址" width="140">
              <template #default="{ row }">
                <el-input v-model="row.local" size="small" placeholder="203.0.113.1" />
              </template>
            </el-table-column>
            <el-table-column label="对端地址" width="140">
              <template #default="{ row }">
                <el-input v-model="row.remote" size="small" placeholder="198.51.100.2" />
              </template>
            </el-table-column>
            <el-table-column label="本端子网（逗号分隔）">
              <template #default="{ row }">
                <el-input v-model="row.localTsText" size="small" placeholder="10.1.0.0/24" />
              </template>
            </el-table-column>
            <el-table-column label="对端子网（逗号分隔）">
              <template #default="{ row }">
                <el-input v-model="row.remoteTsText" size="small" placeholder="10.2.0.0/24" />
              </template>
            </el-table-column>
            <el-table-column label="预共享密钥" width="160">
              <template #default="{ row }">
                <el-input
                  v-model="row.psk"
                  size="small"
                  type="password"
                  show-password
                  placeholder="至少 8 位"
                />
              </template>
            </el-table-column>
            <el-table-column label="启用" width="70">
              <template #default="{ row }">
                <el-switch v-model="row.enabled" size="small" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="70">
              <template #default="{ $index }">
                <el-button link type="danger" size="small" @click="ipsecDefs.splice($index, 1)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-button size="small" style="margin-top: 8px" @click="addIpsec">+ 添加连接</el-button>
          <el-alert
            type="warning"
            :closable="false"
            show-icon
            style="margin-top: 8px"
            title="读取时密钥显示为 ********。不改它就直接保存，会保留原密钥；改了才会替换。"
          />
        </el-card>

        <el-card shadow="never" style="margin-top: 12px">
          <template #header>
            <div class="card-head">
              <span>协商状态（strongSwan）</span>
              <el-button size="small" :loading="ipsecLoading" @click="loadIpsec">刷新</el-button>
            </div>
          </template>
          <pre class="tool-pre">{{ ipsecSas || '暂无已建立的 SA' }}</pre>
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, reactive } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';
// 配置是否加载失败：失败时表单是空的，保存必须被拦下，否则会用空数据覆盖真实配置。
const LoadFailed = ref(false);

const tab = ref('mesh');
const localSite = ref('');
const plan = ref<any>(null);
const planError = ref('');
const planLoading = ref(false);
const applyLoading = ref(false);
const saveLoading = ref(false);

const mesh = reactive<any>({
  name: 'wan',
  transport: 'gre',
  psk: '',
  sites: [] as any[],
});

const greStatus = ref<any[]>([]);
const greDefs = ref<any[]>([]);
const greLoading = ref(false);
const greSaveLoading = ref(false);
const greApplyLoading = ref(false);
const ipsecDefs = ref<any[]>([]);
const ipsecSas = ref('');
const ipsecLoading = ref(false);
const ipsecSaveLoading = ref(false);
const ipsecApplyLoading = ref(false);

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  const msg = d?.message || d?.detail || e?.message || fallback;
  ElMessage.error(msg);
}

function addSite() {
  mesh.sites.push({ name: '', public_ip: '', subnetsText: '', tunnel_ip: '' });
}

// The backend takes []string; the table binds a comma separated cell so an
// operator can type "10.1.0.0/24, 10.1.1.0/24" without a repeatable field.
function toPayload() {
  return {
    local: localSite.value,
    mesh: {
      name: mesh.name,
      transport: mesh.transport,
      psk: mesh.psk,
      sites: mesh.sites.map((s: any) => ({
        name: (s.name || '').trim(),
        public_ip: (s.public_ip || '').trim(),
        subnets: String(s.subnetsText || '')
          .split(',')
          .map((x) => x.trim())
          .filter(Boolean),
        tunnel_ip: (s.tunnel_ip || '').trim(),
      })),
    },
  };
}

async function loadMesh() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  try {
    const res = await api.get('/api/v1/sdwan/mesh');
    const m = res.data?.mesh;
    localSite.value = res.data?.local || '';
    if (m) {
      mesh.name = m.name || 'wan';
      mesh.transport = m.transport || 'gre';
      mesh.psk = m.psk === '********' ? '' : m.psk || '';
      mesh.sites = (m.sites || []).map((s: any) => ({
        name: s.name,
        public_ip: s.public_ip,
        subnetsText: (s.subnets || []).join(', '),
        tunnel_ip: s.tunnel_ip || '',
      }));
    }
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '加载拓扑失败');
  }
}

async function saveMesh() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  saveLoading.value = true;
  try {
    const body = toPayload();
    if (!body.local) throw new Error('请先选择本机站点');
    await api.post('/api/v1/sdwan/mesh', body);
    ElMessage.success('拓扑已保存');
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '保存失败');
  } finally {
    saveLoading.value = false;
  }
}

async function loadPlan() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  planLoading.value = true;
  planError.value = '';
  try {
    const res = await api.get('/api/v1/sdwan/plan');
    if (res.data?.ok === false) {
      plan.value = null;
      planError.value = res.data?.error || '无法生成计划';
      return;
    }
    plan.value = res.data?.plan || null;
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '生成计划失败');
  } finally {
    planLoading.value = false;
  }
}

async function applyMesh() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  applyLoading.value = true;
  try {
    const res = await api.post('/api/v1/sdwan/apply');
    if (res.data?.ok === false) {
      ElMessage.error(res.data?.error || '应用失败');
      return;
    }
    const gre = res.data?.gre || 0;
    const routes = res.data?.routes || 0;
    const ipsec = res.data?.ipsec || 0;
    const skipped = res.data?.skipped || [];
    // A partial mesh is the case where a success toast does the most damage:
    // three sites configured, two tunnels built, everything green. Say what
    // was left out and why, in the same breath as the success.
    if (skipped.length) {
      ElMessage.warning({
        message: `已应用 ${gre} 条 GRE、${routes} 条路由、${ipsec} 条 IPsec；${skipped.length} 个对端被跳过：${skipped.join('；')}`,
        duration: 8000,
        showClose: true,
      });
    } else {
      ElMessage.success(`已应用：GRE ${gre} 条、路由 ${routes} 条、IPsec ${ipsec} 条`);
    }
    await Promise.all([loadGre(), loadIpsec(), loadPlan()]);
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '应用失败');
  } finally {
    applyLoading.value = false;
  }
}

async function loadGre() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  greLoading.value = true;
  try {
    const [defs, st] = await Promise.all([
      api.get('/api/v1/tunnel/gre'),
      api.get('/api/v1/tunnel/gre/status'),
    ]);
    greDefs.value = (defs.data?.tunnels || []).map((t: any) => ({
      name: t.name,
      local: t.local || '',
      remote: t.remote,
      address: t.address || '',
      ttl: t.ttl || 0,
      enabled: !!t.enabled,
    }));
    greStatus.value = st.data?.status || [];
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '加载 GRE 失败');
  } finally {
    greLoading.value = false;
  }
}

function addGre() {
  greDefs.value.push({ name: '', local: '', remote: '', address: '', ttl: 0, enabled: true });
}

async function saveGre() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  greSaveLoading.value = true;
  try {
    // The endpoint takes a bare array. enabled is sent explicitly: the server
    // treats an absent field as enabled, but being explicit here keeps the
    // switch in the table the single source of truth.
    const payload = greDefs.value
      .filter((t: any) => (t.name || '').trim() && (t.remote || '').trim())
      .map((t: any) => ({
        name: t.name.trim(),
        local: (t.local || '').trim(),
        remote: t.remote.trim(),
        address: (t.address || '').trim(),
        ttl: Number(t.ttl) || 0,
        enabled: !!t.enabled,
      }));
    await api.post('/api/v1/tunnel/gre', payload);
    ElMessage.success(`已保存 ${payload.length} 条隧道定义`);
    await loadGre();
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '保存失败');
  } finally {
    greSaveLoading.value = false;
  }
}

async function applyGre() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  greApplyLoading.value = true;
  try {
    const res = await api.post('/api/v1/tunnel/gre/apply');
    const applied = res.data?.applied || 0;
    const disabled = res.data?.disabled || 0;
    if (disabled) {
      ElMessage.warning(`已应用 ${applied} 条，另有 ${disabled} 条停用（链路被拆除）`);
    } else {
      ElMessage.success(`已应用 ${applied} 条隧道`);
    }
    await loadGre();
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '应用失败');
  } finally {
    greApplyLoading.value = false;
  }
}

async function loadIpsec() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  ipsecLoading.value = true;
  try {
    const [conns, sas] = await Promise.all([
      api.get('/api/v1/tunnel/ipsec'),
      api.get('/api/v1/tunnel/ipsec/status'),
    ]);
    // The server returns the PSK as ********. Keeping that literal value in
    // the model is what makes "save without touching the field" preserve the
    // stored secret — the handler recognises the placeholder.
    ipsecDefs.value = (conns.data?.conns || []).map((c: any) => ({
      name: c.name,
      local: c.local,
      remote: c.remote,
      localTsText: (c.local_ts || []).join(', '),
      remoteTsText: (c.remote_ts || []).join(', '),
      psk: c.psk || '',
      enabled: !!c.enabled,
    }));
    ipsecSas.value = sas.data?.raw || sas.data?.error || '';
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '加载 IPsec 失败');
  } finally {
    ipsecLoading.value = false;
  }
}

function addIpsec() {
  ipsecDefs.value.push({
    name: '',
    local: '',
    remote: '',
    localTsText: '',
    remoteTsText: '',
    psk: '',
    enabled: true,
  });
}

async function saveIpsec() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  ipsecSaveLoading.value = true;
  try {
    const payload = ipsecDefs.value
      .filter((c: any) => (c.name || '').trim() && (c.remote || '').trim())
      .map((c: any) => ({
        name: c.name.trim(),
        local: (c.local || '').trim(),
        remote: c.remote.trim(),
        local_ts: String(c.localTsText || '')
          .split(',')
          .map((x) => x.trim())
          .filter(Boolean),
        remote_ts: String(c.remoteTsText || '')
          .split(',')
          .map((x) => x.trim())
          .filter(Boolean),
        psk: c.psk || '********',
        enabled: !!c.enabled,
      }));
    await api.post('/api/v1/tunnel/ipsec', payload);
    ElMessage.success(`已保存 ${payload.length} 条连接定义`);
    await loadIpsec();
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '保存失败');
  } finally {
    ipsecSaveLoading.value = false;
  }
}

async function applyIpsec() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  ipsecApplyLoading.value = true;
  try {
    const res = await api.post('/api/v1/tunnel/ipsec/apply');
    if (res.data?.ok === false) {
      ElMessage.error(res.data?.error || '应用失败');
      return;
    }
    ElMessage.success(`已写入 ${res.data?.conns || 0} 条连接并重新加载 strongSwan`);
    await loadIpsec();
  } catch (e: any) {
    LoadFailed.value = true;
    const d = e?.response?.data;
    showError(e, d?.error || '应用失败');
  } finally {
    ipsecApplyLoading.value = false;
  }
}

onMounted(async () => {
  await loadMesh();
  await Promise.all([loadGre(), loadIpsec()]);
});
</script>

<style scoped>
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.tool-pre {
  margin: 0;
  padding: 10px;
  background: #f6f8fa;
  border-radius: 4px;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 420px;
  overflow: auto;
}
.skip-line {
  font-size: 12px;
  line-height: 1.7;
}
</style>
