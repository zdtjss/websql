<template>
  <!-- 概览 Tab：核心指标 + 资源与引擎 + 服务器基础信息 -->
  <div
    v-loading="loading"
    class="monitor-overview"
    :class="{ 'is-fill': fill }"
    :aria-busy="loading"
    role="region"
    aria-label="监控概览"
  >
    <div class="overview-toolbar">
      <span v-if="metrics?.timestamp" class="update-time" aria-live="polite">更新于 {{ metrics.timestamp }}</span>
      <div class="overview-actions">
        <el-button
          size="small"
          :type="autoRefresh ? 'success' : 'default'"
          :aria-pressed="autoRefresh"
          :aria-label="autoRefresh ? '停止自动刷新' : '每 5 秒自动刷新'"
          @click="toggleAutoRefresh"
        >
          {{ autoRefresh ? '停止自动' : '自动刷新' }}
        </el-button>
        <el-button type="primary" size="small" :loading="loading" aria-label="刷新监控数据" @click="refresh">
          刷新
        </el-button>
      </div>
    </div>

    <el-alert v-if="loadError" :title="loadError" type="error" show-icon :closable="false" class="overview-error" />
    <el-alert
      v-if="serverInfoWarning"
      :title="serverInfoWarning"
      type="warning"
      show-icon
      :closable="false"
      class="overview-error"
    />

    <!-- 核心指标：连接数与活跃/线程合并展示，其余保留独立高价值信号 -->
    <div class="kpi-grid">
      <div class="kpi-tile" role="group" :aria-label="`连接数：${connectionText}`">
        <span class="kpi-label">连接数</span>
        <span class="kpi-value" :class="{ 'is-muted': connectionText === '—' }">{{ connectionText }}</span>
        <span class="kpi-hint" :title="connectionHint">{{ connectionHint }}</span>
      </div>
      <div class="kpi-tile" role="group" :aria-label="`QPS：${qpsText}`">
        <span class="kpi-label">QPS</span>
        <span class="kpi-value" :class="{ 'is-muted': qpsText === '—' }">{{ qpsText }}</span>
        <span class="kpi-hint" :title="qpsHint">{{ qpsHint }}</span>
      </div>
      <div class="kpi-tile" role="group" :aria-label="`TPS：${tpsText}`">
        <span class="kpi-label">TPS</span>
        <span class="kpi-value" :class="{ 'is-muted': tpsText === '—' }">{{ tpsText }}</span>
        <span class="kpi-hint" :title="tpsHint">{{ tpsHint }}</span>
      </div>
      <div
        class="kpi-tile"
        :class="{ 'is-danger': hasSlowQueries, 'is-clickable': canDrillSlow }"
        :role="canDrillSlow ? 'button' : 'group'"
        :tabindex="canDrillSlow ? 0 : undefined"
        :aria-label="canDrillSlow ? `慢查询：${slowText}，查看详情` : `慢查询：${slowText}`"
        @click="openSlowDetail"
        @keydown.enter.prevent="openSlowDetail"
        @keydown.space.prevent="openSlowDetail"
      >
        <span class="kpi-label">慢查询</span>
        <span class="kpi-value" :class="{ 'is-muted': slowText === '—' }">{{ slowText }}</span>
        <span class="kpi-foot">
          <span class="kpi-hint" :title="slowHint">{{ slowHint }}</span>
          <span v-if="canDrillSlow" class="kpi-action">详情 ›</span>
        </span>
      </div>
      <div class="kpi-tile" :class="{ 'is-danger': hasLockWaits }" role="group" :aria-label="`锁等待：${lockText}`">
        <span class="kpi-label">锁等待</span>
        <span class="kpi-value" :class="{ 'is-muted': lockText === '—' }">{{ lockText }}</span>
        <span class="kpi-hint" :title="lockHint">{{ lockHint }}</span>
      </div>
      <div class="kpi-tile" :class="hitRateClass" role="group" :aria-label="`缓冲池命中率：${hitRateText}`">
        <span class="kpi-label">缓冲池命中率</span>
        <span class="kpi-value" :class="{ 'is-muted': hitRateText === '—' }">{{ hitRateText }}</span>
        <span class="kpi-hint" :title="bufferPoolHint">{{ bufferPoolHint }}</span>
      </div>
    </div>

    <!-- 资源与引擎：按数据库实际能力裁剪展示，避免不适用项出现无意义的 0 -->
    <div v-if="showResourceCards" class="resource-grid">
      <div v-if="showBufferPoolUsage" class="resource-card">
        <div class="resource-title">缓冲池使用</div>
        <div class="resource-row">
          <span class="resource-label">已用 / 总大小</span>
          <span class="resource-value">
            {{ formatBytes(resources?.bufferPoolUsed ?? 0) }} / {{ formatBytes(resources?.bufferPoolSize ?? 0) }}
          </span>
        </div>
        <el-progress
          :percentage="bufferUsagePercent"
          :stroke-width="8"
          :color="bufferUsageColor"
          :show-text="false"
          role="progressbar"
          :aria-valuenow="bufferUsagePercent"
          aria-valuemin="0"
          aria-valuemax="100"
          aria-label="缓冲池使用率"
        />
        <div class="resource-foot">
          <span>使用率 {{ bufferUsagePercent }}%</span>
          <span>命中率 {{ hitRateText }}</span>
        </div>
      </div>

      <div v-if="showStorage" class="resource-card">
        <div class="resource-title">存储资源</div>
        <div class="mini-grid">
          <template v-if="isMysqlLike">
            <div class="mini-stat">
              <span class="mini-label">数据大小</span>
              <span class="mini-value">{{ formatBytes(resources?.dataSize) }}</span>
            </div>
            <div class="mini-stat">
              <span class="mini-label">索引大小</span>
              <span class="mini-value">{{ formatBytes(resources?.indexSize) }}</span>
            </div>
          </template>
          <div class="mini-stat">
            <span class="mini-label">表数量</span>
            <span class="mini-value">{{ formatNum(resources?.tableCount) }}</span>
          </div>
          <div v-if="isMysqlLike" class="mini-stat">
            <span class="mini-label">估算行数</span>
            <span class="mini-value">{{ formatNum(resources?.totalRows) }}</span>
          </div>
        </div>
      </div>

      <div v-if="showInnodbRows" class="resource-card">
        <div class="resource-title">InnoDB 行操作</div>
        <div class="mini-grid">
          <div class="mini-stat">
            <span class="mini-label">读取</span>
            <span class="mini-value">{{ formatNum(resources?.innodbRowsRead) }}</span>
          </div>
          <div class="mini-stat">
            <span class="mini-label">插入</span>
            <span class="mini-value">{{ formatNum(resources?.innodbRowsInserted) }}</span>
          </div>
          <div class="mini-stat">
            <span class="mini-label">更新</span>
            <span class="mini-value">{{ formatNum(resources?.innodbRowsUpdated) }}</span>
          </div>
          <div class="mini-stat">
            <span class="mini-label">删除</span>
            <span class="mini-value">{{ formatNum(resources?.innodbRowsDeleted) }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 服务器基础信息（已剔除与指标卡重复的连接数/慢查询数） -->
    <div v-if="serverEntries.length > 0" class="server-info">
      <div class="resource-title">服务器信息</div>
      <div class="info-grid">
        <div v-for="item in serverEntries" :key="item.label" class="info-item">
          <span class="info-label">{{ item.label }}</span>
          <span class="info-value" :title="item.value">{{ item.value }}</span>
        </div>
      </div>
    </div>

    <SlowQueryDetailDialog
      v-model="slowDetailVisible"
      :conn-id="connId"
      :db-type="dbType"
      :slow-count="slowCount"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import { getMonitorMetrics, getMonitorResources, getMonitorAllStatus, getMonitorAllVariables } from '@/api/conn'
import { handleError } from '@/utils/errorHandler'
import { formatBytes, formatNum, formatUptime } from '../composables/useMonitorFormat'
import SlowQueryDetailDialog from './MonitorSlowQueryDetailDialog.vue'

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
  dataSize?: number
  indexSize?: number
  tableCount?: number
  totalRows?: number
  innodbRowsRead?: number
  innodbRowsInserted?: number
  innodbRowsUpdated?: number
  innodbRowsDeleted?: number
  /** 无法采集的资源指标及原因（键如 bufferPoolHitRate） */
  unavailable?: Record<string, string>
  [key: string]: unknown
}

