<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>Mesh 节点管理</span>
          <el-button size="small" @click="loadNodes">刷新</el-button>
        </div>
      </template>

      <el-table :data="nodes" v-loading="nodesLoading" size="small" empty-text="还没有注册的 Mesh 节点">
        <el-table-column prop="mac" label="MAC" min-width="150" />
        <el-table-column prop="name" label="名称" min-width="120">
          <template #default="{ row }">{{ row.name || '—' }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" min-width="120">
          <template #default="{ row }">{{ row.ip || '—' }}</template>
        </el-table-column>
        <el-table-column prop="note" label="备注" min-width="150">
          <template #default="{ row }">{{ row.note || '—' }}</template>
        </el-table-column>
        <el-table-column label="在线状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.online ? 'success' : 'info'" size="small">{{ row.online ? '在线' : '离线' }}</el-tag>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 注册节点卡片 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>注册 Mesh 节点</span></template>
      <el-form :inline="true" size="small" @submit.prevent>
        <el-form-item label="MAC">
          <el-input v-model="regForm.mac" placeholder="如 aa:bb:cc:dd:ee:ff" style="width:180px" />
          <el-button size="small" type="danger" @click="clearMac">清除</el-button>
        </el-form-item>
        <el-form-item label="名称">
          <el-input v-model="regForm.name" placeholder="如 客厅网关" style="width:140px" />
        </el-form-item>
        <el-form-item label="IP">
          <el-input v-model="regForm.ip" placeholder="如 192.168.1.30" style="width:150px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="regSaving" @click="registerNode">注册</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- 状态查询卡片 -->
    <el-card shadow="never">
      <template #header><span>Mesh 状态查询</span></template>
      <el-form :inline="true" size="small">
        <el-form-item label="网卡">
          <el-input v-model="statusIface" placeholder="mesh0" style="width:150px" />
          <el-button size="small" type="primary" @click="queryStatus">查询</el-button>
        </el-form-item>
      </el-form>

      <el-divider></el-divider>

      <template v-if="statusEnabled">
        <p>接口：{{ statusIface }}，启用：是</p>
        <p>邻居数：{{ statusNeighbors.length }}</p>
        <el-table style="margin-top:8px; width:100%" size="tiny">
          <el-table-column prop="mac" label="MAC" min-width="130" />
          <el-table-column prop="signal" label="信号" min-width="80" />
        </el-table>
      </template>

      <template v-else>
        <p style="color:#909399">接口 {{ statusIface }}：{{ statusDetail || '未能探测到 mesh 状态' }}</p>
      </template>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed } from 'vue'
import { ElMessage } from 'element-plus'
import api from '../api'

interface MeshNode {
  mac: string
  name?: string
  ip?: string
  note?: string
  online?: boolean
}

interface StatusResp {
  iface: string
  enabled: boolean
  detail?: string
  neighbors?: Array<{ mac: string; signal?: number }>
}

const nodes = ref<MeshNode[]>([])
const nodesLoading = ref(false)

const regForm = reactive({ mac: '', name: '', ip: '' })
const regSaving = ref(false)

// 状态查询相关
const statusIface = ref('mesh0')
const statusEnabled = ref(false)
const statusDetail = ref<string | null>(null)
const statusNeighbors = ref<Array<{ mac: string; signal?: number }>>([])

function clearMac() {
  regForm.mac = ''
}

// 加载节点列表
async function loadNodes() {
  nodesLoading.value = true
  try {
    const res = await api.get('/api/v1/mesh/nodes')
    const list = res.data?.nodes
    nodes.value = Array.isArray(list) ? list : []
  } catch (e) {
    ElMessage.error((e as any)?.response?.data?.message || '加载 Mesh 节点列表失败')
  } finally {
    nodesLoading.value = false
  }
}

// 注册节点
async function registerNode() {
  const mac = regForm.mac.trim()
  if (!mac) {
    ElMessage.warning('MAC 必填')
    return
  }
  // MAC 格式简单校验：必须包含冒号或短横线
  if (!/^[0-9a-fA-F:.-]+$/.test(mac)) {
    ElMessage.warning('MAC 格式不正确，应为 xx:xx:xx:xx:xx:xx 或 xx-xx-xx-xx-xx-xx')
    return
  }
  regSaving.value = true
  try {
    await api.post('/api/v1/mesh/nodes', {
      mac,
      name: regForm.name.trim(),
      ip: regForm.ip.trim(),
    })
    ElMessage.success('Mesh 节点已注册')
    regForm.mac = ''
    regForm.name = ''
    regForm.ip = ''
    await loadNodes()
  } catch (e) {
    ElMessage.error((e as any)?.response?.data?.message || '注册 Mesh 节点失败')
  } finally {
    regSaving.value = false
  }
}

// 查询状态
async function queryStatus() {
  const iface = statusIface.value.trim() || 'mesh0'
  statusIface.value = iface
  statusEnabled.value = false
  statusDetail.value = null
  statusNeighbors.value = []
  try {
    const res = await api.get('/api/v1/mesh/status', { params: { iface } })
    const d: StatusResp = res.data || {}
    statusEnabled.value = !!d.enabled
    if (d.detail) {
      statusDetail.value = d.detail
    }
    if (d.neighbors) {
      statusNeighbors.value = d.neighbors
    }
    if (d.iface) {
      statusIface.value = d.iface
    }
  } catch (e) {
    ElMessage.error((e as any)?.response?.data?.message || '查询 Mesh 状态失败')
    statusDetail.value = '查询失败'
  }
}
</script>

<style scoped>
/deep/ .el-tag {
  margin-right: 4px;
}
</style>