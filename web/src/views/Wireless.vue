<template>
  <div>
    <el-card shadow="never" class="section">
      <template #header>本机无线（AP 模式）— SSID 配置</template>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
        title="仅配置本机无线网卡。本系统不做 AC 控制器（不管理远程 AP）。"
      />

      <el-form inline @submit.prevent="addSSID">
        <el-form-item label="名称">
          <el-input v-model="newSSID.name" placeholder="SSID 名称" />
        </el-form-item>
        <el-form-item label="安全">
          <el-select v-model="newSSID.security" style="width: 120px;">
            <el-option label="wpa2" value="wpa2" />
            <el-option label="wpa3" value="wpa3" />
            <el-option label="open" value="open" />
          </el-select>
        </el-form-item>
        <el-form-item label="密码">
          <el-input v-model="newSSID.password" placeholder="密码（open 时可空）" />
        </el-form-item>
        <el-form-item label="VLAN">
          <el-input-number v-model="newSSID.vlan" :min="1" :max="4094" />
        </el-form-item>
        <el-form-item label="频段">
          <el-select v-model="newSSID.band" style="width: 140px;">
            <el-option label="2.4GHz" value="2.4g" />
            <el-option label="5GHz" value="5g" />
            <el-option label="6GHz" value="6g" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="addSSID">添加</el-button>
        </el-form-item>
      </el-form>

      <el-table :data="ssids" border style="width: 100%; margin-top: 12px;">
        <el-table-column prop="name" label="SSID" />
        <el-table-column prop="security" label="安全" width="100" />
        <el-table-column prop="vlan" label="VLAN" width="80" />
        <el-table-column prop="band" label="频段" width="100">
          <template #default="{ row }">
            {{ row.band || '2.4g' }}
          </template>
        </el-table-column>
        <el-table-column prop="enabled" label="启用" width="80">
          <template #default="{ row }">
            <el-switch v-model="row.enabled" size="small" />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="110">
          <template #default="{ row }">
            <el-button type="danger" size="small" @click="removeSSID(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-button type="primary" style="margin-top: 12px" :loading="submitting" @click="submitSSIDs">提交</el-button>

      <el-divider v-if="hostapdText || wpaText">渲染配置</el-divider>
      <div v-if="hostapdText || wpaText" style="display:flex; gap: 12px; margin-top:8px;">
        <div v-if="hostapdText" style="flex:1;">
          <strong>hostapd.conf</strong>
          <pre class="cmd-output">{{ hostapdText }}</pre>
        </div>
        <div v-if="wpaText" style="flex:1;">
          <strong>wpa_supplicant.conf</strong>
          <pre class="cmd-output">{{ wpaText }}</pre>
        </div>
      </div>
    </el-card>

    <el-card shadow="never" class="section">
      <template #header>信道扫描（周边 AP）</template>
      <el-form inline @submit.prevent="runScan">
        <el-form-item label="接口">
          <el-input v-model="scanIface" placeholder="如 wlan0" style="width:160px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="scanning" @click="runScan">扫描周边 AP</el-button>
        </el-form-item>
      </el-form>

      <el-alert
        v-if="scanError"
        type="error"
        :closable="false"
        show-icon
        :title="scanError"
      />

      <el-table
        v-if="scanDone && !scanError"
        :data="scanAps"
        border
        size="small"
        style="width: 100%;"
        empty-text="未扫描到任何 AP"
      >
        <el-table-column prop="ssid" label="SSID" min-width="160">
          <template #default="{ row }">{{ row.ssid || '(隐藏/空 SSID)' }}</template>
        </el-table-column>
        <el-table-column prop="bssid" label="BSSID" min-width="160" />
        <el-table-column prop="channel" label="信道" width="80" />
        <el-table-column label="信号" width="110">
          <template #default="{ row }">{{ row.signal }} dBm</template>
        </el-table-column>
        <el-table-column prop="encryption" label="加密" width="110" />
        <el-table-column label="快速漫游 (FT)" min-width="130">
          <template #default="{ row }">
            <el-tag v-if="row.ft_enabled" type="success" size="small">
              支持{{ row.mobility_domain ? ' · MD ' + row.mobility_domain : '' }}
            </el-tag>
            <span v-else style="color:#909399">—</span>
          </template>
        </el-table-column>
      </el-table>
      <div v-if="scanDone && !scanError" style="margin-top: 8px; color:#909399; font-size:12px">
        共 {{ scanAps.length }} 个 AP，按信号强度降序（后端排序）。
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

