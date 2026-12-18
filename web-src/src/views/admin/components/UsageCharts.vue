<template>
  <div class="usage-charts">
    <div class="chart-card chart-trend">
      <div class="chart-head">
        <span class="chart-title">近 7 日操作趋势</span>
        <span class="chart-sub">操作数与活跃用户 · 多实例数据合并统计</span>
      </div>
      <EChart v-if="hasTrend" :option="trendOption" height="240px" />
      <div v-else class="chart-empty">
        <el-icon :size="26"><TrendCharts /></el-icon>
        <span>暂无操作记录</span>
      </div>
    </div>

    <div class="chart-card chart-type">
      <div class="chart-head">
        <span class="chart-title">操作类型 Top 5</span>
        <span class="chart-sub">按 SQL 类型聚合 · 不含管理员操作</span>
      </div>
      <EChart v-if="hasType" :option="typeOption" height="240px" />
      <div v-else class="chart-empty">
        <el-icon :size="26"><Histogram /></el-icon>
        <span>暂无操作类型数据</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Histogram, TrendCharts } from '@element-plus/icons-vue'
import EChart from '@/components/common/EChart.vue'
import { useTheme } from '@/utils/useTheme'
import type { AdminOverviewUsage } from '@/api/admin'

const props = defineProps<{
  usage: AdminOverviewUsage
}>()

const { currentTheme } = useTheme()

interface ChartPalette {
  accent: string
  accentFillStart: string
  accentFillEnd: string
  dau: string
  muted: string
  text: string
  axis: string
  tooltipBg: string
  tooltipBorder: string
  tooltipText: string
}

// 图表使用令牌解析后的实际色值（canvas 无法直接读取 CSS 变量），随主题切换重绘
const palette = computed<ChartPalette>(() =>
  currentTheme.value === 'dark'
    ? {
        accent: '#a78bfa',
        accentFillStart: 'rgba(167, 139, 250, 0.32)',
        accentFillEnd: 'rgba(167, 139, 250, 0.02)',
        dau: '#22d3ee',
        muted: '#64748b',
        text: '#9ca3af',
        axis: 'rgba(255, 255, 255, 0.10)',
        tooltipBg: '#1e1b2e',
        tooltipBorder: 'rgba(167, 139, 250, 0.35)',
        tooltipText: '#e5e7eb',
      }
    : {
        accent: '#6d28d9',
        accentFillStart: 'rgba(109, 40, 217, 0.26)',
        accentFillEnd: 'rgba(109, 40, 217, 0.01)',
        dau: '#0891b2',
        muted: '#94a3b8',
        text: '#6b7280',
        axis: 'rgba(17, 24, 39, 0.08)',
        tooltipBg: '#ffffff',
        tooltipBorder: '#ddd6fe',
        tooltipText: '#303133',
      },
)

const trendData = computed(() => props.usage?.trend7d || [])
const typeData = computed(() => props.usage?.byType || [])

const hasTrend = computed(() => trendData.value.length > 0 && trendData.value.some((p) => Number(p.count) > 0))
const hasType = computed(() => typeData.value.length > 0 && typeData.value.some((t) => Number(t.count) > 0))

function typeLabel(name: string): string {
  switch ((name || '').toUpperCase()) {
    case 'SELECT':
      return '查询'
    case 'INSERT':
      return '插入'
    case 'UPDATE':
      return '更新'
    case 'DELETE':
      return '删除'
    case 'REPLACE':
      return '替换'
    case 'MERGE':
      return '合并'
    case 'DDL':
      return '结构变更'
    case 'ALTER':
      return '修改结构'
    case 'CREATE':
      return '新建对象'
    case 'DROP':
      return '删除对象'
    case 'TRUNCATE':
      return '清空表'
    case 'EXPORT':
      return '数据导出'
    case 'IMPORT':
      return '数据导入'
    case 'SYNC':
      return '数据同步'
    case 'RESTORE':
      return '备份恢复'
    case 'FS_WRITE':
      return '文件写入'
    case 'SHELL':
      return '命令执行'
    case 'CODEGEN':
      return '代码生成'
    default:
      return name || '其他'
  }
}

// Top 5 横向条形图：同标签合并后取前 5，其余合并为「其他」
const typeTop5 = computed(() => {
  const grouped = new Map<string, number>()
  for (const t of typeData.value) {
    const value = Number(t.count) || 0
    if (value <= 0) continue
    const label = typeLabel(t.name)
    grouped.set(label, (grouped.get(label) || 0) + value)
  }
  const rows = Array.from(grouped, ([name, value]) => ({ name, value })).sort((a, b) => b.value - a.value)
  if (rows.length <= 5) return rows
  const rest = rows.slice(5).reduce((sum, r) => sum + r.value, 0)
  return rest > 0 ? [...rows.slice(0, 5), { name: '其他', value: rest }] : rows.slice(0, 5)
})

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
        splitLine: { lineStyle: { color: p.axis, type: 'dashed' } },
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
        areaStyle: {
          color: {
            type: 'linear',
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: p.accentFillStart },
              { offset: 1, color: p.accentFillEnd },
            ],
          },
        },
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
        lineStyle: { width: 2, color: p.dau, type: 'dashed' },
        itemStyle: { color: p.dau },
        data: trendData.value.map((d) => Number(d.activeUsers) || 0),
      },
    ],
  }
})

const typeOption = computed(() => {
  const p = palette.value
  const rows = typeTop5.value
  const total = rows.reduce((sum, r) => sum + r.value, 0)
  return {
    animationDuration: 500,
    grid: { left: 8, right: 48, top: 8, bottom: 4, containLabel: true },
    tooltip: {
      trigger: 'item',
      formatter: (params: any) => {
        const pct = total > 0 ? ((Number(params.value) / total) * 100).toFixed(1) : '0.0'
        return `${params.name}: ${params.value} (${pct}%)`
      },
      backgroundColor: p.tooltipBg,
      borderColor: p.tooltipBorder,
      textStyle: { color: p.tooltipText, fontSize: 12 },
    },
    xAxis: {
      type: 'value',
      minInterval: 1,
      splitLine: { lineStyle: { color: p.axis, type: 'dashed' } },
      axisLabel: { color: p.text, fontSize: 11 },
    },
    yAxis: {
      type: 'category',
      inverse: true,
      data: rows.map((r) => r.name),
      axisLine: { lineStyle: { color: p.axis } },
      axisTick: { show: false },
      axisLabel: { color: p.text, fontSize: 11 },
    },
    series: [
      {
        type: 'bar',
        barWidth: 14,
        data: rows.map((r) => ({
          value: r.value,
          itemStyle: {
            color: r.name === '其他' ? p.muted : p.accent,
            borderRadius: [0, 4, 4, 0],
          },
        })),
        label: { show: true, position: 'right', color: p.text, fontSize: 11 },
      },
    ],
  }
})
</script>

<style scoped>
.usage-charts {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 16px;
}

.chart-card {
  min-width: 0;
  padding: 18px 20px 14px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.chart-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 6px;
}

.chart-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.chart-sub {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.chart-empty {
  height: 240px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--text-tertiary);
  font-size: 13px;
}

.chart-empty .el-icon {
  color: var(--admin-accent-border);
}

@media (max-width: 1023px) {
  .usage-charts {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
