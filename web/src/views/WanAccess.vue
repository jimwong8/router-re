<template>
  <div>
    <el-alert
      v-if="failMsg"
      :title="failMsg"
      type="error"
      show-icon
      :closable="true"
      @close="failMsg = ''"
      style="margin-bottom: 12px"
    />
  </div>
  <div class="wan-page">
    <!-- 汇总条：一眼看出几条线路、几条通、谁在出口 -->
    <div class="summary-bar">
      <div
        v-for="f in filters"
        :key="f.key"
        class="filter-chip"
        :class="{ active: filter === f.key }"
        @click="filter = f.key"
      >
        <span class="chip-dot" :class="f.dot" />
        <span>{{ f.label }}</span>
        <span class="chip-count">{{ f.count }}</span>
      </div>

      <div class="summary-right">
        <span class="metric">
          <span class="metric-label">在线</span>
          <span class="metric-value">{{ summary.connected }}/{{ summary.total }}</span>
        </span>
        <el-button size="small" :loading="loading" @click="loadList">刷新</el-button>
      </div>
    </div>

    <!-- 线路表：列全平铺，不藏信息 -->
    <el-table
      v-loading="loading"
      :data="visibleRows"
      class="wan-table"
      size="small"
      :row-class-name="rowClass"
      empty-text="没有匹配的接口"
    >
      <el-table-column prop="iface" label="接口" width="110">
        <template #default="{ row }">
          <span class="iface-name">{{ row.iface }}</span>
        </template>
      </el-table-column>

      <el-table-column label="接入方式" width="130">
        <template #default="{ row }">
          <span :class="['type-tag', row.type]">{{ typeLabel(row.type) }}</span>
        </template>
      </el-table-column>

      <el-table-column label="启用" width="76">
        <template #default="{ row }">
          <!-- 停用的线路不拨号，但配置保留。开关直接保存：保存后才算数，
               拖动本身不改任何东西（见 toggleEnabled）。 -->
          <el-switch
            :model-value="row.enabled !== false"
            :loading="toggling === row.iface"
            size="small"
            @change="(v: any) => toggleEnabled(row, v === true)"
          />
        </template>
      </el-table-column>

      <el-table-column label="状态" width="130">
        <template #default="{ row }">
          <span v-if="row.enabled === false" class="status off" title="线路已停用：配置保留，不会拨号">
            <span class="dot" />
            已停用
          </span>
          <span v-else class="status" :class="row.status && row.status.running ? 'on' : 'off'">
            <span class="dot" />
            {{ row.status && row.status.running ? '已连接' : '未连接' }}
          </span>
        </template>
      </el-table-column>

      <!-- 数据来自「监控中心 → 链路检测」，这里只按接口汇总。
           没配过目标就显示"未配置"，不给一个没有依据的绿点。 -->
      <el-table-column label="链路检测" width="136">
        <template #default="{ row }">
          <template v-if="row.link">
            <span v-if="row.link.ok" class="status on" :title="linkTitle(row.link)">
              <span class="dot" />
              正常 {{ row.link.up }}/{{ row.link.total }}
            </span>
            <span v-else class="status off" :title="linkTitle(row.link)">
              <span class="dot" />
              全部失败 {{ row.link.total }}
            </span>
          </template>
          <span v-else class="muted">未配置</span>
        </template>
      </el-table-column>

      <el-table-column label="本端地址" min-width="150">
        <template #default="{ row }">
          <span class="mono">{{ view(row).ip || '—' }}</span>
        </template>
      </el-table-column>

      <el-table-column label="对端地址" width="140">
        <template #default="{ row }">
          <!-- 非 PPPoE 线路的「对端」是默认网关（DHCP）或配置的网关（静态），
               之前这里写死看 status.peer（只有 pppd 会给），所以恒为 —。 -->
          <span class="mono">{{ view(row).gateway || '—' }}</span>
        </template>
      </el-table-column>

      <el-table-column label="运营商 DNS" min-width="180">
        <template #default="{ row }">
          <span class="mono dim">{{ (view(row).dns || []).join('  ') || '—' }}</span>
        </template>
      </el-table-column>

      <el-table-column label="在线时长" width="110">
        <template #default="{ row }">
          <span class="dim" :title="view(row).note || ''">{{ uptime(view(row).uptime_sec) }}</span>
        </template>
      </el-table-column>

      <el-table-column label="默认路由" width="100">
        <template #default="{ row }">
          <span v-if="view(row).default_route" class="default-tag">出口</span>
          <span v-else class="dim">—</span>
        </template>
      </el-table-column>

      <el-table-column prop="username" label="账号" min-width="150">
        <template #default="{ row }">
          <span class="dim mono">{{ row.username || '—' }}</span>
        </template>
      </el-table-column>

      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <a class="link" @click="openDrawer(row)">配置</a>
          <a
            v-if="row.type === 'pppoe'"
            class="link"
            :class="{ warn: row.status && row.status.running }"
            :title="row.enabled === false ? '线路已停用，先在「启用」里打开' : ''"
            @click="quickDial(row)"
          >
            {{ row.status && row.status.running ? '断开' : '拨号' }}
          </a>
        </template>
      </el-table-column>
    </el-table>

    <!-- 配置抽屉：列表保持可见，配置不挤占主界面 -->
    <el-drawer
      v-model="drawer"
      :title="cur.iface + ' 接入配置'"
      size="560px"
      :close-on-click-modal="false"
    >
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="线路启用">
          <el-switch v-model="form.enabled" />
          <span class="hint" style="margin-left:10px">
            {{ form.enabled ? '启用：按配置正常拨号' : '停用：配置保留，但不会拨号' }}
          </span>
        </el-form-item>
        <el-alert
          v-if="!form.enabled"
          title="已停用：保存后这条线路不会拨号（若正在拨，保存时会自动断开）。配置会完整保留，重新打开「线路启用」并保存即可恢复。"
          type="warning"
          show-icon
          :closable="false"
          style="margin-bottom:14px"
        />

        <el-form-item label="接入方式">
          <el-radio-group v-model="form.type" @change="onTypeChange">
            <el-radio-button value="pppoe">PPPoE 拨号</el-radio-button>
            <el-radio-button value="dhcp">DHCP</el-radio-button>
            <el-radio-button value="static">静态地址</el-radio-button>
          </el-radio-group>
        </el-form-item>

        <template v-if="form.type === 'pppoe'">
          <el-form-item label="宽带账号">
            <el-input v-model="form.username" placeholder="运营商给的账号" autocomplete="off" />
          </el-form-item>
          <el-form-item label="宽带密码">
            <el-input
              v-model="form.password"
              type="password"
              show-password
              placeholder="留空表示沿用已保存的密码"
              autocomplete="new-password"
            />
          </el-form-item>
          <el-form-item label="服务名（Service-Name）">
            <el-input v-model="form.service" placeholder="留空表示接受任意接入服务器" />
          </el-form-item>
          <el-form-item label="AC 名称">
            <el-input v-model="form.ac" placeholder="留空表示接受任意 AC，如 SZ-BRAS-01" />
            <span class="hint">
              同一物理口下有多台 BRAS 时用它锁定其中一台；与服务名不是一个东西
            </span>
          </el-form-item>
          <el-form-item label="MTU（下行 / 发送）">
            <el-input-number v-model="form.mtu" :min="576" :max="1500" :step="4" />
            <span class="hint">默认 1492（1500 减 8 字节 PPPoE 头）</span>
          </el-form-item>
          <el-form-item label="MRU（上行 / 接收）">
            <el-input-number v-model="form.mru" :min="576" :max="1500" :step="4" />
            <span class="hint">
              留空（0）= 跟随 MTU；只有上下行路径 MTU 不一致时才需要单独填
            </span>
          </el-form-item>

          <!-- 错误 IP 检测：pppd 认为拿到地址就是成功，但运营商可能分一个
               出不去网的段。这种状态 pppd 自己发现不了，只能按地址判定。 -->
          <el-collapse v-model="advPanels" style="margin-bottom:16px">
            <el-collapse-item name="errip">
              <template #title>
                <span style="font-size:13px">
                  错误 IP 自动重拨
                  <span v-if="form.errorIpRanges.length" class="default-tag" style="margin-left:6px">
                    已启用
                  </span>
                </span>
              </template>
              <div class="hint" style="margin:0 0 10px; line-height:1.6">
                拨到这些地址就断开重拨。留空 = 不检测。<br />
                三种写法都认：<code>10.248.130</code>（整段，和 iKuai 的写法一致）、
                <code>100.64.0.0/10</code>（CIDR）、<code>10.1.2.3</code>（单个地址）。<br />
                注意：部分地区运营商给 10.x / 100.64.x 仍能正常上网（NAT 后是公网），
                配错会让线路反复掉线，请先确认当地情况。
              </div>
              <div v-for="(r, i) in form.errorIpRanges" :key="i" class="fwd-row" style="display:flex; gap:8px; margin-bottom:8px; align-items:center">
                <el-input
                  v-model="form.errorIpRanges[i]"
                  placeholder="10.248.130 或 100.64.0.0/10"
                  style="width:260px"
                />
                <el-button size="small" type="danger" text @click="form.errorIpRanges.splice(i, 1)">删除</el-button>
              </div>
              <el-button size="small" @click="form.errorIpRanges.push('')">+ 添加网段</el-button>
              <el-form-item label="重拨上限" style="margin-top:12px">
                <el-input-number v-model="form.errorIpMaxRetry" :min="0" :max="100" />
                <!-- iKuai 本身不限次数，所以默认也必须是 0=不限，
                     否则从 iKuai 迁过来会觉得"怎么重拨几次就不动了"。 -->
                <span class="hint">0 = 不限次数（与 iKuai 一致）；运营商一直给同段地址时可设上限</span>
              </el-form-item>
            </el-collapse-item>

            <el-collapse-item name="reset">
              <template #title>
                <span style="font-size:13px">
                  定时 / 周期重拨
                  <span v-if="form.timingReset.enabled" class="default-tag" style="margin-left:6px">已启用</span>
                </span>
              </template>
              <div class="hint" style="margin:0 0 10px; line-height:1.6">
                有些地区长时间不重拨会被限速、或拿不到想要的公网段。<br />
                重拨会断网几秒，默认关闭。
              </div>
              <el-form-item label="启用">
                <el-switch v-model="form.timingReset.enabled" />
              </el-form-item>
              <template v-if="form.timingReset.enabled">
                <el-form-item label="每天几点">
                  <el-time-picker
                    v-model="form.timingReset.time"
                    format="HH:mm"
                    value-format="HH:mm"
                    placeholder="04:00"
                    style="width:140px"
                  />
                  <span class="hint">留空则不按点重拨</span>
                </el-form-item>
                <!-- 时间是按"设备时区"解释的。设备常是 UTC，用户以为是本地
                     时间的话，填 04:00 实际是中午，而且不触发时毫无提示。 -->
                <el-alert
                  v-if="serverClock"
                  :type="tzDiffersFromLocal ? 'warning' : 'info'"
                  :closable="false"
                  show-icon
                  style="margin-bottom:12px"
                >
                  <template #title>
                    按设备时间填写：设备当前 {{ serverClock }}（{{ serverTz }}，UTC{{ tzOffsetText }}）
                    <template v-if="tzDiffersFromLocal">
                      — 与你本地时间相差 {{ localTzOffsetText }}，别按本地钟点填
                    </template>
                  </template>
                </el-alert>
                <el-form-item label="星期">
                  <el-checkbox-group v-model="form.timingReset.days">
                    <el-checkbox :label="1">一</el-checkbox>
                    <el-checkbox :label="2">二</el-checkbox>
                    <el-checkbox :label="3">三</el-checkbox>
                    <el-checkbox :label="4">四</el-checkbox>
                    <el-checkbox :label="5">五</el-checkbox>
                    <el-checkbox :label="6">六</el-checkbox>
                    <el-checkbox :label="7">日</el-checkbox>
                  </el-checkbox-group>
                  <span class="hint">不勾=每天</span>
                </el-form-item>
                <el-form-item label="或每隔">
                  <el-input-number v-model="form.timingReset.cycleMinutes" :min="0" :max="43200" :step="60" />
                  <!-- 单位必须是分钟：iKuai 的 cycle_rst_time 直接乘 60 传给 pppd 的
                       maxconnect（pppd 收秒），所以原厂单位就是分钟。 -->
                  <span class="hint">分钟重拨一次（0=不用；填了就按周期，忽略上面的时间）</span>
                  <span v-if="form.timingReset.cycleMinutes" class="hint" style="margin-left:8px">
                    ≈ {{ cycleText }}
                  </span>
                </el-form-item>
              </template>
            </el-collapse-item>
          </el-collapse>
        </template>

        <template v-else-if="form.type === 'static'">
          <el-form-item label="IP 地址">
            <el-input v-model="form.address" placeholder="192.168.1.2" />
          </el-form-item>
          <el-form-item label="子网掩码">
            <el-input v-model="form.netmask" placeholder="255.255.255.0" />
          </el-form-item>
          <el-form-item label="网关">
            <el-input v-model="form.gateway" placeholder="192.168.1.1" />
          </el-form-item>
          <el-form-item label="DNS">
            <el-input v-model="form.dns" placeholder="多个用逗号分隔" />
          </el-form-item>
        </template>

        <el-alert
          v-else
          title="DHCP：界面只记录选择，实际取址由系统网络管理负责，不改 /etc/network/interfaces"
          type="info"
          show-icon
          :closable="false"
        />
      </el-form>

      <div class="drawer-actions">
        <el-button :loading="previewing" @click="doPreview">预览</el-button>
        <el-button type="primary" :loading="saving" @click="doSave">保存</el-button>
        <template v-if="form.type === 'pppoe'">
          <el-button type="success" :loading="dialing" :disabled="!form.enabled" @click="doDial('up')">拨号</el-button>
          <el-button
            type="warning"
            :disabled="!(cur.status && cur.status.running)"
            :loading="dialing"
            @click="doDial('down')"
          >
            断开
          </el-button>
        </template>
      </div>

      <el-alert
        v-if="notice.text"
        :title="notice.text"
        :type="notice.type"
        show-icon
        :closable="false"
        style="margin-top:12px"
      />

      <!-- 保存即拨号：逐条展示拨号结果。保存本身成功了不代表拨号成功，
           失败原因必须原样显示（systemctl 的输出），不能让用户看到绿色就以为连上了。 -->
      <div v-if="dialResults.length" class="dial-results">
        <div v-for="d in dialResults" :key="d.iface" class="dial-row" :class="dialClass(d.dial)">
          <span class="dial-iface">{{ d.iface }}</span>
          <span class="dial-text">{{ dialText(d.dial) }}</span>
        </div>
      </div>

      <el-collapse v-model="openPanels" style="margin-top:14px">
        <el-collapse-item title="将要写入的配置" name="preview">
          <div v-if="preview" class="pre-block">
            <div v-if="preview.peers_path" class="path">{{ preview.peers_path }}</div>
            <pre v-if="preview.peers_content">{{ preview.peers_content }}</pre>
            <div v-if="preview.chap_path" class="path">{{ preview.chap_path }}</div>
            <pre v-if="preview.chap_line">{{ preview.chap_line }}</pre>
            <pre v-if="preview.interfaces_stanza">{{ preview.interfaces_stanza }}</pre>
          </div>
          <el-empty v-else description="点「预览」看会写什么（不会落盘）" :image-size="50" />
        </el-collapse-item>

        <el-collapse-item title="拨号日志" name="log">
          <div class="log-head">
            <span class="dim">{{ logSource || '未拉取' }}</span>
            <el-button size="small" text :loading="loadingLog" @click="loadLog">拉取</el-button>
          </div>
          <pre v-if="logText" class="log-pre">{{ logText }}</pre>
          <el-empty v-else description="暂无日志" :image-size="50" />
        </el-collapse-item>
      </el-collapse>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

