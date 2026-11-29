<template>
  <div>
    <el-card shadow="never" class="service-card">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center; gap:12px">
          <div style="display:flex; align-items:center; gap:10px">
            <span style="font-size:18px; font-weight:600">Docker 管理</span>
            <el-tag :type="status?.active ? 'success' : 'info'" size="small">
              {{ status?.active ? '运行中' : '已停止' }}
            </el-tag>
          </div>
          <div style="display:flex; gap:8px">
            <el-button size="small" :loading="statusLoading" @click="loadStatus">刷新状态</el-button>
            <el-button size="small" :loading="listLoading" @click="loadCurrent">刷新数据</el-button>
          </div>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom:12px" />
      <el-alert
        v-if="status && !status.installed"
        type="warning" show-icon :closable="false" style="margin-bottom:12px"
        title="未检测到 Docker 引擎"
        description="请先安装 Docker（Debian：apt-get update && apt-get install -y docker.io），再刷新本页。"
      />

      <div v-if="status" class="stat-grid">
        <div class="stat-box">
          <div class="stat-label">Docker 引擎</div>
          <div class="state-line"><span :class="['dot', status.installed ? 'ok' : 'bad']"></span><b>{{ status.installed ? '已安装' : '未安装' }}</b></div>
        </div>
        <div class="stat-box">
          <div class="stat-label">服务状态</div>
          <div class="state-line"><span :class="['dot', status.active ? 'ok' : 'bad']"></span><b>{{ status.active ? '运行中' : '已停止' }}</b></div>
        </div>
        <div class="stat-box">
          <div class="stat-label">开机自启</div>
          <div class="state-line"><span :class="['dot', status.enabled ? 'ok' : 'warn']"></span><b>{{ status.enabled ? '已启用' : '未启用' }}</b></div>
        </div>
        <div class="stat-box">
          <div class="stat-label">Docker Socket</div>
          <div class="state-line"><span :class="['dot', status.socket ? 'ok' : 'bad']"></span><b>{{ status.socket ? '可用' : '不可用' }}</b></div>
        </div>
      </div>

      <div style="margin-top:14px; display:flex; align-items:center; gap:12px; flex-wrap:wrap">
        <el-switch
          :model-value="!!status?.active"
          :disabled="statusLoading || !status?.available"
          active-text="运行中" inactive-text="已停止" @change="toggleService"
        />
        <span style="font-size:13px; color:#606266">{{ status?.detail || '正在读取 Docker 状态…' }}</span>
        <span style="font-size:12px; color:#909399; margin-left:auto">{{ status?.version }}</span>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-top:12px">
      <el-tabs v-model="activeTab" @tab-change="loadCurrent">
        <el-tab-pane label="容器" name="containers">
          <div class="toolbar">
            <span class="muted">容器总数 {{ containers.length }}</span>
            <div>
              <el-button size="small" type="primary" @click="createContainerDialog = true">创建容器</el-button>
              <el-button size="small" :loading="listLoading" @click="loadContainers">刷新</el-button>
            </div>
          </div>
          <el-alert v-if="listAvailable === false" :title="listDetail || 'Docker 未运行'" type="warning" :closable="false" style="margin-bottom:10px" />
          <el-table :data="containers" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="names" label="容器" min-width="150" show-overflow-tooltip>
              <template #default="{ row }"><b>{{ row.names?.replace(/^\//, '') || '—' }}</b></template>
            </el-table-column>
            <el-table-column prop="image" label="镜像" min-width="180" show-overflow-tooltip />
            <el-table-column prop="status" label="状态" min-width="150">
              <template #default="{ row }">
                <el-tag :type="row.state === 'running' ? 'success' : row.state === 'paused' ? 'warning' : 'info'" size="small">{{ row.state || row.status || '—' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="ports" label="端口" min-width="190" show-overflow-tooltip />
            <el-table-column prop="created_at" label="创建时间" min-width="160" show-overflow-tooltip />
            <el-table-column label="操作" width="380" fixed="right">
              <template #default="{ row }">
                <el-button v-if="row.state !== 'running'" link type="success" size="small" :loading="busyId === row.id" @click="containerAction(row, 'start')">启动</el-button>
                <el-button v-if="row.state === 'running'" link type="warning" size="small" :loading="busyId === row.id" @click="containerAction(row, 'stop')">停止</el-button>
                <el-button link type="primary" size="small" :loading="busyId === row.id" @click="containerAction(row, 'restart')">重启</el-button>
                <el-button v-if="row.state === 'running'" link type="info" size="small" :loading="busyId === row.id" @click="containerAction(row, 'pause')">暂停</el-button>
                <el-button v-if="row.state === 'paused'" link type="info" size="small" :loading="busyId === row.id" @click="containerAction(row, 'unpause')">恢复</el-button>
                <el-button v-if="row.state === 'running'" link type="danger" size="small" :loading="busyId === row.id" @click="containerAction(row, 'kill')">强杀</el-button>
                <el-button link type="danger" size="small" :loading="busyId === row.id" @click="containerAction(row, 'remove')">删除</el-button>
                <el-button link type="primary" size="small" @click="openDetail(row)">详情</el-button>
                <el-button link type="primary" size="small" @click="openLogs(row)">日志</el-button>
                <el-button link type="primary" size="small" @click="openStats(row)">统计</el-button>
                <el-button link type="warning" size="small" @click="openExec(row)">终端</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="镜像" name="images">
          <div class="toolbar">
            <span class="muted">本地镜像 {{ images.length }}</span>
            <div>
              <el-button size="small" type="primary" @click="pullDialog = true">拉取镜像</el-button>
              <el-button size="small" :loading="listLoading" @click="loadImages">刷新</el-button>
            </div>
          </div>
          <el-alert v-if="listAvailable === false" :title="listDetail || 'Docker 未运行'" type="warning" :closable="false" style="margin-bottom:10px" />
          <el-table :data="images" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="repository" label="仓库" min-width="180" show-overflow-tooltip />
            <el-table-column prop="tag" label="标签" width="130" />
            <el-table-column prop="id" label="镜像 ID" min-width="200" show-overflow-tooltip />
            <el-table-column prop="size" label="大小" width="110" />
            <el-table-column prop="created_at" label="创建时间" min-width="160" show-overflow-tooltip />
            <el-table-column label="操作" width="100" fixed="right">
              <template #default="{ row }">
                <el-button link type="danger" size="small" :loading="busyId === row.id" @click="removeImage(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="网络" name="networks">
          <div class="toolbar">
            <span class="muted">Docker 网络 {{ networks.length }}</span>
            <div>
              <el-button size="small" type="primary" @click="networkDialog = true">创建网络</el-button>
              <el-button size="small" :loading="listLoading" @click="loadNetworks">刷新</el-button>
            </div>
          </div>
          <el-alert v-if="listAvailable === false" :title="listDetail || 'Docker 未运行'" type="warning" :closable="false" style="margin-bottom:10px" />
          <el-table :data="networks" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="name" label="名称" min-width="160" />
            <el-table-column prop="driver" label="驱动" width="130" />
            <el-table-column prop="scope" label="范围" width="110" />
            <el-table-column prop="id" label="网络 ID" min-width="180" show-overflow-tooltip />
            <el-table-column prop="created_at" label="创建时间" min-width="180" show-overflow-tooltip />
            <el-table-column label="操作" width="100" fixed="right">
              <template #default="{ row }">
                <el-button link type="danger" size="small" :disabled="['bridge','host','none'].includes(row.name)" :loading="busyId === row.id" @click="removeNetwork(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="数据卷" name="volumes">
          <div class="toolbar">
            <span class="muted">Docker 卷 {{ volumes.length }}</span>
            <div>
              <el-button size="small" type="primary" @click="createVolumeDialog = true">创建卷</el-button>
              <el-button size="small" :loading="listLoading" @click="loadVolumes">刷新</el-button>
            </div>
          </div>
          <el-alert v-if="listAvailable === false" :title="listDetail || 'Docker 未运行'" type="warning" :closable="false" style="margin-bottom:10px" />
          <el-table :data="volumes" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="name" label="名称" min-width="180" />
            <el-table-column prop="driver" label="驱动" width="120" />
            <el-table-column prop="mountpoint" label="挂载路径" min-width="320" show-overflow-tooltip />
            <el-table-column label="操作" width="100" fixed="right">
              <template #default="{ row }">
                <el-button link type="danger" size="small" :loading="busyId === row.name" @click="removeVolume(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="磁盘占用" name="df">
          <div class="toolbar">
            <span class="muted">Docker 资源磁盘占用</span>
            <el-button size="small" :loading="listLoading" @click="loadDF">刷新</el-button>
          </div>
          <el-alert v-if="listAvailable === false" :title="listDetail || 'Docker 未运行'" type="warning" :closable="false" style="margin-bottom:10px" />
          <el-table :data="diskUsage" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="type" label="资源类型" min-width="180" />
            <el-table-column prop="total_count" label="数量" width="120" />
            <el-table-column prop="active" label="活跃" width="120" />
            <el-table-column prop="size" label="占用" width="130" />
            <el-table-column prop="reclaimable" label="可回收" width="130" />
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="Compose 项目" name="compose">
          <div class="toolbar">
            <span class="muted">已登记项目 {{ composeProjects.length }}（目录白名单：/srv/docker、/opt/docker、/var/lib/docker-projects）</span>
            <div>
              <el-button size="small" type="primary" @click="openComposeEditor()">新建项目</el-button>
              <el-button size="small" :loading="listLoading" @click="loadCompose">刷新</el-button>
            </div>
          </div>
          <el-table :data="composeProjects" v-loading="listLoading" stripe border style="width:100%">
            <el-table-column prop="name" label="项目" min-width="160" />
            <el-table-column label="状态" width="170">
              <template #default="{ row }">
                <el-tag :type="composeStatuses[row.name]?.state === 'running' ? 'success' : composeStatuses[row.name]?.state === 'stopped' ? 'warning' : 'info'" size="small">
                  {{ composeStatuses[row.name]?.state || '加载中' }}
                </el-tag>
                <span class="muted" style="margin-left:6px">{{ composeStatuses[row.name]?.running || 0 }}/{{ composeStatuses[row.name]?.containers || 0 }} 运行</span>
              </template>
            </el-table-column>
            <el-table-column prop="file" label="Compose 文件" min-width="300" show-overflow-tooltip />
            <el-table-column label="操作" width="430" fixed="right">
              <template #default="{ row }">
                <el-button link type="success" size="small" :loading="busyId === row.name" @click="composeAction(row, 'up')">启动</el-button>
                <el-button link type="primary" size="small" :loading="busyId === row.name" @click="composeAction(row, 'restart')">重启</el-button>
                <el-button link type="warning" size="small" :loading="busyId === row.name" @click="composeUpdate(row)">拉取并更新</el-button>
                <el-button link type="info" size="small" :loading="busyId === row.name" @click="composeAction(row, 'stop')">停止</el-button>
                <el-button link type="info" size="small" :loading="busyId === row.name" @click="composeAction(row, 'logs')">日志</el-button>
                <el-button link type="primary" size="small" @click="openComposeEditor(row)">编辑</el-button>
                <el-button link type="danger" size="small" :loading="busyId === row.name" @click="composeAction(row, 'down')">关闭并删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-empty v-if="!listLoading && composeProjects.length === 0" description="白名单目录下暂无 docker-compose.yml" :image-size="80" />
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <el-dialog v-model="pullDialog" title="拉取镜像" width="520px" @close="pullRef = ''">
      <el-form @submit.prevent="pullImage">
        <el-form-item label="镜像引用">
          <el-input v-model="pullRef" placeholder="例如 nginx:latest 或 registry.example.com/app:v1" autofocus />
        </el-form-item>
        <div class="muted">拉取可能耗时较长，请勿重复提交。</div>
      </el-form>
      <template #footer>
        <el-button @click="pullDialog = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!pullRef.trim()" @click="pullImage">开始拉取</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="networkDialog" title="创建 Docker 网络" width="520px" @close="networkForm.name = ''; networkForm.driver = 'bridge'">
      <el-form @submit.prevent="createNetwork">
        <el-form-item label="网络名称"><el-input v-model="networkForm.name" placeholder="例如 app-net" autofocus /></el-form-item>
        <el-form-item label="驱动">
          <el-select v-model="networkForm.driver" style="width:100%">
            <el-option v-for="d in ['bridge','overlay','macvlan','ipvlan']" :key="d" :label="d" :value="d" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="networkDialog = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!networkForm.name.trim()" @click="createNetwork">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="textDialog" :title="textTitle" width="760px">
      <pre class="pre-box">{{ textContent || '暂无输出' }}</pre>
    </el-dialog>

    <el-dialog v-model="logsDialog" title="容器日志" width="900px" @open="loadLogs">
      <div class="toolbar">
        <span class="muted">容器：{{ currentContainer?.names }}</span>
        <el-select v-model="logTail" size="small" style="width:130px" @change="loadLogs">
          <el-option v-for="n in [100,500,1000,2000]" :key="n" :label="`最近 ${n} 行`" :value="n" />
        </el-select>
        <el-button size="small" :loading="busy" @click="loadLogs">刷新</el-button>
      </div>
      <pre class="pre-box logs-box">{{ logsText || '暂无日志' }}</pre>
    </el-dialog>

    <el-dialog v-model="statsDialog" title="容器实时统计" width="680px" @open="loadStats">
      <div class="toolbar">
        <span class="muted">{{ currentContainer?.names }}</span>
        <el-button size="small" :loading="busy" @click="loadStats">刷新采样</el-button>
      </div>
      <el-descriptions :column="2" border>
        <el-descriptions-item label="CPU">{{ statsData?.cpu_perc || '—' }}</el-descriptions-item>
        <el-descriptions-item label="内存">{{ statsData?.mem_usage || '—' }}（{{ statsData?.mem_perc || '—' }}）</el-descriptions-item>
        <el-descriptions-item label="网络 IO">{{ statsData?.net_io || '—' }}</el-descriptions-item>
        <el-descriptions-item label="磁盘 IO">{{ statsData?.block_io || '—' }}</el-descriptions-item>
        <el-descriptions-item label="进程数">{{ statsData?.pids || '—' }}</el-descriptions-item>
        <el-descriptions-item label="容器 ID">{{ currentContainer?.id?.slice(0, 12) || '—' }}</el-descriptions-item>
      </el-descriptions>
    </el-dialog>

    <el-dialog v-model="execDialog" title="容器内诊断" width="760px" @close="execOutput = ''">
      <el-alert type="warning" :closable="false" style="margin-bottom:10px" title="只允许白名单只读命令：ls/ps/df/du/free/cat/head/tail/grep/find/ip/ss/netstat/top/env/printenv/id/whoami；不经过 shell。" />
      <el-input v-model="execCommand" placeholder="例如 ps -ef 或 df -h" @keyup.enter="runExec" />
      <div style="margin-top:10px; display:flex; justify-content:flex-end">
        <el-button type="primary" size="small" :loading="busy" :disabled="!execCommand.trim()" @click="runExec">执行</el-button>
      </div>
      <pre class="pre-box logs-box" style="margin-top:10px">{{ execOutput || '执行后在这里显示输出' }}</pre>
    </el-dialog>
    <el-dialog v-model="composeEditorDialog" :title="composeEditor.create ? '新建 Compose 项目' : `编辑 Compose - ${composeEditor.project}`" width="820px">
      <el-form label-width="90px">
        <el-form-item label="项目名">
          <el-input v-model="composeEditor.project" :disabled="!composeEditor.create" placeholder="my-app" />
        </el-form-item>
        <el-form-item label="目录">
          <span class="muted">{{ composeEditor.file || '/srv/docker/<项目名>/docker-compose.yml（保存时校验）' }}</span>
        </el-form-item>
        <el-form-item label="YAML">
          <el-input v-model="composeEditor.yaml" type="textarea" :rows="16" class="yaml-editor" placeholder="services:
  web:
    image: nginx:alpine" />
        </el-form-item>
      </el-form>
      <el-alert type="info" :closable="false" title="保存前会执行 docker-compose config -q 校验；只允许写入 /srv/docker 与既有白名单项目。" />
      <template #footer>
        <el-button @click="composeEditorDialog = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!composeEditor.project.trim() || !composeEditor.yaml.trim()" @click="saveComposeEditor">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="createContainerDialog" title="创建容器" width="760px" @close="createContainerForm = { name: '', image: 'busybox:latest', command: 'sleep 3600', ports: '', env: '', volumes: '', restart: 'no' }">
      <el-form label-width="100px">
        <el-form-item label="镜像"><el-input v-model="createContainerForm.image" placeholder="busybox:latest" /></el-form-item>
        <el-form-item label="容器名"><el-input v-model="createContainerForm.name" placeholder="可留空自动生成" /></el-form-item>
        <el-form-item label="命令"><el-input v-model="createContainerForm.command" placeholder="sleep 3600" /></el-form-item>
        <el-form-item label="端口映射"><el-input v-model="createContainerForm.ports" placeholder="80:80/tcp, 443:443" /></el-form-item>
        <el-form-item label="环境变量"><el-input v-model="createContainerForm.env" placeholder="KEY=value, FOO=bar" /></el-form-item>
        <el-form-item label="卷映射"><el-input v-model="createContainerForm.volumes" placeholder="/host:/container" /></el-form-item>
        <el-form-item label="重启策略">
          <el-select v-model="createContainerForm.restart" style="width:100%">
            <el-option label="不重启" value="no" />
            <el-option label="always" value="always" />
            <el-option label="unless-stopped" value="unless-stopped" />
            <el-option label="on-failure" value="on-failure" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createContainerDialog = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!createContainerForm.image.trim()" @click="createContainer">创建并启动</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="createVolumeDialog" title="创建数据卷" width="520px" @close="createVolumeForm = { name: '', driver: 'local' }">
      <el-form label-width="90px">
        <el-form-item label="卷名"><el-input v-model="createVolumeForm.name" placeholder="app-data" autofocus /></el-form-item>
        <el-form-item label="驱动">
          <el-select v-model="createVolumeForm.driver" style="width:100%">
            <el-option v-for="d in ['local']" :key="d" :label="d" :value="d" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVolumeDialog = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!createVolumeForm.name.trim()" @click="createVolume">创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface DockerStatus {
  installed: boolean;
  service_installed: boolean;
  systemd_available: boolean;
  active: boolean;
  enabled: boolean;
  socket: boolean;
  version?: string;
  available: boolean;
  detail?: string;
}
interface Container { id: string; image: string; status: string; state: string; names: string; ports?: string; created_at?: string; }
interface Image { id: string; repository: string; tag: string; size: string; created_at?: string; }
interface Network { id: string; name: string; driver: string; scope: string; created_at?: string; }
interface Volume { name: string; driver: string; mountpoint: string; }
interface DiskUsage { type: string; total_count: string; active: string; size: string; reclaimable: string; }
interface ComposeProject { name: string; file: string; }
interface ComposeStatus { project: string; services: number; containers: number; running: number; state: string; file: string; }
interface ContainerStats { cpu_perc: string; mem_usage: string; mem_perc: string; net_io: string; block_io: string; pids: string; }

const status = ref<DockerStatus | null>(null);
const activeTab = ref('containers');
const containers = ref<Container[]>([]);
const images = ref<Image[]>([]);
const networks = ref<Network[]>([]);
const volumes = ref<Volume[]>([]);
const diskUsage = ref<DiskUsage[]>([]);
const listAvailable = ref<boolean | null>(null);
const listDetail = ref('');
const statusLoading = ref(false);
const listLoading = ref(false);
const busy = ref(false);
const busyId = ref('');
const error = ref('');
const pullDialog = ref(false);
const pullRef = ref('');
const networkDialog = ref(false);
const networkForm = ref({ name: '', driver: 'bridge' });
const composeProjects = ref<ComposeProject[]>([]);
const composeStatuses = ref<Record<string, ComposeStatus>>({});
const composeEditorDialog = ref(false);
const composeEditor = ref({ project: '', yaml: '', create: true, file: '' });
const currentContainer = ref<Container | null>(null);
const textDialog = ref(false);
const textTitle = ref('');
const textContent = ref('');
const logsDialog = ref(false);
const logsText = ref('');
const logTail = ref(500);
const statsDialog = ref(false);
const statsData = ref<ContainerStats | null>(null);
const execDialog = ref(false);
const execCommand = ref('');
const execOutput = ref('');
const createContainerDialog = ref(false);
const createContainerForm = ref({ name: '', image: 'busybox:latest', command: 'sleep 3600', ports: '', env: '', volumes: '', restart: 'no' });
const createVolumeDialog = ref(false);
const createVolumeForm = ref({ name: '', driver: 'local' });

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  ElMessage.error(d?.message || e?.message || fallback);
}