const props = defineProps<{
  connId?: string
  schema?: string
  active: boolean
  fill?: boolean
}>()

const loading = ref(false)
const loadError = ref('')
const metrics = ref<MonitorMetrics | null>(null)
const resources = ref<MonitorResources | null>(null)
const serverInfo = ref<Record<string, string>>({})
const serverInfoWarning = ref('')

const autoRefresh = ref(false)
let timer: ReturnType<typeof setInterval> | null = null

// 当前数据库类型与版本（由 /monitor/variables/all 等接口返回，用于裁剪不适用指标）
const dbType = ref('')
const dbVersion = ref('')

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

// 指标不可用原因：来自后端采集失败/无权限时的 unavailable 字段
function metricUnavailable(key: string): string {
  return metrics.value?.unavailable?.[key] || ''
}
function resourceUnavailable(key: string): string {
  return resources.value?.unavailable?.[key] || ''
}

// ===== 核心指标展示（不支持采集的指标显示 —，避免误读为 0） =====
const connectionText = computed(() => {
  if (!metrics.value || isSqlite.value || metricUnavailable('connections')) return '—'
  return String(metrics.value.connections ?? 0)
})

const connectionHint = computed(() => {
  if (isSqlite.value) return '当前数据库不支持'
  const reason = metricUnavailable('connections')
  if (reason) return reason
  if (!metrics.value) return '暂无数据'
  const parts = [`活跃 ${metrics.value.activeConnections ?? 0}`]
  if (isMysqlLike.value) {
    parts.push(`线程 ${metrics.value.threadsRunning ?? 0}/${metrics.value.threadsConnected ?? 0}`)
  }
  return parts.join(' · ')
})

