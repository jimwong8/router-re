<template>
  <div>
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>AP 列表</span>
          <el-button size="small" :loading="apsLoading" @click="loadAps">刷新</el-button>
        </div>
      </template>

      <el-table :data="aps" v-loading="apsLoading" size="small" style="width:100%" empty-text="还没有注册的 AP">
        <el-table-column prop="mac" label="MAC" min-width="150" />
        <el-table-column prop="name" label="名称" min-width="120">
          <template #default="{ row }">{{ row.name || '—' }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" min-width="120">
          <template #default="{ row }">{{ row.ip || '—' }}</template>
        </el-table-column>
        <el-table-column prop="model" label="型号" min-width="130">
          <template #default="{ row }">{{ row.model || '—' }}</template>
        </el-table-column>
        <el-table-column label="在线状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.online ? 'success' : 'info'" size="small">{{ row.online ? '在线' : '离线' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="最后心跳" min-width="110">
          <template #default="{ row }">{{ lastSeenText(row.last_seen) }}</template>
        </el-table-column>
      </el-table>

      <div style="margin-top:12px; color:#909399; font-size:12px">
        共 {{ aps.length }} 台 AP。轻量 AC 语义：AP 通过 HTTP 拉取配置（/api/v1/ac/config/{mac}）并心跳上报（/api/v1/ac/heartbeat），不实现厂商私有 AC 协议。
      </div>
    </el-card>

    <el-card shadow="never" style="margin-bottom:16px">
      <template #header><span>注册 AP</span></template>
      <el-form :inline="true" size="small" @submit.prevent>
        <el-form-item label="MAC">
          <el-input v-model="regForm.mac" placeholder="如 aa:bb:cc:dd:ee:ff" style="width:180px" />
        </el-form-item>
        <el-form-item label="名称">
          <el-input v-model="regForm.name" placeholder="如 客厅 AP" style="width:140px" />
        </el-form-item>
        <el-form-item label="IP">
          <el-input v-model="regForm.ip" placeholder="如 192.168.1.30" style="width:150px" />
        </el-form-item>
        <el-form-item label="型号">
          <el-input v-model="regForm.model" placeholder="如 Xiaomi AX3000T" style="width:170px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="regSaving" @click="registerAp">注册</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <template #header><span>SSID 模板（统一下发给所有已注册 AP）</span></template>
      <el-form label-width="110px" size="small" style="max-width:560px" v-loading="tplLoading">
        <el-form-item label="SSID">
          <el-input v-model="tplForm.ssid" placeholder="如 Home-WiFi" style="width:240px" />
        </el-form-item>
        <el-form-item label="频段">
          <el-select v-model="tplForm.band" style="width:160px" placeholder="选择频段">
            <el-option label="2.4GHz" value="2.4g" />
            <el-option label="5GHz" value="5g" />
            <el-option label="6GHz" value="6g" />
          </el-select>
        </el-form-item>
        <el-form-item label="信道">
          <el-input-number v-model="tplForm.channel" :min="0" :max="233" style="width:160px" />
        </el-form-item>
        <el-form-item label="WPA 密码">
          <el-input
            v-model="tplForm.wpa_passphrase"
            type="password"
            show-password
            style="width:240px"
            :placeholder="wpaSet ? '留空则不修改当前密码' : '设置 WPA 密码'"
          />
          <div style="width:100%; margin-top:4px; color:#909399; font-size:12px">
            当前状态：{{ wpaSet ? '已设置密码' : '未设置密码' }}；密码不回显，留空提交表示不修改。
          </div>
        </el-form-item>
        <el-form-item label="隐藏 SSID">
          <el-switch v-model="tplForm.hidden" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="tplSaving" @click="saveTemplate">保存模板</el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  if (d?.message) {
    ElMessage.error(d.detail ? `${d.message}：${d.detail}` : d.message);
  } else {
    ElMessage.error(fallback);
  }
}

interface AcAp {
  mac: string;
  name?: string;
  ip?: string;
  model?: string;
  online: boolean;
  last_seen?: number;
}

interface AcTemplateResp {
  ssid?: string;
  band?: string;
  channel?: number;
  wpa_set?: boolean;
  hidden?: boolean;
}

const aps = ref<AcAp[]>([]);
const apsLoading = ref(false);
const tplLoading = ref(false);
const regSaving = ref(false);
const tplSaving = ref(false);

const wpaSet = computed(() => !!tpl.value.wpa_set);
const tpl = ref<AcTemplateResp>({});

const regForm = reactive({ mac: '', name: '', ip: '', model: '' });
const tplForm = reactive({
  ssid: '',
  band: '',
  channel: 0,
  wpa_passphrase: '',
  hidden: false,
});

// 相对时间显示依赖一个会走的时钟，否则页面开着时"刚刚"永远是旧值
const nowTs = ref(Date.now() / 1000);
let tick: number | undefined;

function lastSeenText(lastSeen?: number): string {
  if (!lastSeen || lastSeen <= 0) return '从未上报';
  const delta = Math.max(0, Math.floor(nowTs.value - lastSeen));
  if (delta < 60) return `${delta} 秒前`;
  if (delta < 3600) return `${Math.floor(delta / 60)} 分钟前`;
  if (delta < 86400) return `${Math.floor(delta / 3600)} 小时前`;
  return `${Math.floor(delta / 86400)} 天前`;
}

async function loadAps() {
  apsLoading.value = true;
  try {
    const res = await api.get('/api/v1/ac/aps');
    const list = res.data?.aps;
    aps.value = Array.isArray(list) ? list : [];
  } catch (e) {
    showError(e, '加载 AP 列表失败');
  } finally {
    apsLoading.value = false;
  }
}

async function loadTemplate() {
  tplLoading.value = true;
  try {
    const res = await api.get('/api/v1/ac/template');
    const d: AcTemplateResp = res.data || {};
    tpl.value = d;
    tplForm.ssid = d.ssid || '';
    tplForm.band = d.band || '';
    tplForm.channel = typeof d.channel === 'number' ? d.channel : 0;
    tplForm.hidden = !!d.hidden;
    // 密码不回显（后端只回 wpa_set），留空=不修改
    tplForm.wpa_passphrase = '';
  } catch (e) {
    showError(e, '加载 SSID 模板失败');
  } finally {
    tplLoading.value = false;
  }
}

async function registerAp() {
  const mac = regForm.mac.trim();
  if (!mac) {
    ElMessage.warning('MAC 必填');
    return;
  }
  regSaving.value = true;
  try {
    await api.post('/api/v1/ac/aps', {
      mac,
      name: regForm.name.trim(),
      ip: regForm.ip.trim(),
      model: regForm.model.trim(),
    });
    ElMessage.success('AP 已注册');
    regForm.mac = '';
    regForm.name = '';
    regForm.ip = '';
    regForm.model = '';
    await loadAps();
  } catch (e) {
    showError(e, '注册 AP 失败');
  } finally {
    regSaving.value = false;
  }
}

async function saveTemplate() {
  tplSaving.value = true;
  try {
    const payload: Record<string, unknown> = {
      ssid: tplForm.ssid.trim(),
      band: tplForm.band,
      channel: tplForm.channel,
      hidden: tplForm.hidden,
    };
    // 留空不修改：不带 wpa_passphrase 字段（后端以字段缺失为"不动"语义）
    const pass = tplForm.wpa_passphrase.trim();
    if (pass) payload.wpa_passphrase = pass;
    await api.post('/api/v1/ac/template', payload);
    ElMessage.success('模板已保存');
    await loadTemplate();
  } catch (e) {
    showError(e, '保存模板失败');
  } finally {
    tplSaving.value = false;
  }
}

function load() {
  loadAps();
  loadTemplate();
}

onMounted(() => {
  load();
  tick = window.setInterval(() => {
    nowTs.value = Date.now() / 1000;
  }, 30000);
});

onUnmounted(() => {
  if (tick !== undefined) window.clearInterval(tick);
});
</script>
