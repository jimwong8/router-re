<script setup lang="ts">
import { ref, watch, onBeforeUnmount } from 'vue';
import api from '../api';

// 地址模式输入：手填地址/CIDR，或用模糊模式（* 通配 hextet）/识别引用（@iface:/@iface-prefix:/@device:）
// 按当前真实地址选。候选从识别层实时拉（接口地址/前缀/邻居/租约），点选即填；
// 输入模式表达式时实时预览「当前命中哪些地址」，避免填完才发现没命中（动态前缀下这是常态）。
//
// selectorMode：绑定的值是完整选择器（如 ip6:2409:...、ip:1.2.3.4、mac:aa:..）。
// 此时模式判断/预览/候选填充都只作用于第一个 ':' 之后的值部分，kind 前缀保留。

const props = withDefaults(defineProps<{
  modelValue: string;
  placeholder?: string;
  size?: string;
  disabled?: boolean;
  selectorMode?: boolean;
  // 是否拉候选并显示预览（mac 选择器这类场景可关）
  assisted?: boolean;
}>(), {
  placeholder: '',
  size: undefined,
  disabled: false,
  selectorMode: false,
  assisted: true,
});

const emit = defineEmits<{ 'update:modelValue': [value: string] }>();

interface CandOption { value: string; label: string; desc?: string }

let candCache: { at: number; options: CandOption[] } | null = null;

async function loadCandidates(): Promise<CandOption[]> {
  if (candCache && Date.now() - candCache.at < 30000) return candCache.options;
  const options: CandOption[] = [];
  try {
    const res: any = await api.get('/api/v1/ipv6/resolve/candidates');
    const d = res.data || {};
    const prefixes: Record<string, string[]> = d.prefixes || {};
    const ifaces: Record<string, string[]> = d.ifaces || {};
    const neighbors: any[] = d.neighbors || [];
    const leases: any[] = d.leases || [];
    for (const [iface, cidrs] of Object.entries(prefixes)) {
      for (const c of cidrs) {
        options.push({ value: `@iface-prefix:${iface}`, label: `${c}（接口 ${iface} 当前前缀）` });
      }
    }
    const seenMac = new Set<string>();
    for (const n of neighbors) {
      if (n.mac && !seenMac.has(n.mac)) {
        seenMac.add(n.mac);
        options.push({ value: `@device:${n.mac}`, label: `${n.addr} · ${n.mac}（按设备识别，含其全部地址）` });
      }
      if (n.addr) options.push({ value: n.addr, label: `邻居地址（${n.iface || ''}）` });
    }
    for (const l of leases) {
      if (l.mac && !seenMac.has(l.mac)) {
        seenMac.add(l.mac);
        options.push({ value: `@device:${l.mac}`, label: `${l.hostname || l.addr} · ${l.mac}（DHCPv6 租约设备）` });
      }
      if (l.addr) options.push({ value: l.addr, label: `租约地址${l.hostname ? '（' + l.hostname + '）' : ''}` });
    }
    for (const [iface, addrs] of Object.entries(ifaces)) {
      for (const a of addrs) {
        if (a.startsWith('fe80:') || a === '::1') continue; // 链路本地/回环做策略目标没意义
        options.push({ value: a, label: `接口 ${iface} 地址` });
      }
    }
  } catch {
    // 候选拉取失败不阻塞手填：降级为纯输入框，预览也会失败但不影响保存。
  }
  candCache = { at: Date.now(), options };
  return options;
}

function splitSelector(v: string): { kind: string; val: string } {
  if (!props.selectorMode) return { kind: '', val: v };
  const m = v.match(/^(ip6|ip|mac):([\s\S]*)$/);
  return m ? { kind: m[1], val: m[2] } : { kind: '', val: v };
}

function joinSelector(kind: string, val: string): string {
  if (!props.selectorMode) return val;
  if (kind) return `${kind}:${val}`;
  // 没写 kind 又选了 IPv6 候选/模式：自动补 ip6: 前缀（IPv4 候选不补，维持手填习惯）
  if (val.includes(':')) return `ip6:${val}`;
  return val;
}

