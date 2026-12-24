<template>
  <TrendChartCard
    :title="meta.title"
    :subtitle="meta.subtitle"
    :current="showCurrent ? meta.current : ''"
    :option="meta.option"
    :has-data="meta.hasData"
    :loading="loading"
    :height="height"
    :empty-text="meta.emptyText"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { InstanceMetrics, OverviewHistoryMetricsPoint, OverviewHistoryRange } from '@/api/admin'
import { areaGradient, useAdminChartPalette } from './adminChartPalette'
import {
  fmtBytes,
  fmtCores,
  fmtCount,
  fmtNum,
  fmtPercent,
  fmtRate,
  formatChartAxisTime,
  formatChartTooltipTime,
  hostMemPercent,
  isContainerScope,
  loadText,
  type RuntimeMetricKey,
} from './runtimeFormat'
import TrendChartCard from './TrendChartCard.vue'

const props = withDefaults(
  defineProps<{
    metric: RuntimeMetricKey
    points: OverviewHistoryMetricsPoint[]
    loading: boolean
    range: OverviewHistoryRange
    snapshot?: InstanceMetrics
    height?: string
    /** 是否在卡片右上角展示当前值（首屏指标块已展示时可关闭，避免重复） */
    showCurrent?: boolean
  }>(),
  {
    height: '180px',
    showCurrent: true,
  },
)

const palette = useAdminChartPalette()

interface SeriesDef {
  name: string
  color: string
  values: Array<number | null | undefined>
  area?: boolean
  dashed?: boolean
  width?: number
  /** 所属 Y 轴，默认左轴 */
  axis?: 'left' | 'right'
  formatter: (v: number) => string
}