async function loadStatus() {
  statusLoading.value = true;
  error.value = '';
  try {
    status.value = (await api.get('/api/v1/docker')).data || null;
  } catch (e: any) {
    error.value = e?.response?.data?.message || e?.message || '加载 Docker 状态失败';
    showError(e, '加载 Docker 状态失败');
  } finally {
    statusLoading.value = false;
  }
}

async function loadCurrent() {
  switch (activeTab.value) {
    case 'containers': await loadContainers(); break;
    case 'images': await loadImages(); break;
    case 'networks': await loadNetworks(); break;
    case 'volumes': await loadVolumes(); break;
    case 'df': await loadDF(); break;
    case 'compose': await loadCompose(); break;
  }
}

async function loadList(path: string, assign: (items: any[]) => void) {
  listLoading.value = true;
  error.value = '';
  try {
    const res = await api.get(path);
    listAvailable.value = !!res.data?.available;
    listDetail.value = res.data?.detail || '';
    assign(res.data?.items || []);
  } catch (e: any) {
    listAvailable.value = false;
    listDetail.value = e?.response?.data?.message || e?.message || '加载 Docker 资源失败';
    showError(e, '加载 Docker 资源失败');
  } finally {
    listLoading.value = false;
  }
}

const loadContainers = () => loadList('/api/v1/docker/containers', x => { containers.value = x; });
const loadImages = () => loadList('/api/v1/docker/images', x => { images.value = x; });
const loadNetworks = () => loadList('/api/v1/docker/networks', x => { networks.value = x; });
const loadVolumes = () => loadList('/api/v1/docker/volumes', x => { volumes.value = x; });
const loadDF = () => loadList('/api/v1/docker/df', x => { diskUsage.value = x; });
async function loadCompose() {
  await loadList('/api/v1/docker/compose/projects', x => { composeProjects.value = x; });
  const entries = await Promise.all(composeProjects.value.map(async p => {
    try {
      const st = (await api.get('/api/v1/docker/compose/status', { params: { project: p.name } })).data;
      return [p.name, st] as const;
    } catch { return [p.name, null] as const; }
  }));
  composeStatuses.value = Object.fromEntries(entries.filter(([, st]) => st));
}

