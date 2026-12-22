<template>
  <div class="runtime-trends">
    <TrendChartCard
      title="CPU 使用率"
      subtitle="进程 / 宿主"
      :current="currentCpu"
      :option="cpuOption"
      :has-data="hasCpu"
      :loading="loading"
      height="180px"
      empty-text="暂无 CPU 采样数据"
    />
    <TrendChartCard
      title="内存占用"
      subtitle="已分配 / 系统申请"
      :current="currentMemory"
      :option="memoryOption"
      :has-data="hasMemory"
      :loading="loading"
      height="180px"
      empty-text="暂无内存采样数据"
    />
    <TrendChartCard
      title="系统负载"
      subtitle="1 / 5 / 15 分钟平均"
      :current="currentLoad"
      :option="loadOption"
      :has-data="hasLoad"
      :loading="loading"
      height="180px"
      empty-text="该平台暂不支持系统负载采集或暂无采样数据"
    />
    <TrendChartCard
      title="Goroutine 数量"
      subtitle="当前运行协程数"
      :current="currentGoroutines"
      :option="goroutineOption"
      :has-data="hasGoroutines"
      :loading="loading"
      height="180px"
      empty-text="暂无 Goroutine 采样数据"
    />
    <TrendChartCard
      title="磁盘 IO 吞吐"
      subtitle="读 / 写速率"
      :current="currentIO"
      :option="ioOption"
      :has-data="hasIO"
      :loading="loading"
      height="180px"
      empty-text="该平台暂不支持 IO 采集或暂无采样数据"
    />
    <TrendChartCard
      title="网络带宽利用率"
      subtitle="接收 / 发送"
      :current="currentNetwork"
      :option="networkOption"
      :has-data="hasNetwork"
      :loading="loading"
      height="180px"
      empty-text="该平台暂不支持网络采集或暂无采样数据"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { InstanceMetrics, OverviewHistoryMetricsPoint, OverviewHistoryRange } from '@/api/admin'
import { areaGradient, useAdminChartPalette } from './adminChartPalette'
import {
  fmtBytes,
  fmtCount,
  fmtNum,
  fmtPercent,
  fmtRate,
  formatChartAxisTime,
  formatChartTooltipTime,
  loadText,
} from './runtimeFormat'
import TrendChartCard from './TrendChartCard.vue'

const props = defineProps<{
  points: OverviewHistoryMetricsPoint[]
  loading: boolean
  range: OverviewHistoryRange
  snapshot?: InstanceMetrics
}>()

const palette = useAdminChartPalette()

interface SeriesDef {
  name: string
  color: string
  values: Array<number | null | undefined>
  area?: boolean
  dashed?: boolean
  width?: number
  formatter: (v: number) => string
}

interface ChartOpts {
  yFormatter: (v: number) => string
  minInterval?: number
  max?: number | ((v: { min: number; max: number }) => number)
}

function formatAxisTime(ts: number): string {
  return formatChartAxisTime(ts, props.range)
}

function formatTooltipTime(ts: number): string {
  return formatChartTooltipTime(ts, props.range)
}

function buildOption(defs: SeriesDef[], opts: ChartOpts) {
  const p = palette.value
  const times = props.points.map((pt) => pt.t)
  const showSymbol = times.length <= 1
  return {
    animationDuration: 350,
    grid: { left: 4, right: 12, top: defs.length > 1 ? 28 : 10, bottom: 2, containLabel: true },
    legend:
      defs.length > 1
        ? {
            top: 0,
            right: 0,
            icon: 'circle',
            itemWidth: 8,
            itemHeight: 8,
            itemGap: 12,
            textStyle: { color: p.text, fontSize: 11 },
          }
        : undefined,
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
        const list = Array.isArray(params) ? params : [params]
        if (!list.length) return ''
        const firstVal = list[0]?.value
        const ts = Array.isArray(firstVal) ? Number(firstVal[0]) : Number(firstVal)
        const lines = list.map((item: any) => {
          const raw = Array.isArray(item.value) ? item.value[1] : item.value
          const def = defs[item.seriesIndex]
          const text =
            raw == null || !Number.isFinite(Number(raw)) ? '—' : def ? def.formatter(Number(raw)) : String(raw)
          return `${item.marker || ''}${item.seriesName}: ${text}`
        })
        return `<div style="margin-bottom:4px;opacity:0.78">${formatTooltipTime(ts)}</div>${lines.join('<br/>')}`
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
        formatter: (val: number) => formatAxisTime(val),
      },
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      min: 0,
      max: opts.max,
      minInterval: opts.minInterval,
      splitNumber: 3,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: p.gridSplit, type: 'dashed' } },
      axisLabel: { color: p.text, fontSize: 10.5, formatter: (val: number) => opts.yFormatter(val) },
    },
    series: defs.map((def) => ({
      name: def.name,
      type: 'line',
      smooth: 0.3,
      symbol: 'circle',
      symbolSize: 5,
      showSymbol,
      connectNulls: false,
      lineStyle: { width: def.width ?? 2, color: def.color, type: def.dashed ? 'dashed' : 'solid' },
      itemStyle: { color: def.color },
      areaStyle: def.area ? { color: areaGradient(def.color, 0.22, 0.01) } : undefined,
      data: times.map((t, i) => [t, def.values[i] ?? null]),
    })),
  }
}

const points = computed(() => props.points || [])
const latest = computed(() => (points.value.length ? points.value[points.value.length - 1] : null))

