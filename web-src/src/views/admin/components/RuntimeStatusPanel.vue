<template>
  <div class="runtime-panel">
    <!-- 管理库监控与近 7 日操作趋势并排展示，压缩纵向占用 -->
    <div class="runtime-top">
      <!-- 共享资源：管理库为多实例共用，状态与连接池只展示一次 -->
      <div class="runtime-card shared-card">
        <div class="shared-bar">
          <div class="shared-db">
            <span class="shared-title">管理库</span>
            <span class="status-dot" :class="runtime.db === 'ok' ? 'is-ok' : 'is-bad'"></span>
            <span class="shared-status mono">{{ runtimeDbText }}</span>
            <span class="shared-identity">{{ managementDbIdentity }}</span>
          </div>
          <div v-if="runtime.dbPool" class="shared-pool">
            <span class="pools-stats">
              <span class="pools-stat">使用中 <b class="mono">{{ runtime.dbPool.inUse }}</b></span>
              <span class="pools-stat">空闲 <b class="mono">{{ runtime.dbPool.idle }}</b></span>
              <span class="pools-stat">
                上限 <b class="mono">{{ runtime.dbPool.maxOpen > 0 ? runtime.dbPool.maxOpen : '不限' }}</b>
              </span>
            </span>
            <div class="pool-usage">
              <div class="pools-bar" :class="poolStatBarClass(runtime.dbPool)">
                <span class="pools-bar-fill" :style="{ width: poolItemPercent(runtime.dbPool) + '%' }"></span>
              </div>
              <span class="pool-usage-pct mono" :class="poolStatBarClass(runtime.dbPool)">
                {{ poolItemPercent(runtime.dbPool) }}%
              </span>
            </div>
            <span
              v-if="(runtime.dbPool.waitCount ?? 0) > 0"
              class="pools-wait"
              :title="`最近采样周期内有请求等待空闲连接，等待耗时 ${fmtDurationMs(runtime.dbPool.waitDurationMs)}`"
            >
              等待 {{ runtime.dbPool.waitCount }} 次
            </span>
            <span v-else class="pools-ok">无等待</span>
          </div>
        </div>

        <PoolTrendCard
          class="shared-trend"
          title="管理库连接池趋势"
          subtitle="多实例共享 · 当前实例视角"
          :current="mgmtPoolCurrent"
          :points="history?.managementPool || []"
          :range="range"
          :loading="historyPending"
          height="150px"
          empty-text="暂无管理库连接池采样数据"
        />
      </div>

      <UsageCharts class="runtime-usage" :usage="usage" />
    </div>

    <!-- 多实例运行状态与趋势 -->
    <div class="runtime-card instances-card">
      <div class="inst-toolbar">
        <div class="inst-tabs" role="tablist" aria-label="实例切换">
          <button
            v-for="(inst, idx) in visibleInstances"
            :key="inst.instanceId"
            type="button"
            role="tab"
            class="inst-tab"
            :class="{
              'is-active': selectedInstance?.instanceId === inst.instanceId,
              'is-offline': !inst.online,
            }"
            :style="{ '--inst-accent': instanceAccent(idx) }"
            :aria-selected="selectedInstance?.instanceId === inst.instanceId"
            @click="selectedInstanceId = inst.instanceId"
          >
            <span class="status-dot" :class="inst.online ? 'is-ok' : 'is-bad'"></span>
            <span class="inst-tab-name">{{ inst.hostname || inst.instanceId }}</span>
            <span v-if="inst.isCurrent" class="inst-badge">当前</span>
            <span v-if="!inst.online" class="inst-offline-tag">离线</span>
          </button>
        </div>
        <div class="inst-toolbar-right">
          <button
            v-if="offlineCount > 0"
            type="button"
            class="offline-toggle"
            :class="{ 'is-active': showOffline }"
            :aria-pressed="showOffline"
            @click="showOffline = !showOffline"
          >
            {{ showOffline ? '隐藏离线' : `显示离线 (${offlineCount})` }}
          </button>
          <div class="range-switch" role="group" aria-label="趋势时间范围">
            <button
              v-for="opt in RANGE_OPTIONS"
              :key="opt.value"
              type="button"
              class="range-btn"
              :class="{ 'is-active': range === opt.value }"
              @click="range = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>
      </div>

      <div v-if="!selectedInstance && instances.length > 0" class="inst-empty">
        暂无在线实例，可点击「显示离线」查看已离线实例
      </div>

      <div v-if="historyError" class="trend-error">
        <el-icon :size="15"><WarningFilled /></el-icon>
        <span>{{ historyError }}</span>
        <el-button link type="primary" size="small" @click="retryHistory">重试</el-button>
      </div>

      <div v-if="selectedInstance" class="inst-detail" :style="{ '--inst-accent': selectedAccent }">
        <div class="inst-head">
          <div class="inst-title-line">
            <span class="status-dot" :class="selectedInstance.online ? 'is-ok' : 'is-bad'"></span>
            <span class="inst-name">{{ selectedInstance.hostname || selectedInstance.instanceId }}</span>
            <span v-if="selectedInstance.isCurrent" class="inst-badge">当前</span>
            <span v-if="!selectedInstance.online" class="inst-offline-tag">离线</span>
          </div>
          <div class="inst-meta">
            <span class="mono">{{ selectedInstance.addr || '—' }}</span>
            <span v-if="selectedInstance.pid">· PID {{ selectedInstance.pid }}</span>
            <span v-if="selectedInstance.goVersion">· Go {{ selectedInstance.goVersion }}</span>
            <span v-if="!selectedInstance.online">· 最后心跳 {{ fmtTime(selectedInstance.lastSeenAt) }}</span>
          </div>
          <span class="inst-uptime mono">运行 {{ fmtUptime(selectedInstance.uptimeSeconds) }}</span>
        </div>

        <div class="metric-tiles">
          <div v-for="tile in currentTiles" :key="tile.key" class="metric-tile" :title="tile.title">
            <span class="metric-tile-label">{{ tile.label }}</span>
            <span class="metric-tile-value mono">{{ tile.value }}</span>
            <span class="metric-tile-hint mono">{{ tile.hint }}</span>
          </div>
        </div>

        <RuntimeTrendCharts
          class="inst-trends"
          :points="history?.metrics || []"
          :loading="historyPending"
          :range="range"
          :snapshot="selectedInstance.metrics"
        />

        <div v-if="showPoolSection" class="inst-pools">
          <div class="pools-head">
            <div class="pools-head-main">
              <span class="pools-title">连接池</span>
              <span class="pools-count">{{ selectedPools?.poolCount ?? allPoolItems.length }} 个</span>
              <span v-if="poolViewHint" class="pools-hint">{{ poolViewHint }}</span>
            </div>
            <div v-if="allPoolItems.length > POOL_DEFAULT_LIMIT" class="pools-head-right">
              <el-select
                class="pool-select"
                :model-value="selectedPoolId || undefined"
                size="small"
                filterable
                clearable
                :filter-method="filterPool"
                placeholder="指定连接池…"
                aria-label="指定连接池"
                @update:model-value="onPoolSelect"
                @visible-change="onPoolVisibleChange"
              >
                <el-option
                  v-for="item in filteredPoolOptions"
                  :key="item.id"
                  :value="item.id"
                  :label="`${item.name}${item.subtitle ? ` · ${item.subtitle}` : ''}`"
                />
              </el-select>
            </div>
          </div>

          <div class="pool-trends">
            <PoolTrendCard
              v-for="item in visiblePoolItems"
              :key="item.id"
              class="pool-trend"
              :title="item.name"
              :subtitle="item.subtitle"
              :current="item.current"
              :points="item.points"
              :range="range"
              :loading="historyPending"
              height="160px"
              empty-text="暂无该连接池采样数据"
            />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { WarningFilled } from '@element-plus/icons-vue'