async function toggleService(next: boolean) {
  if (!next) {
    try {
      await ElMessageBox.confirm('停止 Docker 会停止所有正在运行的容器，确定继续？', '确认停止 Docker', {
        type: 'warning', confirmButtonText: '停止', cancelButtonText: '取消',
      });
    } catch { return; }
  }
  statusLoading.value = true;
  try {
    await api.post('/api/v1/docker/service', { enabled: next, confirm: !next });
    ElMessage.success(next ? 'Docker 已启动' : 'Docker 已停止');
    await loadStatus();
    await loadCurrent();
  } catch (e) {
    showError(e, next ? '启动 Docker 失败' : '停止 Docker 失败');
    await loadStatus();
  } finally { statusLoading.value = false; }
}

async function containerAction(row: Container, action: string) {
  const dangerous = ['remove', 'kill'].includes(action);
  if (dangerous) {
    try {
      await ElMessageBox.confirm(
        action === 'remove' ? `确定删除容器 ${row.names}？此操作不可恢复。` : `确定强制终止容器 ${row.names}？`,
        '危险操作确认',
        { type: 'warning', confirmButtonText: '确认', cancelButtonText: '取消' },
      );
    } catch { return; }
  }
  busyId.value = row.id;
  try {
    await api.post(`/api/v1/docker/containers/${encodeURIComponent(row.id)}/action`, { action, confirm: dangerous });
    ElMessage.success('容器操作已执行');
    await loadContainers();
  } catch (e) {
    showError(e, '容器操作失败');
  } finally { busyId.value = ''; }
}