interface Row {
  iface: string;
  type: string;
  username?: string;
  has_config: boolean;
  // 服务端始终给布尔；旧后端不给这个字段时按启用处理（升级兼容）
  enabled?: boolean;
  address?: string;
  spec: any;
  status: any;
}

// wanDetail 是 /api/v1/wan/access/details 返回的补充状态，字段与
// wanaccess.Status 对齐，同时覆盖 PPPoE 和 DHCP/静态。
interface WanDetail {
  iface: string;
  type: string;
  online: boolean;
  ip?: string;
  gateway?: string;
  dns?: string[];
  uptime_sec?: number;
  default_route: boolean;
  source?: string;
  note?: string;
}

// 表里统一用 view(row) 渲染状态列。
//
// 之前四列各写各的：本端地址读 status.ip || row.address，对端/DNS/在线
// 时长只看 status（那是 pppd 专用的），于是一条正常工作的 DHCP 线路
// 除了地址以外全是「—」。现在有 detail 就用 detail，没有（老后端、
// 详情请求失败）就退回 row.status/row.address，保证退化和原来一致。
function view(row: Row): WanDetail {
  const d = details.value[row.iface];
  if (d) return d;
  const st = row.status || {};
  const isPPP = row.type === 'pppoe';
  return {
    iface: row.iface,
    type: row.type,
    online: !!st.running,
    ip: st.ip || row.address || '',
    // status.peer 只有 pppd 会给；非拨号线路这里本来就是空的，
    // 没有 detail 时维持原样而不是编一个。
    gateway: isPPP ? st.peer || '' : '',
    dns: st.dns || [],
    uptime_sec: st.uptime_sec ?? 0,
    default_route: !!st.default_route,
  };
}