const hasCpu = computed(() => points.value.length > 0)
const hasMemory = computed(() => points.value.length > 0)
const hasLoad = computed(() => points.value.some((p) => p.load1 != null || p.load5 != null || p.load15 != null))
const hasGoroutines = computed(() => points.value.length > 0)
const hasIO = computed(() => points.value.some((p) => p.ioReadBps != null || p.ioWriteBps != null))
const hasNetwork = computed(() => points.value.some((p) => p.netRxUtilPercent != null || p.netTxUtilPercent != null))

const currentCpu = computed(() => {
  const m = props.snapshot
  if (m) return `进程 ${fmtPercent(m.cpuPercent)} · 宿主 ${fmtPercent(m.systemCpuPercent)}`
  const p = latest.value
  return p ? `进程 ${fmtPercent(p.cpuPercent)} · 宿主 ${fmtPercent(p.systemCpuPercent)}` : ''
})

const currentMemory = computed(() => {
  const m = props.snapshot
  if (m) return `分配 ${fmtBytes(m.memAllocBytes)} · 系统 ${fmtBytes(m.memSysBytes)}`
  const p = latest.value
  return p ? `分配 ${fmtBytes(p.memAllocBytes)} · 系统 ${fmtBytes(p.memSysBytes)}` : ''
})

const currentLoad = computed(() => {
  const m = props.snapshot
  if (m) return loadText(m)
  const p = latest.value
  if (!p || (p.load1 == null && p.load5 == null && p.load15 == null)) return ''
  return `${fmtNum(p.load1)} / ${fmtNum(p.load5)} / ${fmtNum(p.load15)}`
})

const currentGoroutines = computed(() => {
  const m = props.snapshot
  if (m) {
    const peak = m.goroutinesPeak ?? 0
    return `当前 ${fmtCount(m.goroutines)}${peak > 0 ? ` · 峰值 ${peak}` : ''}`
  }
  const p = latest.value
  return p ? `当前 ${Math.round(p.goroutines)}` : ''
})

const currentIO = computed(() => {
  const m = props.snapshot
  if (m) return `读 ${fmtRate(m.ioReadBps)} · 写 ${fmtRate(m.ioWriteBps)}`
  const p = latest.value
  return p ? `读 ${fmtRate(p.ioReadBps)} · 写 ${fmtRate(p.ioWriteBps)}` : ''
})

const currentNetwork = computed(() => {
  const m = props.snapshot
  if (m) return `收 ${fmtPercent(m.netRxUtilPercent)} · 发 ${fmtPercent(m.netTxUtilPercent)}`
  const p = latest.value
  return p ? `收 ${fmtPercent(p.netRxUtilPercent)} · 发 ${fmtPercent(p.netTxUtilPercent)}` : ''
})

const cpuOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: '进程 CPU',
        color: p.accent,
        values: points.value.map((pt) => pt.cpuPercent),
        area: true,
        formatter: (v) => `${v.toFixed(1)}%`,
      },
      {
        name: '宿主 CPU',
        color: p.accent2,
        values: points.value.map((pt) => pt.systemCpuPercent),
        formatter: (v) => `${v.toFixed(1)}%`,
      },
    ],
    { yFormatter: (v) => `${Math.round(v)}%` },
  )
})

const memoryOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: '已分配',
        color: p.accent,
        values: points.value.map((pt) => pt.memAllocBytes),
        area: true,
        formatter: fmtBytes,
      },
      {
        name: '系统申请',
        color: p.accent2,
        values: points.value.map((pt) => pt.memSysBytes),
        formatter: fmtBytes,
      },
    ],
    { yFormatter: (v) => fmtBytes(v) },
  )
})

const loadOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: '1 分钟',
        color: p.accent,
        values: points.value.map((pt) => pt.load1),
        formatter: (v) => v.toFixed(2),
      },
      {
        name: '5 分钟',
        color: p.accent2,
        values: points.value.map((pt) => pt.load5),
        formatter: (v) => v.toFixed(2),
      },
      {
        name: '15 分钟',
        color: p.accent4,
        values: points.value.map((pt) => pt.load15),
        formatter: (v) => v.toFixed(2),
      },
    ],
    { yFormatter: (v) => (v >= 10 ? v.toFixed(0) : v.toFixed(1)) },
  )
})

const goroutineOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: 'Goroutine',
        color: p.accent3,
        values: points.value.map((pt) => pt.goroutines),
        area: true,
        formatter: (v) => `${Math.round(v)}`,
      },
    ],
    { yFormatter: (v) => `${Math.round(v)}`, minInterval: 1 },
  )
})

const ioOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: '读取',
        color: p.accent,
        values: points.value.map((pt) => pt.ioReadBps),
        area: true,
        formatter: fmtRate,
      },
      {
        name: '写入',
        color: p.accent2,
        values: points.value.map((pt) => pt.ioWriteBps),
        formatter: fmtRate,
      },
    ],
    { yFormatter: (v) => fmtRate(v) },
  )
})

const networkOption = computed(() => {
  const p = palette.value
  return buildOption(
    [
      {
        name: '接收',
        color: p.accent,
        values: points.value.map((pt) => pt.netRxUtilPercent),
        area: true,
        formatter: (v) => `${v.toFixed(1)}%`,
      },
      {
        name: '发送',
        color: p.accent2,
        values: points.value.map((pt) => pt.netTxUtilPercent),
        formatter: (v) => `${v.toFixed(1)}%`,
      },
    ],
    {
      yFormatter: (v) => `${Math.round(v)}%`,
      max: (v) => Math.min(100, Math.max(10, Math.ceil(v.max * 1.15))),
    },
  )
})
</script>

<style scoped>
.runtime-trends {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 1279px) {
  .runtime-trends {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .runtime-trends {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
