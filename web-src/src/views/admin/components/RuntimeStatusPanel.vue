<template>
  <div class="runtime-panel">
    <div class="runtime-card">
      <!-- 共享资源：管理库为多实例共用，状态与连接池只展示一次 -->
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

      <!-- 多实例指标 -->
      <div class="instances-section">

        <!-- 实例卡片：实例信息 + 指标条 + 连接池 -->
        <div class="instance-list">
          <div
            v-for="(inst, idx) in visibleInstances"
            :key="inst.instanceId"
            class="instance-card"
            :class="{ 'is-offline': !inst.online }"
            :style="{ '--inst-accent': instanceAccent(idx) }"
          >
            <div class="inst-head">
              <div class="inst-title-line">
                <span class="status-dot" :class="inst.online ? 'is-ok' : 'is-bad'"></span>
                <span class="inst-name">{{ inst.hostname || inst.instanceId }}</span>
                <span v-if="inst.isCurrent" class="inst-badge">当前</span>
                <span v-if="!inst.online" class="inst-offline-tag">离线</span>
              </div>
              <div class="inst-meta">
                <span class="mono">{{ inst.addr || '—' }}</span>
                <span v-if="inst.pid">· PID {{ inst.pid }}</span>
                <span v-if="!inst.online">· 最后心跳 {{ fmtTime(inst.lastSeenAt) }}</span>
              </div>
              <span class="inst-uptime mono">运行 {{ fmtUptime(inst.uptimeSeconds) }}</span>
            </div>

            <div class="metric-strip">
              <div class="metric-item" title="进程 / 宿主 CPU 使用率">
                <span class="metric-label">CPU</span>
                <span class="metric-value mono">
                  进程 {{ fmtPercent(inst.metrics?.cpuPercent) }} · 宿主 {{ fmtPercent(inst.metrics?.systemCpuPercent) }}
                </span>
              </div>
              <div class="metric-item" title="1 / 5 / 15 分钟平均负载">
                <span class="metric-label">负载</span>
                <span class="metric-value mono">{{ loadText(inst) }}</span>
              </div>
              <div class="metric-item" title="已分配内存 / 向系统申请的内存">
                <span class="metric-label">内存</span>
                <span class="metric-value mono">
                  分配 {{ fmtBytes(inst.metrics?.memAllocBytes) }} · 系统 {{ fmtBytes(inst.metrics?.memSysBytes) }}
                </span>
              </div>
              <div class="metric-item">
                <span class="metric-label">IO</span>
                <span class="metric-value mono">
                  读 {{ fmtRate(inst.metrics?.ioReadBps) }} · 写 {{ fmtRate(inst.metrics?.ioWriteBps) }}
                </span>
              </div>
              <div class="metric-item">
                <span class="metric-label">网络</span>
                <span class="metric-value mono">
                  收 {{ fmtPercent(inst.metrics?.netRxUtilPercent) }} · 发 {{ fmtPercent(inst.metrics?.netTxUtilPercent) }}
                </span>
              </div>
              <div class="metric-item" :title="goroutinesTitle(inst)">
                <span class="metric-label">Goroutine</span>
                <span class="metric-value mono">
                  当前 {{ fmtCount(inst.metrics?.goroutines) }}
                  <template v-if="(inst.metrics?.goroutinesPeak ?? 0) > 0">
                    · 峰值 {{ inst.metrics?.goroutinesPeak }}
                  </template>
                </span>
              </div>
              <div class="metric-item" title="Go 运行时版本">
                <span class="metric-label">Go 版本</span>
                <span class="metric-value mono">{{ inst.goVersion || '—' }}</span>
              </div>
            </div>

            <div v-if="hasPools(inst)" class="inst-pools">
              <div class="pools-head">
                <div class="pools-head-main">
                  <span class="pools-title">连接池</span>
                  <span class="pools-count">{{ inst.pools?.poolCount }} 个</span>
                  <span
                    v-if="hasHiddenPools(inst)"
                    class="pools-hint"
                    title="按等待次数与使用率排序，仅展示最值得关注的连接池"
                  >
                    展示前 {{ topPools(inst).length }} 个
                  </span>
                  <span class="pools-stats">
                    <span class="pools-stat">使用中 <b class="mono">{{ inst.pools?.inUse ?? 0 }}</b></span>
                    <span class="pools-stat">空闲 <b class="mono">{{ inst.pools?.idle ?? 0 }}</b></span>
                    <span class="pools-stat">
                      上限 <b class="mono">{{ (inst.pools?.maxOpen ?? 0) > 0 ? inst.pools?.maxOpen : '不限' }}</b>
                    </span>
                  </span>
                </div>
                <div class="pools-head-right">
                  <div class="pool-usage">
                    <div class="pools-bar" :class="poolBarClass(inst.pools)">
                      <span class="pools-bar-fill" :style="{ width: poolUsagePercent(inst.pools) + '%' }"></span>
                    </div>
                    <span class="pool-usage-pct mono" :class="poolBarClass(inst.pools)">
                      {{ poolUsagePercent(inst.pools) }}%
                    </span>
                  </div>
                  <span
                    v-if="(inst.pools?.waitCount ?? 0) > 0"
                    class="pools-wait"
                    :title="`最近采样周期内有请求等待空闲连接，等待耗时 ${fmtDurationMs(inst.pools?.waitDurationMs)}`"
                  >
                    等待 {{ inst.pools?.waitCount }} 次
                  </span>
                  <span v-else class="pools-ok">无等待</span>
                </div>
              </div>
              <div v-if="topPools(inst).length > 0" class="pool-list">
                <div
                  v-for="p in topPools(inst)"
                  :key="p.id"
                  class="pool-item"
                  :class="{ 'is-busy': p.inUse > 0, 'is-warn': p.waitCount > 0 }"
                  :title="poolTitle(p)"
                >
                  <div class="pool-item-main">
                    <div class="pool-item-title">
                      <span class="pool-item-name">{{ p.name || p.id }}</span>
                      <span class="pool-item-dir" :title="`所属目录：${p.dirName || '未指定'}`">
                        {{ p.dirName || '未指定' }}
                      </span>
                    </div>
                    <span class="pool-item-identity">{{ poolIdentity(p) }}</span>
                  </div>
                  <div class="pool-item-bar">
                    <span class="pool-item-bar-fill" :style="{ width: poolItemPercent(p) + '%' }"></span>
                  </div>
                  <span class="pool-item-value mono">{{ p.inUse }}/{{ p.maxOpen > 0 ? p.maxOpen : '∞' }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="hasOverflowInstances" class="list-toggle">
          <el-button link type="primary" size="small" @click="showAll = !showAll">
            {{ showAll ? '收起' : `展开全部（${instances.length} 个实例）` }}
          </el-button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type {
  AdminOverviewAI,
  AdminOverviewRuntime,
  InstanceInfo,
  PoolSnapshot,
  PoolStat,
} from '@/api/admin'
import { dbIdentityText } from '@/utils/dbType'

const props = defineProps<{
  runtime: AdminOverviewRuntime
  instances: InstanceInfo[]
  ai: AdminOverviewAI
}>()

const showAll = ref(false)
const hasOverflowInstances = computed(() => props.instances.length > 3)
const visibleInstances = computed(() => {
  if (!hasOverflowInstances.value || showAll.value) return props.instances
  return props.instances.slice(0, 3)
})

const modeLabel = computed(() => {
  if (props.runtime?.isDesktop) return '桌面模式'
  if (props.runtime?.mode === 'remote') return '远程模式'
  return '本地模式'
})

// 多实例区分色板：按实例顺序循环取色，用于卡片左侧色条、标题与浅色底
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

function fmtBytes(bytes?: number | null): string {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes)) return '—'
  const abs = Math.abs(bytes)
  if (abs >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(2)} GB`
  if (abs >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(1)} MB`
  if (abs >= 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${Math.round(bytes)} B`
}

function fmtRate(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return `${fmtBytes(v)}/s`
}

function fmtPercent(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return `${v.toFixed(1)}%`
}

function fmtNum(v: unknown, digits = 2): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return v.toFixed(digits)
}

function loadText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  if (m.load1 == null && m.load5 == null && m.load15 == null) return '—'
  return `${fmtNum(m.load1)} / ${fmtNum(m.load5)} / ${fmtNum(m.load15)}`
}

function fmtCount(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return String(Math.round(v))
}

function goroutinesTitle(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return ''
  const cur = m.goroutines ?? 0
  const peak = m.goroutinesPeak ?? 0
  if (peak > 0) return `当前 ${cur} · 启动以来峰值 ${peak}`
  return `当前 ${cur}`
}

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

function poolIdentity(p: PoolStat): string {
  return dbIdentityText(p.dbType, p.dbVersion) || p.dbType || '—'
}

function poolStatBarClass(p?: PoolStat): string {
  if (!p) return ''
  if (p.waitCount > 0 || (p.maxOpen > 0 && p.inUse >= p.maxOpen)) return 'is-danger'
  return poolItemPercent(p) >= 70 ? 'is-warn' : ''
}

function hasPools(inst: InstanceInfo): boolean {
  return !!inst.pools && inst.pools.poolCount > 0
}

function topPools(inst: InstanceInfo): PoolStat[] {
  return inst.pools?.top ?? []
}

function hasHiddenPools(inst: InstanceInfo): boolean {
  return !!inst.pools && inst.pools.poolCount > topPools(inst).length
}

function poolUsagePercent(pools?: PoolSnapshot): number {
  if (!pools || pools.maxOpen <= 0) return 0
  return Math.min(100, Math.round((pools.inUse / pools.maxOpen) * 100))
}

function poolItemPercent(p: PoolStat): number {
  if (p.maxOpen <= 0 || p.inUse <= 0) return 0
  return Math.min(100, Math.round((p.inUse / p.maxOpen) * 100))
}

function poolBarClass(pools?: PoolSnapshot): string {
  if (!pools) return ''
  if (pools.waitCount > 0 || (pools.maxOpen > 0 && pools.inUse >= pools.maxOpen)) return 'is-danger'
  return poolUsagePercent(pools) >= 70 ? 'is-warn' : ''
}

function poolTitle(p: PoolStat): string {
  const identity = poolIdentity(p)
  const lines = [
    `${p.name || p.id}${identity && identity !== '—' ? ` · ${identity}` : ''}`,
    `所属目录：${p.dirName || '未指定'}`,
    `使用 ${p.inUse} · 空闲 ${p.idle} · 打开 ${p.open} · 上限 ${p.maxOpen > 0 ? p.maxOpen : '不限'}`,
  ]
  if (p.waitCount > 0) {
    lines.push(`最近采样周期等待 ${p.waitCount} 次，等待耗时 ${fmtDurationMs(p.waitDurationMs)}`)
  }
  return lines.join('\n')
}

function fmtDurationMs(ms?: number | null): string {
  if (typeof ms !== 'number' || !Number.isFinite(ms) || ms <= 0) return '0 ms'
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)} s`
  return `${Math.round(ms)} ms`
}