const loading = ref(false);
const rows = ref<Row[]>([]);
// iface -> 补充状态。和 rows 分开存：列表刷新后 detail 可能暂时落后于
// rows（两次请求之间），分开存才能让 view() 老数据在场时退回 status。
const details = ref<Record<string, WanDetail>>({});
// 加载线路详情失败的可见提示；空 = 上次成功或从未加载。
const failMsg = ref('');
const summary = reactive({ total: 0, connected: 0, default_iface: '' });
const filter = ref<'all' | 'up' | 'down' | 'default'>('all');

const drawer = ref(false);
const cur = ref<Row>({ iface: '', type: 'dhcp', has_config: false, spec: {}, status: {} });
const form = reactive({
  enabled: true,
  type: 'pppoe',
  username: '',
  password: '',
  service: '',
  ac: '',
  mtu: 1492,
  // 0 = 跟随 MTU。存量配置没有这个字段，读出来就是 0，保存时按 0 回写，
  // 渲染层于是继续回落成 mru=mtu —— 和升级前逐字节一致。
  mru: 0,
  errorIpRanges: [] as string[],
  errorIpMaxRetry: 0,
  timingReset: { enabled: false, days: [] as number[], time: '', cycleMinutes: 0 },
  address: '',
  netmask: '',
  gateway: '',
  dns: '',
});