import {
  getAdminOverviewHistory,
  type AdminOverviewAI,
  type AdminOverviewHistory,
  type AdminOverviewRuntime,
  type AdminOverviewUsage,
  type InstanceInfo,
  type OverviewHistoryPoolPoint,
  type OverviewHistoryPoolSeries,
  type OverviewHistoryRange,
  type PoolSnapshot,
  type PoolStat,
} from '@/api/admin'
import { dbIdentityText } from '@/utils/dbType'
import PoolTrendCard from './PoolTrendCard.vue'
import RuntimeTrendCharts from './RuntimeTrendCharts.vue'
import UsageCharts from './UsageCharts.vue'
import {
  fmtBytes,
  fmtCount,
  fmtDurationMs,
  fmtPercent,
  fmtRate,
  fmtTime,
  fmtUptime,
  loadText,
} from './runtimeFormat'

const props = defineProps<{
  runtime: AdminOverviewRuntime
  instances: InstanceInfo[]
  ai: AdminOverviewAI
  usage: AdminOverviewUsage
  /** 概览每次刷新后变化，用于联动刷新趋势数据 */
  refreshKey?: string
}>()

const RANGE_OPTIONS: { value: OverviewHistoryRange; label: string }[] = [
  { value: '1h', label: '1 小时' },
  { value: '6h', label: '6 小时' },
  { value: '24h', label: '24 小时' },
  { value: '7d', label: '7 天' },
]

