<template>
  <div class="db-monitor">
    <!-- 性能趋势：历史趋势（优先展示），时间范围复用运行详情顶部切换 -->
    <section class="dm-section">
      <div class="dm-section-head">
        <span class="dm-section-title">性能趋势</span>
        <div class="dm-trend-toolbar">
          <el-button size="small" :loading="historyLoading" @click="loadHistory">刷新</el-button>
        </div>
      </div>

      <!-- 部分指标无法采集时的原因提示（如 Oracle 账号缺少 v$ 视图权限） -->
      <el-alert v-if="metricsWarning" :title="metricsWarning" type="warning" show-icon :closable="false" />

      <div v-if="historyAllEmpty" class="dm-empty">{{ historyLoading ? '加载中…' : historyUnavailableText }}</div>
      <div v-else class="dm-history-grid">
        <div v-for="chart in historyCharts" :key="chart.key" class="dm-history-card">
          <div class="dm-history-head">
            <div class="dm-history-title">
              <span class="dm-tile-legend" :style="{ background: chart.color }"></span>
              <span>{{ chart.label }}</span>
            </div>
            <span v-if="chart.statsText" class="dm-history-stats" :title="chart.statsTitle">
              {{ chart.statsText }}
            </span>
          </div>
          <div v-if="chart.option" class="dm-chart">
            <EChart :option="chart.option" height="120px" />
          </div>
          <div v-else class="dm-history-empty" :title="chart.emptyText">{{ chart.emptyText }}</div>
        </div>
      </div>
    </section>

    <!-- 监控概览：核心指标组 + 慢查询/锁等待 + 资源与服务器信息 -->
    <section class="dm-section">
      <div class="dm-section-head">
        <div class="dm-section-title-group">
          <span class="dm-section-title">监控概览</span>
          <span v-if="updateTime" class="dm-update-time">更新于 {{ updateTime }}</span>
        </div>
        <el-button size="small" :loading="loading" @click="refresh">刷新</el-button>
      </div>

      <el-alert v-if="loadError" :title="loadError" type="error" show-icon :closable="false" />
      <!-- 服务器信息/变量接口降级提示（如 Oracle 账号缺少 v$parameter 权限） -->
      <el-alert v-if="serverInfoWarning" :title="serverInfoWarning" type="warning" show-icon :closable="false" />

      <!-- 核心指标组：概览与性能趋势共用 QPS / TPS / 连接数 / 缓冲池命中率 -->
      <div class="dm-core-grid">
        <div
          v-for="tile in coreTiles"
          :key="tile.key"
          class="dm-tile dm-core-tile"
          :class="tile.tone ? `is-${tile.tone}` : ''"
        >
          <div class="dm-tile-head">
            <span class="dm-tile-label">{{ tile.label }}</span>
            <span class="dm-tile-legend" :style="{ background: tile.color }"></span>
          </div>
          <span class="dm-tile-value" :class="{ 'is-muted': tile.muted }">{{ tile.value }}</span>
          <span class="dm-tile-hint" :title="tile.hint">{{ tile.hint }}</span>
        </div>
      </div>

      <!-- 概览其余指标 -->
      <div class="dm-extra-grid">
        <div
          class="dm-tile"
          :class="{ 'is-danger': hasSlowQueries }"
          :role="canDrillSlow ? 'button' : undefined"
          :tabindex="canDrillSlow ? 0 : undefined"
          :aria-label="canDrillSlow ? `慢查询：${slowText}，查看详情` : undefined"
          @click="openSlowDetail"
          @keydown.enter.prevent="openSlowDetail"
          @keydown.space.prevent="openSlowDetail"
        >
          <span class="dm-tile-label">慢查询</span>
          <span class="dm-tile-value" :class="{ 'is-muted': slowText === '—' }">{{ slowText }}</span>
          <span class="dm-tile-hint" :title="slowHint">{{ slowHint }}</span>
          <span v-if="canDrillSlow" class="dm-tile-action">详情 ›</span>
        </div>
        <div class="dm-tile" :class="{ 'is-danger': hasLockWaits }">
          <span class="dm-tile-label">锁等待</span>
          <span class="dm-tile-value" :class="{ 'is-muted': lockText === '—' }">{{ lockText }}</span>
          <span class="dm-tile-hint" :title="lockHint">{{ lockHint }}</span>
        </div>
      </div>

      <!-- 资源与引擎：按数据库实际能力裁剪展示 -->
      <div v-if="showResourceCards" class="dm-resource-grid">
        <div v-if="showBufferPoolUsage" class="dm-card">
          <div class="dm-card-title">缓冲池使用</div>
          <div class="dm-resource-row">
            <span class="dm-resource-label">已用 / 总大小</span>
            <span class="dm-resource-value">
              {{ formatBytes(resources?.bufferPoolUsed ?? 0) }} / {{ formatBytes(resources?.bufferPoolSize ?? 0) }}
            </span>
          </div>
          <el-progress :percentage="bufferUsagePercent" :stroke-width="8" :color="bufferUsageColor" :show-text="false" />
          <div class="dm-resource-foot">
            <span>使用率 {{ bufferUsagePercent }}%</span>
            <span>命中率 {{ hitRateText }}</span>
          </div>
        </div>

        <div v-if="showInnodbRows" class="dm-card">
          <div class="dm-card-title">InnoDB 行操作</div>
          <div class="dm-mini-grid">
            <div class="dm-mini-stat">
              <span class="dm-mini-label">读取</span>
              <span class="dm-mini-value">{{ formatNum(resources?.innodbRowsRead) }}</span>
            </div>
            <div class="dm-mini-stat">
              <span class="dm-mini-label">插入</span>
              <span class="dm-mini-value">{{ formatNum(resources?.innodbRowsInserted) }}</span>
            </div>
            <div class="dm-mini-stat">
              <span class="dm-mini-label">更新</span>
              <span class="dm-mini-value">{{ formatNum(resources?.innodbRowsUpdated) }}</span>
            </div>
            <div class="dm-mini-stat">
              <span class="dm-mini-label">删除</span>
              <span class="dm-mini-value">{{ formatNum(resources?.innodbRowsDeleted) }}</span>
            </div>
          </div>
        </div>
      </div>

      <div v-if="serverEntries.length > 0" class="dm-card">
        <div class="dm-card-title">服务器信息</div>
        <div class="dm-info-grid">
          <div v-for="item in serverEntries" :key="item.label" class="dm-info-item">
            <span class="dm-info-label">{{ item.label }}</span>
            <span class="dm-info-value" :title="item.value">{{ item.value }}</span>
          </div>
        </div>
      </div>
    </section>

    <SlowQueryDetailDialog
      v-model="slowDetailVisible"
      :conn-id="connId"
      :db-type="dbType"
      :slow-count="slowCount"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { OverviewHistoryRange } from '@/api/admin'
