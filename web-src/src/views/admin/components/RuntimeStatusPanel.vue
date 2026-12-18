<template>
  <div class="runtime-panel">
    <!-- 运行状态摘要：本次响应请求实例视角 -->
    <div class="runtime-card summary-card">
      <div class="card-head">
        <span class="card-title">状态摘要</span>
        <span class="card-sub">当前响应实例视角</span>
      </div>
      <div class="summary-list">
        <div class="summary-row">
          <span class="summary-label">服务状态</span>
          <span class="summary-value">
            <span class="status-dot" :class="runtime.status === 'ok' ? 'is-ok' : 'is-bad'"></span>
            {{ runtime.status === 'ok' ? '正常' : '异常' }}
          </span>
        </div>
        <div class="summary-row">
          <span class="summary-label">部署模式</span>
          <span class="summary-value">{{ modeLabel }}</span>
        </div>
        <div class="summary-row">
          <span class="summary-label">Go 版本</span>
          <span class="summary-value mono">{{ runtime.goVersion || '—' }}</span>
        </div>
        <div class="summary-row">
          <span class="summary-label">管理库</span>
          <span class="summary-value">
            <span class="status-dot" :class="runtime.db === 'ok' ? 'is-ok' : 'is-bad'"></span>
            {{ runtime.db === 'ok' ? '正常' : '异常' }}
            <span class="summary-extra mono">· {{ runtime.dbLatencyMs }} ms</span>
          </span>
        </div>
        <div class="summary-row">
          <span class="summary-label">实例在线</span>
          <span class="summary-value mono">{{ runtime.instancesOnline }} / {{ runtime.instancesTotal }} 在线</span>
        </div>
        <div class="summary-row">
          <span class="summary-label">AI 模型</span>
          <span class="summary-value">
            <template v-if="ai?.configured">已配置 · {{ ai.modelCount }} 个模型</template>
            <template v-else>未配置</template>
          </span>
        </div>
      </div>
    </div>

    <!-- 多实例指标 -->
    <div class="runtime-card instances-card">
      <div class="card-head">
        <span class="card-title">实例指标</span>
        <span class="card-sub">
          共 {{ instances.length }} 个实例
          <template v-if="instances.length > 1"> · 多实例聚合</template>
        </span>
      </div>

      <!-- 实例数 ≤ 3：卡片列表 -->
      <div v-if="!isMulti" class="instance-cards">
        <div
          v-for="inst in instances"
          :key="inst.instanceId"
          class="instance-card"
          :class="{ 'is-offline': !inst.online }"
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
            </div>
          </div>
          <div class="inst-metrics">
            <div class="metric-line">
              <span class="metric-label">CPU</span>
              <span class="metric-value mono">{{ cpuText(inst) }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">负载</span>
              <span class="metric-value mono">{{ loadText(inst) }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">内存</span>
              <span class="metric-value mono">{{ memText(inst) }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">IO</span>
              <span class="metric-value mono">{{ ioText(inst) }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">网络</span>
              <span class="metric-value mono">{{ netText(inst) }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">Goroutine</span>
              <span class="metric-value mono">{{ inst.metrics?.goroutines ?? '—' }}</span>
            </div>
            <div class="metric-line">
              <span class="metric-label">运行时长</span>
              <span class="metric-value mono">{{ fmtUptime(inst.uptimeSeconds) }}</span>
            </div>
          </div>
          <div v-if="!inst.online" class="inst-offline-foot">
            最后心跳：{{ fmtTime(inst.lastSeenAt) }}
          </div>
        </div>
      </div>

      <!-- 实例数 > 3：折叠紧凑表格 -->
      <div v-else class="instance-table-wrap">
        <table class="instance-table">
          <thead>
            <tr>
              <th>实例</th>
              <th>状态</th>
              <th>CPU（进程 / 宿主）</th>
              <th>负载（1 / 5 / 15）</th>
              <th>内存</th>
              <th>IO 吞吐</th>
              <th>网络负载（收 / 发）</th>
              <th>Goroutine / 运行</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="inst in visibleInstances"
              :key="inst.instanceId"
              :class="{ 'is-offline': !inst.online }"
            >
              <td>
                <div class="table-inst-name">
                  <span class="status-dot" :class="inst.online ? 'is-ok' : 'is-bad'"></span>
                  <span>{{ inst.hostname || inst.instanceId }}</span>
                  <span v-if="inst.isCurrent" class="inst-badge">当前</span>
                </div>
                <div class="table-inst-sub mono">{{ inst.addr || '—' }}</div>
                <div v-if="!inst.online" class="table-inst-sub">最后心跳 {{ fmtTime(inst.lastSeenAt) }}</div>
              </td>
              <td>{{ inst.online ? '在线' : '离线' }}</td>
              <td class="mono">{{ cpuText(inst) }}</td>
              <td class="mono">{{ loadText(inst) }}</td>
              <td class="mono">{{ memText(inst) }}</td>
              <td class="mono">{{ ioText(inst) }}</td>
              <td class="mono">{{ netText(inst) }}</td>
              <td class="mono">
                {{ inst.metrics?.goroutines ?? '—' }} / {{ fmtUptime(inst.uptimeSeconds) }}
              </td>
            </tr>
          </tbody>
        </table>
        <div class="table-toggle">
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
import type { AdminOverviewAI, AdminOverviewRuntime, InstanceInfo } from '@/api/admin'

const props = defineProps<{
  runtime: AdminOverviewRuntime
  instances: InstanceInfo[]
  ai: AdminOverviewAI
}>()

const showAll = ref(false)
const isMulti = computed(() => props.instances.length > 3)
const visibleInstances = computed(() => {
  if (!isMulti.value || showAll.value) return props.instances
  return props.instances.slice(0, 3)
})

const modeLabel = computed(() => {
  if (props.runtime?.isDesktop) return '桌面模式'
  if (props.runtime?.mode === 'remote') return '远程模式'
  return '本地模式'
})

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

function cpuText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  return `${fmtPercent(m.cpuPercent)} / ${fmtPercent(m.systemCpuPercent)}`
}

function loadText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  if (m.load1 == null && m.load5 == null && m.load15 == null) return '—'
  return `${fmtNum(m.load1)} / ${fmtNum(m.load5)} / ${fmtNum(m.load15)}`
}

function memText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  return `${fmtBytes(m.memAllocBytes)} / ${fmtBytes(m.memSysBytes)}`
}

function ioText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  if (m.ioReadBps == null && m.ioWriteBps == null) return '—'
  return `读 ${fmtRate(m.ioReadBps)} · 写 ${fmtRate(m.ioWriteBps)}`
}

function netText(inst: InstanceInfo): string {
  const m = inst.metrics
  if (!m) return '—'
  if (m.netRxUtilPercent == null && m.netTxUtilPercent == null) return '—'
  return `收 ${fmtPercent(m.netRxUtilPercent)} · 发 ${fmtPercent(m.netTxUtilPercent)}`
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
  display: grid;
  grid-template-columns: minmax(240px, 300px) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.runtime-card {
  min-width: 0;
  padding: 18px 20px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
}

.card-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.card-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.card-sub {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.summary-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.summary-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
}

.summary-label {
  color: var(--text-tertiary);
  flex-shrink: 0;
}

.summary-value {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--text-primary);
  text-align: right;
  min-width: 0;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.summary-extra {
  color: var(--text-tertiary);
  font-size: 12px;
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

.instance-cards {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.instance-card {
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  transition: border-color 0.15s ease;
}

.instance-card:hover {
  border-color: var(--admin-accent-border);
}

.instance-card.is-offline {
  opacity: 0.68;
}

.inst-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
  flex-wrap: wrap;
}

.inst-title-line {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.inst-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inst-badge {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 7px;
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
  padding: 0 7px;
  line-height: 18px;
}

.inst-meta {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.inst-metrics {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px 18px;
}

.metric-line {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  font-size: 12px;
}

.metric-label {
  color: var(--text-tertiary);
  flex-shrink: 0;
  width: 62px;
}

.metric-value {
  color: var(--text-secondary);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inst-offline-foot {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed var(--border-secondary);
  font-size: 12px;
  color: var(--text-tertiary);
}

/* 紧凑表格（>3 实例） */
.instance-table-wrap {
  overflow-x: auto;
}

.instance-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.instance-table th {
  text-align: left;
  font-weight: 600;
  color: var(--text-tertiary);
  padding: 6px 10px;
  border-bottom: 1px solid var(--border-primary);
  white-space: nowrap;
}

.instance-table td {
  padding: 9px 10px;
  border-bottom: 1px solid var(--border-secondary);
  color: var(--text-secondary);
  vertical-align: top;
  white-space: nowrap;
}

.instance-table tr.is-offline td {
  opacity: 0.65;
}

.table-inst-name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--text-primary);
  font-weight: 500;
}

.table-inst-sub {
  margin-top: 3px;
  color: var(--text-tertiary);
  font-size: 11.5px;
}

.table-toggle {
  display: flex;
  justify-content: center;
  padding-top: 6px;
}

@media (max-width: 1023px) {
  .runtime-panel {
    grid-template-columns: minmax(0, 1fr);
  }

  .inst-metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .inst-metrics {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