const range = ref<OverviewHistoryRange>('1h')
const selectedInstanceId = ref('')
const showOffline = ref(false)
const selectedPoolId = ref('')
const poolSearchQuery = ref('')
const history = ref<AdminOverviewHistory | null>(null)
const historyLoading = ref(false)
const historyError = ref('')
let historySeq = 0

// 默认不列举已离线实例，避免历史实例长期占用标签栏
const visibleInstances = computed(() => {
  const list = props.instances || []
  return showOffline.value ? list : list.filter((item) => item.online)
})

const offlineCount = computed(() => (props.instances || []).filter((item) => !item.online).length)

const selectedInstance = computed(() => {
  const list = visibleInstances.value
  return list.find((item) => item.instanceId === selectedInstanceId.value) || list[0] || null
})

// 仅在首次加载/切换实例或范围时展示加载态，后台定时刷新保持旧图避免闪烁
const historyPending = computed(() => historyLoading.value && !history.value)

watch(
  [() => props.instances, showOffline],
  () => {
    const list = visibleInstances.value
    if (list.length === 0) {
      selectedInstanceId.value = ''
      return
    }
    if (!list.some((item) => item.instanceId === selectedInstanceId.value)) {
      // 首次进入或当前选中实例不可见时优先展示当前实例，避免默认落到其他旧实例
      selectedInstanceId.value = (list.find((item) => item.isCurrent) || list[0]).instanceId
    }
  },
  { immediate: true },
)

watch(
  [() => selectedInstance.value?.instanceId ?? '', range, () => props.refreshKey ?? ''],
  ([instanceId]) => {
    if (!instanceId) {
      history.value = null
      historyError.value = ''
      historyLoading.value = false
      return
    }
    void loadHistory(instanceId, range.value)
  },
  { immediate: true },
)

watch(
  () => selectedInstance.value?.instanceId ?? '',
  () => {
    selectedPoolId.value = ''
    poolSearchQuery.value = ''
  },
)

async function loadHistory(instanceId: string, targetRange: OverviewHistoryRange) {
  const seq = ++historySeq
  const switching =
    !!history.value && (history.value.instanceId !== instanceId || history.value.range !== targetRange)
  if (switching) history.value = null
  historyLoading.value = true
  historyError.value = ''
  try {
    const resp = await getAdminOverviewHistory({ instanceId, range: targetRange })
    if (seq !== historySeq) return
    const data = resp.data?.data
    if (!data) throw new Error(resp.data?.msg || '响应数据为空')
    history.value = data
  } catch (e: any) {
    if (seq !== historySeq) return
    historyError.value = e?.message || '加载趋势数据失败'
    if (switching) history.value = null
  } finally {
    if (seq === historySeq) historyLoading.value = false
  }
}

function retryHistory() {
  const id = selectedInstance.value?.instanceId
  if (id) void loadHistory(id, range.value)
}

// 多实例区分色板：按实例顺序循环取色，用于标签、卡片左侧色条与指标块
const INSTANCE_ACCENTS = [
  '#3b82f6',
  '#10b981',
  '#f59e0b',
  '#ec4899',
  '#8b5cf6',
  '#06b6d4',
  '#f97316',
  '#84cc16',
]

