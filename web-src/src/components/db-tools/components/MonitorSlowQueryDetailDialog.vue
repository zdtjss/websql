<template>
  <!-- 慢查询下钻明细：从概览指标卡进入，列表展示慢 SQL 统计，行展开查看完整 SQL 与更多指标 -->
  <el-dialog
    v-model="visible"
    title="慢查询详情"
    width="1100px"
    :draggable="!isFullscreen"
    :fullscreen="isFullscreen"
    :show-close="false"
    append-to-body
    destroy-on-close
    class="slow-detail-dialog"
    aria-label="慢查询详情"
  >
    <template #header="{ close }">
      <div class="sd-header">
        <span class="sd-header-title">慢查询详情</span>
        <div class="sd-header-actions">
          <!-- 图标按钮：仅图标无文字，需补充 aria-label（复用 title 的值） -->
          <el-button
            text
            :title="isFullscreen ? '还原' : '全屏'"
            :aria-label="isFullscreen ? '还原窗口大小' : '全屏显示'"
            @click="isFullscreen = !isFullscreen"
          >
            <el-icon><FullScreen /></el-icon>
          </el-button>
          <el-button text title="关闭" aria-label="关闭对话框" aria-keyshortcuts="Escape" @click="close">
            <el-icon><Close /></el-icon>
          </el-button>
        </div>
      </div>
    </template>
    <div class="sd-summary">
      <span class="sd-summary-item">
        慢查询总数
        <b class="sd-summary-value">{{ slowCount ?? '—' }}</b>
      </span>
      <span class="sd-summary-item">
        命中条数
        <b class="sd-summary-value">{{ formatCount(total) }}</b>
      </span>
      <span class="sd-tip" :title="sourceTip">{{ sourceTip }}</span>
    </div>

    <div class="sd-filters">
      <el-input
        v-model="keyword"
        size="small"
        clearable
        maxlength="200"
        placeholder="按 SQL 文本模糊查询"
        aria-label="SQL 文本模糊查询"
        style="width: 240px"
        @keyup.enter="handleSearch"
        @clear="handleSearch"
      />
      <el-date-picker
        v-model="dateRange"
        type="datetimerange"
        size="small"
        range-separator="至"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        format="YYYY-MM-DD HH:mm:ss"
        value-format="YYYY-MM-DD HH:mm:ss"
        aria-label="发生时间范围"
        style="width: 350px"
        @change="handleSearch"
      />
      <el-button type="primary" size="small" :loading="loading" @click="handleSearch">查询</el-button>
      <el-button size="small" @click="handleReset">重置</el-button>
      <el-button size="small" :loading="loading" class="sd-refresh" @click="load">刷新</el-button>
    </div>

    <el-alert
      v-if="notice"
      :title="notice"
      :type="error ? 'error' : 'warning'"
      show-icon
      :closable="false"
      class="sd-alert"
    />

    <el-table
      v-loading="loading"
      :data="list"
      size="small"
      stripe
      border
      :max-height="tableMaxHeight"
      row-key="rowKey"
      aria-label="慢查询明细列表"
    >
      <el-table-column type="expand" width="42">
        <template #default="{ row }">
          <div class="sd-detail">
            <div class="sd-detail-block">
              <div class="sd-detail-title">SQL 文本</div>
              <pre class="sd-sql">{{ row.digestText || '（空）' }}</pre>
            </div>
            <div class="sd-detail-grid">
              <div v-for="item in detailItems(row as MonitorSlowQuery)" :key="item.label" class="sd-detail-item">
                <span class="sd-detail-label">{{ item.label }}</span>
                <span class="sd-detail-value">{{ item.value }}</span>
              </div>
            </div>
          </div>
        </template>
      </el-table-column>
      <el-table-column prop="digestText" label="SQL 摘要" min-width="330" show-overflow-tooltip />
      <el-table-column prop="avgMs" label="平均耗时(ms)" width="100" align="right">
        <template #default="{ row }">{{ row.avgMs != null ? formatDecimal(row.avgMs) : '-' }}</template>
      </el-table-column>
      <el-table-column prop="totalMs" label="总耗时(ms)" width="100" align="right">
        <template #default="{ row }">{{ row.totalMs != null ? formatDecimal(row.totalMs) : '-' }}</template>
      </el-table-column>
      <el-table-column prop="execCount" label="执行次数" width="90" align="right">
        <template #default="{ row }">{{ formatCount(row.execCount) }}</template>
      </el-table-column>
      <el-table-column prop="rowsExamined" label="扫描行数" width="90" align="right">
        <template #default="{ row }">{{ row.rowsExamined != null ? formatCount(row.rowsExamined) : '-' }}</template>
      </el-table-column>
      <el-table-column prop="lastSeen" label="最后出现" width="150" show-overflow-tooltip>
        <template #default="{ row }">{{ row.lastSeen || '-' }}</template>
      </el-table-column>
    </el-table>

    <el-empty v-if="!loading && list.length === 0" :description="emptyDesc" :image-size="60" />

    <div v-if="total > 0" class="sd-pagination">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :page-sizes="[10, 20, 50, 100]"
        :total="total"
        layout="total, sizes, prev, pager, next"
        size="small"
        @current-change="load"
        @size-change="handleSizeChange"
      />
    </div>

    <template #footer>
      <el-button @click="visible = false">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Close, FullScreen } from '@element-plus/icons-vue'