function showText(title: string, content: string) {
  textTitle.value = title;
  textContent.value = content;
  textDialog.value = true;
}

async function openDetail(row: Container) {
  currentContainer.value = row;
  busy.value = true;
  try {
    const d = (await api.get(`/api/v1/docker/containers/${encodeURIComponent(row.id)}/detail`)).data;
    showText(`容器详情 - ${row.names}`, JSON.stringify(d, null, 2));
  } catch (e) {
    showError(e, '加载容器详情失败');
  } finally { busy.value = false; }
}

async function openLogs(row: Container) {
  currentContainer.value = row;
  logsText.value = '';
  logsDialog.value = true;
  await loadLogs();
}

async function loadLogs() {
  if (!currentContainer.value) return;
  busy.value = true;
  try {
    logsText.value = (await api.get(`/api/v1/docker/containers/${encodeURIComponent(currentContainer.value.id)}/logs`, {
      params: { tail: logTail.value },
    })).data?.logs || '';
  } catch (e) {
    showError(e, '加载容器日志失败');
  } finally { busy.value = false; }
}

async function openStats(row: Container) {
  currentContainer.value = row;
  statsData.value = null;
  statsDialog.value = true;
  await loadStats();
}

async function loadStats() {
  if (!currentContainer.value) return;
  busy.value = true;
  try {
    statsData.value = (await api.get(`/api/v1/docker/containers/${encodeURIComponent(currentContainer.value.id)}/stats`)).data;
  } catch (e) {
    showError(e, '加载容器统计失败');
  } finally { busy.value = false; }
}

