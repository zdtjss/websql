<template>
  <div class="runtime-panel">
    <!-- 管理库监控与近 7 日操作趋势并排展示 -->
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
          height="130px"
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
          <button type="button" class="detail-link" @click="openDetail">
            运行详情
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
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
            <span
              class="inst-scope-badge"
              :class="containerScope ? 'is-container' : 'is-host'"
              :title="scopeTitle"
            >
              {{ containerScope ? '容器' : '宿主' }}
            </span>
            <span v-if="!selectedInstance.online" class="inst-offline-tag">离线</span>
          </div>
          <div class="inst-meta">
            <span class="mono">{{ selectedInstance.addr || '—' }}</span>
            <span v-if="selectedInstance.pid">· PID {{ selectedInstance.pid }}</span>
            <span v-if="selectedInstance.goVersion">· {{ selectedInstance.goVersion }}</span>
            <span v-if="!selectedInstance.online">· 最后心跳 {{ fmtTime(selectedInstance.lastSeenAt) }}</span>
          </div>
          <span class="inst-uptime mono">运行 {{ fmtUptime(selectedInstance.uptimeSeconds) }}</span>
        </div>

        <div class="metric-tiles">
          <div v-for="tile in currentTiles" :key="tile.key" class="metric-tile" :title="tile.title">
            <span class="metric-tile-label">{{ tile.label }}</span>
            <span class="metric-tile-value mono" :class="tile.tone ? `is-${tile.tone}` : ''">{{ tile.value }}</span>
            <span class="metric-tile-hint mono">
              <span
                v-if="tile.badge"
                class="metric-tile-badge"
                :class="tile.badgeTone ? `is-${tile.badgeTone}` : ''"
              >
                {{ tile.badge }}
              </span>
              {{ tile.hint }}
            </span>
          </div>
        </div>

        <RuntimeTrendCharts
          class="inst-trends"
          :points="history?.metrics || []"
          :loading="historyPending"
          :range="range"
          :snapshot="selectedInstance.metrics"
        />
      </div>
    </div>

    <!-- 运行详情抽屉：性能趋势、监控概览、监控快捷入口与连接池监控 -->
    <el-drawer
      v-model="detailOpen"
      class="runtime-detail-drawer"
      size="min(1180px, 90vw)"
      :title="detailTitle"
    >
      <div v-if="selectedInstance" class="detail-body">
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

        <div v-if="historyError" class="trend-error">
          <el-icon :size="15"><WarningFilled /></el-icon>
          <span>{{ historyError }}</span>
          <el-button link type="primary" size="small" @click="retryHistory">重试</el-button>
        </div>

        <!-- 共享数据库连接：性能趋势、监控概览、监控快捷入口与连接池监控共用同一连接 -->
        <div class="detail-conn-bar">
          <div class="detail-conn-field">
            <span class="detail-conn-label">数据库连接</span>
            <el-select
              v-model="selectedConnId"
              class="conn-select"
              :style="{ '--conn-select-w': connSelectWidth }"
              size="small"
              filterable
              :value-on-clear="''"
              :loading="monitorConnLoading"
              placeholder="选择数据库连接…"
              aria-label="选择数据库连接"
            >
              <el-option
                v-for="opt in connOptions"
                :key="opt.id"
                :label="connOptionLabel(opt)"
                :value="opt.id"
              />
            </el-select>
          </div>
          <div class="detail-monitor-actions" role="group" aria-label="数据库监控快捷入口">
            <button
              v-for="tab in quickMonitorTabs"
              :key="tab.name"
              type="button"
              class="monitor-entry"
              :disabled="!selectedConnId"
              :title="selectedConnId ? `查看${tab.label}` : '请先选择数据库连接'"
              @click="openMonitorDialog(tab)"
            >
              {{ tab.label }}
            </button>
          </div>
        </div>

        <!-- 数据库监控：优先展示性能趋势，其次监控概览 -->
        <section class="detail-monitor">
          <div v-if="monitorConnError && connOptions.length === 0" class="detail-monitor-placeholder is-error">
            <el-icon :size="20"><WarningFilled /></el-icon>
            <span>{{ monitorConnError }}</span>
            <el-button size="small" @click="loadMonitorConnections()">重试</el-button>
          </div>
          <div v-else-if="!selectedConnId" class="detail-monitor-placeholder">
            <span>请选择数据库连接查看性能趋势与监控概览</span>
          </div>
          <DbMonitorDetail
            v-else
            :key="selectedConnId"
            :conn-id="selectedConnId"
            :active="detailOpen"
          />
        </section>

        <!-- 连接池监控：置后展示 -->
        <div v-if="showPoolSection" class="inst-pools detail-pools">
          <!-- 已选数据库连接：单列大图；未选时回退展示使用率最高的连接池 -->
          <div v-if="poolPicked && pickedPool" class="pool-trends is-picked">
            <PoolTrendCard
              :key="pickedPool.id"
              class="pool-trend"
              :title="`系统中连接池监控 · ${pickedPool.name}`"
              :subtitle="pickedPool.subtitle"
              :current="pickedPool.current"
              :points="pickedPool.points"
              :range="range"
              :loading="historyPending"
              height="280px"
              empty-text="暂无该连接池采样数据"
            />
          </div>
          <div v-else-if="selectedConnId" class="pool-empty">所选连接在当前实例暂无连接池采样数据</div>
          <div v-else class="pool-trends">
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
              height="140px"
              empty-text="暂无该连接池采样数据"
            />
          </div>
        </div>
      </div>
    </el-drawer>

    <!-- 监控快捷对话框：复用数据库监控页签组件，支持全屏 -->
    <el-dialog
      v-model="monitorDialogOpen"
      :title="activeMonitorTab?.label || '数据库监控'"
      width="960px"
      :draggable="!monitorFullscreen"
      :fullscreen="monitorFullscreen"
      :show-close="false"
      append-to-body
      destroy-on-close
      class="runtime-monitor-dialog"
      :aria-label="`${activeMonitorTab?.label || '数据库监控'}对话框`"
    >
      <template #header="{ close }">
        <div class="rm-header">
          <div class="rm-header-title">
            <span>{{ activeMonitorTab?.label }}</span>
            <span v-if="selectedConnId" class="rm-header-conn" :title="selectedConnLabel">
              {{ selectedConnLabel }}
            </span>
          </div>
          <div class="rm-header-actions">
            <el-button
              text
              :title="monitorFullscreen ? '还原' : '全屏'"
              :aria-label="monitorFullscreen ? '还原窗口大小' : '全屏显示'"
              @click="monitorFullscreen = !monitorFullscreen"
            >
              <el-icon><FullScreen /></el-icon>
            </el-button>
            <el-button text title="关闭" aria-label="关闭对话框" aria-keyshortcuts="Escape" @click="close">
              <el-icon><Close /></el-icon>
            </el-button>
          </div>
        </div>
      </template>
      <div class="rm-body" :class="{ 'is-fullscreen': monitorFullscreen }">
        <component
          :is="activeMonitorTab?.component"
          :key="`${selectedConnId}::${activeMonitorTab?.name}`"
          :conn-id="selectedConnId"
          :schema="activeMonitorTab?.schema ? selectedConnSchema : undefined"
          :active="monitorDialogOpen"
          :fill="monitorFullscreen"
        />
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { ArrowRight, Close, FullScreen, WarningFilled } from '@element-plus/icons-vue'
import {
  getAdminOverviewHistory,
  type AdminOverviewAI,
  type AdminOverviewHistory,
  type AdminOverviewRuntime,
  type AdminOverviewUsage,
  type InstanceInfo,
  type InstanceMetrics,
  type OverviewHistoryPoolPoint,
  type OverviewHistoryPoolSeries,
  type OverviewHistoryRange,
  type PoolStat,
} from '@/api/admin'
import { listUserConn, type UserConn } from '@/api/conn'
import { MONITOR_TABS, type MonitorTabDef } from '@/components/db-tools/components/monitorTabs'
import { dbIdentityText } from '@/utils/dbType'
import { handleError } from '@/utils/errorHandler'
import DbMonitorDetail from './DbMonitorDetail.vue'
import PoolTrendCard from './PoolTrendCard.vue'
import RuntimeTrendCharts from './RuntimeTrendCharts.vue'
import UsageCharts from './UsageCharts.vue'
import {
  fmtBytes,
  fmtCores,
  fmtCount,
  fmtDurationMs,
  fmtHostMem,
  fmtPercent,
  fmtRate,
  fmtTime,
  fmtUptime,
  hostMemPercent,
  isContainerScope,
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
const selectedConnId = ref('')
const monitorDialogOpen = ref(false)
const monitorFullscreen = ref(false)
const activeMonitorTab = shallowRef<MonitorTabDef | null>(null)
const history = ref<AdminOverviewHistory | null>(null)
const historyLoading = ref(false)
const historyError = ref('')
const detailOpen = ref(false)
let historySeq = 0

// 快捷入口仅展示数据库监控中的常用页签，点击后以对话框形式查看
const QUICK_MONITOR_TAB_NAMES = ['sessions', 'variables', 'status', 'locks']
const quickMonitorTabs = MONITOR_TABS.filter((tab) => QUICK_MONITOR_TAB_NAMES.includes(tab.name))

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

function openDetail() {
  detailOpen.value = true
}

const detailTitle = computed(() => {
  const inst = selectedInstance.value
  if (!inst) return '运行详情'
  return `运行详情 · ${inst.hostname || inst.instanceId}`
})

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

const pickedPool = computed<PoolTrendItem | null>(
  () => allPoolItems.value.find((item) => item.id === selectedConnId.value) || null,
)

const visiblePoolItems = computed<PoolTrendItem[]>(() => {
  const all = allPoolItems.value
  if (selectedConnId.value) return pickedPool.value ? [pickedPool.value] : []
  if (all.length <= POOL_DEFAULT_LIMIT) return all
  return all.slice(0, POOL_DEFAULT_LIMIT)
})

const poolPicked = computed(() => !!selectedConnId.value && !!pickedPool.value)

const showPoolSection = computed(() => allPoolItems.value.length > 0)

// ===== 数据库连接：性能趋势、监控概览、监控快捷对话框与连接池监控共用同一 connId =====
interface ConnOption {
  id: string
  name: string
  subtitle: string
}

const monitorConns = ref<UserConn[]>([])
const monitorConnLoading = ref(false)
const monitorConnError = ref('')
let monitorLoaded = false

// 下拉选项：优先连接池快照（按使用率排序），补充尚未建池的用户连接
const connOptions = computed<ConnOption[]>(() => {
  const map = new Map<string, ConnOption>()
  for (const item of allPoolItems.value) {
    map.set(item.id, { id: item.id, name: item.name, subtitle: item.subtitle })
  }
  for (const conn of monitorConns.value) {
    if (map.has(conn.connId)) continue
    const identity = dbIdentityText(conn.dbType, conn.dbVersion) || conn.dbType || ''
    map.set(conn.connId, {
      id: conn.connId,
      name: conn.name || conn.connId,
      subtitle: [identity !== '—' ? identity : '', conn.dirName || ''].filter(Boolean).join(' · '),
    })
  }
  return [...map.values()]
})

// 下拉框宽度贴合当前选中项文本，上限 350px（预留左右内边距、边框与下拉箭头）
const CONN_SELECT_MAX_WIDTH = 350
const CONN_SELECT_EXTRA_WIDTH = 40
let connMeasureCtx: CanvasRenderingContext2D | null = null
let connMeasureFont = ''

function measureConnLabelWidth(text: string): number {
  if (!connMeasureCtx) connMeasureCtx = document.createElement('canvas').getContext('2d')
  if (!connMeasureCtx) return 0
  if (!connMeasureFont) {
    connMeasureFont = `12px ${getComputedStyle(document.body).fontFamily || 'sans-serif'}`
  }
  connMeasureCtx.font = connMeasureFont
  return connMeasureCtx.measureText(text).width
}

function connOptionLabel(opt: ConnOption): string {
  return `${opt.name}${opt.subtitle ? ` · ${opt.subtitle}` : ''}`
}

const selectedConnLabel = computed(() => {
  const opt = connOptions.value.find((item) => item.id === selectedConnId.value)
  return opt ? connOptionLabel(opt) : '选择数据库连接…'
})

const connSelectWidth = computed(() => {
  const width = Math.ceil(measureConnLabelWidth(selectedConnLabel.value)) + CONN_SELECT_EXTRA_WIDTH
  return `${Math.min(CONN_SELECT_MAX_WIDTH, width)}px`
})

// 会话终止 / 状态重置等操作需要携带连接默认库名
const selectedConnSchema = computed(() => {
  const conn = monitorConns.value.find((item) => item.connId === selectedConnId.value)
  return conn?.dbSchema || ''
})

function openMonitorDialog(tab: MonitorTabDef) {
  if (!selectedConnId.value) return
  activeMonitorTab.value = tab
  monitorFullscreen.value = false
  monitorDialogOpen.value = true
}

async function loadMonitorConnections() {
  monitorConnLoading.value = true
  try {
    const res = await listUserConn({ skipGlobalError: true })
    const list = Array.isArray(res.data?.data) ? (res.data.data as UserConn[]) : []
    monitorConns.value = list
    monitorConnError.value = ''
    monitorLoaded = true
  } catch (e) {
    monitorConnError.value = handleError(e, '加载数据库连接', { silent: true })
  } finally {
    monitorConnLoading.value = false
  }
}

// 首次打开抽屉时再加载连接列表，避免概览页无谓请求
watch(detailOpen, (open) => {
  if (open && !monitorLoaded && !monitorConnLoading.value) void loadMonitorConnections()
})

// 抽屉打开且选项就绪后默认选中首个连接（优先使用率最高的连接池对应连接）
watch([detailOpen, connOptions], () => {
  if (!detailOpen.value) return
  const opts = connOptions.value
  if (opts.length === 0) return
  if (!selectedConnId.value || !opts.some((o) => o.id === selectedConnId.value)) {
    selectedConnId.value = opts[0].id
  }
})

interface MetricTile {
  key: string
  label: string
  value: string
  hint: string
  title: string
  tone?: 'warn' | 'danger'
  badge?: string
  badgeTone?: 'warn' | 'danger'
}

const containerScope = computed(() => isContainerScope(selectedInstance.value?.metrics))

const scopeTitle = computed(() =>
  containerScope.value
    ? '指标采集口径：容器 cgroup（CPU/内存/IO/网络为容器口径，负载为宿主负载）'
    : '指标采集口径：宿主机',
)

function containerCpuTile(m: InstanceMetrics): MetricTile {
  const usage = m.cpuUsageCores ?? 0
  const limit = m.cpuLimitCores ?? 0
  const throttledCount = m.cpuThrottledCount ?? 0
  const throttledMs = m.cpuThrottledMs ?? 0
  const throttledText = throttledCount > 0 ? `被限流 ${throttledCount} 次，共 ${fmtDurationMs(throttledMs)}` : '未触发限流'
  const badge = throttledCount > 0 ? `限流 ${throttledCount} 次` : undefined
  if (m.cpuLimited) {
    return {
      key: 'cpu',
      label: 'CPU',
      value: `配额 ${fmtPercent(m.systemCpuPercent)}`,
      hint: `${fmtCores(usage)} / ${fmtCores(limit)} 核`,
      title: `容器 CPU 配额占用率（实际 ${fmtCores(usage)} / 上限 ${fmtCores(limit)} 核）· 最近采样${throttledText} · 进程 CPU ${fmtPercent(m.cpuPercent)}`,
      badge,
      badgeTone: 'warn',
    }
  }
  return {
    key: 'cpu',
    label: 'CPU',
    value: `${fmtCores(usage)} 核`,
    hint: `可用 ${fmtCores(limit)} 核 · 未限额`,
    title: `容器实际 CPU 核数（未设置配额上限，可用 ${fmtCores(limit)} 核）· 最近采样${throttledText} · 进程 CPU ${fmtPercent(m.cpuPercent)}`,
    badge,
    badgeTone: 'warn',
  }
}

function containerMemoryTile(m: InstanceMetrics): MetricTile {
  const used = m.systemMemUsedBytes
  const total = m.systemMemTotalBytes
  const pct = hostMemPercent(used, total)
  const proc = `进程已分配 ${fmtBytes(m.memAllocBytes)} · 向系统申请 ${fmtBytes(m.memSysBytes)}`
  if (m.memLimited) {
    const tone = pct != null && pct >= 100 ? 'danger' : pct != null && pct >= 90 ? 'warn' : undefined
    return {
      key: 'memory',
      label: '内存',
      value: `容器 ${fmtPercent(pct)}`,
      hint: `${fmtBytes(used)} / ${fmtBytes(total)}`,
      title: `容器内存工作集（不含可回收 page cache）${fmtBytes(used)} / 上限 ${fmtBytes(total)} · ${proc}`,
      tone,
    }
  }
  return {
    key: 'memory',
    label: '内存',
    value: `容器 ${fmtBytes(used)}`,
    hint: `无上限 · 宿主共 ${fmtBytes(total)}`,
    title: `容器内存工作集（不含可回收 page cache）${fmtBytes(used)} · 未设置内存上限，总量按宿主 ${fmtBytes(total)} 展示 · ${proc}`,
  }
}

const currentTiles = computed<MetricTile[]>(() => {
  const inst = selectedInstance.value
  if (!inst) return []
  const m = inst.metrics
  const peak = m?.goroutinesPeak ?? 0
  const container = isContainerScope(m)
  const cpuTile: MetricTile = container
    ? containerCpuTile(m)
    : {
        key: 'cpu',
        label: 'CPU',
        value: `进程 ${fmtPercent(m?.cpuPercent)}`,
        hint: `宿主 ${fmtPercent(m?.systemCpuPercent)}`,
        title: '进程 / 宿主 CPU 使用率',
      }
  const memoryTile: MetricTile = container
    ? containerMemoryTile(m)
    : {
        key: 'memory',
        label: '内存',
        value: `分配 ${fmtBytes(m?.memAllocBytes)}`,
        hint: `宿主 ${fmtHostMem(m?.systemMemUsedBytes, m?.systemMemTotalBytes)}`,
        title: `进程已分配 ${fmtBytes(m?.memAllocBytes)} · 向系统申请 ${fmtBytes(m?.memSysBytes)} · 宿主已用 ${fmtBytes(m?.systemMemUsedBytes)} / 总量 ${fmtBytes(m?.systemMemTotalBytes)}`,
      }
  const loadTile: MetricTile = container
    ? {
        key: 'load',
        label: '负载',
        value: loadText(m),
        hint: '宿主负载 · 1/5/15 分钟',
        title: '宿主机 1 / 5 / 15 分钟平均负载（容器内无独立负载均值）',
      }
    : {
        key: 'load',
        label: '负载',
        value: loadText(m),
        hint: '1 / 5 / 15 分钟',
        title: '1 / 5 / 15 分钟平均负载',
      }
  const ioTile: MetricTile = {
    key: 'io',
    label: 'IO',
    value: `读 ${fmtRate(m?.ioReadBps)}`,
    hint: `写 ${fmtRate(m?.ioWriteBps)}`,
    title: container ? '容器 cgroup 磁盘读写速率' : '磁盘读写速率',
  }
  const networkTile: MetricTile = container
    ? {
        key: 'network',
        label: '网络',
        value: `收 ${fmtRate(m?.netRxBps)}`,
        hint: `发 ${fmtRate(m?.netTxBps)}`,
        title: '容器网卡收发速率',
      }
    : {
        key: 'network',
        label: '网络',
        value: `收 ${fmtPercent(m?.netRxUtilPercent)}`,
        hint: `发 ${fmtPercent(m?.netTxUtilPercent)}`,
        title: '网络带宽利用率',
      }
  const goroutineTile: MetricTile = {
    key: 'goroutine',
    label: 'Goroutine',
    value: fmtCount(m?.goroutines),
    hint: peak > 0 ? `峰值 ${peak}` : '当前协程数',
    title: peak > 0 ? `当前 ${m?.goroutines ?? 0} · 启动以来峰值 ${peak}` : `当前 ${m?.goroutines ?? 0}`,
  }
  return [cpuTile, memoryTile, loadTile, ioTile, networkTile, goroutineTile]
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
  gap: 10px;
}

/* 管理库监控与近 7 日操作趋势并排 */
.runtime-top {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 10px;
  align-items: stretch;
}

.shared-card {
  min-width: 0;
}

.runtime-card {
  min-width: 0;
  padding: 10px 12px;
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
  gap: 4px 12px;
  padding: 6px 10px;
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
  margin-top: 8px;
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

.detail-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 26px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--admin-accent);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.detail-link:hover {
  text-decoration: underline;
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
  margin-top: 8px;
  padding: 10px 12px;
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

/* 指标采集口径徽标：容器 cgroup / 宿主机 */
.inst-scope-badge {
  display: inline-flex;
  align-items: center;
  height: 17px;
  padding: 0 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  line-height: 17px;
  white-space: nowrap;
  color: var(--text-tertiary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
}

.inst-scope-badge.is-container {
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
  border-color: var(--admin-accent-border);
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
  gap: 6px;
  margin-top: 8px;
}

.metric-tile {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  padding: 6px 9px;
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

.metric-tile-value.is-warn {
  color: var(--warning-color, #e6a23c);
}

.metric-tile-value.is-danger {
  color: var(--danger-color, #f56c6c);
}

.metric-tile-badge {
  display: inline-flex;
  align-items: center;
  height: 15px;
  padding: 0 5px;
  margin-right: 4px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 600;
  color: var(--warning-color, #e6a23c);
  background: color-mix(in srgb, var(--warning-color, #e6a23c) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--warning-color, #e6a23c) 30%, transparent);
}

.metric-tile-badge.is-danger {
  color: var(--danger-color, #f56c6c);
  background: color-mix(in srgb, var(--danger-color, #f56c6c) 12%, transparent);
  border-color: color-mix(in srgb, var(--danger-color, #f56c6c) 30%, transparent);
}

.inst-trends {
  margin-top: 8px;
}

/* 连接池：按连接展示高占比池的独立趋势 */
.inst-pools {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed var(--border-secondary);
}

.detail-pools {
  margin-top: 0;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

/* 共享数据库连接选择条 */
.detail-conn-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 12px;
  padding: 6px 10px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.detail-conn-field {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.detail-conn-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

/* 数据库监控快捷入口：居右显示在连接选择框右侧 */
.detail-monitor-actions {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
}

.monitor-entry {
  height: 28px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.15s ease, background-color 0.15s ease, color 0.15s ease;
}

.monitor-entry:hover:not(:disabled) {
  border-color: var(--admin-accent-border);
  background: var(--admin-accent-soft);
  color: var(--admin-accent);
}

.monitor-entry:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.conn-select {
  width: var(--conn-select-w, 280px);
  min-width: 120px;
  max-width: 350px;
}

.conn-select :deep(.el-select__wrapper) {
  min-height: 28px;
  padding: 0 8px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  box-shadow: none;
  font-size: 12px;
}

.conn-select :deep(.el-select__wrapper:hover),
.conn-select :deep(.el-select__wrapper.is-focused) {
  border-color: var(--admin-accent-border);
  box-shadow: none;
}

.conn-select :deep(.el-select__placeholder) {
  color: var(--text-secondary);
}

.pool-empty {
  margin-top: 10px;
  padding: 18px 12px;
  border-radius: 10px;
  border: 1px dashed var(--border-secondary);
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  font-size: 12px;
  text-align: center;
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
  gap: 8px;
  margin-top: 6px;
}

/* 指定连接池后单卡占满整行并放大图表 */
.pool-trends.is-picked {
  grid-template-columns: minmax(0, 1fr);
}

/* 运行详情抽屉：抽屉被 Teleport 到 body 且不继承父组件 scopeId，需用 :global 命中 */
:global(.runtime-detail-drawer .el-drawer__header) {
  margin-bottom: 0;
  padding: 14px 18px 12px;
  border-bottom: 1px solid var(--border-secondary);
  color: var(--text-primary);
  font-size: 15px;
  font-weight: 600;
}

:global(.runtime-detail-drawer .el-drawer__body) {
  padding: 12px 18px 20px;
  overflow-y: auto;
}

.detail-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

/* 数据库监控：性能趋势 / 监控概览 */
.detail-monitor {
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.detail-monitor-placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 140px;
  color: var(--text-tertiary);
  font-size: 12px;
  text-align: center;
}

.detail-monitor-placeholder .el-icon {
  color: var(--admin-accent-border);
}

.detail-monitor-placeholder.is-error .el-icon {
  color: var(--danger-color, #f56c6c);
}

/* 监控快捷对话框：与运行详情抽屉保持一致的头部与全屏布局 */
:global(.runtime-monitor-dialog .el-dialog__header) {
  margin-right: 0;
  border-bottom: 1px solid var(--border-secondary);
}

:global(.runtime-monitor-dialog .el-dialog__body) {
  padding: 12px 18px 16px;
}

:global(.runtime-monitor-dialog.is-fullscreen) {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

:global(.runtime-monitor-dialog.is-fullscreen .el-dialog__body) {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.rm-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
}

.rm-header-title {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  color: var(--text-primary);
  font-size: 16px;
  font-weight: 600;
  white-space: nowrap;
}

.rm-header-conn {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-tertiary);
  font-size: 12px;
  font-weight: 400;
}

.rm-header-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.rm-body {
  /* 将 db-tools 变量映射到管理员主题令牌，与驾驶舱视觉保持一致 */
  --db-accent: var(--admin-accent);
  --db-card-bg: var(--bg-primary);
  --db-card-border: var(--border-primary);
  --db-card-shadow: none;
  --db-text-primary: var(--text-primary);
  --db-text-secondary: var(--text-secondary);
  --db-text-tertiary: var(--text-tertiary);
  --db-bg-secondary: var(--bg-secondary);
  --db-bg-hover: var(--admin-accent-soft);
  --db-border-light: var(--border-primary);
  --db-code-bg: var(--bg-secondary);
  --db-code-border: var(--border-primary);
  --db-success: var(--success-color, #67c23a);
  --db-warning: var(--warning-color, #e6a23c);
  --db-danger: var(--danger-color, #f56c6c);
  --db-info: var(--text-tertiary);
  min-width: 0;
}

.rm-body.is-fullscreen {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

@media (max-width: 1279px) {
  .pool-trends {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .metric-tiles {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 1023px) {
  .runtime-top {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 767px) {
  .inst-uptime {
    margin-left: 0;
  }

  .shared-pool {
    margin-left: 0;
  }

  .detail-conn-field {
    flex: 1 1 100%;
  }

  .detail-monitor-actions {
    flex: 1 1 100%;
    margin-left: 0;
  }

  .conn-select {
    flex: 1 1 auto;
    width: auto;
    max-width: none;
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