import {
  getMonitorAllStatus,
  getMonitorAllVariables,
  getMonitorHistory,
  getMonitorMetrics,
  getMonitorResources,
} from '@/api/conn'
import { handleError } from '@/utils/errorHandler'
import { formatBytes, formatNum, formatUptime } from '@/components/db-tools/composables/useMonitorFormat'
import SlowQueryDetailDialog from '@/components/db-tools/components/MonitorSlowQueryDetailDialog.vue'
import EChart from '@/components/common/EChart.vue'
import { areaGradient, useAdminChartPalette } from './adminChartPalette'

interface MonitorMetrics {
  connections?: number
  activeConnections?: number
  qps?: number
  tps?: number
  threadsRunning?: number
  threadsConnected?: number
  slowQueries?: number
  lockWaits?: number
  timestamp?: string
  /** 无法采集的指标及原因（键为 qps/tps/connections/slowQueries/lockWaits） */
  unavailable?: Record<string, string>
  [key: string]: unknown
}

interface MonitorResources {
  bufferPoolHitRate?: number
  bufferPoolSize?: number
  bufferPoolUsed?: number
  innodbRowsRead?: number
  innodbRowsInserted?: number
  innodbRowsUpdated?: number
  innodbRowsDeleted?: number
  /** 无法采集的资源指标及原因（键如 bufferPoolHitRate） */
  unavailable?: Record<string, string>
  [key: string]: unknown
}

