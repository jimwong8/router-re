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
              <span>GRE 链路</span>
              <el-button size="small" :loading="greLoading" @click="loadGre">刷新</el-button>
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
          <el-empty v-if="!greStatus.length" description="还没有 GRE 隧道，先在「站点拓扑」里应用一次" :image-size="60" />
        </el-card>
      </el-tab-pane>

      <!-- ── IPsec ───────────────────────────────────────────── -->
      <el-tab-pane label="IPsec 隧道" name="ipsec">
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <span>IPsec 连接</span>
              <el-button size="small" :loading="ipsecLoading" @click="loadIpsec">刷新</el-button>
            </div>
          </template>
          <el-table :data="ipsecConns" size="small" border>
            <el-table-column prop="name" label="连接名" width="170" />
            <el-table-column prop="local" label="本端" width="150" />
            <el-table-column prop="remote" label="对端" width="150" />
            <el-table-column label="本端子网">
              <template #default="{ row }">{{ (row.local_ts || []).join(', ') }}</template>
            </el-table-column>
            <el-table-column label="对端子网">
              <template #default="{ row }">{{ (row.remote_ts || []).join(', ') }}</template>
            </el-table-column>
            <el-table-column label="密钥" width="90">
              <template #default="{ row }">
                <el-tag size="small" type="info">{{ row.psk === '********' ? '已配置' : '未设置' }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
          <el-empty v-if="!ipsecConns.length" description="还没有 IPsec 连接" :image-size="60" />
          <el-divider style="margin: 16px 0">协商状态（strongSwan）</el-divider>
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
const greLoading = ref(false);
const ipsecConns = ref<any[]>([]);
const ipsecSas = ref('');
const ipsecLoading = ref(false);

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
    showError(e, '加载拓扑失败');
  }
}

async function saveMesh() {
  saveLoading.value = true;
  try {
    const body = toPayload();
    if (!body.local) throw new Error('请先选择本机站点');
    await api.post('/api/v1/sdwan/mesh', body);
    ElMessage.success('拓扑已保存');
  } catch (e: any) {
    showError(e, '保存失败');
  } finally {
    saveLoading.value = false;
  }
}

async function loadPlan() {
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
    showError(e, '生成计划失败');
  } finally {
    planLoading.value = false;
  }
}

async function applyMesh() {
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
    showError(e, '应用失败');
  } finally {
    applyLoading.value = false;
  }
}

async function loadGre() {
  greLoading.value = true;
  try {
    const res = await api.get('/api/v1/tunnel/gre/status');
    greStatus.value = res.data?.status || [];
  } catch (e: any) {
    showError(e, '加载 GRE 状态失败');
  } finally {
    greLoading.value = false;
  }
}

async function loadIpsec() {
  ipsecLoading.value = true;
  try {
    const [conns, sas] = await Promise.all([
      api.get('/api/v1/tunnel/ipsec'),
      api.get('/api/v1/tunnel/ipsec/status'),
    ]);
    ipsecConns.value = conns.data?.conns || [];
    ipsecSas.value = sas.data?.raw || sas.data?.error || '';
  } catch (e: any) {
    showError(e, '加载 IPsec 状态失败');
  } finally {
    ipsecLoading.value = false;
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