function fmtUptime(sec?: number): string {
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

function fmtTime(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}
</script>

<style scoped>
.runtime-panel {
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

.instances-section {
  margin-top: 8px;
}

.instance-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.instance-card {
  min-width: 0;
  padding: 8px 10px 8px 12px;
  border-radius: 8px;
  border: 1px solid color-mix(in srgb, var(--inst-accent, var(--border-secondary)) 28%, var(--border-secondary));
  border-left: 3px solid var(--inst-accent, var(--admin-accent));
  background: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 5%, var(--bg-secondary));
  transition: border-color 0.15s ease, background-color 0.15s ease;
}

.instance-card:hover {
  border-color: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 55%, var(--border-secondary));
  border-left-color: var(--inst-accent, var(--admin-accent));
}

.instance-card.is-offline {
  opacity: 0.68;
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
  font-size: 13px;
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

/* 指标条 */
.metric-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 18px;
  margin-top: 6px;
  padding: 6px 10px;
  border-radius: 6px;
  border: 1px solid color-mix(in srgb, var(--inst-accent, var(--border-secondary)) 22%, transparent);
  background: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 7%, transparent);
}

.metric-item {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  min-width: 0;
  white-space: nowrap;
}

.metric-label {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-tertiary);
}

.metric-value {
  font-size: 12px;
  color: var(--text-primary);
}