const previewing = ref(false);
const saving = ref(false);
// 正在切换启用的接口名。开关是受控组件：拖了不会立刻变，
// 等后端保存成功、列表刷新后才反映真实状态，避免"看起来关了其实还在拨"。
const toggling = ref('');
const dialing = ref(false);
const loadingLog = ref(false);
// 上次保存触发的拨号结果。保存成功 ≠ 拨号成功，所以要单独列出每条线的结果：
// ok（绿）/ fail: 原因（红）/ skip（灰，本来就在拨，没动它）。
const dialResults = ref<{ iface: string; dial: string }[]>([]);
function dialClass(v: string) {
  if (v === 'ok') return 'is-ok';
  if (v.startsWith('skip')) return 'is-skip';
  return 'is-fail';
}
function dialText(v: string) {
  if (v === 'ok') return '已发起拨号，pppd 会自动重连';
  if (v.startsWith('skip')) return '已在拨号，未重启连接';
  return '拨号失败：' + v.replace(/^fail:\s*/, '');
}
const preview = ref<any>(null);
const logText = ref('');
const logSource = ref('');
const openPanels = ref<string[]>([]);
// 分钟数对人不直观，旁边补一句等值说明
const cycleText = computed(() => {
  const m = form.timingReset.cycleMinutes || 0
  if (!m) return ''
  if (m % 1440 === 0) return `${m / 1440} 天`
  if (m % 60 === 0) return `${m / 60} 小时`
  return `${m} 分钟`
})