type CoreMetricKey = 'qps' | 'tps' | 'connections' | 'bufferHitRate'

interface HistoryPoint {
  timestamp: string
  value: number
}

interface CoreTile {
  key: CoreMetricKey
  label: string
  color: string
  value: string
  hint: string
  muted: boolean
  tone?: 'warn' | 'danger'
}

// 时间范围配置：与运行详情顶部时间范围一致（1 小时 / 6 小时 / 24 小时 / 7 天）
const HISTORY_RANGE_CONFIG: Record<OverviewHistoryRange, { interval: 'raw' | '5min' | '1hour'; durationMs: number }> = {
  '1h': { interval: 'raw', durationMs: 60 * 60 * 1000 },
  '6h': { interval: '5min', durationMs: 6 * 60 * 60 * 1000 },
  '24h': { interval: '5min', durationMs: 24 * 60 * 60 * 1000 },
  '7d': { interval: '1hour', durationMs: 7 * 24 * 60 * 60 * 1000 },
}

const props = defineProps<{
  connId: string
  /** 复用运行详情的时间范围（1 小时 / 6 小时 / 24 小时 / 7 天） */
  range: OverviewHistoryRange
  /** 抽屉可见时才加载趋势，关闭后停止请求 */
  active: boolean
}>()

const palette = useAdminChartPalette()

const loading = ref(false)
const loadError = ref('')
const metrics = ref<MonitorMetrics | null>(null)
const resources = ref<MonitorResources | null>(null)
const serverInfo = ref<Record<string, string>>({})
const serverInfoWarning = ref('')
const dbType = ref('')

const dbKind = computed<'mysql' | 'oracle' | 'sqlite' | ''>(() => {
  const t = (dbType.value || '').toLowerCase()
  if (t === 'mysql' || t === 'mariadb') return 'mysql'
  if (t === 'oracle') return 'oracle'
  if (t === 'sqlite' || t === 'sqlite3') return 'sqlite'
  return ''
})
const isMysqlLike = computed(() => dbKind.value === 'mysql')
const isOracle = computed(() => dbKind.value === 'oracle')
const isSqlite = computed(() => dbKind.value === 'sqlite')

// 历史趋势数据：按指标 key 缓存时间序列，支持多指标小图并列展示
const historySeries = ref<Record<string, HistoryPoint[]>>({})
const historyLoading = ref(false)
// 请求序号：范围快速切换时丢弃过期响应
let historyRequestSeq = 0

const updateTime = computed(() => metrics.value?.timestamp || '')

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

// 格式化为后端可解析的时间字符串 "YYYY-MM-DD HH:mm:ss"
function formatDateTime(date: Date): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`
}

// 根据时间范围格式化 X 轴时间标签
function formatHistoryTime(ts: string, range: OverviewHistoryRange): string {
  const d = new Date(ts.replace(/-/g, '/'))
  if (range === '1h') return `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
  if (range === '6h' || range === '24h') return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

// 核心指标定义：监控概览使用，指标与配色和性能趋势保持一致
const coreMetricDefs = computed(() => {
  const p = palette.value
  return [
    { key: 'qps' as const, label: 'QPS', color: p.accent, display: (v: number) => v.toFixed(1) },
    { key: 'tps' as const, label: 'TPS', color: p.accent3, display: (v: number) => v.toFixed(1) },
    { key: 'connections' as const, label: '连接数', color: p.accent4, display: (v: number) => String(Math.round(v)) },
    { key: 'bufferHitRate' as const, label: '缓冲池命中率', color: p.accent2, display: (v: number) => `${v.toFixed(1)}%` },
  ]
})