function instanceAccent(index: number): string {
  return INSTANCE_ACCENTS[index % INSTANCE_ACCENTS.length]
}

const selectedAccent = computed(() => {
  const idx = visibleInstances.value.findIndex((item) => item.instanceId === selectedInstance.value?.instanceId)
  return instanceAccent(idx >= 0 ? idx : 0)
})

const POOL_DEFAULT_LIMIT = 6

interface PoolTrendItem {
  id: string
  name: string
  subtitle: string
  current: string
  points: OverviewHistoryPoolPoint[]
}

const selectedPools = computed<PoolSnapshot | undefined>(() => selectedInstance.value?.pools)
const selectedTopPools = computed<PoolStat[]>(() => topPools(selectedInstance.value))

const allPoolItems = computed<PoolTrendItem[]>(() => {
  const seriesList = history.value?.poolSeries || []
  const seriesMap = new Map<string, OverviewHistoryPoolSeries>(seriesList.map((s) => [s.id, s]))
  const liveMap = new Map<string, PoolStat>(selectedTopPools.value.map((p) => [p.id, p]))
  const items: PoolTrendItem[] = []
  const seen = new Set<string>()

  const addItem = (pool?: PoolStat, series?: OverviewHistoryPoolSeries) => {
    const id = pool?.id || series?.id || ''
    if (!id || seen.has(id)) return
    seen.add(id)
    const dbType = pool?.dbType || series?.dbType || ''
    const dbVersion = pool?.dbVersion || series?.dbVersion || ''
    const dirName = pool?.dirName || series?.dirName || ''
    const identity = dbIdentityText(dbType, dbVersion) || dbType || '—'
    items.push({
      id,
      name: pool?.name || series?.name || id,
      subtitle: [identity !== '—' ? identity : '', dirName ? `${dirName}` : ''].filter(Boolean).join(' · '),
      current: pool ? poolCurrentText(pool) : seriesCurrentText(series),
      points: series?.points || [],
    })
  }

  // 当前快照已按使用率降序，优先按当前排序；其余历史连接池按历史平均使用率补充
  for (const p of selectedTopPools.value) addItem(p, seriesMap.get(p.id))
  for (const s of seriesList) addItem(liveMap.get(s.id), s)
  return items
})

const filteredPoolOptions = computed<PoolTrendItem[]>(() => {
  const q = poolSearchQuery.value.trim().toLowerCase()
  if (!q) return allPoolItems.value
  const tokens = q.split(/\s+/)
  return allPoolItems.value.filter((item) => {
    const text = `${item.name} ${item.subtitle}`.toLowerCase()
    return tokens.every((token) => text.includes(token))
  })
})

watch(allPoolItems, (list) => {
  if (selectedPoolId.value && !list.some((item) => item.id === selectedPoolId.value)) {
    selectedPoolId.value = ''
  }
})

const visiblePoolItems = computed<PoolTrendItem[]>(() => {
  const all = allPoolItems.value
  if (all.length <= POOL_DEFAULT_LIMIT) return all
  if (selectedPoolId.value) {
    const picked = all.find((item) => item.id === selectedPoolId.value)
    if (picked) return [picked]
  }
  return all.slice(0, POOL_DEFAULT_LIMIT)
})

const poolViewHint = computed(() => {
  const total = allPoolItems.value.length
  const reported = selectedPools.value?.poolCount ?? total
  const parts: string[] = []
  // 旧版本实例心跳只上报前几个连接池，明确提示数量差异，避免总数与图表数量对不上
  if (reported > total) parts.push(`实例仅上报 ${total} 个，共 ${reported} 个`)
  if (total > POOL_DEFAULT_LIMIT) {
    if (selectedPoolId.value) parts.push(`共 ${total} 个，仅展示所选连接池`)
    else parts.push(`展示使用率最高的前 ${POOL_DEFAULT_LIMIT} 个，共 ${total} 个`)
  }
  return parts.join('；')
})

const showPoolSection = computed(() => allPoolItems.value.length > 0)