const advPanels = ref<string[]>([]);
const notice = reactive<{ text: string; type: 'success' | 'error' | 'info' | 'warning' }>({
  text: '',
  type: 'info',
});

const filters = computed(() => [
  { key: 'all' as const, label: '全部', dot: 'dot-all', count: summary.total },
  { key: 'up' as const, label: '已连接', dot: 'dot-up', count: summary.connected },
  {
    key: 'down' as const,
    label: '未连接',
    dot: 'dot-down',
    count: Math.max(0, summary.total - summary.connected),
  },
  { key: 'default' as const, label: '默认出口', dot: 'dot-def', count: summary.default_iface ? 1 : 0 },
]);

const visibleRows = computed(() => {
  if (filter.value === 'up') return rows.value.filter((r) => r.status && r.status.running);
  if (filter.value === 'down') return rows.value.filter((r) => !(r.status && r.status.running));
  if (filter.value === 'default') return rows.value.filter((r) => r.status && r.status.default_route);
  return rows.value;
});

// 悬停能看到"测的什么地方、错在哪"，表格里放不下这些
// 设备时钟。定时重拨按设备时间执行，和浏览器本地时间常常不是一个钟。
const serverClock = ref('');
const serverTz = ref('');
const serverOffsetMin = ref<number | null>(null);

const tzOffsetText = computed(() => {
  if (serverOffsetMin.value === null) return '';
  const m = serverOffsetMin.value;
  const sign = m >= 0 ? '+' : '-';
  const a = Math.abs(m);
  return sign + String(Math.floor(a / 60)).padStart(2, '0') + ':' + String(a % 60).padStart(2, '0');
});

const localTzOffsetText = computed(() => {
  const m = -new Date().getTimezoneOffset();
  const sign = m >= 0 ? '+' : '-';
  const a = Math.abs(m);
  return sign + String(Math.floor(a / 60)).padStart(2, '0') + ':' + String(a % 60).padStart(2, '0');
});

const tzDiffersFromLocal = computed(() => {
  if (serverOffsetMin.value === null) return false;
  return serverOffsetMin.value !== -new Date().getTimezoneOffset();
});

function linkTitle(l: any) {
  const parts: string[] = [];
  if (typeof l.up === 'number' && typeof l.total === 'number') {
    parts.push(l.up + '/' + l.total + ' 个目标在线');
  }
  if (l.err) parts.push(l.err);
  if (l.last_reason) parts.push('原因 ' + l.last_reason);
  if (!l.err && !l.last_reason) parts.push('明细见「监控中心 → 链路检测」');
  return parts.join('｜');
}

const typeLabel = (t: string) => (t === 'pppoe' ? 'PPPoE 拨号' : t === 'static' ? '静态地址' : 'DHCP');

function uptime(sec?: number) {
  if (!sec) return '—';
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (h > 0) return h + '时' + m + '分';
  if (m > 0) return m + '分' + (sec % 60) + '秒';
  return sec + '秒';
}

function rowClass({ row }: { row: Row }) {
  return row.status && row.status.running ? 'row-on' : '';
}

function clearNotice() {
  notice.text = '';
  dialResults.value = [];
}

async function loadList() {
  loading.value = true;
  try {
    const { data } = await api.get('/api/v1/wan/access/list');
    rows.value = data.interfaces || [];
    Object.assign(summary, data.summary || {});
    // 抽屉开着时同步当前行状态，否则"断开"按钮的可用性会停在旧值
    if (drawer.value) {
      const fresh = rows.value.find((r) => r.iface === cur.value.iface);
      if (fresh) cur.value = fresh;
    }
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    loading.value = false;
  }
  await loadDetails();
}

// 拉补充状态（非 PPPoE 的网关/DNS/在线时长）。
//
// 失败不影响列表：detail 只是让状态列更好看，列表本身已经有 type/启用/
// 拨号状态。老后端没有这个路由（404）时 view() 会退回 row.status，
// 表现和改动前一致——所以这里刻意不弹错误。
async function loadDetails() {
  const names = rows.value.map((r) => r.iface).filter(Boolean);
  if (!names.length) return;
  try {
    const { data } = await api.get('/api/v1/wan/access/details', {
      params: { ifaces: names.join(',') },
    });
    const next: Record<string, WanDetail> = {};
    for (const d of data.details || []) {
      if (d && d.iface) next[d.iface] = d;
    }
    details.value = next;
  } catch (e) {
    console.error('[wan] loadDetails failed:', e);
    failMsg.value = '加载线路详情失败，表单仍显示上次数据；此时保存会用空值覆盖，请刷新后重试';
  }
}

