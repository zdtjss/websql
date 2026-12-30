<template>
    <div class="result-panel" :class="{ 'is-maximized': maximized }">
        <!-- 统一结果头部 28px：结果页签 / 行数 / 错误摘要 + 耗时 / 导出 / 刷新 / 继续加载 / 最大化 -->
        <div class="result-head" @dblclick="onHeadDblClick">
            <div class="result-head-left">
                <template v-if="sqlError">
                    <button
                        type="button"
                        class="error-summary"
                        :aria-expanded="errorExpanded"
                        title="点击展开 / 收起完整错误"
                        @click="errorExpanded = !errorExpanded"
                    >
                        <el-icon :size="13" class="error-icon"><WarningFilled /></el-icon>
                        <span class="error-summary-text">{{ errorSummary }}</span>
                        <el-icon :size="11" class="error-caret" :class="{ 'is-open': errorExpanded }"><CaretRight /></el-icon>
                    </button>
                </template>
                <template v-else-if="isBatchMode && batchDisplayTabs.length > 0">
                    <SqlBatchResultTabs
                        :tabs="batchDisplayTabs"
                        :model-value="activeResultTab"
                        @update:model-value="emit('update:activeResultTab', $event)"
                        @change="emit('batchTabChange', $event)"
                    />
                </template>
                <template v-else>
                    <span class="result-title" :title="rowHintText">
                        <template v-if="result.length > 0">结果 · {{ result.length }} 行</template>
                        <template v-else>结果</template>
                    </span>
                    <span v-if="executionTime !== null && executionTime !== undefined" class="exec-time"
                        :title="`执行耗时 ${formatDuration(executionTime)}`">{{ formatDuration(executionTime) }}</span>
                </template>
            </div>
            <div class="result-head-right">
                <span v-if="canInlineEdit && result.length > 0" class="inline-edit-badge" title="当前结果集有主键，支持双击单元格内联编辑">可编辑</span>
                <el-tooltip
                    :content="roleForbidModify ? '当前角色禁止修改数据' : (canModify ? '当前允许修改数据，点击切换为只读' : '当前为只读模式，点击允许修改数据')"
                    placement="bottom" :show-after="400">
                    <label class="modify-toggle">
                        <el-switch :model-value="canModify" size="small" :disabled="roleForbidModify"
                            @update:model-value="(v: string | number | boolean) => emit('update:canModify', !!v)" />
                        <span class="modify-label">{{ canModify ? '可写' : '只读' }}</span>
                    </label>
                </el-tooltip>
                <el-divider direction="vertical" class="head-divider" />
                <el-dropdown trigger="click" @command="(c: string) => emit('export', c)">
                    <el-button size="small" text class="head-export-btn" :disabled="result.length === 0" title="导出结果">
                        导出<el-icon class="el-icon--right" :size="11"><ArrowDown /></el-icon>
                    </el-button>
                    <template #dropdown>
                        <el-dropdown-menu>
                            <el-dropdown-item :disabled="result.length === 0" command="insert">SQL 新增</el-dropdown-item>
                            <el-dropdown-item :disabled="result.length === 0" command="update">SQL 修改</el-dropdown-item>
                            <el-dropdown-item :disabled="result.length === 0" command="xlsx" divided>Excel (.xlsx)</el-dropdown-item>
                            <el-dropdown-item :disabled="result.length === 0" command="csv">CSV</el-dropdown-item>
                            <el-dropdown-item :disabled="result.length === 0" command="json">JSON</el-dropdown-item>
                        </el-dropdown-menu>
                    </template>
                </el-dropdown>
                <el-tooltip content="刷新结果" placement="bottom" :show-after="400">
                    <button type="button" class="head-icon-btn" aria-label="刷新结果" @click="emit('execRefresh', true)">
                        <el-icon :size="13"><Refresh /></el-icon>
                    </button>
                </el-tooltip>
                <el-button v-if="hasMore" size="small" type="primary" link class="head-btn" :loading="loadingMore" @click="emit('loadMore')">
                    继续加载
                </el-button>
                <el-tooltip :content="maximized ? '恢复结果区' : '最大化结果'" placement="bottom" :show-after="400">
                    <button type="button" class="head-icon-btn" :aria-label="maximized ? '恢复结果区' : '最大化结果'" @click="emit('toggleMaximize')">
                        <el-icon :size="13"><ScaleToOriginal v-if="maximized" /><FullScreen v-else /></el-icon>
                    </button>
                </el-tooltip>
            </div>
        </div>

        <div class="result-body">
            <SqlErrorPanel v-if="sqlError && errorExpanded" :error="sqlError" />
            <div v-else-if="sqlError" class="error-collapsed-hint">点击上方错误摘要展开完整错误</div>
            <div v-else class="result-grid-wrap">
                <el-auto-resizer>
                    <template #default="{ height: autoHeight, width: autoWidth }">
                        <div ref="resultScrollRef"
                            :style="{ height: autoHeight + 'px', overflowX: 'auto', overflowY: 'hidden' }"
                            @paste="handlePaste2" @keydown="onTableKeydown2" @scroll="onResultScroll"
                            @mouseup="onTableMouseUp2" @mouseleave="onTableMouseUp2">
                            <el-table-v2 :columns="displayColumns" :data="result"
                                :width="Math.max(totalColumnWidth, autoWidth)" :height="autoHeight"
                                :row-height="30" :header-height="28" scrollbar-always-on />
                        </div>
                    </template>
                </el-auto-resizer>
            </div>
        </div>
        <SqlInlineEditor v-if="canInlineEdit && inlineChangeCount > 0" :change-count="inlineChangeCount"
            :saving="savingInline" @save="saveInlineChanges" @discard="discardInlineChanges" />

        <!-- 复制格式右键菜单 -->
        <div v-if="ctxMenu.visible" class="grid-ctx-mask" @click="closeContextMenu"
            @contextmenu.prevent="closeContextMenu"></div>
        <div v-if="ctxMenu.visible" class="grid-ctx-menu"
            :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }">
            <div v-for="fmt in copyFormats" :key="fmt" class="grid-ctx-item" @click="copyAs(fmt)">
                {{ GRID_COPY_FORMAT_LABELS[fmt] }}
            </div>
            <div class="grid-ctx-item" @click="copyColumnNames">复制列名</div>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { ref, computed, watch, h, nextTick, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import {
    ArrowDown,
    CaretRight,
    FullScreen,
    Refresh,
    ScaleToOriginal,
    WarningFilled,
} from '@element-plus/icons-vue'
import { execSQL } from '@/api/sql'
import { buildWhereCondition, fmtVal, getDatePickerKind, isBinaryOrLobColumnType, quoteId } from '@/utils/sqlHelper'
import { buildGridText, GRID_COPY_FORMAT_LABELS, type GridCopyFormat } from '@/utils/gridCopy'
import SqlBatchResultTabs from './SqlBatchResultTabs.vue'
import SqlErrorPanel from './SqlErrorPanel.vue'
import SqlInlineEditor from './SqlInlineEditor.vue'

const props = defineProps<{
    result: any[]
    rawColumns: any[]
    sqlError: string
    isBatchMode: boolean
    batchDisplayTabs: any[]
    activeResultTab: string
    canInlineEdit: boolean
    canModify: boolean
    roleForbidModify: boolean
    canEdit: boolean
    tableKeys: string[]
    connId: string
    schema: string
    /** 是否仍可能有后续行（由行数上限截断） */
    hasMore?: boolean
    /** 是否正在加载下一页 */
    loadingMore?: boolean
    maxLine: string
    currentSelectTable: string
    effectiveDbType: string
    /** 执行耗时（毫秒），由结果头部统一展示 */
    executionTime?: number | null
    /** 结果区是否处于最大化状态 */
    maximized?: boolean
}>()

const emit = defineEmits<{
    'update:activeResultTab': [value: string]
    batchTabChange: [name: string | number]
    openDataDetails: [rowIndex: number]
    execRefresh: [silent: boolean]
    loadMore: []
    export: [command: string]
    toggleMaximize: []
    'update:canModify': [value: boolean]
}>()

const errorExpanded = ref(true)

const errorSummary = computed(() => {
    const text = String(props.sqlError || '').trim()
    if (!text) return ''
    const firstLine = text.split('\n')[0].trim()
    return firstLine.length > 140 ? firstLine.slice(0, 140) + '…' : firstLine
})

const rowHintText = computed(() =>
    props.hasMore
        ? `已显示前 ${props.result.length} 行（仍可能更多）`
        : `共 ${props.result.length} 行`
)

watch(
    () => props.sqlError,
    (err) => {
        if (err) errorExpanded.value = true
    }
)

function onHeadDblClick(e: MouseEvent) {
    const target = e.target as HTMLElement | null
    if (target?.closest('button, a, input, textarea, select, [role="button"], .el-dropdown, .batch-tabs-inline')) return
    emit('toggleMaximize')
}

function onEscKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !props.maximized) return
    if (editingCellRow.value >= 0 || ctxMenu.value.visible) return
    if (document.querySelector(
        '.el-overlay:not([style*="display: none"]), .el-message-box, .el-drawer__container:not([style*="display: none"])'
    )) return
    e.preventDefault()
    emit('toggleMaximize')
}