const ssids = ref<any[]>([]);
const submitting = ref(false);
const hostapdText = ref('');
const wpaText = ref('');

// 信道扫描
const scanIface = ref('wlan0');
const scanning = ref(false);
const scanAps = ref<any[]>([]);
const scanDone = ref(false);
const scanError = ref('');

const newSSID = ref({ name: '', security: 'wpa2', password: '', vlan: 10, enabled: true, band: '2.4g' });

function loadSSIDs() {
  api.get('/api/v1/wireless/ssids').then((res) => {
    ssids.value = res.data?.ssids || [];
  }).catch((e: any) => ElMessage.error(e?.response?.data?.message || e.message));
}

// 默认接口：从系统接口列表里挑第一个无线命名（wl*），拿不到就保持 wlan0
async function pickDefaultIface() {
  try {
    const res = await api.get('/api/v1/interfaces');
    const list = Array.isArray(res.data?.interfaces) ? res.data.interfaces : [];
    const wl = list.find((it: any) => typeof it?.name === 'string' && /^wl/.test(it.name));
    if (wl) scanIface.value = wl.name;
  } catch {
    // 接口列表不可用时不打扰用户，保留 wlan0 默认值
  }
}

async function runScan() {
  const iface = scanIface.value.trim();
  if (!iface) {
    ElMessage.warning('请输入接口名');
    return;
  }
  scanning.value = true;
  scanError.value = '';
  try {
    const res = await api.get('/api/v1/wireless/scan', { params: { iface } });
    const aps = res.data?.aps;
    // 后端已按信号强度降序排序，直接使用
    scanAps.value = Array.isArray(aps) ? aps : [];
    scanDone.value = true;
  } catch (e: any) {
    // 失败不伪造空表：清结果、亮错误条，展示后端 message(+detail)
    scanDone.value = false;
    scanAps.value = [];
    const d = e?.response?.data;
    // message 与 detail 有时是同一句（如 503「请安装 iw 工具」），
    // 直接拼会出现「请安装 iw 工具：请安装 iw 工具」。相同就只显示一次；
    // detail 只是复述 message 的前缀时也只显示更完整的 detail。
    const msg = String(d?.message || '');
    const detail = String(d?.detail || '');
    if (detail && msg) {
      scanError.value = detail.includes(msg) ? detail : `${msg}：${detail}`;
    } else {
      scanError.value = detail || msg || (e?.message || '扫描失败');
    }
  } finally {
    scanning.value = false;
  }
}

function addSSID() {
  if (!newSSID.value.name) {
    ElMessage.warning('SSID 名称必填');
    return;
  }
  ssids.value.push({ ...newSSID.value });
  newSSID.value = { name: '', security: 'wpa2', password: '', vlan: 10, enabled: true, band: '2.4g' };
}

function removeSSID(row: any) {
  ssids.value = ssids.value.filter((s) => s !== row);
}

async function submitSSIDs() {
  submitting.value = true;
  try {
    const res = await api.post('/api/v1/wireless/ssids', {
      ssids: ssids.value.map((s) => ({
        name: s.name,
        security: s.security,
        password: s.password,
        vlan: s.vlan,
        enabled: s.enabled,
        band: s.band,
      })),
    });
    hostapdText.value = res.data?.hostapd || res.data?.hostapd_conf || '';
    wpaText.value = res.data?.wpa_supplicant || res.data?.wpa_conf || '';
    if (Array.isArray(res.data?.ssids)) {
      ssids.value = res.data.ssids;
    }
    await loadSSIDs();
    ElMessage.success('已提交');
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    submitting.value = false;
  }
}

onMounted(() => {
  loadSSIDs();
  pickDefaultIface();
});
</script>

<style scoped>
.section { margin-bottom: 16px; }
.cmd-output {
  background: #1e1e1e; color: #d4d4d4; padding: 12px;
  border-radius: 4px; white-space: pre-wrap; word-break: break-all; font-size: 13px;
}
</style>
