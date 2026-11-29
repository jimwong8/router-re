<template>
  <div>
    <el-card shadow="never">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>Docker 管理</span>
          <el-button size="small" :loading="loading" @click="load">刷新状态</el-button>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" style="margin-bottom:12px" />

      <el-alert
        v-if="status && !status.installed"
        type="warning"
        show-icon
        :closable="false"
        style="margin-bottom:12px"
        title="未检测到 Docker 引擎"
        description="请先在系统里安装 Docker（Debian：apt-get update && apt-get install -y docker.io），安装后刷新本页。"
      />

      <div v-if="status" class="stat-grid">
        <div class="stat-box">
          <div class="stat-label">Docker 引擎</div>
          <div class="state-line">
            <span :class="['dot', status.installed ? 'ok' : 'bad']"></span>
            <b>{{ status.installed ? '已安装' : '未安装' }}</b>
          </div>
        </div>
        <div class="stat-box">
          <div class="stat-label">服务状态</div>
          <div class="state-line">
            <span :class="['dot', status.active ? 'ok' : 'bad']"></span>
            <b>{{ status.active ? '运行中' : '已停止' }}</b>
          </div>
        </div>
        <div class="stat-box">
          <div class="stat-label">开机自启</div>
          <div class="state-line">
            <span :class="['dot', status.enabled ? 'ok' : 'warn']"></span>
            <b>{{ status.enabled ? '已启用' : '未启用' }}</b>
          </div>
        </div>
        <div class="stat-box">
          <div class="stat-label">Docker Socket</div>
          <div class="state-line">
            <span :class="['dot', status.socket ? 'ok' : 'bad']"></span>
            <b>{{ status.socket ? '存在' : '不存在' }}</b>
          </div>
        </div>
      </div>

      <el-descriptions v-if="status" :column="2" border size="small" style="margin-top:12px">
        <el-descriptions-item label="版本">{{ status.version || '—' }}</el-descriptions-item>
        <el-descriptions-item label="systemd">{{ status.systemd_available ? '可用' : '不可用' }}</el-descriptions-item>
        <el-descriptions-item label="服务单元">{{ status.service_installed ? 'docker.service 已安装' : 'docker.service 未安装' }}</el-descriptions-item>
        <el-descriptions-item label="详情">{{ status.detail || '—' }}</el-descriptions-item>
      </el-descriptions>

      <div style="margin-top:16px; display:flex; align-items:center; gap:12px">
        <el-switch
          :model-value="!!status?.active"
          :disabled="loading || !status?.available"
          active-text="运行中"
          inactive-text="已停止"
          @change="toggle"
        />
        <span style="font-size:13px; color:#606266">
          关闭会执行 systemctl disable docker && systemctl stop docker，所有容器会停止。
        </span>
      </div>
    </el-card>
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

const status = ref<DockerStatus | null>(null);
const loading = ref(false);
const error = ref('');

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  if (d?.message) {
    ElMessage.error(d.detail ? `${d.message}：${d.detail}` : d.message);
  } else {
    ElMessage.error(fallback);
  }
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const res = await api.get('/api/v1/docker');
    status.value = res.data || null;
  } catch (e: any) {
    error.value = e?.response?.data?.message || e?.message || '加载 Docker 状态失败';
    showError(e, '加载 Docker 状态失败');
  } finally {
    loading.value = false;
  }
}

async function toggle(next: boolean) {
  if (!next) {
    try {
      await ElMessageBox.confirm(
        '停止 Docker 会停止所有正在运行的容器，确定继续？',
        '确认停止 Docker',
        { type: 'warning', confirmButtonText: '停止', cancelButtonText: '取消' },
      );
    } catch {
      return;
    }
  }
  loading.value = true;
  try {
    await api.post('/api/v1/docker/service', { enabled: next, confirm: !next });
    ElMessage.success(next ? 'Docker 已启动' : 'Docker 已停止');
    await load();
  } catch (e) {
    showError(e, next ? '启动 Docker 失败' : '停止 Docker 失败');
    await load();
  } finally {
    loading.value = false;
  }
}

onMounted(load);
</script>

<style scoped>
.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.stat-box {
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  padding: 12px;
  background: var(--el-fill-color-blank);
}
.stat-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-bottom: 8px;
}
.state-line {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
}
.dot.ok { background: var(--el-color-success); }
.dot.bad { background: var(--el-color-danger); }
.dot.warn { background: var(--el-color-warning); }
@media (max-width: 900px) {
  .stat-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>