function openExec(row: Container) {
  currentContainer.value = row;
  execCommand.value = '';
  execOutput.value = '';
  execDialog.value = true;
}

async function runExec() {
  const argv = execCommand.value.trim().split(/\s+/).filter(Boolean);
  if (!currentContainer.value || argv.length === 0) return;
  try {
    await ElMessageBox.confirm('将在容器内执行白名单只读诊断命令，确定继续？', '确认执行', {
      type: 'warning', confirmButtonText: '执行', cancelButtonText: '取消',
    });
  } catch { return; }
  busy.value = true;
  try {
    execOutput.value = (await api.post(`/api/v1/docker/containers/${encodeURIComponent(currentContainer.value.id)}/exec`, {
      argv, confirm: true,
    })).data?.output || '命令执行完成，无输出';
  } catch (e) {
    showError(e, '容器内执行失败');
  } finally { busy.value = false; }
}

async function composeAction(row: ComposeProject, action: string) {
  if (action === 'down') {
    try {
      await ElMessageBox.confirm(`compose down 会停止并删除项目 ${row.name} 的容器，确定继续？`, '危险操作确认', {
        type: 'warning', confirmButtonText: '确认关闭', cancelButtonText: '取消',
      });
    } catch { return; }
  }
  busyId.value = row.name;
  try {
    const res = await api.post('/api/v1/docker/compose/action', { project: row.name, action, confirm: action === 'down' });
    if (action === 'logs') {
      showText(`Compose 日志 - ${row.name}`, res.data?.output || '暂无日志');
    } else {
      ElMessage.success('Compose 操作已执行');
    }
    await loadCompose();
  } catch (e) {
    showError(e, 'Compose 操作失败');
  } finally { busyId.value = ''; }
}