onMounted(() => window.addEventListener('keydown', onEscKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onEscKeydown))

function formatDuration(ms: number): string {
    if (ms < 1000) return `${ms}ms`
    if (ms < 60000) return `${(ms / 1000).toFixed(2)}s`
    const minutes = Math.floor(ms / 60000)
    const seconds = Math.round((ms % 60000) / 1000)
    return `${minutes}m ${seconds}s`
}

// ── 显示列（含 cellRenderer），从 rawColumns 构建 ──
const displayColumns = ref<any[]>([])

const totalColumnWidth = computed(() => {
    if (!displayColumns.value || displayColumns.value.length === 0) return 800
    return displayColumns.value.reduce((sum: number, col: any) => sum + (col.width || 150), 0)
})

// ── 内联编辑状态 ──
const editingCellRow = ref(-1)
const editingCellCol = ref('')
const editingCellValue = ref('')
const inlineChanges = ref(new Map<string, any>())
/** 每个待保存单元格对应的原始值（键同 inlineChanges），用于生成 WHERE 与回退 */
const inlineOriginals = ref(new Map<string, any>())
const savingInline = ref(false)

const inlineChangeCount = computed(() => inlineChanges.value.size)

// ── 范围选择状态 ──
const activeCellRow2 = ref(-1)
const activeCellCol2 = ref('')
const pasteSnapshot2 = ref<any>(null)

const selStart2 = ref({ row: -1, col: -1 })
const selEnd2 = ref({ row: -1, col: -1 })
const selAnchor2 = ref({ row: -1, col: -1 })
const pendingStart2 = ref<{ row: number; col: number } | null>(null)
const pendingMoved2 = ref(false)

const selectionBounds2 = computed(() => {
    if (selStart2.value.row < 0 || selEnd2.value.row < 0) return null
    return {
        rowMin: Math.min(selStart2.value.row, selEnd2.value.row),
        rowMax: Math.max(selStart2.value.row, selEnd2.value.row),
        colMin: Math.min(selStart2.value.col, selEnd2.value.col),
        colMax: Math.max(selStart2.value.col, selEnd2.value.col),
    }
})

// ── 滚动条偏移 ──
const resultScrollRef = ref<HTMLElement | null>(null)
let cachedVScrollbar: HTMLElement | null = null
let rafId: number | null = null

function getVScrollbar(): HTMLElement | null {
    if (cachedVScrollbar && cachedVScrollbar.isConnected) return cachedVScrollbar
    const container = resultScrollRef.value
    if (!container) return null
    cachedVScrollbar = container.querySelector('.el-vl__vertical') as HTMLElement
    return cachedVScrollbar
}

function applyVScrollbarOffset() {
    const container = resultScrollRef.value
    if (!container) return
    const scrollLeft = container.scrollLeft
    const containerWidth = container.clientWidth
    const tableWidth = Math.max(totalColumnWidth.value, containerWidth)
    const vScrollbar = getVScrollbar()
    if (vScrollbar) {
        vScrollbar.style.transform = `translateX(${containerWidth - tableWidth + scrollLeft}px)`
    }
    rafId = null
}

function onResultScroll() {
    if (rafId !== null) return
    rafId = requestAnimationFrame(applyVScrollbarOffset)
}

