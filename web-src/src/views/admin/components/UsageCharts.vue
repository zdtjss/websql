<template>
  <div class="usage-charts">
    <div class="chart-card">
      <div class="chart-head">
        <span class="chart-title">近 7 日操作趋势</span>
      </div>
      <EChart v-if="hasTrend" :option="trendOption" height="clamp(150px, 22vh, 250px)" />
      <div v-else class="chart-empty">
        <el-icon :size="26"><TrendCharts /></el-icon>
        <span>暂无操作记录</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { TrendCharts } from '@element-plus/icons-vue'
import EChart from '@/components/common/EChart.vue'
import type { AdminOverviewUsage } from '@/api/admin'
import { areaGradient, useAdminChartPalette } from './adminChartPalette'

const props = defineProps<{
  usage: AdminOverviewUsage
}>()

const palette = useAdminChartPalette()

const trendData = computed(() => props.usage?.trend7d || [])
const hasTrend = computed(() => trendData.value.length > 0 && trendData.value.some((p) => Number(p.count) > 0))

const trendOption = computed(() => {
  const p = palette.value
  return {
    animationDuration: 500,
    grid: { left: 8, right: 12, top: 32, bottom: 6, containLabel: true },
    legend: {
      top: 0,
      right: 0,
      icon: 'circle',
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 14,
      textStyle: { color: p.text, fontSize: 11 },
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: p.tooltipBg,
      borderColor: p.tooltipBorder,
      textStyle: { color: p.tooltipText, fontSize: 12 },
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: trendData.value.map((d) => (d.date || '').slice(5)),
      axisLine: { lineStyle: { color: p.axis } },
      axisTick: { show: false },
      axisLabel: { color: p.text, fontSize: 11 },
    },
    yAxis: [
      {
        type: 'value',
        minInterval: 1,
        splitLine: { lineStyle: { color: p.gridSplit, type: 'dashed' } },
        axisLabel: { color: p.text, fontSize: 11 },
      },
      {
        type: 'value',
        minInterval: 1,
        splitLine: { show: false },
        axisLabel: { color: p.text, fontSize: 11 },
      },
    ],
    series: [
      {
        name: '操作数',
        type: 'line',
        smooth: true,
        symbol: 'circle',
        symbolSize: 6,
        showSymbol: false,
        lineStyle: { width: 2.5, color: p.accent },
        itemStyle: { color: p.accent },
        areaStyle: { color: areaGradient(p.accent, 0.26, 0.01) },
        data: trendData.value.map((d) => Number(d.count) || 0),
      },
      {
        name: '活跃用户',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbol: 'circle',
        symbolSize: 6,
        showSymbol: false,
        lineStyle: { width: 2, color: p.accent2, type: 'dashed' },
        itemStyle: { color: p.accent2 },
        data: trendData.value.map((d) => Number(d.activeUsers) || 0),
      },
    ],
  }
})
</script>

<style scoped>
.usage-charts {
  display: block;
}

.chart-card {
  min-width: 0;
  padding: 10px 14px 8px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.chart-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 4px;
}

.chart-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.chart-empty {
  height: clamp(150px, 22vh, 250px);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--text-tertiary);
  font-size: 12px;
}

.chart-empty .el-icon {
  color: var(--admin-accent-border);
}
</style>