function filterPool(query: string) {
  poolSearchQuery.value = query
}

function onPoolVisibleChange(visible: boolean) {
  if (!visible) poolSearchQuery.value = ''
}

function onPoolSelect(id?: string) {
  selectedPoolId.value = id || ''
}

const currentTiles = computed(() => {
  const inst = selectedInstance.value
  if (!inst) return []
  const m = inst.metrics
  const peak = m?.goroutinesPeak ?? 0
  return [
    {
      key: 'cpu',
      label: 'CPU',
      value: `进程 ${fmtPercent(m?.cpuPercent)}`,
      hint: `宿主 ${fmtPercent(m?.systemCpuPercent)}`,
      title: '进程 / 宿主 CPU 使用率',
    },
    {
      key: 'memory',
      label: '内存',
      value: `分配 ${fmtBytes(m?.memAllocBytes)}`,
      hint: `系统 ${fmtBytes(m?.memSysBytes)}`,
      title: '已分配内存 / 向系统申请的内存',
    },
    {
      key: 'load',
      label: '负载',
      value: loadText(m),
      hint: '1 / 5 / 15 分钟',
      title: '1 / 5 / 15 分钟平均负载',
    },
    {
      key: 'io',
      label: 'IO',
      value: `读 ${fmtRate(m?.ioReadBps)}`,
      hint: `写 ${fmtRate(m?.ioWriteBps)}`,
      title: '磁盘读写速率',
    },
    {
      key: 'network',
      label: '网络',
      value: `收 ${fmtPercent(m?.netRxUtilPercent)}`,
      hint: `发 ${fmtPercent(m?.netTxUtilPercent)}`,
      title: '网络带宽利用率',
    },
    {
      key: 'goroutine',
      label: 'Goroutine',
      value: fmtCount(m?.goroutines),
      hint: peak > 0 ? `峰值 ${peak}` : '当前协程数',
      title: peak > 0 ? `当前 ${m?.goroutines ?? 0} · 启动以来峰值 ${peak}` : `当前 ${m?.goroutines ?? 0}`,
    },
  ]
})

const runtimeDbText = computed(() => {
  const rt = props.runtime
  if (!rt || rt.db !== 'ok') return '异常'
  if (typeof rt.dbLatencyMs !== 'number' || !Number.isFinite(rt.dbLatencyMs)) return '正常'
  return `正常 ${rt.dbLatencyMs} ms`
})

const managementDbIdentity = computed(() => {
  const rt = props.runtime
  if (!rt) return '—'
  return dbIdentityText(rt.dbType, rt.dbVersion) || '—'
})

const mgmtPoolCurrent = computed(() => {
  const p = props.runtime?.dbPool
  if (!p) return ''
  const parts = [`使用中 ${p.inUse}`, `空闲 ${p.idle}`, `上限 ${p.maxOpen > 0 ? p.maxOpen : '不限'}`]
  if (p.waitCount > 0) parts.push(`等待 ${p.waitCount} 次`)
  return parts.join(' · ')
})

function poolCurrentText(p: PoolStat): string {
  const parts = [`使用中 ${p.inUse}`, `空闲 ${p.idle}`, `上限 ${p.maxOpen > 0 ? p.maxOpen : '不限'}`]
  if (p.waitCount > 0) parts.push(`等待 ${p.waitCount} 次`)
  return parts.join(' · ')
}

function seriesCurrentText(series?: OverviewHistoryPoolSeries): string {
  const points = series?.points || []
  const latest = points.length ? points[points.length - 1] : null
  if (!latest) return ''
  const parts = [
    `使用中 ${fmtPoolCount(latest.inUse)}`,
    `空闲 ${fmtPoolCount(latest.idle)}`,
    `上限 ${latest.maxOpen > 0 ? fmtPoolCount(latest.maxOpen) : '不限'}`,
  ]
  if (latest.waitCount > 0) parts.push(`等待 ${Math.round(latest.waitCount)} 次`)
  return parts.join(' · ')
}

function fmtPoolCount(v: number): string {
  if (!Number.isFinite(v)) return '—'
  return Number.isInteger(v) ? String(v) : v.toFixed(1)
}