// 指标不可用原因：来自后端采集失败/无权限时的 unavailable 字段
function metricUnavailable(key: string): string {
  return metrics.value?.unavailable?.[key] || ''
}
function resourceUnavailable(key: string): string {
  return resources.value?.unavailable?.[key] || ''
}

// 性能趋势区域统一提示：汇总所有不可用原因（去重）
const metricsWarning = computed(() => {
  const msgs = new Set<string>()
  for (const msg of Object.values(metrics.value?.unavailable || {})) {
    if (msg) msgs.add(msg)
  }
  for (const msg of Object.values(resources.value?.unavailable || {})) {
    if (msg) msgs.add(msg)
  }
  return [...msgs].join('；')
})

const coreTiles = computed<CoreTile[]>(() => {
  const m = metrics.value
  const r = resources.value
  const notApplicableHint = dbKind.value ? '当前数据库不适用' : '暂无数据'
  return coreMetricDefs.value.map((def) => {
    if (def.key === 'connections') {
      if (isSqlite.value) {
        return { ...def, value: '—', hint: '当前数据库不支持', muted: true }
      }
      const reason = metricUnavailable('connections')
      if (reason) {
        return { ...def, value: '—', hint: reason, muted: true }
      }
      const parts: string[] = []
      if (m) {
        parts.push(`活跃 ${m.activeConnections ?? 0}`)
        if (isMysqlLike.value) parts.push(`线程 ${m.threadsRunning ?? 0}/${m.threadsConnected ?? 0}`)
      }
      return {
        ...def,
        value: m ? String(m.connections ?? 0) : '—',
        hint: m ? parts.join(' · ') : '暂无数据',
        muted: !m,
      }
    }
    if (def.key === 'bufferHitRate') {
      if (isSqlite.value) {
        return { ...def, value: '—', hint: notApplicableHint, muted: true }
      }
      const reason = resourceUnavailable('bufferPoolHitRate')
      if (reason) {
        return { ...def, value: '—', hint: reason, muted: true }
      }
      if (!isMysqlLike.value && !isOracle.value) {
        return { ...def, value: '—', hint: notApplicableHint, muted: true }
      }
      const size = r?.bufferPoolSize ?? 0
      const hit = r?.bufferPoolHitRate ?? 0
      return {
        ...def,
        value: r ? `${hit.toFixed(1)}%` : '—',
        hint: r
          ? isOracle.value
            ? '数据块缓存命中率'
            : size > 0
              ? `已用 ${formatBytes(r.bufferPoolUsed ?? 0)} / ${formatBytes(size)}`
              : '缓冲池未启用'
          : '暂无数据',
        muted: !r,
        tone: r && hit <= 95 ? 'warn' : undefined,
      }
    }
    // QPS / TPS：SQLite 不支持；MySQL/MariaDB/Oracle 已支持，采集失败时展示原因
    if (isSqlite.value) {
      return { ...def, value: '—', hint: notApplicableHint, muted: true }
    }
    const reason = metricUnavailable(def.key)
    if (reason) {
      return { ...def, value: '—', hint: reason, muted: true }
    }
    const val = def.key === 'qps' ? m?.qps ?? 0 : m?.tps ?? 0
    return {
      ...def,
      value: m ? def.display(val) : '—',
      hint: m ? (def.key === 'qps' ? '每秒查询数' : '每秒事务数') : '暂无数据',
      muted: !m,
    }
  })
})

// ===== 概览其余指标 =====
const slowCount = computed(() => metrics.value?.slowQueries ?? 0)
const slowUnavailable = computed(() => metricUnavailable('slowQueries'))
const hasSlowQueries = computed(() => !isSqlite.value && !slowUnavailable.value && slowCount.value > 0)
const slowText = computed(() => {
  if (!metrics.value || isSqlite.value || slowUnavailable.value) return '—'
  return String(slowCount.value)
})
const slowHint = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  if (slowUnavailable.value) return slowUnavailable.value
  if (!metrics.value) return '暂无数据'
  return hasSlowQueries.value ? '存在慢查询' : '运行正常'
})

