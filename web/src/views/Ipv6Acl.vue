<template>
  <div>
    <el-card shadow="never" style="margin-bottom: 16px;">
      <template #header>
        <span>DHCPv6 MAC 黑白名单</span>
      </template>
      <el-form :model="form" label-width="120px">
        <el-form-item label="模式">
          <el-radio-group v-model="form.mode">
            <el-radio value="disable">关闭</el-radio>
            <el-radio value="whitelist">白名单</el-radio>
            <el-radio value="blacklist">黑名单</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="LAN 接口">
          <el-input v-model="form.iface" placeholder="如 br-lan" style="max-width: 320px;" />
        </el-form-item>
        <el-form-item label="MAC 列表">
          <el-select
            v-model="form.macs"
            multiple
            filterable
            allow-create
            default-first-option
            :reserve-keyword="false"
            placeholder="输入 MAC 后回车，或从下方批量粘贴"
            style="width: 100%;"
          >
            <el-option v-for="mac in form.macs" :key="mac" :label="mac" :value="mac" />
          </el-select>
        </el-form-item>
        <el-form-item label="批量导入">
          <el-input
            v-model="pasteText"
            type="textarea"
            :rows="3"
            placeholder="支持多行、逗号、分号、斜杠或空格分隔，例如：&#10;aa:bb:cc:dd:ee:ff, 11-22-33-44-55-66&#10;aabb.ccdd.eeff"
          />
          <div style="margin-top: 8px;">
            <el-button @click="importMACs">解析导入</el-button>
            <span style="margin-left: 8px; color: #909399; font-size: 12px;">
              非法项会提示并跳过，重复项自动去重
            </span>
          </div>
        </el-form-item>
        <el-form-item label="已选数量">
          <el-tag type="info">{{ form.macs.length }} 个</el-tag>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="saving" @click="savePlan">保存并生成命令</el-button>
          <el-button :loading="loading" @click="loadConfig">重新加载</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <span>即将执行的命令</span>
      </template>
      <div style="margin-bottom: 12px;">
        <el-tag type="warning">未下发</el-tag>
        <span style="margin-left: 8px; color: #606266; font-size: 13px;">
          需系统安装 ip6tables 与 ipset，命令仅预览
        </span>
      </div>
      <el-alert
        title="当前只保存配置并生成命令，未对系统生效；applied=false"
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 12px;"
      />
      <pre style="white-space: pre-wrap; word-break: break-all; background: #f5f7fa; padding: 12px; border-radius: 4px; min-height: 80px;">{{ planText }}</pre>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { ElMessage } from 'element-plus';
import api from '../api';

type AclMode = 'disable' | 'whitelist' | 'blacklist';

const loading = ref(false);
const saving = ref(false);
const pasteText = ref('');
const plan = ref<string[]>([]);
const applied = ref(false);

const form = ref<{ mode: AclMode; iface: string; macs: string[] }>({
  mode: 'disable',
  iface: 'br-lan',
  macs: [],
});

const planText = computed(() => {
  if (plan.value.length === 0) return '（暂无命令，保存后生成）';
  return plan.value.join('\n');
});

// api 拦截器会把后端原始 detail 挪到 message，把英文类别留在 detail；
// 这里优先展示原始 detail（422 的校验原文）。
function errDetail(e: any): string {
  const data = e?.response?.data;
  if (typeof data?.detail === 'string' && typeof data?.message === 'string' && data.detail !== data.message) {
    return data.message;
  }
  if (typeof data?.detail === 'string' && data.detail) return data.detail;
  if (typeof data?.message === 'string' && data.message) return data.message;
  return e?.message || '请求失败';
}

// 用字符类展开量词，避免某些静态检查器把正则里的 {n} 误当成代码块。
const colonOrDash =
  /^[0-9a-fA-F][0-9a-fA-F][:-][0-9a-fA-F][0-9a-fA-F][:-][0-9a-fA-F][0-9a-fA-F][:-][0-9a-fA-F][0-9a-fA-F][:-][0-9a-fA-F][0-9a-fA-F][:-][0-9a-fA-F][0-9a-fA-F]$/;
const dotted =
  /^[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]\.[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]\.[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]$/;

// 统一成小写冒号格式；不合法的三种写法返回空串。
function normalizeMAC(raw: string): string {
  const s = raw.trim();
  if (colonOrDash.test(s)) return s.replace(/-/g, ':').toLowerCase();
  if (dotted.test(s)) {
    const hex = s.replace(/\./g, '');
    const parts: string[] = [];
    for (let i = 0; i < 12; i += 2) parts.push(hex.slice(i, i + 2));
    return parts.join(':').toLowerCase();
  }
  return '';
}

function loadConfig() {
  loading.value = true;
  api
    .get('/api/v1/ipv6/acl')
    .then((res) => {
      const cfg = res.data?.config || {};
      form.value.mode = cfg.mode || 'disable';
      form.value.iface = cfg.iface || cfg.lan_iface || 'br-lan';
      form.value.macs = Array.isArray(cfg.macs) ? cfg.macs.map((m: string) => normalizeMAC(m) || m) : [];
      plan.value = Array.isArray(res.data?.plan) ? res.data.plan : [];
      applied.value = res.data?.applied === true;
    })
    .catch((e: any) => {
      ElMessage.error(errDetail(e));
    })
    .finally(() => {
      loading.value = false;
    });
}

function savePlan() {
  saving.value = true;
  const body = {
    mode: form.value.mode,
    iface: form.value.iface,
    macs: form.value.macs,
  };
  api
    .post('/api/v1/ipv6/acl', body)
    .then((res) => {
      plan.value = Array.isArray(res.data?.plan) ? res.data.plan : [];
      applied.value = res.data?.applied === true;
      if (res.data?.config) {
        form.value.mode = res.data.config.mode || form.value.mode;
        form.value.macs = Array.isArray(res.data.config.macs)
          ? res.data.config.macs.map((m: string) => normalizeMAC(m) || m)
          : form.value.macs;
      }
      if (applied.value) {
        ElMessage.success('已保存并下发');
      } else {
        ElMessage.success('已保存并生成命令（未下发）');
      }
    })
    .catch((e: any) => {
      // 422 等错误：显示后端 detail 原文
      ElMessage.error(errDetail(e));
    })
    .finally(() => {
      saving.value = false;
    });
}

function importMACs() {
  const tokens = pasteText.value.split(/[,;/\s]+/).filter((t) => t.trim() !== '');
  if (tokens.length === 0) {
    ElMessage.warning('没有可导入的 MAC');
    return;
  }
  const bad: string[] = [];
  // 先归一化已有项再建去重集合：否则已有 aabb.ccdd.eeff 与粘贴的 aa:bb:cc:dd:ee:ff
  // 会被当成两条，allow-create 手动输入的写法也会重复导入。
  const merged = form.value.macs.map((m) => normalizeMAC(m) || m.trim().toLowerCase());
  const seen = new Set(merged);
  let added = 0;
  for (const token of tokens) {
    const mac = normalizeMAC(token);
    if (!mac) {
      bad.push(token);
      continue;
    }
    if (seen.has(mac)) continue;
    seen.add(mac);
    merged.push(mac);
    added += 1;
  }
  form.value.macs = merged;
  if (bad.length > 0) {
    ElMessage.warning('以下 MAC 格式非法，已跳过：' + bad.join(', '));
  }
  if (added > 0) {
    ElMessage.success('已导入 ' + added + ' 个 MAC');
  }
  return;
}

onMounted(() => {
  loadConfig();
});
</script>
