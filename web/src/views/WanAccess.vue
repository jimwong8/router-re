<template>
  <div>
    <!-- 实时状态放在最上面：拨号这类事，用户第一眼要的是"通没通" -->
    <el-card shadow="never">
      <template #header>
        <div style="display:flex;align-items:center;justify-content:space-between">
          <span>WAN 接入状态</span>
          <el-button size="small" :loading="loading" @click="load">刷新</el-button>
        </div>
      </template>

      <el-descriptions :column="3" border>
        <el-descriptions-item label="接口">{{ cfg.iface || '-' }}</el-descriptions-item>
        <el-descriptions-item label="接入方式">
          <el-tag :type="cfg.type === 'pppoe' ? 'primary' : 'info'">{{ typeLabel(cfg.type) }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="连接状态">
          <el-tag :type="status.running ? 'success' : 'danger'">
            {{ status.running ? '拨号中/已连接' : '未连接' }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="本端地址">{{ status.ip || '—' }}</el-descriptions-item>
        <el-descriptions-item label="对端地址">{{ status.peer || '—' }}</el-descriptions-item>
        <el-descriptions-item label="运行时长">{{ uptimeText }}</el-descriptions-item>
        <el-descriptions-item label="默认路由">
          <el-tag :type="status.default_route ? 'success' : 'warning'" size="small">
            {{ status.default_route ? '走本线路' : '不在本线路' }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="运营商 DNS" :span="2">
          {{ status.dns?.length ? status.dns.join('  ') : '—' }}
        </el-descriptions-item>
      </el-descriptions>
      <el-alert v-if="status.note" :title="status.note" type="info" show-icon :closable="false" style="margin-top:10px" />
    </el-card>

    <!-- 配置 -->
    <el-card shadow="never" style="margin-top:16px">
      <template #header>接入配置</template>
      <el-form label-width="130px" @submit.prevent>
        <el-form-item label="WAN 接口">
          <el-select v-model="cfg.iface" style="width:220px" @change="load">
            <el-option v-for="i in ifaces" :key="i.name" :label="`${i.name}（${i.state}）`" :value="i.name" />
          </el-select>
        </el-form-item>

        <el-form-item label="接入方式">
          <el-radio-group v-model="cfg.type">
            <el-radio-button value="pppoe">PPPoE 拨号</el-radio-button>
            <el-radio-button value="dhcp">DHCP 自动获取</el-radio-button>
            <el-radio-button value="static">静态地址</el-radio-button>
          </el-radio-group>
        </el-form-item>

        <template v-if="cfg.type === 'pppoe'">
          <el-form-item label="宽带账号">
            <el-input v-model="pppoe.username" placeholder="运营商给的账号" style="width:280px" autocomplete="off" />
          </el-form-item>
          <el-form-item label="宽带密码">
            <el-input
              v-model="pppoe.password"
              type="password"
              show-password
              placeholder="留 *** 表示沿用已保存的密码"
              style="width:280px"
              autocomplete="new-password"
            />
          </el-form-item>
          <el-form-item label="服务名">
            <el-input v-model="pppoe.service" placeholder="留空表示接受任意接入服务器" style="width:280px" />
          </el-form-item>
          <el-form-item label="MTU">
            <el-input-number v-model="cfg.mtu" :min="576" :max="1500" :step="4" />
            <span class="hint" style="margin-left:8px">PPPoE 默认 1492（1500 减去 8 字节 PPPoE 头）</span>
          </el-form-item>
        </template>

        <template v-else-if="cfg.type === 'static'">
          <el-form-item label="IP 地址">
            <el-input v-model="staticCfg.address" placeholder="192.168.1.2" style="width:220px" />
          </el-form-item>
          <el-form-item label="子网掩码">
            <el-input v-model="staticCfg.netmask" placeholder="255.255.255.0" style="width:220px" />
          </el-form-item>
          <el-form-item label="网关">
            <el-input v-model="staticCfg.gateway" placeholder="192.168.1.1" style="width:220px" />
          </el-form-item>
          <el-form-item label="DNS">
            <el-input v-model="dnsStr" placeholder="多个用逗号分隔" style="width:280px" />
          </el-form-item>
        </template>

        <template v-else>
          <el-alert
            title="DHCP：配置会记录为选择，实际获取地址由系统的网络管理负责，界面不直接改动 /etc/network/interfaces"
            type="info"
            show-icon
            :closable="false"
            style="margin-bottom:14px"
          />
        </template>

        <el-form-item>
          <el-button :loading="previewing" @click="doPreview">预览配置</el-button>
          <el-button type="primary" :loading="saving" @click="doSave">保存配置</el-button>
          <template v-if="cfg.type === 'pppoe'">
            <el-button type="success" :loading="dialing" @click="doDial('up')">拨号</el-button>
            <el-button type="warning" :disabled="!status.running" :loading="dialing" @click="doDial('down')">断开</el-button>
          </template>
        </el-form-item>
      </el-form>

      <el-alert v-if="saveDetail" :title="saveDetail" type="success" show-icon :closable="false" />
      <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" />
    </el-card>

    <!-- 预览 -->
    <el-card v-if="preview" shadow="never" style="margin-top:16px">
      <template #header>将要写入的内容（未落盘）</template>
      <div v-if="preview.peers_path" class="hint" style="margin-bottom:6px">{{ preview.peers_path }}</div>
      <pre v-if="preview.peers_content" class="cmd-output">{{ preview.peers_content }}</pre>
      <div v-if="preview.chap_path" class="hint" style="margin:10px 0 6px">{{ preview.chap_path }}</div>
      <pre v-if="preview.chap_line" class="cmd-output">{{ preview.chap_line }}</pre>
      <pre v-if="preview.interfaces_stanza" class="cmd-output">{{ preview.interfaces_stanza }}</pre>
    </el-card>

    <!-- 日志 -->
    <el-card shadow="never" style="margin-top:16px">
      <template #header>
        <div style="display:flex;align-items:center;justify-content:space-between">
          <span>拨号日志</span>
          <el-button size="small" :loading="loadingLog" @click="loadLog">拉取</el-button>
        </div>
      </template>
      <div v-if="logSource" class="hint" style="margin-bottom:6px">来源：{{ logSource }}</div>
      <pre v-if="logText" class="cmd-output" style="max-height:420px;overflow:auto">{{ logText }}</pre>
      <el-empty v-else description="暂无日志（拨一次号后再看，或该接口从未拨过）" :image-size="60" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

type WanType = 'pppoe' | 'dhcp' | 'static';

interface IfaceItem { name: string; state: string }

const loading = ref(false);
const previewing = ref(false);
const saving = ref(false);
const dialing = ref(false);
const loadingLog = ref(false);

const ifaces = ref<IfaceItem[]>([]);
const errorMsg = ref('');
const saveDetail = ref('');
const preview = ref<any>(null);
const logText = ref('');
const logSource = ref('');

const cfg = reactive<{ iface: string; type: WanType; mtu: number }>({
  iface: 'net1',
  type: 'pppoe',
  mtu: 1492,
});
const pppoe = reactive({ username: '', password: '', service: '' });
const staticCfg = reactive({ address: '', netmask: '', gateway: '' });
const dnsStr = ref('');

const status = reactive<any>({
  running: false, ip: '', peer: '', uptime_sec: 0, dns: [], default_route: false, note: '',
});

const typeLabel = (t: string) =>
  t === 'pppoe' ? 'PPPoE 拨号' : t === 'static' ? '静态地址' : 'DHCP';

const uptimeText = computed(() => {
  const s = status.uptime_sec || 0;
  if (!s) return '—';
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  return h > 0 ? `${h} 小时 ${m} 分` : m > 0 ? `${m} 分 ${sec} 秒` : `${sec} 秒`;
});

function clearNotices() {
  errorMsg.value = '';
  saveDetail.value = '';
}

async function loadIfaces() {
  try {
    const { data } = await api.get('/api/v1/interfaces');
    ifaces.value = (data.interfaces || []).map((i: any) => ({ name: i.name, state: i.state || '' }));
  } catch {
    ifaces.value = [];
  }
}

async function load() {
  loading.value = true;
  clearNotices();
  try {
    const { data } = await api.get('/api/v1/wan/access', { params: { iface: cfg.iface } });
    const sp = data.spec || {};
    cfg.type = (sp.type || 'dhcp') as WanType;
    cfg.mtu = sp.mtu || 1492;
    if (sp.pppoe) {
      pppoe.username = sp.pppoe.username || '';
      // 密码永远是 ***：后端不下发明文，这里也不保留上一次的输入
      pppoe.password = '';
      pppoe.service = sp.pppoe.service || '';
    }
    if (sp.static) {
      staticCfg.address = sp.static.address || '';
      staticCfg.netmask = sp.static.netmask || '';
      staticCfg.gateway = sp.static.gateway || '';
      dnsStr.value = (sp.static.dns || []).join(', ');
    }
    Object.assign(status, data.status || {});
    if (data.note) status.note = data.note;
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.message || e.message;
  } finally {
    loading.value = false;
  }
}

function buildSpec() {
  const spec: any = { iface: cfg.iface, type: cfg.type, mtu: cfg.mtu };
  if (cfg.type === 'pppoe') {
    spec.pppoe = {
      username: pppoe.username,
      // 空密码不在前端编造，交给后端报错：宁可失败也不要悄悄用旧密码
      password: pppoe.password || '***',
      service: pppoe.service,
    };
  }
  if (cfg.type === 'static') {
    spec.static = {
      address: staticCfg.address,
      netmask: staticCfg.netmask,
      gateway: staticCfg.gateway,
      dns: dnsStr.value.split(/[,\s]+/).filter(Boolean),
    };
  }
  return spec;
}

async function doPreview() {
  previewing.value = true;
  clearNotices();
  try {
    const { data } = await api.post('/api/v1/wan/access/preview', buildSpec());
    preview.value = data;
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.message || e.message;
  } finally {
    previewing.value = false;
  }
}

async function doSave() {
  saving.value = true;
  clearNotices();
  try {
    const { data } = await api.post('/api/v1/wan/access', buildSpec());
    saveDetail.value = data.detail || '已保存';
    preview.value = null;
    await load();
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.message || e.message;
  } finally {
    saving.value = false;
  }
}

async function doDial(action: 'up' | 'down') {
  if (action === 'up') {
    try {
      await ElMessageBox.confirm(
        `将用 ${cfg.iface} 发起 PPPoE 拨号。如果这台设备目前正靠这条线远程管理，` +
          '拨号成功会改默认路由，连接可能中断；拨不上则不影响现有网络。',
        '确认拨号',
        { confirmButtonText: '拨号', cancelButtonText: '取消', type: 'warning' },
      );
    } catch {
      return;
    }
  }
  dialing.value = true;
  clearNotices();
  try {
    await api.post('/api/v1/wan/dial', { iface: cfg.iface, action });
    ElMessage.success(action === 'up' ? '已下发拨号，请等几秒后刷新' : '已下发断开');
    // pppd 协商要几秒，立刻查是查不出结果的
    setTimeout(load, 3000);
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.message || e.message;
  } finally {
    dialing.value = false;
  }
}

async function loadLog() {
  loadingLog.value = true;
  try {
    const { data } = await api.get('/api/v1/wan/access/log', { params: { iface: cfg.iface, lines: 120 } });
    logText.value = data.log || '';
    logSource.value = data.source === 'none' ? '（没找到 pppd 日志）' : data.source;
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.message || e.message;
  } finally {
    loadingLog.value = false;
  }
}

onMounted(async () => {
  await loadIfaces();
  await load();
});
</script>