import { getSlowQueries, type MonitorSlowQuery, type MonitorSlowQueryParams } from '@/api/conn'
import { handleError } from '@/utils/errorHandler'

const props = defineProps<{
  connId?: string
  dbType?: string
  /** 当前快照中的慢查询总数（用于与明细列表对照） */
  slowCount?: number
}>()

const visible = defineModel<boolean>({ default: false })

/** 表格行数据：附加稳定行 key 供展开行复用 */
type SlowRow = MonitorSlowQuery & { rowKey: number }

const isFullscreen = ref(false)
const loading = ref(false)
const error = ref('')
const reason = ref('')
const list = ref<SlowRow[]>([])
const page = ref(1)
const pageSize = ref(20)
const total = ref(0)
const keyword = ref('')
const dateRange = ref<string[] | null>(null)
let requestSeq = 0

const tableMaxHeight = computed(() => (isFullscreen.value ? 'calc(100vh - 320px)' : 420))

const notice = computed(() => {
  if (error.value) return error.value
  return reason.value
})

const emptyDesc = computed(() => {
  if (error.value) return '加载慢查询详情失败'
  if (keyword.value.trim() || (dateRange.value && dateRange.value.length === 2)) return '无匹配的慢查询明细'
  return '暂无慢查询明细'
})

const sourceTip = computed(() => {
  const t = (props.dbType || '').toLowerCase()
  if (t === 'mysql' || t === 'mariadb') {
    return '总数来自 Slow_queries 状态变量（实例累计）；明细来自 performance_schema digest 统计，按平均耗时降序，时间范围按最后出现时间筛选'
  }
  if (t === 'oracle') {
    return '总数为 v$sql 中平均执行耗时 ≥ 1 秒的 SQL 数；明细来自 v$sql，按平均执行耗时降序，时间范围按最后出现时间筛选'
  }
  return '按平均耗时降序展示慢 SQL 统计，点击行可展开完整 SQL 与更多指标，时间范围按最后出现时间筛选'
})

function formatDecimal(v: unknown): string {
  const n = Number(v)
  if (!Number.isFinite(n)) return '-'
  if (Math.abs(n) >= 100) return n.toLocaleString('zh-CN', { maximumFractionDigits: 1 })
  return n.toFixed(2)
}

function formatCount(v: unknown): string {
  if (v == null || v === '') return '-'
  const n = Number(v)
  if (!Number.isFinite(n)) return '-'
  return n.toLocaleString('zh-CN')
}

function detailItems(row: MonitorSlowQuery): { label: string; value: string }[] {
  const items: { label: string; value: string }[] = []
  const push = (label: string, value: string) => {
    if (value && value !== '-') items.push({ label, value })
  }
  push('平均耗时(ms)', formatDecimal(row.avgMs))
  if (row.totalMs != null) push('总耗时(ms)', formatDecimal(row.totalMs))
  if (row.cpuMs != null) push('CPU 耗时(ms)', formatDecimal(row.cpuMs))
  push('执行次数', formatCount(row.execCount))
  if (row.rowsExamined != null && row.rowsExamined > 0) push('扫描行数', formatCount(row.rowsExamined))
  if (row.rowsSent != null && row.rowsSent > 0) push('返回行数', formatCount(row.rowsSent))
  if (row.rowsAffected != null && row.rowsAffected > 0) push('影响行数', formatCount(row.rowsAffected))
  if (row.noIndexUsed != null && row.noIndexUsed > 0) push('未用索引次数', formatCount(row.noIndexUsed))
  if (row.bufferGets != null && row.bufferGets > 0) push('逻辑读', formatCount(row.bufferGets))
  if (row.diskReads != null && row.diskReads > 0) push('物理读', formatCount(row.diskReads))
  push('首次出现', row.firstSeen || '')
  push('最后出现', row.lastSeen || '')
  push('SQL ID', row.sqlId || '')
  push('解析用户', row.schemaName || '')
  push('模块', row.module || '')
  return items
}