const qpsText = computed(() => {
  if (!metrics.value || isSqlite.value || metricUnavailable('qps')) return '—'
  return (metrics.value.qps ?? 0).toFixed(1)
})
const qpsHint = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  const reason = metricUnavailable('qps')
  if (reason) return reason
  if (!metrics.value) return '暂无数据'
  return '每秒查询数'
})

const tpsText = computed(() => {
  if (!metrics.value || isSqlite.value || metricUnavailable('tps')) return '—'
  return (metrics.value.tps ?? 0).toFixed(1)
})
const tpsHint = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  const reason = metricUnavailable('tps')
  if (reason) return reason
  if (!metrics.value) return '暂无数据'
  return '每秒事务数'
})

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
const canDrillSlow = computed(() => hasSlowQueries.value && !!props.connId)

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

const hitRateSupported = computed(() => isMysqlLike.value || isOracle.value)
const hitRateValue = computed(() => resources.value?.bufferPoolHitRate ?? 0)
const hitRateText = computed(() => {
  if (!resources.value || !hitRateSupported.value || resourceUnavailable('bufferPoolHitRate')) return '—'
  return `${hitRateValue.value.toFixed(1)}%`
})
const hitRateClass = computed(() => {
  if (!resources.value || !hitRateSupported.value || resourceUnavailable('bufferPoolHitRate')) return ''
  return hitRateValue.value > 95 ? 'is-good' : 'is-warn'
})
const bufferPoolHint = computed(() => {
  if (isSqlite.value) return '当前数据库不适用'
  const reason = resourceUnavailable('bufferPoolHitRate')
  if (reason) return reason
  if (!hitRateSupported.value) return dbKind.value ? '当前数据库不适用' : '暂无数据'
  if (!resources.value) return '暂无数据'
  if (isOracle.value) return '数据块缓存命中率'
  const size = resources.value.bufferPoolSize ?? 0
  if (size > 0) {
    return `已用 ${formatBytes(resources.value.bufferPoolUsed ?? 0)} / ${formatBytes(size)}`
  }
  return '缓冲池未启用'
})