// 慢查询下钻：存在慢查询且指标可用时开放详情入口
const slowDetailVisible = ref(false)
const canDrillSlow = computed(() => hasSlowQueries.value)

function openSlowDetail() {
  if (canDrillSlow.value) slowDetailVisible.value = true
}

const lockCount = computed(() => metrics.value?.lockWaits ?? 0)
const lockUnavailable = computed(() => metricUnavailable('lockWaits'))
const hasLockWaits = computed(() => !isSqlite.value && !lockUnavailable.value && lockCount.value > 0)
const lockText = computed(() => {
  if (!metrics.value || isSqlite.value || lockUnavailable.value) return '—'
  return String(lockCount.value)
})
const lockHint = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  if (lockUnavailable.value) return lockUnavailable.value
  if (!metrics.value) return '暂无数据'
  return hasLockWaits.value ? '存在阻塞' : '无阻塞'
})

const hitRateValue = computed(() => resources.value?.bufferPoolHitRate ?? 0)
const hitRateText = computed(() =>
  resources.value && (isMysqlLike.value || isOracle.value) && !resourceUnavailable('bufferPoolHitRate')
    ? `${hitRateValue.value.toFixed(1)}%`
    : '—',
)

const showBufferPoolUsage = computed(() => isMysqlLike.value && (resources.value?.bufferPoolSize ?? 0) > 0)
const bufferUsagePercent = computed(() => {
  const size = resources.value?.bufferPoolSize ?? 0
  if (size <= 0) return 0
  return Math.min(100, Math.round(((resources.value?.bufferPoolUsed ?? 0) / size) * 100))
})
const bufferUsageColor = computed(() => {
  const p = bufferUsagePercent.value
  if (p >= 90) return 'var(--danger-color, #f56c6c)'
  if (p >= 75) return 'var(--warning-color, #e6a23c)'
  return 'var(--admin-accent)'
})

const showInnodbRows = computed(() => {
  if (!isMysqlLike.value || !resources.value) return false
  const r = resources.value
  return (
    (r.innodbRowsRead ?? 0) + (r.innodbRowsInserted ?? 0) + (r.innodbRowsUpdated ?? 0) + (r.innodbRowsDeleted ?? 0) >
    0
  )
})
const showResourceCards = computed(() => showBufferPoolUsage.value || showInnodbRows.value)

const serverEntries = computed(() => Object.entries(serverInfo.value).map(([label, value]) => ({ label, value })))

// ===== 历史指标定义 =====
const historyMetrics = computed(() => {
  const p = palette.value
  return [
    { key: 'qps', metric: 'qps', label: 'QPS', color: p.accent, display: (v: number) => v.toFixed(1) },
    { key: 'tps', metric: 'tps', label: 'TPS', color: p.accent3, display: (v: number) => v.toFixed(1) },
    {
      key: 'connections',
      metric: 'connections',
      label: '连接数',
      color: p.accent4,
      display: (v: number) => String(Math.round(v)),
    },
    {
      key: 'buffer_pool_hit_rate',
      metric: 'buffer_pool_hit_rate',
      label: '缓冲池命中率',
      color: p.accent2,
      display: (v: number) => `${v.toFixed(1)}%`,
    },
    {
      key: 'slow_queries',
      metric: 'slow_queries',
      label: '慢查询',
      color: p.accent5,
      display: (v: number) => String(Math.round(v)),
    },
    {
      key: 'lock_waits',
      metric: 'lock_waits',
      label: '锁等待',
      color: p.accent4,
      display: (v: number) => String(Math.round(v)),
    },
  ]
})

// ===== 历史趋势图：各指标小图 =====
interface HistoryChartItem {
  key: string
  label: string
  color: string
  statsText: string
  statsTitle: string
  option: Record<string, any> | null
  /** 无数据时的占位文案：不可采集时展示原因，否则为"暂无数据" */
  emptyText: string
}

// 历史趋势 key → 快照 unavailable 字段名
const HISTORY_UNAVAILABLE_KEY: Record<string, string> = {
  qps: 'qps',
  tps: 'tps',
  connections: 'connections',
  buffer_pool_hit_rate: 'bufferPoolHitRate',
  slow_queries: 'slowQueries',
  lock_waits: 'lockWaits',
}