async function load() {
  if (!props.connId) return
  const seq = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const params: MonitorSlowQueryParams = { page: page.value, pageSize: pageSize.value }
    const kw = keyword.value.trim()
    if (kw) params.keyword = kw
    if (dateRange.value && dateRange.value.length === 2) {
      params.startTime = dateRange.value[0]
      params.endTime = dateRange.value[1]
    }
    const res = await getSlowQueries(props.connId, params)
    if (seq !== requestSeq) return
    const data = res.data?.data
    const queries = Array.isArray(data?.queries) ? data.queries : []
    list.value = queries.map((q, index) => ({ ...q, rowKey: index }))
    total.value = typeof data?.total === 'number' ? data.total : queries.length
    reason.value = data?.supported === false ? data?.reason || '当前数据库不支持慢查询明细分析' : data?.reason || ''
    // 数据减少导致当前页越界时回退到最后一页重新加载
    const maxPage = Math.max(1, Math.ceil(total.value / pageSize.value))
    if (page.value > maxPage) {
      page.value = maxPage
      void load()
    }
  } catch (e) {
    if (seq !== requestSeq) return
    list.value = []
    total.value = 0
    reason.value = ''
    error.value = handleError(e, '加载慢查询详情', { silent: true })
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function handleSearch() {
  page.value = 1
  void load()
}

function handleReset() {
  keyword.value = ''
  dateRange.value = null
  page.value = 1
  void load()
}

function handleSizeChange() {
  page.value = 1
  void load()
}

watch(visible, (v) => {
  if (v) {
    isFullscreen.value = false
    page.value = 1
    void load()
  }
})
</script>

<style scoped>
.sd-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.sd-header-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--db-text-primary, var(--text-primary));
}

.sd-header-actions {
  display: flex;
  gap: 4px;
}

.sd-summary {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 14px;
  margin-bottom: 10px;
}

.sd-filters {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
}

.sd-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 10px;
}

.sd-summary-item {
  display: inline-flex;
  align-items: baseline;
  gap: 4px;
  font-size: 12px;
  color: var(--db-text-tertiary, var(--text-tertiary));
  white-space: nowrap;
}

.sd-summary-value {
  font-size: 14px;
  font-weight: 700;
  color: var(--db-text-primary, var(--text-primary));
  font-variant-numeric: tabular-nums;
}

.sd-tip {
  flex: 1 1 260px;
  min-width: 0;
  font-size: 11.5px;
  color: var(--db-text-tertiary, var(--text-tertiary));
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sd-refresh {
  margin-left: auto;
}

.sd-alert {
  margin-bottom: 10px;
}

.sd-detail {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 4px 8px 6px;
}

.sd-detail-block {
  min-width: 0;
}

.sd-detail-title {
  margin-bottom: 4px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--db-text-secondary, var(--text-secondary));
}

.sd-sql {
  margin: 0;
  padding: 8px 10px;
  max-height: 180px;
  overflow: auto;
  border-radius: 8px;
  border: 1px solid var(--db-code-border, var(--border-primary));
  background: var(--db-code-bg, var(--bg-secondary));
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--db-text-primary, var(--text-primary));
  white-space: pre-wrap;
  word-break: break-all;
}

.sd-detail-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 6px 12px;
}

.sd-detail-item {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  padding: 4px 8px;
  border-radius: 6px;
  background: var(--db-bg-secondary, var(--bg-secondary));
}

.sd-detail-label {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--db-text-tertiary, var(--text-tertiary));
  white-space: nowrap;
}

.sd-detail-value {
  min-width: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--db-text-primary, var(--text-primary));
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>
