<template>
  <div class="range-switch" role="group" aria-label="趋势时间范围">
    <button
      v-for="opt in RANGE_OPTIONS"
      :key="opt.value"
      type="button"
      class="range-btn"
      :class="{ 'is-active': modelValue === opt.value }"
      @click="emit('update:modelValue', opt.value)"
    >
      {{ opt.label }}
    </button>
  </div>
</template>

<script setup lang="ts">
import type { OverviewHistoryRange } from '@/api/admin'

const RANGE_OPTIONS: { value: OverviewHistoryRange; label: string }[] = [
  { value: '1h', label: '1 小时' },
  { value: '6h', label: '6 小时' },
  { value: '24h', label: '24 小时' },
  { value: '7d', label: '7 天' },
]

defineProps<{
  modelValue: OverviewHistoryRange
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: OverviewHistoryRange): void
}>()
</script>

<style scoped>
.range-switch {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 8px;
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  flex-shrink: 0;
}

.range-btn {
  height: 26px;
  padding: 0 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.range-btn:hover {
  color: var(--text-primary);
}

.range-btn.is-active {
  background: var(--admin-accent);
  color: var(--admin-on-accent, #ffffff);
  font-weight: 600;
  box-shadow: 0 2px 6px color-mix(in srgb, var(--admin-accent) 28%, transparent);
}
</style>
