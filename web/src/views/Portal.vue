<template>
  <div>
    <!-- 设置卡片 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>上网认证设置</template>
      <el-form inline>
        <el-form-item label="启用">
          <el-switch v-model="cfg.enabled" />
        </el-form-item>
        <el-form-item label="认证方式">
          <el-select v-model="cfg.auth_method" style="width:160px">
            <el-option label="密码认证" value="password" />
            <el-option label="一键通过" value="onepress" />
            <el-option label="短信验证码" value="sms" />
            <el-option label="微信授权" value="wechat" />
            <el-option label="卡密" value="voucher" />
          </el-select>
        </el-form-item>
        <el-form-item label="门户端口">
          <el-input-number v-model="cfg.portal_port" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item label="默认时长(分钟)">
          <el-input-number v-model="cfg.default_minutes" :min="1" />
        </el-form-item>
        <!-- 认证密码：之前后端既没有存储路径、前端也没有输入框，
             选了「密码」认证方式后认证页永远报「未配置认证密码」，
             而管理员根本无从设置。 -->
        <el-form-item label="认证密码">
          <el-input
            v-model="pwForm.password"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="cfg.auth_password_set ? '已设置，留空表示不修改' : '至少 4 位'"
            style="width:220px"
          />
          <el-tag v-if="cfg.auth_password_set" type="success" size="small" style="margin-left:8px">
            已设置
          </el-tag>
          <el-tag v-else type="warning" size="small" style="margin-left:8px">
            未设置
          </el-tag>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="saving" @click="saveConfig">保存设置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- 短信/微信网关配置：url/token/secret 后端只写不回显，留空保存表示不修改，
         只有清除按钮才发空串（后端 pointer 三态）。 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>短信/微信认证网关</span>
          <span>
            <el-tag :type="gw.sms_configured ? 'success' : 'info'" size="small" style="margin-right:8px">
              短信{{ gw.sms_configured ? '已配置' : '未配置' }}
            </el-tag>
            <el-tag :type="gw.wechat_configured ? 'success' : 'info'" size="small">
              微信{{ gw.wechat_configured ? '已配置' : '未配置' }}
            </el-tag>
          </span>
        </div>
      </template>
      <el-form inline>
        <el-form-item label="Webhook URL">
          <el-input v-model="gwForm.sms_webhook_url" placeholder="输入后保存，留空不修改" style="width:260px" />
          <el-button v-if="gw.sms_configured" size="small" type="danger" text :loading="clearing === 'sms_webhook_url'" @click="clearGatewayField('sms_webhook_url', '短信 Webhook URL')">清除</el-button>
        </el-form-item>
        <el-form-item label="Webhook Token">
          <el-input v-model="gwForm.sms_webhook_token" type="password" show-password autocomplete="new-password" :placeholder="gw.sms_token_set ? '已设置，输入覆盖，留空不修改' : '未设置'" style="width:220px" />
          <el-tag v-if="gw.sms_token_set" type="success" size="small" style="margin-left:8px">已设置</el-tag>
          <el-button v-if="gw.sms_token_set" size="small" type="danger" text :loading="clearing === 'sms_webhook_token'" @click="clearGatewayField('sms_webhook_token', 'Webhook Token')">清除</el-button>
        </el-form-item>
        <el-form-item label="短信模板">
          <el-input v-model="gwForm.sms_template" placeholder="portal-auth" style="width:160px" />
        </el-form-item>
        <el-form-item label="微信 AppID">
          <el-input v-model="gwForm.wechat_appid" placeholder="wx 开头应用ID" style="width:200px" />
        </el-form-item>
        <el-form-item label="微信 AppSecret">
          <el-input v-model="gwForm.wechat_appsecret" type="password" show-password autocomplete="new-password" :placeholder="gw.wechat_secret_set ? '已设置，输入覆盖，留空不修改' : '未设置'" style="width:220px" />
          <el-tag v-if="gw.wechat_secret_set" type="success" size="small" style="margin-left:8px">已设置</el-tag>
          <el-button v-if="gw.wechat_secret_set" size="small" type="danger" text :loading="clearing === 'wechat_appsecret'" @click="clearGatewayField('wechat_appsecret', '微信 AppSecret')">清除</el-button>
        </el-form-item>
        <el-form-item label="网关超时(秒)">
          <el-input-number v-model="gwForm.gateway_timeout_sec" :min="0" :max="120" />
          <span style="margin-left:8px; font-size:12px; color:#909399">0=恢复默认5秒</span>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="savingGw" @click="saveGateway">保存网关配置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- 授权表单 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>授权客户端</template>
      <el-form inline>
        <el-form-item label="MAC">
          <el-input v-model="authForm.mac" placeholder="aa:bb:cc:dd:ee:ff" style="width:180px" />
        </el-form-item>
        <el-form-item label="IP">
          <el-input v-model="authForm.ip" placeholder="192.168.1.10" style="width:150px" />
        </el-form-item>
        <el-form-item label="时长(分钟)">
          <el-input-number v-model="authForm.minutes" :min="1" :default-value="cfg.default_minutes" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="authing" @click="authorize">授权</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- Portal 状态 -->
    <el-card shadow="never" style="margin-bottom:16px">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>Portal 状态</span>
          <el-button size="small" :loading="statusLoading" @click="loadPortalStatus">刷新</el-button>
        </div>
      </template>
      <el-alert v-if="statusErr" type="error" :closable="false" show-icon :title="statusErr" style="margin-bottom:12px" />
      <el-descriptions :column="3" border size="small" style="margin-bottom:12px">
        <el-descriptions-item label="在线">{{ portalStatus.online ? '是' : '否' }}</el-descriptions-item>
        <el-descriptions-item label="在线数量">{{ portalStatus.online_count ?? 0 }}</el-descriptions-item>
        <el-descriptions-item label="已认证客户端">{{ (portalStatus.clients || []).length }}</el-descriptions-item>
      </el-descriptions>
      <el-table :data="portalStatus.clients || []" border size="small" style="width:100%" empty-text="暂无在线客户端">
        <el-table-column prop="mac" label="MAC" width="170" />
        <el-table-column prop="ip" label="IP" width="150" />
        <el-table-column label="已授权" width="90">
          <template #default="{ row }">
            <el-tag :type="row.authorized ? 'success' : 'info'">{{ row.authorized ? '是' : '否' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="授权时间">
          <template #default="{ row }">
            {{ row.authorized_at ? new Date(row.authorized_at * 1000).toLocaleString() : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="过期时间">
          <template #default="{ row }">
            {{ row.expires_at ? new Date(row.expires_at * 1000).toLocaleString() : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="操作" width="160">
          <template #default="{ row }">
            <el-button type="warning" size="small" :loading="logoutBusy === row.mac" @click="logoutClient(row)">登出</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div v-if="logoutResult" style="margin-top:8px; font-size:13px; color:#606266">
        上次登出：revoked={{ logoutResult.revoked }}，online={{ logoutResult.online }}，online_count={{ logoutResult.online_count }}
      </div>
    </el-card>

    <!-- 客户端表格 -->
    <el-card shadow="never">
      <template #header>
        <div style="display:flex; justify-content:space-between; align-items:center">
          <span>在线客户端（{{ clients.length }}）</span>
          <el-button size="small" :loading="loading" @click="loadClients">刷新</el-button>
        </div>
      </template>
      <el-table :data="clients" border style="width:100%">
        <el-table-column prop="mac" label="MAC" width="170" />
        <el-table-column prop="ip" label="IP" width="150" />
        <el-table-column label="已授权" width="90">
          <template #default="{ row }">
            <el-tag :type="row.authorized ? 'success' : 'info'">{{ row.authorized ? '是' : '否' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="授权时间">
          <template #default="{ row }">
            {{ row.authorized_at ? new Date(row.authorized_at * 1000).toLocaleString() : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="过期时间">
          <template #default="{ row }">
            {{ row.expires_at ? new Date(row.expires_at * 1000).toLocaleString() : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="操作" width="100">
          <template #default="{ row }">
            <el-button type="danger" size="small" @click="revoke(row)">撤销</el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-divider>nft 输出</el-divider>
      <pre v-if="nftText" class="nft-out">{{ nftText }}</pre>
      <el-empty v-else description="授权后将在此显示下发的 nft 规则" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface PortalClient {
  mac: string;
  ip: string;
  authorized: boolean;
  authorized_at: number;
  expires_at: number;
}

const clients = ref<PortalClient[]>([]);
const loading = ref(false);
const authing = ref(false);
const saving = ref(false);
const nftText = ref('');
const cfg = reactive({
  enabled: false,
  portal_port: 8080,
  default_minutes: 60,
  auth_method: 'password',
  auth_password_set: false,
});
// 密码单独放，不进 cfg：cfg 会被 Object.assign 回填成服务端响应，
// 服务端永远不回明文，混在 cfg 里只会让「已设置」的提示逻辑更难写。
const pwForm = reactive({ password: '' });
const authForm = reactive({ mac: '', ip: '', minutes: 60 });

async function loadClients() {
  loading.value = true;
  try {
    const res = await api.get('/api/v1/portal/clients');
    clients.value = res.data?.clients || [];
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    loading.value = false;
  }
}

async function loadConfig() {
  try {
    const res = await api.get('/api/v1/portal/config');
    Object.assign(cfg, res.data || {});
    applyGatewayEcho(res.data || {});
    authForm.minutes = cfg.default_minutes;
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

async function saveConfig() {
  saving.value = true;
  try {
    // 只有用户真的输入了才带 auth_password：
    // 后端用 *string 区分「没传」(不改密码) 与「传空」(清空密码)，
    // 不输入就传空串会把已设的密码静默抹掉。
    // payload 显式列字段而不是展开 cfg：GET 回显含网关键（sms_template 等），
    // 展开会把它们当普通字段回发，空值等于误发清除。
    const payload: Record<string, unknown> = {
      enabled: cfg.enabled,
      portal_port: cfg.portal_port,
      default_minutes: cfg.default_minutes,
      auth_method: cfg.auth_method,
    };
    if (pwForm.password !== '') {
      payload.auth_password = pwForm.password;
    }
    const res = await api.post('/api/v1/portal/config', payload);
    Object.assign(cfg, res.data || {});
    if (res.data?.auth_password_set) {
      pwForm.password = '';
      cfg.auth_password_set = true;
    }
    if (res.data?.applied === false) {
      // 配置存下来了，但认证页服务没起起来（端口被占之类）。
      // 这种情况下说"设置已保存"会让人以为认证页已经能用了。
      ElMessage.error(`设置已保存，但认证页服务未启动：${res.data?.error || '未知原因'}`);
    } else {
      ElMessage.success(cfg.enabled ? '设置已保存，认证页已启动' : '设置已保存，认证页已关闭');
    }
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    saving.value = false;
  }
}

async function authorize() {
  if (!authForm.mac || !authForm.ip) {
    ElMessage.warning('MAC 和 IP 必填');
    return;
  }
  authing.value = true;
  try {
    const res = await api.post('/api/v1/portal/authorize', {
      mac: authForm.mac,
      ip: authForm.ip,
      minutes: authForm.minutes,
    });
    nftText.value = res.data?.nft || '';
    if (res.data?.applied) {
      ElMessage.success('已授权并下发规则');
    } else {
      ElMessage.warning('已授权，但 nft 下发失败: ' + (res.data?.error || ''));
    }
    await loadClients();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    authing.value = false;
  }
}

async function revoke(row: PortalClient) {
  try {
    await ElMessageBox.confirm(`确认撤销客户端 ${row.mac}?`, '撤销授权', { type: 'warning' });
  } catch {
    return;
  }
  try {
    const res = await api.post('/api/v1/portal/revoke', { mac: row.mac });
    nftText.value = res.data?.nft || '';
    if (res.data?.applied === false) {
      // 授权表里删掉了，但 nft 规则没应用成功——设备现在还能上网。
      // 这种情况下报"已撤销"是在骗人。
      ElMessage.error(`已从列表移除，但防火墙规则没生效：${res.data?.error || '未知原因'}。该设备当前仍可上网，请重试。`);
    } else {
      ElMessage.success(res.data?.revoked ? '已撤销' : '未找到该客户端');
    }
    await loadClients();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

const portalStatus = ref<any>({ online: false, online_count: 0, clients: [] });

// 短信/微信网关配置：gw 为服务端 Redacted 回显（布尔/模板/appid/超时），
// gwForm 为输入值，不回显字段（url/token/secret）默认留空（留空保存等于不修改）。
const gw = reactive({
  sms_configured: false,
  sms_token_set: false,
  sms_template: '',
  wechat_configured: false,
  wechat_appid: '',
  wechat_secret_set: false,
  gateway_timeout_sec: 5,
});
const gwForm = reactive({
  sms_webhook_url: '',
  sms_webhook_token: '',
  sms_template: '',
  wechat_appid: '',
  wechat_appsecret: '',
  gateway_timeout_sec: 5,
});
const savingGw = ref(false);
const clearing = ref('');

function applyGatewayEcho(d: Record<string, any>) {
  gw.sms_configured = !!d.sms_configured;
  gw.sms_token_set = !!d.sms_token_set;
  gw.sms_template = d.sms_template || '';
  gw.wechat_configured = !!d.wechat_configured;
  gw.wechat_appid = d.wechat_appid || '';
  gw.wechat_secret_set = !!d.wechat_secret_set;
  gw.gateway_timeout_sec = typeof d.gateway_timeout_sec === 'number' ? d.gateway_timeout_sec : 5;
  gwForm.sms_template = gw.sms_template;
  gwForm.wechat_appid = gw.wechat_appid;
  gwForm.gateway_timeout_sec = gw.gateway_timeout_sec;
  gwForm.sms_webhook_url = '';
  gwForm.sms_webhook_token = '';
  gwForm.wechat_appsecret = '';
}

// 后端 POST /portal/config 会无条件重写 enabled/portal_port/default_minutes/auth_method，
// 所以网关保存/清除必须把基础配置一并带上，否则只发网关字段会关掉门户或重置端口。
function baseConfigPayload(): Record<string, unknown> {
  return {
    enabled: cfg.enabled,
    portal_port: cfg.portal_port,
    default_minutes: cfg.default_minutes,
    auth_method: cfg.auth_method,
  };
}

async function saveGateway() {
  savingGw.value = true;
  try {
    const payload: Record<string, unknown> = {
      ...baseConfigPayload(),
      sms_template: gwForm.sms_template,
      wechat_appid: gwForm.wechat_appid,
      gateway_timeout_sec: gwForm.gateway_timeout_sec,
    };
    if (gwForm.sms_webhook_url !== '') payload.sms_webhook_url = gwForm.sms_webhook_url;
    if (gwForm.sms_webhook_token !== '') payload.sms_webhook_token = gwForm.sms_webhook_token;
    if (gwForm.wechat_appsecret !== '') payload.wechat_appsecret = gwForm.wechat_appsecret;
    const res = await api.post('/api/v1/portal/config', payload);
    applyGatewayEcho(res.data || {});
    ElMessage.success('网关配置已保存');
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    savingGw.value = false;
  }
}

// 显式清除：唯一会发空串的入口（后端 pointer 三态，空串等于清除）。
async function clearGatewayField(field: 'sms_webhook_url' | 'sms_webhook_token' | 'wechat_appsecret', label: string) {
  try {
    await ElMessageBox.confirm('确认清除' + label + '？清除后认证页将无法再用它发送验证码。', '清除确认', { type: 'warning' });
  } catch {
    return;
  }
  clearing.value = field;
  try {
    const payload: Record<string, unknown> = { ...baseConfigPayload() };
    payload[field] = '';
    const res = await api.post('/api/v1/portal/config', payload);
    applyGatewayEcho(res.data || {});
    ElMessage.success('已清除' + label);
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    clearing.value = '';
  }
}
const statusLoading = ref(false);
const statusErr = ref('');
const logoutBusy = ref('');
const logoutResult = ref<any>(null);

async function loadPortalStatus() {
  statusLoading.value = true;
  statusErr.value = '';
  try {
    const res = await api.get('/api/v1/portal/status');
    portalStatus.value = res.data || { online: false, online_count: 0, clients: [] };
  } catch (e: any) {
    statusErr.value = e?.response?.data?.message || e?.response?.data?.detail || e?.message || '加载 Portal 状态失败';
    ElMessage.error(statusErr.value);
  } finally {
    statusLoading.value = false;
  }
}

async function logoutClient(row: PortalClient) {
  try {
    await ElMessageBox.confirm(`确认登出客户端 ${row.mac}（${row.ip}）？`, '登出确认', { type: 'warning' });
  } catch {
    return;
  }
  logoutBusy.value = row.mac;
  try {
    const res = await api.post('/api/v1/portal/logout', { mac: row.mac });
    logoutResult.value = res.data || null;
    if (res.data?.applied === false) {
      // 内存里登出了，但 nft 放行集合没更新——设备实际还在通。
      ElMessage.error(`已从在线列表移除，但防火墙规则没生效：${res.data?.error || '未知原因'}。该设备当前仍可上网。`);
    } else {
      ElMessage.success(`已登出 ${row.mac}（revoked=${res.data?.revoked ?? 0}）`);
    }
    await loadPortalStatus();
    await loadClients();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e?.response?.data?.detail || e?.message || '登出失败');
  } finally {
    logoutBusy.value = '';
  }
}

onMounted(() => {
  loadConfig();
  loadClients();
  loadPortalStatus();
});
</script>

<style scoped>
.nft-out {
  background: #1e1e1e;
  color: #d4d4d4;
  padding: 12px;
  border-radius: 4px;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 13px;
}
</style>