function openDrawer(row: Row) {
  cur.value = row;
  preview.value = null;
  logText.value = '';
  logSource.value = '';
  clearNotice();
  openPanels.value = [];
  const sp = row.spec || {};
  // undefined（老数据 / 老后端）按启用处理，和 Spec.Enabled 为 nil 的规则一致。
  // 必须以 spec.enabled 为准：列表行的 enabled 来自服务端，抽屉保存也回写 spec。
  form.enabled = sp.enabled !== false && row.enabled !== false;
  form.type = sp.type || row.type || 'dhcp';
  form.username = (sp.pppoe && sp.pppoe.username) || '';
  // 后端永远不发明文，这里清空；留空 = 沿用已保存的密码
  form.password = '';
  form.service = (sp.pppoe && sp.pppoe.service) || '';
  form.ac = (sp.pppoe && sp.pppoe.ac) || '';
  form.mtu = sp.mtu || 1492;
  form.mru = sp.mru || 0;
  form.errorIpRanges = Array.isArray(sp.error_ip_ranges) ? [...sp.error_ip_ranges] : [];
  form.errorIpMaxRetry = sp.error_ip_max_retry || 0;
  const tr = sp.timing_reset || {};
  form.timingReset = {
    enabled: !!tr.enabled,
    days: Array.isArray(tr.days) ? [...tr.days] : [],
    time: tr.time || '',
    cycleMinutes: tr.cycle_minutes || 0,
  };
  // 配了网段就默认展开，否则用户不知道有这个开关
  const open: string[] = [];
  if (form.errorIpRanges.length) open.push('errip');
  if (form.timingReset.enabled) open.push('reset');
  advPanels.value = open;
  form.address = (sp.static && sp.static.address) || '';
  form.netmask = (sp.static && sp.static.netmask) || '';
  form.gateway = (sp.static && sp.static.gateway) || '';
  form.dns = ((sp.static && sp.static.dns) || []).join(', ');
  drawer.value = true;
}

function onTypeChange() {
  preview.value = null;
  clearNotice();
}

// 保存前先挡一次：后端对空账号/空地址的报错比较泛，用户看不出是哪个字段没填。
// 密码特殊——留空表示沿用已保存的密码，所以只有在"本来就没有密码"时才要求填写。
function validateForm(): string {
  if (form.type === 'pppoe') {
    // 停用的线路仍然是完整可保存的配置：不校验账号/密码。
    // 否则"先停用一条还没配完的线"会卡在账号必填上。
    if (form.enabled && !form.username.trim()) return '请填写宽带账号';
    const savedPw = !!(cur.value.spec && cur.value.spec.pppoe && cur.value.spec.pppoe.password);
    if (form.enabled && !form.password && !savedPw) return '首次配置需要填写宽带密码';
  } else if (form.type === 'static') {
    const ip = /^\d{1,3}(\.\d{1,3}){3}$/;
    if (!ip.test(form.address.trim())) return 'IP 地址格式不对（如 192.168.1.2）';
    if (!ip.test(form.netmask.trim())) return '子网掩码格式不对（如 255.255.255.0）';
    if (form.gateway.trim() && !ip.test(form.gateway.trim())) return '网关格式不对';
  }
  return '';
}

function buildSpec() {
  const spec: any = { iface: cur.value.iface, type: form.type, mtu: form.mtu, enabled: form.enabled };
  // MRU 只有和 MTU 不同时才发：0 / 与 MTU 相同都表示"跟随 MTU"，
  // 不往存量配置里塞一个永久的 mru 字段，迁移面越小越好。
  if (form.type === 'pppoe' && form.mru && form.mru !== form.mtu) {
    spec.mru = form.mru;
  }
  if (form.type === 'pppoe') {
    spec.pppoe = {
      username: form.username,
      // 空密码不在这里编造，交给后端：宁可失败也不要悄悄用旧密码
      password: form.password || '***',
      service: form.service,
      ac: form.ac.trim(),
    };
    // 空网段一律不发，避免存下一堆空字符串让后端逐条校验
    const ranges = form.errorIpRanges.map((x) => x.trim()).filter(Boolean);
    if (ranges.length) {
      spec.error_ip_ranges = ranges;
      spec.error_ip_max_retry = form.errorIpMaxRetry || 0;
    }
    if (form.timingReset.enabled) {
      spec.timing_reset = {
        enabled: true,
        days: form.timingReset.days,
        time: form.timingReset.time || '',
        cycle_minutes: form.timingReset.cycleMinutes || 0,
      };
    }
  } else if (form.type === 'static') {
    spec.static = {
      address: form.address,
      netmask: form.netmask,
      gateway: form.gateway,
      dns: form.dns.split(/[,\s]+/).filter(Boolean),
    };
  }
  return spec;
}