// ── 列辅助方法 ──

function dataColKeys(): string[] {
    return displayColumns.value.slice(1).map((c: any) => c.dataKey)
}

function dataColIndex(colKey: string): number {
    return dataColKeys().indexOf(colKey)
}

function isCellInSelection2(rowIndex: number, colKey: string): boolean {
    const bounds = selectionBounds2.value
    if (!bounds) return false
    const colIdx = dataColIndex(colKey)
    return (
        rowIndex >= bounds.rowMin &&
        rowIndex <= bounds.rowMax &&
        colIdx >= bounds.colMin &&
        colIdx <= bounds.colMax
    )
}

// ── 范围选择事件 ──

function onCellMouseDown2(rowIndex: number, colKey: string, e: MouseEvent) {
    if (editingCellRow.value >= 0) return
    if (e.button !== 0) return
    const colIdx = dataColIndex(colKey)
    if (colIdx < 0) return

    if (e.altKey) {
        clearRangeSelection2()
        return
    }

    if (e.shiftKey && selAnchor2.value.row >= 0) {
        selEnd2.value = { row: rowIndex, col: colIdx }
        return
    }

    pendingStart2.value = { row: rowIndex, col: colIdx }
    pendingMoved2.value = false
    selAnchor2.value = { row: rowIndex, col: colIdx }
    activeCellRow2.value = rowIndex
    activeCellCol2.value = colKey
}

function onCellMouseMove2(rowIndex: number, colKey: string) {
    if (!pendingStart2.value) return
    const colIdx = dataColIndex(colKey)
    if (colIdx < 0) return
    if (rowIndex === pendingStart2.value.row && colIdx === pendingStart2.value.col) return
    if (!pendingMoved2.value) {
        pendingMoved2.value = true
        selStart2.value = { ...pendingStart2.value }
        selEnd2.value = { row: rowIndex, col: colIdx }
        const sel = window.getSelection()
        if (sel) sel.removeAllRanges()
        return
    }
    selEnd2.value = { row: rowIndex, col: colIdx }
}

function onCellMouseEnter2(rowIndex: number, colKey: string) {
    if (pendingStart2.value && pendingMoved2.value) {
        const colIdx = dataColIndex(colKey)
        if (colIdx < 0) return
        selEnd2.value = { row: rowIndex, col: colIdx }
    }
}

function onTableMouseUp2() {
    if (pendingStart2.value && !pendingMoved2.value) {
        selStart2.value = { ...pendingStart2.value }
        selEnd2.value = { ...pendingStart2.value }
    }
    pendingStart2.value = null
    pendingMoved2.value = false
}

function clearRangeSelection2() {
    selStart2.value = { row: -1, col: -1 }
    selEnd2.value = { row: -1, col: -1 }
    selAnchor2.value = { row: -1, col: -1 }
    pendingStart2.value = null
    pendingMoved2.value = false
}

function copySelectedRange2() {
    const bounds = selectionBounds2.value
    if (!bounds) return

    const colKeys = dataColKeys()
    const cols = colKeys.slice(bounds.colMin, bounds.colMax + 1)
    const selected = props.result.slice(bounds.rowMin, bounds.rowMax + 1)
    const text = buildGridText({ format: 'tsv', columns: cols, rows: selected })
    if (text) {
        navigator.clipboard.writeText(text).catch(() => {})
        ElMessage({ message: `已复制 ${selected.length} 行`, type: 'success' })
    }
}

// ── 右键菜单：多格式复制 ──
const copyFormats: GridCopyFormat[] = ['tsv', 'csv', 'json', 'insert', 'markdown']
const ctxMenu = ref({ visible: false, x: 0, y: 0 })
const ctxRows = ref<Record<string, any>[]>([])
const ctxCols = ref<string[]>([])

/** 右键：有选区时复制选区，否则复制当前行 */
function openContextMenu(e: MouseEvent, rowIndex: number) {
    e.preventDefault()
    const bounds = selectionBounds2.value
    let rows: Record<string, any>[] = []
    let cols: string[] = []
    if (bounds && rowIndex >= bounds.rowMin && rowIndex <= bounds.rowMax) {
        const all = dataColKeys()
        cols = all.slice(bounds.colMin, bounds.colMax + 1)
        rows = props.result.slice(bounds.rowMin, bounds.rowMax + 1)
    } else {
        cols = dataColKeys()
        const row = props.result[rowIndex]
        rows = row ? [row] : []
    }
    if (rows.length === 0 || cols.length === 0) return
    ctxRows.value = rows
    ctxCols.value = cols
    ctxMenu.value = { visible: true, x: e.clientX, y: e.clientY }
}

function closeContextMenu() {
    ctxMenu.value.visible = false
}

async function copyAs(format: GridCopyFormat) {
    const rowCount = ctxRows.value.length
    const text = buildGridText({
        format,
        columns: ctxCols.value,
        rows: ctxRows.value,
        table: props.currentSelectTable,
        dbType: props.effectiveDbType,
    })
    closeContextMenu()
    if (!text) {
        ElMessage({ message: '没有可复制的内容', type: 'warning' })
        return
    }
    try {
        await navigator.clipboard.writeText(text)
        ElMessage({ message: `已复制 ${rowCount} 行（${format.toUpperCase()}）`, type: 'success' })
    } catch {
        ElMessage({ message: '复制失败，请检查浏览器剪贴板权限', type: 'error' })
    }
}

function copyColumnNames() {
    const text = ctxCols.value.join('\t')
    closeContextMenu()
    if (!text) return
    navigator.clipboard
        .writeText(text)
        .then(() => ElMessage({ message: '已复制列名', type: 'success' }))
        .catch(() => ElMessage({ message: '复制失败', type: 'error' }))
}

// ── 内联编辑 ──

function colTypeOf(colKey: string): string | undefined {
    return props.rawColumns.find((c: any) => c.name === colKey)?.type
}

function isDateType(colType: string | undefined): boolean {
    return getDatePickerKind(colType, props.effectiveDbType) === 'datetime'
}

function isDateOnlyType(colType: string | undefined): boolean {
    return getDatePickerKind(colType, props.effectiveDbType) === 'date'
}