/* 连接池：紧凑单行概览 + 单行池卡片 */
.inst-pools {
  margin-top: 8px;
  padding-top: 8px;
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

.pools-head-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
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

.pool-list {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(250px, 100%), 1fr));
  gap: 6px;
  margin-top: 6px;
}

.pool-item {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 4px 8px;
  border-radius: 6px;
  border: 1px solid color-mix(in srgb, var(--inst-accent, var(--border-secondary)) 20%, transparent);
  background: color-mix(in srgb, var(--inst-accent, var(--admin-accent)) 6%, transparent);
  transition: border-color 0.15s ease;
}

.pool-item:hover {
  border-color: var(--admin-accent-border);
}

.pool-item.is-busy {
  border-color: var(--admin-accent-border);
}

.pool-item.is-warn {
  border-color: color-mix(in srgb, var(--danger-color, #f56c6c) 35%, transparent);
}

.pool-item-main {
  display: flex;
  flex-direction: column;
  gap: 1px;
  flex: 0 1 52%;
  min-width: 0;
}

.pool-item-title {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.pool-item-name {
  flex: 0 1 auto;
  min-width: 0;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pool-item-dir {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 55%;
  padding: 0 4px;
  line-height: 15px;
  border-radius: 3px;
  font-size: 10px;
  color: var(--text-tertiary);
  background: var(--bg-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pool-item-identity {
  font-size: 10.5px;
  line-height: 1.3;
  color: var(--text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pool-item-bar {
  flex: 1 1 36px;
  min-width: 24px;
  height: 5px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--text-tertiary) 18%, transparent);
  overflow: hidden;
}

.pool-item-bar-fill {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--admin-accent);
  transition: width 0.3s ease;
}

.pool-item.is-warn .pool-item-bar-fill {
  background: var(--danger-color, #f56c6c);
}

.pool-item-value {
  flex-shrink: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}

.pool-item.is-busy .pool-item-value {
  color: var(--admin-accent);
}

.list-toggle {
  display: flex;
  justify-content: center;
  padding-top: 4px;
}

@media (max-width: 767px) {
  .inst-uptime {
    margin-left: 0;
  }

  .shared-pool {
    margin-left: 0;
  }

  .pool-usage {
    width: 96px;
  }
}
</style>