async function composeUpdate(row: ComposeProject) {
  try {
    await ElMessageBox.confirm('将拉取最新镜像并重建项目容器，可能造成短暂中断，确定继续？', '确认更新', {
      type: 'warning', confirmButtonText: '拉取并更新', cancelButtonText: '取消',
    });
  } catch { return; }
  busyId.value = row.name;
  try {
    await api.post('/api/v1/docker/compose/action', { project: row.name, action: 'pull', confirm: false });
    await api.post('/api/v1/docker/compose/action', { project: row.name, action: 'up', confirm: false });
    ElMessage.success('已拉取并更新');
    await loadCompose();
  } catch (e) {
    showError(e, 'Compose 更新失败');
  } finally { busyId.value = ''; }
}

async function openComposeEditor(row?: ComposeProject) {
  if (row) {
    busy.value = true;
    try {
      const d = (await api.get('/api/v1/docker/compose/project', { params: { project: row.name } })).data;
      composeEditor.value = { project: row.name, yaml: d.yaml, create: false, file: d.file };
    } catch (e) {
      showError(e, '读取 Compose 文件失败');
      return;
    } finally { busy.value = false; }
  } else {
    composeEditor.value = {
      project: '', create: true, file: '',
      yaml: 'services:\n  web:\n    image: nginx:alpine\n    restart: unless-stopped\n    ports:\n      - "8080:80"\n',
    };
  }
  composeEditorDialog.value = true;
}