function toDateTimeLocalInput(val: any): string {
    if (val === null || val === undefined) return ''
    const text = String(val).trim().replace(' ', 'T')
    if (text.length >= 19) return text.substring(0, 19)
    if (text.length === 16) return text + ':00'
    return text
}

function isEditingCell(rowIndex: number, colKey: string) {
    return editingCellRow.value === rowIndex && editingCellCol.value === colKey
}

function isCellChanged(rowIndex: number, colKey: string) {
    const changeKey = rowIndex + '::' + colKey
    return inlineChanges.value.has(changeKey)
}

function startInlineEdit(rowIndex: number, colKey: string, event: MouseEvent) {
    if (!props.canInlineEdit) return
    if (props.tableKeys.length === 0) return
    if (props.tableKeys.includes(colKey)) {
        ElMessage({ message: '主键列不支持在表格中内联修改，请使用 SQL 编辑器修改', type: 'warning' })
        return
    }
    if (isBinaryOrLobColumnType(colTypeOf(colKey))) {
        ElMessage({ message: '二进制/LOB 列不支持在表格中编辑，请使用 SQL 编辑器修改', type: 'warning' })
        return
    }
    const target = event.target as HTMLElement
    if (target.tagName === 'INPUT') return
    clearRangeSelection2()
    editingCellRow.value = rowIndex
    editingCellCol.value = colKey
    const rawVal = props.result[rowIndex]?.[colKey]
    editingCellValue.value = rawVal != null ? String(rawVal) : ''
}

/** 判断两个单元格值是否等价（数值/字符串归一；时间列忽略 T/空格 分隔与未改动时的小数秒） */
function isSameCellValue(origVal: any, newVal: any, colKey?: string): boolean {
    if (origVal === null || origVal === undefined) {
        return newVal === '' || newVal === null || newVal === undefined
    }
    if (newVal === null || newVal === undefined) {
        return origVal === ''
    }
    const origText = String(origVal)
    const newText = String(newVal)
    if (origText === newText) return true
    if (colKey && (isDateType(colTypeOf(colKey)) || isDateOnlyType(colTypeOf(colKey)))) {
        const origNorm = origText.replace('T', ' ')
        const newNorm = newText.replace('T', ' ')
        if (origNorm === newNorm) return true
        // 未改动到秒以下时保留原始小数秒，不视为修改
        if (newNorm.length === 19 && origNorm.startsWith(newNorm + '.')) return true
    }
    return false
}

function commitInlineEdit() {
    if (editingCellRow.value < 0 || !editingCellCol.value) {
        cancelInlineEdit()
        return
    }
    const rowIdx = editingCellRow.value
    const colKey = editingCellCol.value
    let newVal = editingCellValue.value
    if (isDateType(colTypeOf(colKey))) {
        newVal = newVal.replace('T', ' ')
    }
    const row = props.result[rowIdx]
    if (!row) {
        cancelInlineEdit()
        return
    }
    const changeKey = rowIdx + '::' + colKey
    const pending = inlineChanges.value.has(changeKey)
    // 输入框无法表达 NULL：已通过粘贴设为 NULL 且未输入内容时保持原状
    if (pending && row[colKey] === null && newVal === '') {
        cancelInlineEdit()
        return
    }
    const origVal = pending ? inlineOriginals.value.get(changeKey) : row[colKey]
    if (isSameCellValue(origVal, newVal, colKey)) {
        if (pending) {
            inlineChanges.value.delete(changeKey)
            inlineOriginals.value.delete(changeKey)
            row[colKey] = origVal
        }
    } else {
        if (!pending) {
            inlineOriginals.value.set(changeKey, row[colKey])
        }
        inlineChanges.value.set(changeKey, newVal)
        row[colKey] = newVal
    }
    cancelInlineEdit()
}

function cancelInlineEdit() {
    editingCellRow.value = -1
    editingCellCol.value = ''
    editingCellValue.value = ''
}

/** 表引用引用化：支持 schema.table 及已带引号的标识符，避免保留字/特殊字符表名报错 */
function quoteTableRef(name: string, dbType: string): string {
    const trimmed = String(name || '').trim()
    if (!trimmed) return trimmed
    return trimmed
        .split('.')
        .map((part) => {
            const p = part.trim()
            if (!p) return p
            if ((p.startsWith('`') && p.endsWith('`')) || (p.startsWith('"') && p.endsWith('"'))) {
                return p
            }
            return quoteId(p, dbType)
        })
        .join('.')
}