// ===== 资源与引擎卡片 =====
const showBufferPoolUsage = computed(() => isMysqlLike.value && (resources.value?.bufferPoolSize ?? 0) > 0)
const bufferUsagePercent = computed(() => {
  const size = resources.value?.bufferPoolSize ?? 0
  if (size <= 0) return 0
  return Math.min(100, Math.round(((resources.value?.bufferPoolUsed ?? 0) / size) * 100))
})
const bufferUsageColor = computed(() => {
  const p = bufferUsagePercent.value
  if (p >= 90) return 'var(--db-danger)'
  if (p >= 75) return 'var(--db-warning)'
  return 'var(--db-accent)'
})

const showStorage = computed(() => !!resources.value && (isMysqlLike.value || isOracle.value))
const showInnodbRows = computed(() => {
  if (!isMysqlLike.value || !resources.value) return false
  const r = resources.value
  return (
    (r.innodbRowsRead ?? 0) + (r.innodbRowsInserted ?? 0) + (r.innodbRowsUpdated ?? 0) + (r.innodbRowsDeleted ?? 0) >
    0
  )
})
const showResourceCards = computed(() => showBufferPoolUsage.value || showStorage.value || showInnodbRows.value)

const serverEntries = computed(() =>
  Object.entries(serverInfo.value).map(([label, value]) => ({ label, value })),
)

async function loadMetrics() {
  if (!props.connId) return
  try {
    const res = await getMonitorMetrics(props.connId)
    // 后端 response.WriteOK 包成 {code,msg,data}，前端拦截器返回完整 response，
    // 故真实快照在 res.data.data
    metrics.value = res.data?.data
  } catch (e) {
    loadError.value = handleError(e, '加载监控指标', { silent: true })
  }
}

async function loadResources() {
  if (!props.connId) return
  try {
    const res = await getMonitorResources(props.connId, props.schema || '')
    resources.value = res.data?.data?.dbResources
  } catch (e) {
    loadError.value = handleError(e, '加载资源监控', { silent: true })
  }
}

// 加载服务器基础信息（运行时间、版本、字符集等），通过带方言适配的监控接口获取。
// MySQL/MariaDB: 从 SHOW STATUS/VARIABLES 提取；Oracle: 从 v$parameter/v$sysstat 提取对应字段；
// 不支持的数据库或权限不足（接口返回 supported:false + unsupportedMessage）时展示提示。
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

    // 同步数据库类型与版本（任一接口回传即可，便于变量/状态失败时仍能识别 Oracle 等类型）
    if (varsData.dbType) dbType.value = varsData.dbType
    else if (statusData.dbType) dbType.value = statusData.dbType
    if (varsData.version) dbVersion.value = varsData.version
    else if (statusData.version) dbVersion.value = statusData.version

    // 采集失败/接口降级时给出原因提示（如 Oracle 账号缺少 v$parameter/v$sysstat 查询权限）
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
      // Oracle 字段映射：v$parameter 小写命名，无 datadir/Uptime/Slow_queries 概念。
      serverInfo.value = {
        '数据库版本': varsData.version || '-',
        '字符集': varsMap['nls_characterset'] || varsMap['nls_language'] || '-',
        '会话/进程上限': varsMap['processes'] || varsMap['sessions'] || '-',
        'SGA 目标': varsMap['sga_target'] || '-',
        'PGA 聚合目标': varsMap['pga_aggregate_target'] || '-',
      }
    } else {
      // MySQL / MariaDB：仅保留不与指标卡重复的服务器信息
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

async function doRefresh(silent: boolean) {
  if (!props.connId) return
  if (!silent) loading.value = true
  loadError.value = ''
  await Promise.all([loadMetrics(), loadResources(), loadServerInfo()])
  if (!silent) loading.value = false
}

function refresh() {
  return doRefresh(false)
}

function toggleAutoRefresh() {
  autoRefresh.value = !autoRefresh.value
}

function startAutoRefresh() {
  stopAutoRefresh()
  timer = setInterval(() => {
    void doRefresh(true)
  }, 5000)
}

function stopAutoRefresh() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}