function buildHistoryOption(
  def: { label: string; color: string; display: (v: number) => string },
  points: HistoryPoint[],
  values: number[],
): Record<string, any> {
  const p = palette.value
  const xData = points.map((pt) => formatHistoryTime(pt.timestamp, props.range))

  return {
    animationDuration: 300,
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
        const item = list[0]
        return `${item.axisValue}<br/>${item.marker || ''}${def.label}: ${def.display(Number(item.value) || 0)}`
      },
    },
    grid: { left: 2, right: 8, top: 8, bottom: 0, containLabel: true },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: xData,
      axisLine: { lineStyle: { color: p.axis } },
      axisTick: { show: false },
      axisLabel: { color: p.text, fontSize: 10, hideOverlap: true },
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      scale: true,
      splitNumber: 2,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: p.gridSplit, type: 'dashed' } },
      axisLabel: { color: p.text, fontSize: 10 },
    },
    series: [
      {
        name: def.label,
        type: 'line',
        smooth: 0.3,
        symbol: 'circle',
        symbolSize: 4,
        showSymbol: values.length <= 1,
        lineStyle: { width: 1.6, color: def.color },
        itemStyle: { color: def.color },
        areaStyle: { color: areaGradient(def.color, 0.22, 0.01) },
        data: values,
      },
    ],
  }
}

const historyCharts = computed<HistoryChartItem[]>(() => {
  const un = metrics.value?.unavailable || {}
  const run = resources.value?.unavailable || {}
  return historyMetrics.value.map((def) => {
    const points = historySeries.value[def.key] || []
    const unavailableText = isSqlite.value
      ? '当前数据库不适用'
      : (def.key === 'buffer_pool_hit_rate'
          ? run.bufferPoolHitRate
          : un[HISTORY_UNAVAILABLE_KEY[def.key] || '']) || ''
    if (points.length === 0) {
      return {
        key: def.key,
        label: def.label,
        color: def.color,
        statsText: '',
        statsTitle: '',
        option: null,
        emptyText: unavailableText || '暂无数据',
      }
    }
    const values = points.map((pt) => Number(pt.value) || 0)
    const min = Math.min(...values)
    const max = Math.max(...values)
    const avg = values.reduce((a, b) => a + b, 0) / values.length
    const statsText = `最小 ${def.display(min)} · 最大 ${def.display(max)} · 平均 ${def.display(avg)}`
    return {
      key: def.key,
      label: def.label,
      color: def.color,
      statsText,
      statsTitle: statsText,
      option: buildHistoryOption(def, points, values),
      emptyText: '',
    }
  })
})

const historyAllEmpty = computed(() =>
  historyMetrics.value.every((m) => (historySeries.value[m.key]?.length ?? 0) === 0),
)

// 历史趋势全部为空时的占位文案：有不可用原因时优先展示原因
const historyUnavailableText = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  return metricsWarning.value || '暂无历史数据'
})

// ===== 数据加载 =====
async function loadMetrics() {
  if (!props.connId) return
  try {
    const res = await getMonitorMetrics(props.connId)
    metrics.value = res.data?.data || metrics.value
  } catch (e) {
    loadError.value = handleError(e, '加载监控指标', { silent: true })
  }
}

async function loadResources() {
  if (!props.connId) return
  try {
    const res = await getMonitorResources(props.connId, '')
    resources.value = res.data?.data?.dbResources || null
  } catch (e) {
    loadError.value = handleError(e, '加载资源监控', { silent: true })
  }
}