function saveInlineChanges() {
    if (inlineChanges.value.size === 0) return

    // 列类型用于生成 WHERE：MySQL JSON 列必须 CAST 成 JSON 才能参与比较
    const colTypes: Record<string, string> = {}
    props.rawColumns.forEach((c: any) => {
        colTypes[c.name] = c.type
    })
    if (props.tableKeys.some((k) => isBinaryOrLobColumnType(colTypes[k]))) {
        ElMessage({ message: '主键包含二进制/LOB 列，不支持在表格中内联保存，请使用 SQL 编辑器修改', type: 'error' })
        return
    }

    const groupedByRow = new Map<number, Map<string, any>>()
    inlineChanges.value.forEach((newVal, key) => {
        const sep = key.indexOf('::')
        if (sep < 0) return
        const rowIdx = parseInt(key.slice(0, sep), 10)
        const colKey = key.slice(sep + 2)
        if (!groupedByRow.has(rowIdx)) {
            groupedByRow.set(rowIdx, new Map())
        }
        groupedByRow.get(rowIdx)!.set(colKey, newVal)
    })

    const tableRef = quoteTableRef(props.currentSelectTable, props.effectiveDbType)
    const statements: { rowIdx: number; sql: string }[] = []
    let aborted = false

    groupedByRow.forEach((colMap, rowIdx) => {
        const row = props.result[rowIdx]
        if (!row) return

        const missingKey = props.tableKeys.find((k) => !(k in row))
        if (missingKey) {
            ElMessage({
                message: `结果集缺少主键列 ${missingKey}，无法定位要修改的行，请补充主键列后重试`,
                type: 'error',
            })
            aborted = true
            return
        }

        const originalValue = (k: string) => {
            const changeKey = rowIdx + '::' + k
            return inlineOriginals.value.has(changeKey) ? inlineOriginals.value.get(changeKey) : row[k]
        }

        const setClauses: string[] = []
        colMap.forEach((newVal, colKey) => {
            setClauses.push(
                quoteId(colKey, props.effectiveDbType) + ' = ' + fmtVal(newVal, props.effectiveDbType, colTypes[colKey])
            )
        })
        if (setClauses.length === 0) return

        const whereCols =
            props.tableKeys.length > 0 && props.canEdit
                ? props.tableKeys
                : Object.keys(row).filter((k: string) => k !== 'col-idx' && !isBinaryOrLobColumnType(colTypes[k]))
        const whereConditions = whereCols.map((k: string) =>
            buildWhereCondition(k, originalValue(k), props.effectiveDbType, colTypes[k])
        )
        if (whereConditions.length === 0) return

        statements.push({
            rowIdx,
            sql: 'update ' + tableRef + ' set ' + setClauses.join(', ') + ' where ' + whereConditions.join(' and '),
        })
    })

    if (aborted) return
    if (statements.length === 0) {
        ElMessage({ message: '没有可保存的修改', type: 'warning' })
        return
    }

    savingInline.value = true
    // 多条 UPDATE 合并为一次请求，后端在单个事务中执行，避免部分成功
    const batchSql = statements.map((s) => s.sql).join('; ')
    execSQL({
        connId: props.connId,
        schema: props.schema,
        sql: batchSql,
        maxLine: props.maxLine,
        tableName: props.currentSelectTable,
    })
        .then((resp) => {
            const rows = (resp.data?.data as any)?.data
            const missed = Array.isArray(rows)
                ? statements.filter((_, idx) => Number(rows[idx]?.['受影响行数'] ?? 1) === 0).length
                : 0
            inlineChanges.value = new Map()
            inlineOriginals.value = new Map()
            pasteSnapshot2.value = null
            if (missed > 0) {
                ElMessage({
                    message: `已保存，但有 ${missed} 条修改未命中目标行（可能已被删除或修改）`,
                    type: 'warning',
                    duration: 5000,
                })
            } else {
                ElMessage.success('已保存成功')
            }
            emit('execRefresh', true)
        })
        .catch((err) => {
            console.error(err)
            ElMessage.error('保存失败')
        })
        .finally(() => {
            savingInline.value = false
        })
}

function discardInlineChanges() {
    inlineChanges.value = new Map()
    inlineOriginals.value = new Map()
    pasteSnapshot2.value = null
    cancelInlineEdit()
    emit('execRefresh', true)
}

// ── 粘贴与键盘 ──

function handlePaste2(event: ClipboardEvent) {
    if (!props.canInlineEdit) return
    // 单元格编辑态由输入框自行处理粘贴
    if (editingCellRow.value >= 0) return
    const text = event.clipboardData?.getData('text/plain')
    if (!text) return

    let startRowIdx = -1
    let startColIdx = -1
    let targetRowCount = -1
    let targetColCount = -1

    const colKeys = displayColumns.value.map((c: any) => c.dataKey)

    const bounds = selectionBounds2.value
    if (bounds) {
        startRowIdx = bounds.rowMin
        startColIdx = bounds.colMin + 1
        targetRowCount = bounds.rowMax - bounds.rowMin + 1
        targetColCount = bounds.colMax - bounds.colMin + 1
    } else if (activeCellRow2.value >= 0 && activeCellCol2.value) {
        startRowIdx = activeCellRow2.value
        startColIdx = colKeys.indexOf(activeCellCol2.value)
    }

    if (startRowIdx < 0 || startColIdx < 0) return

    // 保留空单元格与空行，避免整行 trim 导致列错位；Excel 复制末尾的换行产生的空行单独丢弃
    const normalizedText = text.replace(/\r\n/g, '\n').replace(/\r/g, '\n')
    const lines = normalizedText.split('\n')
    if (lines.length > 0 && lines[lines.length - 1] === '') {
        lines.pop()
    }
    let grid: string[][] = lines.map((line) => line.split('\t'))
    if (grid.length === 0) return

    event.preventDefault()

    if (targetRowCount > 1 || targetColCount > 1) {
        const pasteRows = grid.length
        const pasteCols = Math.max(...grid.map((r) => r.length))

        if (pasteRows !== targetRowCount || pasteCols !== targetColCount) {
            const tiledGrid: string[][] = []
            for (let r = 0; r < targetRowCount; r++) {
                const row: string[] = []
                const srcRow = grid[r % pasteRows]
                for (let c = 0; c < targetColCount; c++) {
                    row.push(srcRow[c % pasteCols] ?? '')
                }
                tiledGrid.push(row)
            }
            grid = tiledGrid
        }
    }

    const snapshot: any = {
        inlineChanges: new Map(inlineChanges.value),
        inlineOriginals: new Map(inlineOriginals.value),
        restoredCells: [] as { rowIdx: number; colKey: string; oldVal: any }[],
    }

    cancelInlineEdit()

    for (let ri = 0; ri < grid.length; ri++) {
        const targetRowIdx = startRowIdx + ri
        if (targetRowIdx >= props.result.length) break
        const targetRow = props.result[targetRowIdx]

        for (let ci = 0; ci < grid[ri].length; ci++) {
            const targetColIdx = startColIdx + ci
            if (targetColIdx >= colKeys.length) break
            const colKey = colKeys[targetColIdx]
            if (colKey === 'col-idx' || props.tableKeys.includes(colKey)) continue
            if (isBinaryOrLobColumnType(colTypeOf(colKey))) continue

            const rawVal = grid[ri][ci] ?? ''
            // \N 视为 NULL（与表数据视图复制格式一致）
            const newVal: any = rawVal === '\\N' ? null : rawVal

            const changeKey = targetRowIdx + '::' + colKey
            const pending = inlineChanges.value.has(changeKey)
            const oldDisplayVal = targetRow[colKey]
            const origVal = pending ? inlineOriginals.value.get(changeKey) : oldDisplayVal
            snapshot.restoredCells.push({ rowIdx: targetRowIdx, colKey, oldVal: oldDisplayVal })

            if (isSameCellValue(origVal, newVal, colKey)) {
                if (pending) {
                    inlineChanges.value.delete(changeKey)
                    inlineOriginals.value.delete(changeKey)
                    targetRow[colKey] = origVal
                }
            } else {
                if (!pending) {
                    inlineOriginals.value.set(changeKey, oldDisplayVal)
                }
                inlineChanges.value.set(changeKey, newVal)
                targetRow[colKey] = newVal
            }
        }
    }

    pasteSnapshot2.value = snapshot
    activeCellRow2.value = -1
    activeCellCol2.value = ''
}