function isPattern(v: string): boolean {
  const { val } = splitSelector(v);
  const t = (val || '').trim();
  return t.includes('*') || t.startsWith('@');
}

async function fetchSuggestions(query: string, cb: (items: CandOption[]) => void) {
  if (!props.assisted) { cb([]); return; }
  const all = await loadCandidates();
  const { val } = splitSelector(query || '');
  const q = (val || '').trim().toLowerCase();
  if (!q) { cb(all.slice(0, 60)); return; }
  cb(all.filter(o =>
    o.value.toLowerCase().includes(q) ||
    (o.label || '').toLowerCase().includes(q)
  ).slice(0, 60));
}

function onPick(item: CandOption) {
  const { kind } = splitSelector(props.modelValue || '');
  emit('update:modelValue', joinSelector(kind, item.value));
}

// ---- 实时识别预览 ----
const preview = ref<{ n: number; items: string[]; warnings: string[] } | null>(null);
let debounceTimer: ReturnType<typeof setTimeout> | null = null;
let seq = 0;

async function refreshPreview(v: string) {
  const my = ++seq;
  if (!props.assisted || !isPattern(v)) { preview.value = null; return; }
  const { val } = splitSelector(v);
  try {
    const res: any = await api.get('/api/v1/ipv6/resolve', { params: { expr: val.trim() } });
    if (my !== seq) return; // 已有更新的输入，丢弃这次结果
    const d = res.data || {};
    const resolved: string[] = Array.isArray(d.resolved) ? d.resolved : [];
    preview.value = {
      n: resolved.length,
      items: resolved.slice(0, 6),
      warnings: Array.isArray(d.warnings) ? d.warnings.filter((w: string) => !w.includes('租约采集失败')).slice(0, 2) : [],
    };
  } catch {
    if (my === seq) preview.value = null;
  }
}

watch(() => props.modelValue, (v) => {
  if (debounceTimer) clearTimeout(debounceTimer);
  debounceTimer = setTimeout(() => refreshPreview(v || ''), 400);
});

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer);
  seq++;
});
</script>

<template>
  <div class="addr-input-wrap">
    <el-autocomplete
      :model-value="modelValue"
      :fetch-suggestions="fetchSuggestions"
      :placeholder="placeholder"
      :disabled="disabled"
      :size="size"
      value-key="value"
      :trigger-on-focus="assisted"
      select-when-unmatched
      class="addr-input"
      @update:model-value="(v: string) => emit('update:modelValue', v ?? '')"
      @select="onPick"
    >
      <template #default="{ item }">
        <div class="addr-row">
          <span class="addr-value">{{ item.value }}</span>
          <span v-if="item.label" class="addr-desc">{{ item.label }}</span>
        </div>
      </template>
    </el-autocomplete>
    <div v-if="preview" class="addr-preview">
      <template v-if="preview.n > 0">
        <span class="ok">当前命中 {{ preview.n }} 个：{{ preview.items.join('、') }}<span v-if="preview.n > preview.items.length">…</span></span>
      </template>
      <template v-else>
        <span class="warn">当前未命中任何地址（保存后将在前缀到位/设备上线时自动生效）</span>
      </template>
      <span v-for="(w, i) in preview.warnings" :key="i" class="warn">⚠ {{ w }}</span>
    </div>
  </div>
</template>

<style scoped>
.addr-input-wrap { width: 100%; }
.addr-input { width: 100%; }
.addr-row { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
.addr-value { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.addr-desc { color: var(--el-text-color-secondary); font-size: 12px; white-space: nowrap; }
.addr-preview { font-size: 12px; margin-top: 3px; display: flex; flex-direction: column; line-height: 1.5; }
.addr-preview .ok { color: #3fb950; }
.addr-preview .warn { color: #d29922; }
</style>
