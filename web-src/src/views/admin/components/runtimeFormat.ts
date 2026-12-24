import type { InstanceMetrics, OverviewHistoryRange } from '@/api/admin'

/** 实例运行趋势指标键 */
export type RuntimeMetricKey = 'cpu' | 'memory' | 'load' | 'io' | 'network' | 'goroutines'

/** 首屏趋势指标切换顺序 */
export const RUNTIME_METRIC_TABS: { key: RuntimeMetricKey; label: string }[] = [
  { key: 'cpu', label: 'CPU' },
  { key: 'memory', label: '内存' },
  { key: 'load', label: '负载' },
  { key: 'io', label: 'IO' },
  { key: 'network', label: '网络' },
  { key: 'goroutines', label: 'Goroutine' },
]

export function fmtBytes(bytes?: number | null): string {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes)) return '—'
  const abs = Math.abs(bytes)
  if (abs >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(2)} GB`
  if (abs >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(1)} MB`
  if (abs >= 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${Math.round(bytes)} B`
}

export function fmtRate(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return `${fmtBytes(v)}/s`
}

export function fmtPercent(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return `${v.toFixed(1)}%`
}

/** 是否为容器 cgroup 采集口径（旧版本心跳缺 scope 按宿主处理） */
export function isContainerScope(m?: { scope?: string } | null): boolean {
  return m?.scope === 'container'
}

/** 格式化 CPU 核数：大数值保留 2 位，小配额（如 0.01 核）保留更多有效小数并去掉多余 0 */
export function fmtCores(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  const abs = Math.abs(v)
  if (abs >= 100) return `${Math.round(v)}`
  const text = abs >= 1 ? v.toFixed(2) : abs >= 0.01 ? v.toFixed(3) : v.toFixed(4)
  return text.includes('.') ? text.replace(/\.?0+$/, '') : text
}

export function fmtNum(v: unknown, digits = 2): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return v.toFixed(digits)
}

/** 宿主（操作系统）内存使用率（%），数据缺失或异常时返回 null */
export function hostMemPercent(used?: number | null, total?: number | null): number | null {
  if (typeof used !== 'number' || !Number.isFinite(used)) return null
  if (typeof total !== 'number' || !Number.isFinite(total) || total <= 0) return null
  return (used / total) * 100
}

/** 宿主内存摘要：使用率 · 已用量，如 38.4% · 12.3 GB */
export function fmtHostMem(used?: number | null, total?: number | null): string {
  const pct = hostMemPercent(used, total)
  if (pct == null) return '—'
  return `${pct.toFixed(1)}% · ${fmtBytes(used)}`
}

export function loadText(m?: InstanceMetrics | null): string {
  if (!m) return '—'
  if (m.load1 == null && m.load5 == null && m.load15 == null) return '—'
  return `${fmtNum(m.load1)} / ${fmtNum(m.load5)} / ${fmtNum(m.load15)}`
}

export function fmtCount(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return String(Math.round(v))
}

export function fmtDurationMs(ms?: number | null): string {
  if (typeof ms !== 'number' || !Number.isFinite(ms) || ms <= 0) return '0 ms'
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)} s`
  return `${Math.round(ms)} ms`
}

export function fmtUptime(sec?: number): string {
  if (typeof sec !== 'number' || !Number.isFinite(sec) || sec < 0) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  if (d > 0) return `${d}天${h}小时`
  if (h > 0) return `${h}小时${m}分`
  if (m > 0) return `${m}分钟`
  return `${s}秒`
}

export function fmtTime(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

export function formatChartAxisTime(ts: number, range: OverviewHistoryRange): string {
  const d = new Date(Number(ts))
  if (Number.isNaN(d.getTime())) return ''
  if (range === '7d') return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

export function formatChartTooltipTime(ts: number, range: OverviewHistoryRange): string {
  const d = new Date(Number(ts))
  if (Number.isNaN(d.getTime())) return ''
  const date = `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
  const seconds = range === '1h' ? `:${pad2(d.getSeconds())}` : ''
  return `${date} ${pad2(d.getHours())}:${pad2(d.getMinutes())}${seconds}`
}