function poolStatBarClass(p?: PoolStat): string {
  if (!p) return ''
  if (p.waitCount > 0 || (p.maxOpen > 0 && p.inUse >= p.maxOpen)) return 'is-danger'
  return poolItemPercent(p) >= 70 ? 'is-warn' : ''
}

function topPools(inst?: InstanceInfo | null): PoolStat[] {
  return inst?.pools?.top ?? []
}

function poolItemPercent(p: PoolStat): number {
  if (p.maxOpen <= 0 || p.inUse <= 0) return 0
  return Math.min(100, Math.round((p.inUse / p.maxOpen) * 100))
}
</script>

<style scoped>
.runtime-panel {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* 管理库监控与近 7 日操作趋势并排 */
.runtime-top {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 12px;
  align-items: stretch;
}

.shared-card {
  min-width: 0;
}

.runtime-card {
  min-width: 0;
  padding: 12px 14px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.mono {
  font-variant-numeric: tabular-nums;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12.5px;
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
  display: inline-block;
}

.status-dot.is-ok {
  background: var(--success-color, #67c23a);
  box-shadow: 0 0 0 3px rgba(103, 194, 58, 0.15);
}

.status-dot.is-bad {
  background: var(--danger-color, #f56c6c);
  box-shadow: 0 0 0 3px rgba(245, 108, 108, 0.15);
}

/* 共享资源条：管理库为多实例共用 */
.shared-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 14px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
}

.shared-db {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px 8px;
  min-width: 0;
}

.shared-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.shared-status {
  font-size: 12px;
  color: var(--text-primary);
  white-space: nowrap;
}

.shared-identity {
  flex-shrink: 0;
  padding: 0 6px;
  line-height: 17px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
  border: 1px solid var(--admin-accent-border);
  white-space: nowrap;
}

.shared-pool {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 8px;
  margin-left: auto;
}

.shared-trend {
  margin-top: 10px;
}

/* 实例切换与时间范围 */
.inst-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
}

.inst-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.inst-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--border-primary);
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: 12.5px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.15s ease, background-color 0.15s ease, color 0.15s ease, box-shadow 0.15s ease;
}

.inst-tab:hover {
  border-color: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 55%, var(--border-primary));
  color: var(--text-primary);
}

.inst-tab.is-active {
  border-color: var(--inst-accent, var(--admin-accent));
  background: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 12%, var(--bg-primary));
  color: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 76%, var(--text-primary));
  font-weight: 600;
  box-shadow: 0 2px 8px color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 16%, transparent);
}

.inst-tab.is-offline {
  opacity: 0.72;
}

.inst-tab-name {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inst-toolbar-right {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-left: auto;
}

.offline-toggle {
  height: 26px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.offline-toggle:hover {
  color: var(--text-primary);
  border-color: var(--admin-accent-border);
}

.offline-toggle.is-active {
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
  border-color: var(--admin-accent-border);
  font-weight: 600;
}

.inst-empty {
  margin-top: 10px;
  padding: 18px 12px;
  border-radius: 10px;
  border: 1px dashed var(--border-secondary);
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  font-size: 12px;
  text-align: center;
}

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

.trend-error {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  padding: 6px 10px;
  border-radius: 8px;
  background: var(--admin-accent-soft);
  border: 1px solid var(--admin-accent-border);
  color: var(--admin-accent);
  font-size: 12px;
}

/* 实例详情 */
.inst-detail {
  margin-top: 10px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid color-mix(in srgb, var(--inst-accent, var(--border-secondary)) 26%, var(--border-secondary));
  border-left: 3px solid var(--inst-accent, var(--admin-accent));
  background: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 4%, var(--bg-secondary));
}

.inst-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px 10px;
  min-width: 0;
}