// 加载服务器基础信息（运行时间、版本、字符集等）；不支持的数据库或权限不足时展示提示
async function loadServerInfo() {
  if (!props.connId) return
  serverInfoWarning.value = ''
  try {
    const [statusRes, varsRes] = await Promise.all([
      getMonitorAllStatus(props.connId),
      getMonitorAllVariables(props.connId, 'global'),
    ])
    const statusData = statusRes.data?.data || {}
    const varsData = varsRes.data?.data || {}

    if (varsData.dbType) dbType.value = varsData.dbType
    else if (statusData.dbType) dbType.value = statusData.dbType

    // 接口降级（如 Oracle 账号缺少 v$parameter/v$sysstat 查询权限）时给出原因提示
    const notices: string[] = []
    if (statusData.supported === false && statusData.unsupportedMessage) notices.push(statusData.unsupportedMessage)
    if (varsData.supported === false && varsData.unsupportedMessage) notices.push(varsData.unsupportedMessage)
    serverInfoWarning.value = [...new Set(notices)].join('；')

    const type = varsData.dbType || statusData.dbType || dbType.value
    if (statusData.supported === false || varsData.supported === false) {
      // Oracle 版本号来自连接表缓存，即使变量/状态无法查询也保留版本展示
      serverInfo.value = type === 'oracle' && varsData.version ? { '数据库版本': varsData.version } : {}
      return
    }

    const statusMap: Record<string, string> = {}
    const varsMap: Record<string, string> = {}
    ;(statusData.items || []).forEach((r: { name: string; value: string }) => {
      statusMap[r.name] = r.value
    })
    ;(varsData.items || []).forEach((r: { name: string; value: string }) => {
      varsMap[r.name] = r.value
    })

    if (type === 'oracle') {
      serverInfo.value = {
        '数据库版本': varsData.version || '-',
        '字符集': varsMap['nls_characterset'] || varsMap['nls_language'] || '-',
        '会话/进程上限': varsMap['processes'] || varsMap['sessions'] || '-',
        'SGA 目标': varsMap['sga_target'] || '-',
        'PGA 聚合目标': varsMap['pga_aggregate_target'] || '-',
      }
    } else {
      const uptime = parseInt(statusMap['Uptime'] || '0')
      serverInfo.value = {
        '运行时间': formatUptime(uptime),
        '数据库版本': varsMap['version'] || '-',
        '数据目录': varsMap['datadir'] || '-',
        '字符集': varsMap['character_set_server'] || '-',
        '最大连接数': varsMap['max_connections'] || '-',
      }
    }
  } catch (e) {
    loadError.value = handleError(e, '加载服务器信息', { silent: true })
  }
}

async function doRefresh() {
  if (!props.connId) return
  loading.value = true
  loadError.value = ''
  await Promise.all([loadMetrics(), loadResources(), loadServerInfo()])
  loading.value = false
}

async function refresh() {
  await doRefresh()
  await loadHistory()
}

// 加载历史趋势数据：并行拉取全部指标，供小图网格展示
async function loadHistory() {
  if (!props.connId) return
  const cfg = HISTORY_RANGE_CONFIG[props.range]

  const seq = ++historyRequestSeq
  historyLoading.value = true
  const now = new Date()
  const fromStr = formatDateTime(new Date(now.getTime() - cfg.durationMs))
  const toStr = formatDateTime(now)
  const connId = props.connId
  const interval = cfg.interval

  try {
    const entries = await Promise.all(
      historyMetrics.value.map(async (def) => {
        try {
          const res = await getMonitorHistory(connId, def.metric, fromStr, toStr, interval)
          return [def.key, res.data?.data?.points || []] as const
        } catch {
          // 单个指标失败不影响其他指标展示
          return [def.key, [] as HistoryPoint[]] as const
        }
      }),
    )
    if (seq !== historyRequestSeq) return
    const next: Record<string, HistoryPoint[]> = {}
    entries.forEach(([key, points]) => {
      next[key] = points
    })
    historySeries.value = next
  } catch (e) {
    if (seq !== historyRequestSeq) return
    handleError(e, '加载历史趋势', { silent: true })
    historySeries.value = {}
  } finally {
    if (seq === historyRequestSeq) historyLoading.value = false
  }
}

// 抽屉打开时加载监控概览数据，范围切换时仅重新加载历史趋势
watch(
  () => props.active,
  (active) => {
    if (active) void doRefresh()
  },
  { immediate: true },
)