watch(autoRefresh, (val) => {
  if (val) startAutoRefresh()
  else stopAutoRefresh()
})

// 激活时刷新数据并按需恢复自动刷新；离开本 Tab 时停止轮询，避免后台无用请求
watch(
  () => props.active,
  (active) => {
    if (active) {
      void refresh()
      if (autoRefresh.value && !timer) startAutoRefresh()
    } else {
      stopAutoRefresh()
    }
  },
  { immediate: true },
)

onUnmounted(() => {
  stopAutoRefresh()
})

defineExpose({ refresh })
</script>

<style scoped>
.monitor-overview {
  min-height: 200px;
}

.monitor-overview.is-fill {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
}

.monitor-overview.is-fill > * {
  flex-shrink: 0;
}

.overview-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px 12px;
  margin-bottom: 10px;
}

.update-time {
  margin-right: auto;
  color: var(--db-text-tertiary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.overview-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.overview-error {
  margin-bottom: 10px;
}

/* 核心指标块 */
.kpi-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 10px;
}

.kpi-tile {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--db-card-border);
  background: var(--db-card-bg);
  box-shadow: var(--db-card-shadow);
}

.kpi-label {
  font-size: 11.5px;
  color: var(--db-text-tertiary);
  white-space: nowrap;
}

.kpi-value {
  font-size: 20px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--db-accent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-variant-numeric: tabular-nums;
}

.kpi-value.is-muted {
  color: var(--db-text-tertiary);
  font-weight: 500;
}

.kpi-hint {
  font-size: 11px;
  color: var(--db-text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.kpi-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.kpi-foot .kpi-hint {
  flex: 1;
  min-width: 0;
}

.kpi-action {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--db-danger);
  white-space: nowrap;
}

.kpi-tile.is-clickable {
  cursor: pointer;
}

.kpi-tile.is-good .kpi-value {
  color: var(--db-success);
}

.kpi-tile.is-warn .kpi-value {
  color: var(--db-warning);
}

.kpi-tile.is-danger {
  border-color: color-mix(in srgb, var(--db-danger) 45%, var(--db-card-border));
  background: color-mix(in srgb, var(--db-danger) 6%, var(--db-card-bg));
}

.kpi-tile.is-danger .kpi-value,
.kpi-tile.is-danger .kpi-hint {
  color: var(--db-danger);
}

/* 资源与引擎卡片 */
.resource-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 10px;
  margin-top: 10px;
}

.resource-card {
  min-width: 0;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--db-card-border);
  background: var(--db-card-bg);
  box-shadow: var(--db-card-shadow);
}

.resource-title {
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--db-text-secondary);
}

.resource-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
  font-size: 12px;
}

.resource-label {
  color: var(--db-text-tertiary);
  white-space: nowrap;
}

.resource-value {
  font-weight: 600;
  color: var(--db-text-primary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.resource-foot {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 6px;
  font-size: 11px;
  color: var(--db-text-tertiary);
  font-variant-numeric: tabular-nums;
}

.mini-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(84px, 1fr));
  gap: 8px;
}

.mini-stat {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding: 6px 8px;
  border-radius: 8px;
  background: var(--db-bg-secondary);
}

.mini-label {
  font-size: 11px;
  color: var(--db-text-tertiary);
  white-space: nowrap;
}

.mini-value {
  font-size: 14px;
  font-weight: 600;
  color: var(--db-text-primary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 服务器基础信息 */
.server-info {
  margin-top: 10px;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--db-card-border);
  background: var(--db-card-bg);
  box-shadow: var(--db-card-shadow);
}

.info-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
  gap: 8px 14px;
}

.info-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.info-label {
  font-size: 11px;
  color: var(--db-text-tertiary);
}

.info-value {
  font-size: 12.5px;
  color: var(--db-text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

@media (max-width: 1279px) {
  .kpi-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
