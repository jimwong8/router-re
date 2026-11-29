<script setup lang="ts">
import { computed } from 'vue';

export interface PresetOption {
  value: string;
  label?: string;
  desc?: string;
}

const props = withDefaults(defineProps<{
  modelValue: string;
  presets: Array<string | PresetOption>;
  placeholder?: string;
  disabled?: boolean;
  clearable?: boolean;
}>(), {
  placeholder: '',
  disabled: false,
  clearable: true,
});

const emit = defineEmits<{ 'update:modelValue': [value: string] }>();

const options = computed<PresetOption[]>(() => props.presets.map(p => (
  typeof p === 'string' ? { value: p } : p
)));

function fetchSuggestions(query: string, cb: (items: PresetOption[]) => void) {
  const q = (query || '').trim().toLowerCase();
  if (!q) {
    cb(options.value.slice(0, 60));
    return;
  }
  cb(options.value.filter(o =>
    o.value.toLowerCase().includes(q) ||
    (o.label || '').toLowerCase().includes(q) ||
    (o.desc || '').toLowerCase().includes(q)
  ).slice(0, 60));
}
</script>

<template>
  <el-autocomplete
    :model-value="modelValue"
    :fetch-suggestions="fetchSuggestions"
    :placeholder="placeholder"
    :disabled="disabled"
    :clearable="clearable"
    value-key="value"
    trigger-on-focus
    select-when-unmatched
    class="preset-input"
    @update:model-value="(v: string) => emit('update:modelValue', v ?? '')"
  >
    <template #default="{ item }">
      <div class="preset-row">
        <span class="preset-value">{{ item.value }}</span>
        <span v-if="item.label || item.desc" class="preset-desc">{{ item.label || item.desc }}</span>
      </div>
    </template>
  </el-autocomplete>
</template>

<style scoped>
.preset-input { width: 100%; }
.preset-row { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
.preset-value { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.preset-desc { color: var(--el-text-color-secondary); font-size: 12px; white-space: nowrap; }
</style>