async function saveComposeEditor() {
  const ed = composeEditor.value;
  if (!ed.project.trim() || !ed.yaml.trim()) return;
  try {
    await ElMessageBox.confirm(ed.create ? '将在 /srv/docker 下新建 Compose 项目并校验 YAML，确定继续？' : '将覆盖现有 Compose YAML，确定继续？', '确认保存', {
      type: 'warning', confirmButtonText: '保存', cancelButtonText: '取消',
    });
  } catch { return; }
  busy.value = true;
  try {
    if (ed.create) {
      await api.post('/api/v1/docker/compose/project', { project: ed.project.trim(), yaml: ed.yaml, confirm: true });
    } else {
      await api.put('/api/v1/docker/compose/project', { project: ed.project, yaml: ed.yaml, confirm: true });
    }
    ElMessage.success('Compose 项目已保存');
    composeEditorDialog.value = false;
    await loadCompose();
  } catch (e) {
    showError(e, '保存 Compose 项目失败');
  } finally { busy.value = false; }
}


function splitList(s: string) {
  return s.split(/[,，]/).map(x => x.trim()).filter(Boolean);
}

async function createContainer() {
  const form = createContainerForm.value;
  if (!form.image.trim()) return;
  try {
    await ElMessageBox.confirm('创建容器后会立即运行镜像，确定继续？', '确认创建容器', {
      type: 'warning', confirmButtonText: '创建', cancelButtonText: '取消',
    });
  } catch { return; }
  busy.value = true;
  try {
    const res = await api.post('/api/v1/docker/containers/create', {
      name: form.name.trim(),
      image: form.image.trim(),
      command: form.command.trim(),
      ports: splitList(form.ports),
      env: splitList(form.env),
      volumes: splitList(form.volumes),
      restart: form.restart,
      confirm: true,
    });
    ElMessage.success('容器已创建');
    createContainerDialog.value = false;
    await loadContainers();
    showText('容器创建输出', res.data?.output || '容器创建完成');
  } catch (e) {
    showError(e, '创建容器失败');
  } finally { busy.value = false; }
}