function onTableKeydown2(event: KeyboardEvent) {
    // 编辑态交给输入框自身处理（含撤销/重做）
    if (editingCellRow.value >= 0) return
    if ((event.ctrlKey || event.metaKey) && event.key === 'z') {
        if (pasteSnapshot2.value) {
            event.preventDefault()
            undoPaste2()
        }
    }
    if ((event.ctrlKey || event.metaKey) && event.key === 'c') {
        const sel = window.getSelection()
        if (sel && sel.toString().length > 0) return
        if (selectionBounds2.value) {
            event.preventDefault()
            copySelectedRange2()
        }
    }
}

function undoPaste2() {
    const snapshot = pasteSnapshot2.value
    if (!snapshot) return

    inlineChanges.value = new Map()
    snapshot.inlineChanges.forEach((v: any, k: string) => inlineChanges.value.set(k, v))
    inlineOriginals.value = new Map()
    if (snapshot.inlineOriginals) {
        snapshot.inlineOriginals.forEach((v: any, k: string) => inlineOriginals.value.set(k, v))
    }

    for (const cell of snapshot.restoredCells) {
        const { rowIdx, colKey, oldVal } = cell
        if (rowIdx < props.result.length) {
            props.result[rowIdx][colKey] = oldVal
        }
    }

    pasteSnapshot2.value = null
}

// ── 列宽拖拽 ──
let x1: number
let currentDraggingColumn: string | null = null
let originalWidth: number = 0
let dragLineElement: HTMLElement | null = null
let columnItemRef: any = null
let lastDragTime = 0

const dragStart = (e: DragEvent) => {
    x1 = e.clientX
    lastDragTime = 0
    dragLineElement = e.target as HTMLElement

    const headerBox = (e.target as HTMLElement).parentElement as HTMLElement
    if (headerBox && headerBox.classList.contains('header-box')) {
        const headerText = headerBox.querySelector('.header-text')
        if (headerText) {
            const colName = headerText.textContent?.trim()
            const columnItem = displayColumns.value.find((item: any) => item.dataKey === colName)
            if (columnItem) {
                currentDraggingColumn = columnItem.dataKey
                originalWidth = columnItem.width || 150
                columnItemRef = columnItem
                dragLineElement.style.opacity = '1'
                dragLineElement.style.backgroundColor = 'rgba(64, 158, 255, 0.3)'
            }
        }
    }

    e.dataTransfer!.effectAllowed = 'move'
    e.dataTransfer!.setData('text/plain', '')

    document.addEventListener('dragover', handleGlobalDragOver, { passive: false })
    document.addEventListener('dragend', handleGlobalDragEnd)
}

const handleGlobalDragOver = (e: DragEvent) => {
    if (!currentDraggingColumn || !columnItemRef) return
    e.preventDefault()

    const now = Date.now()
    if (now - lastDragTime < 8) return
    lastDragTime = now

    const deltaX = e.clientX - x1
    const newWidth = Math.max(50, originalWidth + deltaX)
    columnItemRef.width = newWidth
}

const handleGlobalDragEnd = () => {
    if (dragLineElement) {
        dragLineElement.style.opacity = '0'
        dragLineElement.style.backgroundColor = 'transparent'
        dragLineElement = null
    }
    currentDraggingColumn = null
    columnItemRef = null
    document.removeEventListener('dragover', handleGlobalDragOver)
    document.removeEventListener('dragend', handleGlobalDragEnd)
}

// ── 列构建 ──