interface ChartOpts {
  yFormatter: (v: number) => string
  minInterval?: number
  max?: number | ((v: { min: number; max: number }) => number)
  /** 右侧副轴：宿主内存与进程内存量级差异大，分轴展示避免进程曲线被压平 */
  secondaryY?: {
    yFormatter: (v: number) => string
    minInterval?: number
  }
  /** 容器模式下在 tooltip 追加配额核数/限流等说明 */
  tooltipExtra?: (ts: number) => string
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
  const baseYAxis = {
    type: 'value',
    min: 0,
    splitNumber: 3,
    axisLine: { show: false },
    axisTick: { show: false },
    splitLine: { lineStyle: { color: p.gridSplit, type: 'dashed' } },
  }
  const yAxis: any[] = [
    {
      ...baseYAxis,
      max: opts.max,
      minInterval: opts.minInterval,
      axisLabel: { color: p.text, fontSize: 10.5, formatter: (val: number) => opts.yFormatter(val) },
    },
  ]
  if (opts.secondaryY) {
    yAxis.push({
      ...baseYAxis,
      position: 'right',
      minInterval: opts.secondaryY.minInterval,
      splitLine: { show: false },
      axisLabel: { color: p.text, fontSize: 10.5, formatter: (val: number) => opts.secondaryY?.yFormatter(val) },
    })
  }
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
        const extra = opts.tooltipExtra ? opts.tooltipExtra(ts) : ''
        const extraHtml = extra ? `<br/><span style="opacity:0.85">${extra}</span>` : ''
        return `<div style="margin-bottom:4px;opacity:0.78">${formatTooltipTime(ts)}</div>${lines.join('<br/>')}${extraHtml}`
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
    yAxis,
    series: defs.map((def) => ({
      name: def.name,
      type: 'line',
      yAxisIndex: def.axis === 'right' ? 1 : 0,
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
/** 容器 cgroup 口径：CPU 为配额占用率、内存为工作集/上限、网络展示收发速率 */
const container = computed(() => isContainerScope(props.snapshot))
const scopeLabel = computed(() => (container.value ? '容器' : '宿主'))

const hasCpu = computed(() => points.value.length > 0)
const hasMemory = computed(() => points.value.length > 0)
const hasHostMemory = computed(() =>
  points.value.some((p) => p.systemMemUsedBytes != null || p.systemMemTotalBytes != null),
)
const hasLoad = computed(() => points.value.some((p) => p.load1 != null || p.load5 != null || p.load15 != null))
const hasGoroutines = computed(() => points.value.length > 0)
const hasIO = computed(() => points.value.some((p) => p.ioReadBps != null || p.ioWriteBps != null))
const hasNetwork = computed(() =>
  container.value
    ? points.value.some((p) => p.netRxBps != null || p.netTxBps != null)
    : points.value.some((p) => p.netRxUtilPercent != null || p.netTxUtilPercent != null),
)

const currentCpu = computed(() => {
  const m = props.snapshot
  if (m) return `进程 ${fmtPercent(m.cpuPercent)} · ${scopeLabel.value} ${fmtPercent(m.systemCpuPercent)}`
  const p = latest.value
  return p ? `进程 ${fmtPercent(p.cpuPercent)} · ${scopeLabel.value} ${fmtPercent(p.systemCpuPercent)}` : ''
})

const currentMemory = computed(() => {
  const m = props.snapshot
  if (m) {
    return `分配 ${fmtBytes(m.memAllocBytes)} · 申请 ${fmtBytes(m.memSysBytes)} · ${scopeLabel.value} ${fmtPercent(
      hostMemPercent(m.systemMemUsedBytes, m.systemMemTotalBytes),
    )}`
  }
  const p = latest.value
  return p
    ? `分配 ${fmtBytes(p.memAllocBytes)} · 申请 ${fmtBytes(p.memSysBytes)} · ${scopeLabel.value} ${fmtPercent(
        hostMemPercent(p.systemMemUsedBytes, p.systemMemTotalBytes),
      )}`
    : ''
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
  if (container.value) {
    if (m) return `收 ${fmtRate(m.netRxBps)} · 发 ${fmtRate(m.netTxBps)}`
    const p = latest.value
    return p ? `收 ${fmtRate(p.netRxBps)} · 发 ${fmtRate(p.netTxBps)}` : ''
  }
  if (m) return `收 ${fmtPercent(m.netRxUtilPercent)} · 发 ${fmtPercent(m.netTxUtilPercent)}`
  const p = latest.value
  return p ? `收 ${fmtPercent(p.netRxUtilPercent)} · 发 ${fmtPercent(p.netTxUtilPercent)}` : ''
})

// 容器 CPU tooltip 追加配额核数、实际核数与限流信息
function cpuTooltipExtra(ts: number): string {
  if (!container.value) return ''
  const pt = points.value.find((p) => p.t === ts)
  if (!pt) return ''
  const parts: string[] = []
  if (pt.cpuLimitCores != null && pt.cpuLimitCores > 0) {
    const usedCores = ((pt.systemCpuPercent ?? 0) / 100) * pt.cpuLimitCores
    parts.push(`配额 ${fmtCores(pt.cpuLimitCores)} 核 · 实际 ${fmtCores(usedCores)} 核`)
  }
  if ((pt.cpuThrottledCount ?? 0) > 0) {
    parts.push(`限流 ${Math.round(pt.cpuThrottledCount)} 次，共 ${Math.round(pt.cpuThrottledMs ?? 0)} ms`)
  }
  return parts.join(' · ')
}

const cpuOption = computed(() => {
  const p = palette.value
  const opts: ChartOpts = { yFormatter: (v) => `${Math.round(v)}%` }
  if (container.value) {
    opts.max = 100
    opts.tooltipExtra = cpuTooltipExtra
  }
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
        name: container.value ? '容器 CPU' : '宿主 CPU',
        color: p.accent2,
        values: points.value.map((pt) => pt.systemCpuPercent),
        formatter: (v) => `${v.toFixed(1)}%`,
      },
    ],
    opts,
  )
})

const memoryOption = computed(() => {
  const p = palette.value
  const defs: SeriesDef[] = [
    {
      name: '进程分配',
      color: p.accent,
      values: points.value.map((pt) => pt.memAllocBytes),
      area: true,
      formatter: fmtBytes,
    },
    {
      name: '进程申请',
      color: p.accent2,
      values: points.value.map((pt) => pt.memSysBytes),
      formatter: fmtBytes,
    },
  ]
  const opts: ChartOpts = { yFormatter: (v) => fmtBytes(v) }
  // 旧版本实例历史采样无宿主/容器内存字段时，不展示对应图例与副轴
  if (hasHostMemory.value) {
    defs.push(
      {
        name: container.value ? '容器已用' : '宿主已用',
        color: p.accent3,
        values: points.value.map((pt) => pt.systemMemUsedBytes),
        axis: 'right',
        formatter: fmtBytes,
      },
      {
        name: container.value ? '容器上限' : '宿主总量',
        color: p.accent4,
        values: points.value.map((pt) => pt.systemMemTotalBytes),
        axis: 'right',
        dashed: true,
        width: 1.5,
        formatter: fmtBytes,
      },
    )
    opts.secondaryY = { yFormatter: (v) => fmtBytes(v) }
  }
  return buildOption(defs, opts)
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
  if (container.value) {
    return buildOption(
      [
        {
          name: '接收',
          color: p.accent,
          values: points.value.map((pt) => pt.netRxBps),
          area: true,
          formatter: fmtRate,
        },
        {
          name: '发送',
          color: p.accent2,
          values: points.value.map((pt) => pt.netTxBps),
          formatter: fmtRate,
        },
      ],
      { yFormatter: (v) => fmtRate(v) },
    )
  }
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

const meta = computed(() => {
  switch (props.metric) {
    case 'cpu':
      return {
        title: 'CPU 使用率',
        subtitle: container.value ? '进程 / 容器配额' : '进程 / 宿主',
        current: currentCpu.value,
        option: cpuOption.value,
        hasData: hasCpu.value,
        emptyText: '暂无 CPU 采样数据',
      }
    case 'memory':
      return {
        title: '内存占用',
        subtitle: container.value ? '进程 / 容器' : '进程 / 宿主',
        current: currentMemory.value,
        option: memoryOption.value,
        hasData: hasMemory.value,
        emptyText: '暂无内存采样数据',
      }
    case 'load':
      return {
        title: '系统负载',
        subtitle: container.value ? '宿主负载 · 1 / 5 / 15 分钟' : '1 / 5 / 15 分钟平均',
        current: currentLoad.value,
        option: loadOption.value,
        hasData: hasLoad.value,
        emptyText: '该平台暂不支持系统负载采集或暂无采样数据',
      }
    case 'io':
      return {
        title: '磁盘 IO 吞吐',
        subtitle: container.value ? '容器 IO · 读 / 写速率' : '读 / 写速率',
        current: currentIO.value,
        option: ioOption.value,
        hasData: hasIO.value,
        emptyText: '该平台暂不支持 IO 采集或暂无采样数据',
      }
    case 'network':
      return {
        title: container.value ? '网络收发速率' : '网络带宽利用率',
        subtitle: container.value ? '容器网卡 · 接收 / 发送' : '接收 / 发送',
        current: currentNetwork.value,
        option: networkOption.value,
        hasData: hasNetwork.value,
        emptyText: '该平台暂不支持网络采集或暂无采样数据',
      }
    case 'goroutines':
      return {
        title: 'Goroutine 数量',
        subtitle: '当前运行协程数',
        current: currentGoroutines.value,
        option: goroutineOption.value,
        hasData: hasGoroutines.value,
        emptyText: '暂无 Goroutine 采样数据',
      }
  }
})
</script>