async function doPreview() {
  const bad = validateForm();
  if (bad) {
    notice.text = bad;
    notice.type = 'error';
    return;
  }
  previewing.value = true;
  clearNotice();
  try {
    const { data } = await api.post('/api/v1/wan/access/preview', buildSpec());
    preview.value = data;
    if (openPanels.value.indexOf('preview') < 0) openPanels.value.push('preview');
  } catch (e: any) {
    notice.text = e?.response?.data?.message || e.message;
    notice.type = 'error';
  } finally {
    previewing.value = false;
  }
}

async function doSave() {
  const bad = validateForm();
  if (bad) {
    notice.text = bad;
    notice.type = 'error';
    return;
  }
  saving.value = true;
  clearNotice();
  try {
    const { data } = await api.post('/api/v1/wan/access', buildSpec());
    notice.text = data.detail || '已保存';
    // 拨号结果单列：保存成功但拨号失败必须红色，不能只显示"已保存"。
    dialResults.value = Array.isArray(data.dial_results) ? data.dial_results : [];
    const dialFailed = dialResults.value.some((d: any) => String(d.dial || '').startsWith('fail'));
    // 挂断失败时后端仍然 200（配置已落盘），但线路可能还在拨——必须报错色，
    // 不能让用户以为停用成功了。
    notice.type = data.hangup_error || dialFailed ? 'error' : 'success';
    preview.value = null;
    await loadList();
    // 拨号下发成功后 pppd 还要协商几秒才有地址，稍后刷一次让列表跟上
    if (dialResults.value.some((d: any) => d.dial === 'ok')) setTimeout(loadList, 3000);
  } catch (e: any) {
    notice.text = e?.response?.data?.message || e.message;
    notice.type = 'error';
  } finally {
    saving.value = false;
  }
}

async function doDial(action: 'up' | 'down') {
  if (action === 'up') {
    try {
      await ElMessageBox.confirm(
        '用 ' + cur.value.iface + ' 发起 PPPoE 拨号。拨通后默认路由会切到这条线；' +
          '如果正靠这条线远程管理，连接可能中断。',
        '确认拨号',
        { confirmButtonText: '拨号', cancelButtonText: '取消', type: 'warning' },
      );
    } catch {
      return;
    }
  }
  dialing.value = true;
  clearNotice();
  try {
    await api.post('/api/v1/wan/dial', { iface: cur.value.iface, action });
    notice.text = action === 'up' ? '已下发拨号，几秒后自动刷新' : '已下发断开';
    notice.type = 'success';
    setTimeout(loadList, 3000);
  } catch (e: any) {
    notice.text = e?.response?.data?.message || e.message;
    notice.type = 'error';
  } finally {
    dialing.value = false;
  }
}

// 行内快速拨号/断开，省去开抽屉
async function quickDial(row: Row) {
  const action = row.status && row.status.running ? 'down' : 'up';
  if (action === 'up' && row.enabled === false) {
    // 后端也会拒（409），但提前挡住能直接告诉用户该点哪里
    ElMessage.warning('线路已停用，请先打开「启用」并保存');
    return;
  }
  if (action === 'up') {
    try {
      await ElMessageBox.confirm(
        '用 ' + row.iface + ' 发起 PPPoE 拨号。拨通后默认路由会切到这条线。',
        '确认拨号',
        { confirmButtonText: '拨号', cancelButtonText: '取消', type: 'warning' },
      );
    } catch {
      return;
    }
  }
  try {
    await api.post('/api/v1/wan/dial', { iface: row.iface, action });
    ElMessage.success(action === 'up' ? '已下发拨号' : '已下发断开');
    setTimeout(loadList, 3000);
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  }
}

// 列表里的启用开关。
//
// 直接调保存接口，而不是在抽屉里改完再存：这个开关的语义是"这条线路现在
// 要不要拨"，用户拖了开关就该立刻生效。请求体沿用服务端已存的 spec 再改
// enabled，避免列表行里缺字段（比如密码只有 ***）把配置冲掉——密码 *** 由
// 后端沿用旧值，其余字段列表都带全了。
async function toggleEnabled(row: Row, on: boolean) {
  if (toggling.value) return;
  if (!on) {
    try {
      await ElMessageBox.confirm(
        '停用 ' + row.iface + ' 会断开当前拨号（若正在拨），但配置会保留，随时可以再启用。',
        '确认停用线路',
        { confirmButtonText: '停用', cancelButtonText: '取消', type: 'warning' },
      );
    } catch {
      return;
    }
  }
  toggling.value = row.iface;
  try {
    const { data } = await api.post('/api/v1/wan/access', { ...(row.spec || {}), iface: row.iface, enabled: on });
    const dr = Array.isArray(data?.dial_results) ? data.dial_results : [];
    const fail = dr.find((d: any) => String(d.dial || '').startsWith('fail'));
    if (data && data.hangup_error) {
      ElMessage.error('已保存为停用，但断开失败：' + data.hangup_error);
    } else if (fail) {
      // 开关打开的语义就是"现在拨"，失败要说清原因，不能报"已启用"了事
      ElMessage.error(row.iface + ' 已启用，但拨号失败：' + String(fail.dial).replace(/^fail:\s*/, ''));
    } else {
      ElMessage.success(on ? '已启用并下发拨号，几秒后看列表状态' : '已停用，不会拨号（配置已保留）');
    }
    await loadList();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.message || e.message);
  } finally {
    toggling.value = '';
  }
}

