<template>
  <TrendChartCard
    :title="title"
    :subtitle="subtitle"
    :current="current"
    :option="option"
    :has-data="hasData"
    :loading="loading"
    :height="height"
    :empty-text="emptyText"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { OverviewHistoryPoolPoint, OverviewHistoryRange } from '@/api/admin'
import { areaGradient, useAdminChartPalette } from './adminChartPalette'
import { formatChartAxisTime, formatChartTooltipTime } from './runtimeFormat'
import TrendChartCard from './TrendChartCard.vue'

const props = withDefaults(
  defineProps<{
    points: OverviewHistoryPoolPoint[]
    range: OverviewHistoryRange
    title: string
    subtitle?: string
    current?: string
    loading?: boolean
    height?: string
    emptyText?: string
  }>(),
  {
    subtitle: '',
    current: '',
    loading: false,
    height: '180px',
    emptyText: '暂无连接池采样数据',
  },
)

const palette = useAdminChartPalette()

function fmtPoolCount(v: number): string {
  if (!Number.isFinite(v)) return '—'
  return Number.isInteger(v) ? String(v) : v.toFixed(1)
}

const points = computed(() => props.points || [])
const hasData = computed(() => points.value.length > 0)
const showMax = computed(() => points.value.some((p) => Number(p.maxOpen) > 0))
const showWait = computed(() => points.value.some((p) => Number(p.waitCount) > 0))

const option = computed(() => {
  const p = palette.value
  const list = points.value
  const times = list.map((pt) => pt.t)
  const showSymbol = times.length <= 1

  const series: any[] = [
    {
      name: '使用中',
      type: 'line',
      stack: 'conn',
      smooth: 0.3,
      symbol: 'circle',
      symbolSize: 5,
      showSymbol,
      lineStyle: { width: 2, color: p.accent },
      itemStyle: { color: p.accent },
      areaStyle: { color: areaGradient(p.accent, 0.26, 0.02) },
      data: times.map((t, i) => [t, list[i].inUse]),
    },
    {
      name: '空闲',
      type: 'line',
      stack: 'conn',
      smooth: 0.3,
      symbol: 'circle',
      symbolSize: 5,
      showSymbol,
      lineStyle: { width: 2, color: p.accent2 },
      itemStyle: { color: p.accent2 },
      areaStyle: { color: areaGradient(p.accent2, 0.18, 0.01) },
      data: times.map((t, i) => [t, list[i].idle]),
    },
  ]
  if (showMax.value) {
    series.push({
      name: '上限',
      type: 'line',
      smooth: 0.2,
      symbol: 'none',
      showSymbol: false,
      lineStyle: { width: 1.5, color: p.accent4, type: 'dashed' },
      itemStyle: { color: p.accent4 },
      data: times.map((t, i) => [t, list[i].maxOpen]),
    })
  }
  if (showWait.value) {
    series.push({
      name: '等待次数',
      type: 'bar',
      yAxisIndex: 1,
      barMaxWidth: 10,
      itemStyle: { color: p.accent5, opacity: 0.72, borderRadius: [2, 2, 0, 0] },
      data: times.map((t, i) => [t, list[i].waitCount]),
    })
  }

  const yAxis: any[] = [
    {
      type: 'value',
      min: 0,
      minInterval: 1,
      splitNumber: 3,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: p.gridSplit, type: 'dashed' } },
      axisLabel: { color: p.text, fontSize: 10.5, formatter: (v: number) => `${Math.round(v)}` },
    },
  ]
  if (showWait.value) {
    yAxis.push({
      type: 'value',
      min: 0,
      minInterval: 1,
      splitNumber: 2,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { show: false },
      axisLabel: { color: p.text, fontSize: 10.5, formatter: (v: number) => `${Math.round(v)}` },
    })
  }

  return {
    animationDuration: 350,
    grid: { left: 4, right: showWait.value ? 12 : 12, top: 28, bottom: 2, containLabel: true },
    legend: {
      top: 0,
      right: 0,
      icon: 'circle',
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 10,
      textStyle: { color: p.text, fontSize: 11 },
    },
    tooltip: {
      trigger: 'axis',
      confine: true,
      backgroundColor: p.tooltipBg,
      borderColor: p.tooltipBorder,
      borderWidth: 1,
      padding: [8, 10],
      textStyle: { color: p.tooltipText, fontSize: 12 },
      axisPointer: { type: 'line', lineStyle: { color: p.axis } },
      formatter: (params: any) => {
        const arr = Array.isArray(params) ? params : [params]
        if (!arr.length) return ''
        const firstVal = arr[0]?.value
        const ts = Array.isArray(firstVal) ? Number(firstVal[0]) : Number(firstVal)
        const lines = arr.map((item: any) => {
          const raw = Array.isArray(item.value) ? item.value[1] : item.value
          const value = Number(raw)
          const text = Number.isFinite(value)
            ? item.seriesName === '等待次数'
              ? `${Math.round(value)} 次`
              : fmtPoolCount(value)
            : '—'
          return `${item.marker || ''}${item.seriesName}: ${text}`
        })
        return `<div style="margin-bottom:4px;opacity:0.78">${formatChartTooltipTime(ts, props.range)}</div>${lines.join('<br/>')}`
      },
    },
    xAxis: {
      type: 'time',
      boundaryGap: false,
      axisLine: { lineStyle: { color: p.axis } },
      axisTick: { show: false },
      axisLabel: {
        color: p.text,
        fontSize: 10.5,
        hideOverlap: true,
        formatter: (val: number) => formatChartAxisTime(val, props.range),
      },
      splitLine: { show: false },
    },
    yAxis,
    series,
  }
})
</script>