function buildColumnDef(col: any): any {
    return {
        key: col.name,
        title: col.name,
        dataKey: col.name,
        comment: col.comment,
        dataType: col.type,
        width: col.width || 150,
        minWidth: 150,
        headerCellRenderer: ({ column }: { column: any }) => {
            return h(
                'div',
                {
                    class: 'header-box',
                    onDragenter: (e: any) => e.preventDefault(),
                    onMouseenter: (e: any) => {
                        const dragLine = e.target.querySelector('.drag-line')
                        if (dragLine) dragLine.style.opacity = '1'
                    },
                    onMouseleave: (e: any) => {
                        const dragLine = e.target.querySelector('.drag-line')
                        if (dragLine) dragLine.style.opacity = '0'
                    },
                },
                [
                    h(
                        'div',
                        {
                            class: 'header-text',
                            title: col.comment,
                        },
                        col.name
                    ),
                    h('div', {
                        class: 'drag-line',
                        draggable: true,
                        style: {
                            position: 'absolute',
                            right: '-4px',
                            top: 0,
                            bottom: 0,
                            width: '8px',
                            cursor: 'ew-resize',
                            backgroundColor: 'transparent',
                            borderRight: '1px solid #409eff',
                            zIndex: 999,
                            transform: 'translateZ(999px)',
                            opacity: 0,
                            transition: 'opacity 0.2s',
                        },
                        onDragstart: (e: any) => dragStart(e),
                        onDragend: () => handleGlobalDragEnd(),
                        onMouseenter: (e: any) => {
                            e.target.style.opacity = '1'
                        },
                        onMouseleave: (e: any) => {
                            e.target.style.opacity = '0'
                        },
                    }),
                ]
            )
        },
        cellRenderer: ({
            cellData,
            rowData: _rowData,
            column,
            rowIndex,
        }: {
            cellData: any
            rowData: any
            column: any
            rowIndex: number
        }) => {
            const colKey = column.dataKey as string
            const isEditing = isEditingCell(rowIndex, colKey)
            const isChanged = isCellChanged(rowIndex, colKey)
            const colType = col.type

            if (isEditing) {
                if (isDateOnlyType(colType)) {
                    return h('input', {
                        type: 'date',
                        value: editingCellValue.value ? String(editingCellValue.value).substring(0, 10) : '',
                        style: {
                            width: '100%',
                            height: '28px',
                            border: '1px solid #409eff',
                            borderRadius: '4px',
                            padding: '0 4px',
                            fontSize: '12px',
                            background: 'var(--bg-secondary)',
                            color: 'var(--text-primary)',
                            boxSizing: 'border-box',
                        },
                        onInput: (e: Event) => {
                            editingCellValue.value = (e.target as HTMLInputElement).value
                        },
                        onKeyup: (e: KeyboardEvent) => {
                            if (e.key === 'Enter') commitInlineEdit()
                            if (e.key === 'Escape') cancelInlineEdit()
                        },
                        onBlur: () => commitInlineEdit(),
                    })
                }
                if (isDateType(colType)) {
                    return h('input', {
                        type: 'datetime-local',
                        step: 1,
                        value: toDateTimeLocalInput(editingCellValue.value),
                        style: {
                            width: '100%',
                            height: '28px',
                            border: '1px solid #409eff',
                            borderRadius: '4px',
                            padding: '0 4px',
                            fontSize: '12px',
                            background: 'var(--bg-secondary)',
                            color: 'var(--text-primary)',
                            boxSizing: 'border-box',
                        },
                        onInput: (e: Event) => {
                            const v = (e.target as HTMLInputElement).value
                            editingCellValue.value = v.length === 16 ? v + ':00' : v
                        },
                        onKeyup: (e: KeyboardEvent) => {
                            if (e.key === 'Enter') commitInlineEdit()
                            if (e.key === 'Escape') cancelInlineEdit()
                        },
                        onPaste: (e: ClipboardEvent) => {
                            const text = e.clipboardData?.getData('text/plain')
                            if (!text) return
                            e.preventDefault()
                            e.stopPropagation()
                            const input = e.target as HTMLInputElement
                            const start = input.selectionStart ?? editingCellValue.value.length
                            const end = input.selectionEnd ?? start
                            const val = editingCellValue.value
                            const newVal = val.substring(0, start) + text + val.substring(end)
                            input.value = newVal
                            editingCellValue.value = newVal
                            const newPos = start + text.length
                            input.setSelectionRange(newPos, newPos)
                        },
                        onBlur: () => commitInlineEdit(),
                    })
                }
                return h('input', {
                    value: editingCellValue.value,
                    style: {
                        width: '100%',
                        height: '28px',
                        border: '1px solid #409eff',
                        borderRadius: '4px',
                        padding: '0 4px',
                        fontSize: '12px',
                        background: 'var(--bg-secondary)',
                        color: 'var(--text-primary)',
                        boxSizing: 'border-box',
                    },
                    onInput: (e: Event) => {
                        const target = e.target as HTMLInputElement
                        editingCellValue.value = target.value
                    },
                    onKeyup: (e: KeyboardEvent) => {
                        if (e.key === 'Enter') commitInlineEdit()
                        if (e.key === 'Escape') cancelInlineEdit()
                    },
                    onPaste: (e: ClipboardEvent) => {
                        const text = e.clipboardData?.getData('text/plain')
                        if (!text) return
                        e.preventDefault()
                        e.stopPropagation()
                        const input = e.target as HTMLInputElement
                        const start = input.selectionStart ?? editingCellValue.value.length
                        const end = input.selectionEnd ?? start
                        const val = editingCellValue.value
                        const newVal = val.substring(0, start) + text + val.substring(end)
                        input.value = newVal
                        editingCellValue.value = newVal
                        const newPos = start + text.length
                        input.setSelectionRange(newPos, newPos)
                    },
                    onBlur: () => commitInlineEdit(),
                })
            }

            const isNull = cellData === null || cellData === undefined
            const displayVal = isNull ? 'NULL' : String(cellData)
            const nullStyle = isNull
                ? { color: 'var(--text-tertiary, #bbb)', fontStyle: 'italic', fontSize: '0.85em' }
                : {}
            const changedStyle = isChanged
                ? {
                      backgroundColor: 'var(--bg-row-changed, #fff7e6)',
                      padding: '2px 4px',
                      borderRadius: '3px',
                      borderBottom: '1px dashed var(--warning-color, #faad14)',
                      cursor: 'pointer',
                  }
                : { cursor: 'pointer' }
            const isSelected = isCellInSelection2(rowIndex, colKey)
            const selectedStyle = isSelected ? { backgroundColor: '#68a6eb', outline: 'none' } : {}

            return h(
                'span',
                {
                    title: displayVal,
                    style: { ...changedStyle, ...nullStyle, ...selectedStyle },
                    onDblclick: (e: MouseEvent) => startInlineEdit(rowIndex, colKey, e),
                    onMousedown: (e: MouseEvent) => onCellMouseDown2(rowIndex, colKey, e),
                    onMousemove: () => onCellMouseMove2(rowIndex, colKey),
                    onMouseenter: () => onCellMouseEnter2(rowIndex, colKey),
                    onContextmenu: (e: MouseEvent) => openContextMenu(e, rowIndex),
                },
                displayVal
            )
        },
    }
}

function buildRowNumberColumn(): any {
    return {
        dataKey: 'col-idx',
        width: 60,
        fixed: true,
        cellRenderer: ({ cellData, rowIndex }: { cellData: any; rowIndex: number }) => {
            return h('div', {}, [
                h('div', { class: 'el-table-v2__cell-text', title: cellData }, cellData),
                h('div', { class: 'data-view', onClick: () => emit('openDataDetails', rowIndex) }),
            ])
        },
    }
}

function rebuildColumns() {
    if (props.rawColumns.length === 0) {
        displayColumns.value = []
        return
    }
    displayColumns.value = [
        buildRowNumberColumn(),
        ...props.rawColumns.map((col: any) => buildColumnDef(col)),
    ]
    clearRangeSelection2()
    nextTick(() => onResultScroll())
}

watch(
    () => props.rawColumns,
    () => {
        // 列元数据变化意味着结果集已切换（重新执行 / 切换批量页签），旧的行号键不再有效
        inlineChanges.value = new Map()
        inlineOriginals.value = new Map()
        pasteSnapshot2.value = null
        cancelInlineEdit()
        rebuildColumns()
    },
    { immediate: true }
)

watch([() => props.result, totalColumnWidth], () => {
    nextTick(() => onResultScroll())
})
</script>

<style scoped>
/* 结果面板：高度由父级 splitter 驱动，头部 28px 统一承载页签 / 行数 / 操作 */
.result-panel {
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-main);
}