watch(
  [() => props.active, () => props.range],
  ([active]) => {
    if (active) void loadHistory()
  },
  { immediate: true },
)
</script>

<style scoped>
.db-monitor {
  /* 趋势区占位高度：与历史趋势（2 行小图）一致 */
  --dm-trend-height: 324px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.dm-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dm-section + .dm-section {
  padding-top: 10px;
  border-top: 1px dashed var(--border-secondary);
}

.dm-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
}

.dm-section-title-group {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.dm-section-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.dm-update-time {
  font-size: 11px;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.dm-core-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}

.dm-extra-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.dm-tile {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding: 8px 10px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-secondary);
}

/* 概览其余指标：单行紧凑排布，减少纵向占用 */
.dm-extra-grid .dm-tile {
  flex-direction: row;
  align-items: baseline;
  gap: 8px;
  padding: 6px 10px;
}

.dm-extra-grid .dm-tile-label {
  flex-shrink: 0;
}

.dm-extra-grid .dm-tile-value {
  font-size: 15px;
  line-height: 1.2;
}

.dm-extra-grid .dm-tile-hint {
  margin-left: auto;
}

.dm-tile-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.dm-tile-label {
  font-size: 11.5px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.dm-tile-legend {
  flex-shrink: 0;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.dm-tile-value {
  font-size: 17px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--admin-accent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dm-tile-value.is-muted {
  color: var(--text-tertiary);
  font-weight: 500;
}

.dm-tile.is-warn .dm-tile-value {
  color: var(--warning-color, #e6a23c);
}

.dm-tile.is-danger .dm-tile-value,
.dm-tile.is-danger .dm-tile-hint {
  color: var(--danger-color, #f56c6c);
}

.dm-tile-action {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--admin-accent);
  white-space: nowrap;
  cursor: pointer;
}

.dm-tile-hint {
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dm-resource-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
  gap: 8px;
}

.dm-card {
  min-width: 0;
  padding: 8px 10px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-secondary);
}

.dm-card-title {
  margin-bottom: 6px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-secondary);
}

.dm-resource-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
  font-size: 12px;
}

.dm-resource-label {
  color: var(--text-tertiary);
  white-space: nowrap;
}

.dm-resource-value {
  font-weight: 600;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.dm-resource-foot {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 4px;
  font-size: 11px;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

.dm-mini-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(78px, 1fr));
  gap: 6px;
}

.dm-mini-stat {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  padding: 4px 7px;
  border-radius: 8px;
  background: var(--bg-primary);
}

.dm-mini-label {
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.dm-mini-value {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 服务器信息：标签与值同行排布，减少一行高度 */
.dm-info-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
}

.dm-info-item {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  flex: 0 1 auto;
  min-width: 0;
  max-width: 100%;
}

.dm-info-label {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.dm-info-value {
  min-width: 0;
  font-size: 12px;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 性能趋势 */
.dm-trend-toolbar {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
}

.dm-chart {
  min-width: 0;
}

/* 历史趋势：多指标小图网格（6 个指标，每行 3 个） */
.dm-history-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.dm-history-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  padding: 8px 10px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-secondary);
}

.dm-history-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  /* 固定头部行高，保证历史趋势网格总高与 --dm-trend-height 一致 */
  line-height: 16px;
}

.dm-history-title {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-secondary);
  white-space: nowrap;
}

.dm-history-stats {
  min-width: 0;
  font-size: 10.5px;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dm-history-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 120px;
  border-radius: 8px;
  background: var(--bg-primary);
  color: var(--text-tertiary);
  font-size: 11.5px;
}

.dm-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: var(--dm-trend-height);
  border-radius: 10px;
  border: 1px dashed var(--border-secondary);
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  font-size: 12px;
}

@media (max-width: 1279px) {
  .dm-core-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .dm-trend-toolbar {
    margin-left: 0;
  }

  .dm-history-grid {
    grid-template-columns: 1fr;
  }
}
</style>