async function loadLog() {
  loadingLog.value = true;
  try {
    const { data } = await api.get('/api/v1/wan/access/log', {
      params: { iface: cur.value.iface, lines: 120 },
    });
    logText.value = data.log || '';
    logSource.value = data.source === 'none' ? '（没找到 pppd 日志）' : data.source;
  } catch (e: any) {
    notice.text = e?.response?.data?.message || e.message;
    notice.type = 'error';
  } finally {
    loadingLog.value = false;
  }
}

onMounted(loadList);
</script>

<style scoped>
.muted {
  color: #b0b4bb;
  font-size: 12px;
}

/* 汇总条：参照 iKuai 的可点击筛选胶囊 */
.summary-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  background: #fff;
  border-radius: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 13px;
  border-radius: 999px;
  background: #f5f6f8;
  cursor: pointer;
  font-size: 13px;
  color: #555;
  transition: background 0.15s, color 0.15s;
  user-select: none;
}
.filter-chip:hover {
  background: #eceef2;
}
.filter-chip.active {
  background: #eaf3ff;
  color: #2563eb;
}
.chip-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
}
.dot-all {
  background: #9aa4b2;
}
.dot-up {
  background: #0f9f3c;
}
.dot-down {
  background: #c0c6cf;
}
.dot-def {
  background: #2563eb;
}
.chip-count {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
.summary-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 14px;
}
.metric {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
}
.metric-label {
  font-size: 12px;
  color: #8a929e;
}
.metric-value {
  font-size: 14px;
  font-weight: 600;
  color: #333;
  font-variant-numeric: tabular-nums;
}

/* 表格：表头压低对比度，让数据成为视觉主体 */
.wan-table {
  border-radius: 8px;
  overflow: hidden;
}
.wan-table :deep(th) {
  background: #f9f9f9 !important;
  color: #666;
  font-size: 12px;
  font-weight: 500;
  height: 40px;
  padding: 0 14px;
}
.wan-table :deep(td) {
  padding: 9px 14px;
  font-size: 13px;
}
.wan-table :deep(.row-on td) {
  background: #fbfefc;
}

.iface-name {
  font-weight: 600;
  color: #222;
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
}
.dim {
  color: #8a929e;
}

.type-tag {
  display: inline-block;
  padding: 1px 8px;
  border-radius: 4px;
  font-size: 12px;
  background: #f2f4f7;
  color: #5b6472;
}
.type-tag.pppoe {
  background: #eef4ff;
  color: #3563c9;
}
.type-tag.static {
  background: #fff4ec;
  color: #b56a20;
}

.status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}
.status .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}
.status.on {
  color: #0f9f3c;
}
.status.on .dot {
  background: #0f9f3c;
}
.status.off {
  color: #98a1ad;
}
.status.off .dot {
  background: #c0c6cf;
}

.default-tag {
  display: inline-block;
  padding: 1px 7px;
  border-radius: 4px;
  font-size: 11px;
  background: #eaf3ff;
  color: #2563eb;
}

/* 行内操作：文字链接，不做成一排按钮 */
.link {
  color: #2563eb;
  cursor: pointer;
  font-size: 13px;
  margin-right: 14px;
  text-decoration: none;
}
.link:hover {
  text-decoration: underline;
}
.link.warn {
  color: #b4741f;
}

/* 抽屉 */
.drawer-actions {
  display: flex;
  gap: 8px;
  padding: 12px 0;
  border-top: 1px solid #f0f2f5;
}
.hint {
  margin-left: 10px;
  font-size: 12px;
  color: #8a929e;
}
.pre-block .path {
  font-size: 12px;
  color: #8a929e;
  margin: 8px 0 4px;
}
.pre-block pre {
  background: #f7f8fa;
  border-radius: 6px;
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.5;
  overflow-x: auto;
  margin: 0;
}
.log-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.log-pre {
  background: #1e2227;
  color: #cfd6de;
  border-radius: 6px;
  padding: 12px;
  font-size: 11.5px;
  line-height: 1.55;
  max-height: 380px;
  overflow: auto;
  margin: 0;
}
/* 保存后的拨号结果：绿=已下发，红=失败带原因，灰=本来就在拨未动 */
.dial-results {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.dial-row {
  display: flex;
  gap: 8px;
  align-items: baseline;
  padding: 6px 10px;
  border-radius: 4px;
  font-size: 12.5px;
  word-break: break-all;
}
.dial-iface {
  font-weight: 600;
  flex: none;
}
.dial-row.is-ok {
  background: #f0f9eb;
  color: #529b2e;
}
.dial-row.is-fail {
  background: #fef0f0;
  color: #c45656;
}
.dial-row.is-skip {
  background: #f4f4f5;
  color: #909399;
}
</style>