.inst-title-line {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.inst-name {
  font-size: 13.5px;
  font-weight: 600;
  color: color-mix(in srgb, var(--inst-accent, var(--text-primary)) 72%, var(--text-primary));
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inst-badge {
  display: inline-flex;
  align-items: center;
  height: 17px;
  padding: 0 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
  border: 1px solid var(--admin-accent-border);
  white-space: nowrap;
}

.inst-offline-tag {
  font-size: 11px;
  color: var(--text-tertiary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  border-radius: 999px;
  padding: 0 6px;
  line-height: 17px;
  white-space: nowrap;
}

.inst-meta {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0 5px;
  min-width: 0;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--text-tertiary);
}

.inst-meta > span {
  white-space: nowrap;
}

.inst-uptime {
  margin-left: auto;
  flex-shrink: 0;
  font-size: 11.5px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

/* 当前指标块 */
.metric-tiles {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
  margin-top: 10px;
}

.metric-tile {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid color-mix(in srgb, var(--inst-accent, var(--border-secondary)) 18%, var(--border-secondary));
  background: color-mix(in srgb, var(--bg-primary) 74%, var(--inst-accent, var(--admin-accent)) 5%);
}

.metric-tile-label {
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.metric-tile-value {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.metric-tile-hint {
  font-size: 11px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.inst-trends {
  margin-top: 10px;
}

/* 连接池：按连接展示高占比池的独立趋势 */
.inst-pools {
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px dashed var(--border-secondary);
}

.pools-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px 12px;
}

.pools-head-main {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 2px 8px;
  min-width: 0;
}

.pools-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
  flex-shrink: 0;
}

.pools-count {
  font-size: 11.5px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.pools-hint {
  font-size: 11.5px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.pools-head-right {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-left: auto;
}

.pool-select {
  width: 220px;
  max-width: 220px;
}

.pool-select :deep(.el-select__wrapper) {
  min-height: 28px;
  padding: 0 8px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  box-shadow: none;
  font-size: 12px;
}

.pool-select :deep(.el-select__wrapper:hover),
.pool-select :deep(.el-select__wrapper.is-focused) {
  border-color: var(--admin-accent-border);
  box-shadow: none;
}

.pool-select :deep(.el-select__placeholder) {
  color: var(--text-secondary);
}

.pools-stats {
  display: inline-flex;
  align-items: baseline;
  gap: 10px;
  margin-left: 2px;
  font-size: 11.5px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.pools-stat b {
  margin-left: 2px;
  font-weight: 600;
  color: var(--text-primary);
}

.pools-wait {
  flex-shrink: 0;
  padding: 0 7px;
  line-height: 17px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--danger-color, #f56c6c);
  background: color-mix(in srgb, var(--danger-color, #f56c6c) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--danger-color, #f56c6c) 28%, transparent);
  white-space: nowrap;
}

.pools-ok {
  flex-shrink: 0;
  padding: 0 7px;
  line-height: 17px;
  border-radius: 999px;
  font-size: 11px;
  color: var(--success-color, #67c23a);
  background: color-mix(in srgb, var(--success-color, #67c23a) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--success-color, #67c23a) 26%, transparent);
  white-space: nowrap;
}

.pool-usage {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: 128px;
  min-width: 96px;
}

.pools-bar {
  flex: 1 1 auto;
  height: 5px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--text-tertiary) 18%, transparent);
  overflow: hidden;
}

.pools-bar-fill {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--admin-accent);
  transition: width 0.3s ease;
}

.pools-bar.is-warn .pools-bar-fill {
  background: var(--warning-color, #e6a23c);
}

.pools-bar.is-danger .pools-bar-fill {
  background: var(--danger-color, #f56c6c);
}

.pool-usage-pct {
  flex-shrink: 0;
  min-width: 30px;
  text-align: right;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-primary);
}

.pool-usage-pct.is-warn {
  color: var(--warning-color, #e6a23c);
}

.pool-usage-pct.is-danger {
  color: var(--danger-color, #f56c6c);
}

.pool-trends {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  margin-top: 8px;
}

@media (max-width: 1279px) {
  .pool-trends {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 1023px) {
  .runtime-top {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 1279px) {
  .metric-tiles {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .inst-uptime {
    margin-left: 0;
  }

  .shared-pool {
    margin-left: 0;
  }

  .pools-head-right {
    margin-left: 0;
  }

  .pool-select {
    width: 100%;
    max-width: 100%;
  }

  .pool-usage {
    width: 96px;
  }

  .inst-detail {
    padding: 10px;
  }

  .metric-tiles {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .pool-trends {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
