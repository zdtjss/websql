<template>
  <div class="trend-card">
    <div class="trend-head">
      <div class="trend-head-main">
        <span class="trend-title">{{ title }}</span>
        <span v-if="subtitle" class="trend-sub">{{ subtitle }}</span>
      </div>
      <span v-if="current" class="trend-current">{{ current }}</span>
    </div>
    <div class="trend-body" :style="{ height }">
      <template v-if="hasData">
        <EChart :option="option" :height="height" />
        <div v-if="loading" class="trend-loading">
          <el-icon class="is-loading" :size="18"><Loading /></el-icon>
        </div>
      </template>
      <div v-else-if="loading" class="trend-state">
        <el-icon class="is-loading" :size="20"><Loading /></el-icon>
        <span>加载趋势数据…</span>
      </div>
      <div v-else class="trend-state">
        <el-icon :size="22"><TrendCharts /></el-icon>
        <span>{{ emptyText }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Loading, TrendCharts } from '@element-plus/icons-vue'
import EChart from '@/components/common/EChart.vue'

withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    current?: string
    option: Record<string, any>
    hasData: boolean
    loading?: boolean
    height?: string
    emptyText?: string
  }>(),
  {
    subtitle: '',
    current: '',
    loading: false,
    height: '190px',
    emptyText: '暂无采样数据',
  },
)
</script>

<style scoped>
.trend-card {
  min-width: 0;
  padding: 12px 14px 10px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.trend-card:hover {
  border-color: var(--admin-accent-border);
  box-shadow: 0 4px 14px rgba(109, 40, 217, 0.05);
}

.trend-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px 12px;
  flex-wrap: wrap;
  margin-bottom: 2px;
}

.trend-head-main {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}

.trend-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.trend-sub {
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.trend-current {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: nowrap;
}

.trend-body {
  position: relative;
  min-width: 0;
}

.trend-state {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--text-tertiary);
  font-size: 12px;
}

.trend-state .el-icon {
  color: var(--admin-accent-border);
}

.trend-loading {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: color-mix(in srgb, var(--bg-primary) 68%, transparent);
  color: var(--admin-accent);
  z-index: 2;
}
</style>