async function createVolume() {
  const form = createVolumeForm.value;
  if (!form.name.trim()) return;
  busy.value = true;
  try {
    const res = await api.post('/api/v1/docker/volumes', { name: form.name.trim(), driver: form.driver, confirm: true });
    ElMessage.success('数据卷已创建');
    createVolumeDialog.value = false;
    await loadVolumes();
    showText('卷创建输出', res.data?.output || '数据卷创建完成');
  } catch (e) {
    showError(e, '创建数据卷失败');
  } finally { busy.value = false; }
}

async function pullImage() {
  const ref = pullRef.value.trim();
  if (!ref) return;
  busy.value = true;
  try {
    await api.post('/api/v1/docker/images/pull', { ref });
    ElMessage.success('镜像拉取完成');
    pullDialog.value = false;
    pullRef.value = '';
    await loadImages();
  } catch (e) {
    showError(e, '镜像拉取失败');
  } finally { busy.value = false; }
}

async function removeImage(row: Image) {
  try {
    await ElMessageBox.confirm(`确定删除镜像 ${row.repository}:${row.tag}？`, '确认删除镜像', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消',
    });
  } catch { return; }
  busyId.value = row.id;
  try {
    await api.post(`/api/v1/docker/images/${encodeURIComponent(row.id)}/remove`, { confirm: true });
    ElMessage.success('镜像已删除');
    await loadImages();
  } catch (e) {
    showError(e, '删除镜像失败');
  } finally { busyId.value = ''; }
}

async function createNetwork() {
  const name = networkForm.value.name.trim();
  if (!name) return;
  busy.value = true;
  try {
    await api.post('/api/v1/docker/networks', { name, driver: networkForm.value.driver });
    ElMessage.success('网络已创建');
    networkDialog.value = false;
    networkForm.value = { name: '', driver: 'bridge' };
    await loadNetworks();
  } catch (e) {
    showError(e, '创建网络失败');
  } finally { busy.value = false; }
}

async function removeNetwork(row: Network) {
  try {
    await ElMessageBox.confirm(`确定删除网络 ${row.name}？`, '确认删除网络', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消',
    });
  } catch { return; }
  busyId.value = row.id;
  try {
    await api.post(`/api/v1/docker/networks/${encodeURIComponent(row.id)}/remove`, { confirm: true });
    ElMessage.success('网络已删除');
    await loadNetworks();
  } catch (e) {
    showError(e, '删除网络失败');
  } finally { busyId.value = ''; }
}

async function removeVolume(row: Volume) {
  try {
    await ElMessageBox.confirm(`删除数据卷 ${row.name} 会丢失其中数据，确定继续？`, '危险操作确认', {
      type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消',
    });
  } catch { return; }
  busyId.value = row.name;
  try {
    await api.post(`/api/v1/docker/volumes/${encodeURIComponent(row.name)}/remove`, { confirm: true });
    ElMessage.success('数据卷已删除');
    await loadVolumes();
  } catch (e) {
    showError(e, '删除数据卷失败');
  } finally { busyId.value = ''; }
}

onMounted(async () => {
  await loadStatus();
  await loadCurrent();
});
</script>

<style scoped>
.service-card { margin-bottom: 0; }
.stat-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.stat-box { border: 1px solid var(--el-border-color-lighter); border-radius: 6px; padding: 12px; background: var(--el-fill-color-blank); }
.stat-label { font-size: 12px; color: var(--el-text-color-secondary); margin-bottom: 8px; }
.state-line { display: flex; align-items: center; gap: 6px; }
.dot { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }
.dot.ok { background: var(--el-color-success); }
.dot.bad { background: var(--el-color-danger); }
.dot.warn { background: var(--el-color-warning); }
.toolbar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; gap: 12px; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.pre-box { max-height: 420px; overflow: auto; background: #0d1117; color: #c9d1d9; border: 1px solid #30363d; border-radius: 6px; padding: 12px; font: 12px/1.55 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; white-space: pre-wrap; word-break: break-word; }
.logs-box { max-height: 56vh; margin-top: 10px; }
.yaml-editor :deep(textarea) { font: 12px/1.55 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
@media (max-width: 900px) { .stat-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>