.result-head {
    height: 28px;
    flex: 0 0 28px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 0 8px;
    background: var(--bg-toolbar);
    border-bottom: 1px solid var(--border-primary);
    box-sizing: border-box;
    min-width: 0;
    user-select: none;
}

.result-head-left {
    display: flex;
    align-items: center;
    min-width: 0;
    flex: 1;
    overflow: hidden;
}

.result-head-right {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
}

.result-title {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-variant-numeric: tabular-nums;
}

.error-summary {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    max-width: 100%;
    height: 22px;
    padding: 0 6px;
    border: none;
    border-radius: 4px;
    background: transparent;
    cursor: pointer;
    text-align: left;
}

.error-summary:hover {
    background: var(--bg-hover);
}

.error-icon {
    color: var(--danger-color, #f56c6c);
    flex-shrink: 0;
}

.error-summary-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--danger-color, #f56c6c);
}

.error-caret {
    color: var(--text-tertiary);
    flex-shrink: 0;
    transition: transform 0.12s ease;
}

.error-caret.is-open {
    transform: rotate(90deg);
}

.result-body {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
}

.result-grid-wrap {
    flex: 1;
    min-height: 0;
    overflow: hidden;
}

.error-collapsed-hint {
    padding: 18px 12px;
    text-align: center;
    font-size: 12px;
    color: var(--text-tertiary);
}

.head-btn {
    height: 22px !important;
    padding: 0 7px !important;
    font-size: 12px !important;
    border-radius: 4px;
    margin-left: 0 !important;
}

.head-export-btn {
    height: 22px !important;
    padding: 0 6px !important;
    font-size: 12px !important;
    border: none !important;
    border-radius: 4px !important;
    background: transparent !important;
    color: var(--text-secondary) !important;
    margin-left: 0 !important;
}

.head-export-btn:hover,
.head-export-btn:focus-visible {
    color: var(--accent-color) !important;
    background: var(--bg-hover) !important;
}

.head-export-btn.is-disabled,
.head-export-btn.is-disabled:hover {
    color: var(--text-tertiary) !important;
    background: transparent !important;
    opacity: 0.55;
}

.head-icon-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    padding: 0;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--text-tertiary);
    cursor: pointer;
}

.head-icon-btn:hover,
.head-icon-btn:focus-visible {
    color: var(--accent-color);
    background: var(--bg-hover);
}

.exec-time {
    margin-left: 8px;
    font-size: 11.5px;
    color: var(--success-color, #67c23a);
    font-weight: 500;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    font-family: 'JetBrains Mono', 'Fira Code', monospace;
}

.modify-toggle {
    display: flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
}

.modify-label {
    font-size: 12px;
    color: var(--text-secondary);
    user-select: none;
    white-space: nowrap;
}

.result-head-right .head-divider {
    margin: 0 2px;
    height: 12px;
}

.inline-edit-badge {
    font-size: 11.5px;
    color: var(--accent-color);
    font-weight: 500;
    white-space: nowrap;
    cursor: default;
}

/* 复制格式右键菜单 */
.grid-ctx-mask {
    position: fixed;
    inset: 0;
    z-index: 3000;
}

.grid-ctx-menu {
    position: fixed;
    z-index: 3001;
    min-width: 220px;
    padding: 4px 0;
    background: var(--bg-secondary, #fff);
    border: 1px solid var(--border-primary, #dcdfe6);
    border-radius: 4px;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
    font-size: 13px;
}

.grid-ctx-item {
    padding: 6px 14px;
    cursor: pointer;
    white-space: nowrap;
}

.grid-ctx-item:hover {
    background: var(--bg-toolbar, #f5f7fa);
}

.data-view {
    cursor: pointer;
}
</style>

<style>
/* ── Result Table (element-plus 全局覆盖) ── */
.el-table-v2__header-cell-text {
    user-select: text;
}

.el-table-v2__row-cell,
.el-table-v2__row-cell > span {
    user-select: text;
}

.el-table-v2__main {
    overflow: visible !important;
}

[data-theme='dark'] .el-scrollbar__thumb {
    background-color: rgba(121, 121, 121, 0.4) !important;
}

[data-theme='dark'] .el-scrollbar__thumb:hover {
    background-color: rgba(121, 121, 121, 0.6) !important;
}

.el-table-v2__row-cell {
    overflow: hidden !important;
}

.el-table-v2__row-cell > span {
    white-space: nowrap !important;
    overflow: hidden !important;
    text-overflow: ellipsis !important;
    display: block !important;
}

.el-table-v2__header-row,
.el-table-v2__header-wrapper {
    height: 28px !important;
}

/* 空状态占位图缩小，避免默认 160px 插图占用过多高度 */
.el-table-v2__empty {
    --el-empty-image-width: 72px;
    --el-empty-description-margin-top: 8px;
}

.el-table-v2__empty .el-empty {
    padding: 8px 0;
}

.header-box {
    position: relative;
    width: 100%;
    height: 100%;
    display: flex;
    align-items: center;
    box-sizing: border-box;
    overflow: visible;
}

.header-box .header-text {
    flex: 1;
    max-width: calc(100% - 12px);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    user-select: text;
    box-sizing: border-box;
    line-height: 28px;
    font-weight: 600;
    font-size: 13px;
    color: var(--text-secondary);
}

.header-box .drag-line {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    cursor: ew-resize;
    width: 12px;
    border-right: 2px solid transparent;
    z-index: 100;
    transition: all 0.15s;
    flex-shrink: 0;
    opacity: 0;
}

.header-box .drag-line:hover {
    opacity: 1;
    border-right-color: var(--accent-color);
    background: rgba(0, 122, 204, 0.08);
}

.el-table-v2__header-cell,
.el-table-v2__header-cell-content {
    overflow: visible !important;
    padding-right: 12px !important;
}

.el-table-v2__header,
.el-table-v2__header-wrapper,
.el-table-v2__header-row {
    overflow: visible !important;
}

.el-table-v2__row-cell > span {
    padding: 2px;
    border-radius: 3px;
}

.el-table-v2 {
    overflow: visible !important;
}

.el-drawer__header {
    margin-bottom: -20px;
}
</style>
