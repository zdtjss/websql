<template>
    <div class="sql-editor-panel" :class="{ 'is-result-maximized': maximizeMode === 'result' }" @keyup.f9="execSmart" @keyup.ctrl.shift.f="formatSql">
        <div ref="splitHostRef" class="sql-split-host" @dblclick="onSplitHostDblClick">
            <el-splitter layout="vertical" @resize-end="onSplitResizeEnd">
                <el-splitter-panel :size="editorPaneSize" :min="editorMinSize" :resizable="maximizeMode === 'none'">
                    <div class="sql-split-pane">
                        <SqlEditorToolbar
                            v-show="maximizeMode !== 'result'"
                            :execting-sql="exectingSql"
                            v-model:max-line="maxLine"
                            :refreshing-schema="refreshingSchema"
                            @exec="execSmart"
                            @format="formatSql"
                            @optimize="toggleOptimizePanel"
                            @open-table-manager="openTableManager"
                            @show-history="historyPanelVisible = true"
                            @show-snippet="snippetVisible = true"
                            @exec-file="execFile"
                            @refresh-schema="refreshSchema"
                            @toggle-maximize="toggleEditorMaximize"
                        />
                        <div id="sqlArea" ref="sqlAreaRef" class="sql-area">
                            <div ref="codemirror" class="codemirror" :class="{ 'table-link-cursor': tableNameUnderCursor }"
                                @contextmenu.prevent="openEditorMenu"
                                @keyup="onKeyup" @keydown="onEditorKeydown" @mousemove="onEditorMousemove"
                                @click="onEditorClick"></div>
                            <el-tooltip :content="maximizeMode === 'editor' ? '恢复编辑器' : '最大化编辑器'" placement="bottom" :show-after="400">
                                <button
                                    type="button"
                                    class="editor-max-btn"
                                    :aria-label="maximizeMode === 'editor' ? '恢复编辑器' : '最大化编辑器'"
                                    @click="toggleEditorMaximize"
                                >
                                    <el-icon :size="13">
                                        <ScaleToOriginal v-if="maximizeMode === 'editor'" />
                                        <FullScreen v-else />
                                    </el-icon>
                                </button>
                            </el-tooltip>
                        </div>
                    </div>
                </el-splitter-panel>
                <el-splitter-panel :size="resultPaneSize" :min="resultMinSize" :resizable="maximizeMode === 'none'">
                    <div class="sql-split-pane">
                        <SqlResultPanel
                            :result="result"
                            :raw-columns="rawColumns"
                            :sql-error="sqlError"
                            :is-batch-mode="isBatchMode"
                            :batch-display-tabs="batchDisplayTabs"
                            :active-result-tab="activeResultTab"
                            :can-inline-edit="canInlineEdit"
                            v-model:can-modify="canModify"
                            :role-forbid-modify="roleForbidModify"
                            :can-edit="canEdit"
                            :table-keys="tableKeys"
                            :conn-id="connId"
                            :schema="schema"
                            :max-line="maxLine"
                            :current-select-table="currentSelectTable"
                            :effective-db-type="effectiveDbType"
                            :has-more="hasMoreResults"
                            :loading-more="loadingMore"
                            :execution-time="executionTime"
                            :maximized="maximizeMode === 'result'"
                            @update:active-result-tab="activeResultTab = $event"
                            @batch-tab-change="onBatchTabChange"
                            @open-data-details="openDataDetails"
                            @exec-refresh="refreshResult"
                            @load-more="loadMoreResults"
                            @export="handleExportResult"
                            @toggle-maximize="toggleResultMaximize"
                        />
                    </div>
                </el-splitter-panel>
            </el-splitter>
        </div>
    </div>

    <el-dialog v-model="exportDialogVisible" title="导表" width="60%" center :draggable="true" :destroyOnClose="true">
        <DBExport :connId="connId" :schema="schema" opt="insert" :canImport="canModify" :dbType="dbType" />
    </el-dialog>

    <SqlBackupDialog v-model="backupDataDrawerShow" :backup-data="backupData" @export="exportBackupData" />

    <SqlHistoryPanel v-model="historyPanelVisible" :conn-id="connId" :schema="schema"
        @apply-sql="applySqlFromHistory" @show-backup="showBackupData" />

    <el-dialog v-model="dataDetailsDialogVisible" :draggable="true" :title="currentSelectTable" width="1000px"
        class="data-details-dialog">
        <div class="dialog-scroll-body">
            <el-form :model="rowData" label-width="auto" style="margin-right: 10px;">
                <el-form-item v-for="col in rawColumns" :key="col.name" :label="col.name" :title="col.comment">
                    <div style="display: flex; align-items: flex-start; gap: 6px; width: 100%;">
                        <el-date-picker v-if="getDatePickerKind(col.type, effectiveDbType) === 'date'" v-model="rowData[col.name]" type="date"
                            value-format="YYYY-MM-DD" :placeholder="rowData[col.name] === null ? 'NULL' : ''"
                            style="flex: 1;" />
                        <el-date-picker v-else-if="getDatePickerKind(col.type, effectiveDbType) === 'datetime'" v-model="rowData[col.name]" type="datetime"
                            value-format="YYYY-MM-DD HH:mm:ss" :placeholder="rowData[col.name] === null ? 'NULL' : ''"
                            style="flex: 1;" />
                        <el-switch v-if="col.type === 'BIT'" v-model="rowData[col.name]" active-value="b'1'"
                            inactive-value="b'0'" />
                        <el-input v-if="isBinaryOrLobColumnType(col.type)" :model-value="rowData[col.name]" type="textarea" autosize
                            disabled placeholder="二进制/LOB 列不支持在此编辑，请使用 SQL 编辑器" style="flex: 1;" />
                        <el-input v-if="getDatePickerKind(col.type, effectiveDbType) === '' && col.type !== 'BIT' && !isBinaryOrLobColumnType(col.type)"
                            v-model="rowData[col.name]" type="textarea" autosize
                            :disabled="tableKeys.includes(col.name)"
                            :placeholder="rowData[col.name] === null ? 'NULL' : ''" style="flex: 1;" />
                        <el-button
                            v-if="getDatePickerKind(col.type, effectiveDbType) === '' && col.type !== 'BIT' && !isBinaryOrLobColumnType(col.type) && !tableKeys.includes(col.name)"
                            size="small"
                            :type="rowData[col.name] === null ? 'warning' : 'default'"
                            link
                            @click="rowData[col.name] = rowData[col.name] === null ? '' : null"
                            :title="rowData[col.name] === null ? '当前为 NULL，点击设为空字符串' : '点击设为 NULL'"
                        >∅</el-button>
                    </div>
                </el-form-item>
            </el-form>
        </div>
        <template #footer>
            <div class="dialog-footer">
                <el-button v-if="canModify && canEdit" type="primary" :loading="onDataSaving"
                    @click="saveData(rowData)">
                    保存
                </el-button>
                <el-button v-if="!(canModify && canEdit)" type="primary" @click="dataDetailsDialogVisible = false">
                    关闭
                </el-button>
            </div>
        </template>
    </el-dialog>

    <SqlSnippetManager v-model="snippetVisible" :current-sql="getEditorDoc()" :conn-id="connId" :schema="schema"
        :db-type="dbType" :schema-path="schemaPath" @apply="onApplySnippet" />

    <SQLOptimizePanel v-model:visible="optimizePanelVisible" :conn-id="connId" :schema="schema" :sql="optimizeSql"
        :db-type="dbType" />

    <!-- 编辑器右键菜单（计划 3.1：复制 / 格式化 / 执行选中 / EXPLAIN） -->
    <div v-if="editorMenu.visible" class="editor-ctx-mask" @click="closeEditorMenu"
        @contextmenu.prevent="closeEditorMenu"></div>
    <div v-if="editorMenu.visible" class="editor-ctx-menu"
        :style="{ left: editorMenu.x + 'px', top: editorMenu.y + 'px' }">
        <div class="editor-ctx-item" @click="menuCopy">复制选中</div>
        <div class="editor-ctx-item" @click="menuFormat">格式化</div>
        <div class="editor-ctx-item" @click="menuExec">执行选中 / 当前语句</div>
        <div class="editor-ctx-item" @click="menuExplain">执行 EXPLAIN</div>
    </div>
</template>

<script lang="ts" setup>
import { EditorView, keymap, lineNumbers, highlightActiveLineGutter } from '@codemirror/view'
import { oneDarkHighlightStyle } from '@codemirror/theme-one-dark'
import { EditorState, Compartment } from '@codemirror/state'
import { standardKeymap, insertTab, history, redo, undo } from '@codemirror/commands'
import { MySQL, PLSQL, StandardSQL, sql } from '@codemirror/lang-sql'
import { syntaxHighlighting, HighlightStyle } from '@codemirror/language'
import { autocompletion } from '@codemirror/autocomplete'
import { tags } from '@lezer/highlight'
import { ref, shallowRef, onMounted, onBeforeUnmount, watch, computed, nextTick } from 'vue'
import { useDbSchemaStore } from '@/stores/dbSchema'
import { ElMessage } from 'element-plus'
import { FullScreen, ScaleToOriginal } from '@element-plus/icons-vue'
import type { SqlLanguage } from 'sql-formatter'
import DBExport from './DBExport.vue'
import SqlSnippetManager from '@/components/sql-editor/SqlSnippetManager.vue'
import SQLOptimizePanel from '@/components/sql-editor/SQLOptimizePanel.vue'
import SqlEditorToolbar from './components/SqlEditorToolbar.vue'
import SqlResultPanel from './components/SqlResultPanel.vue'
import SqlBackupDialog from './components/SqlBackupDialog.vue'
import SqlHistoryPanel from './components/SqlHistoryPanel.vue'
import { canModifyData } from '@/api/auth'
import { showTree } from '@/api/conn'
import { execSQL, type SQLResult } from '@/api/sql'
import { useStorage } from '@/composables/useStorage'
import { buildWhereCondition, fmtVal, getDatePickerKind, getSqlDialect, isBinaryOrLobColumnType, quoteId } from '@/utils/sqlHelper'
import { isUnauthorizedError } from '@/utils/errorHandler'
import { useTheme } from '@/utils/useTheme'
import { useSqlExecution } from './composables/useSqlExecution'
import { useSqlFormat } from './composables/useSqlFormat'
import { useSqlHistory } from './composables/useSqlHistory'
import {
    sqlSplitRatio,
    setSqlSplitRatio,
    getLastGoodSplitRatio,
    resetSqlSplitRatio,
} from './composables/useSqlSplit'

const { currentTheme } = useTheme()
const dbSchemaProxy = useDbSchemaStore()
const storage = useStorage()

// ── 编辑器主题与高亮 ──
const lightEditorTheme = EditorView.theme({
    '&': { backgroundColor: '#ffffff', color: '#303133' },
    '&.cm-focused': { outline: 'none' },
    '.cm-gutters': { backgroundColor: '#fafbfc', color: '#909399', borderRight: '1px solid #ebeef5' },
    '.cm-activeLineGutter': { backgroundColor: '#ecf5ff' },
    '.cm-activeLine': { backgroundColor: '#f5f7fa33' },
    '.cm-cursor': { borderLeftColor: '#303133' },
    '.cm-selectionBackground': { backgroundColor: '#b3d8ff66' },
}, { dark: false })

const darkEditorTheme = EditorView.theme({
    '&': { backgroundColor: '#1e1e2e', color: '#cdd6f4' },
    '&.cm-focused': { outline: 'none' },
    '.cm-gutters': { backgroundColor: '#1e1e2e', color: '#6c7086', borderRight: '1px solid #313244' },
    '.cm-activeLineGutter': { backgroundColor: '#313147' },
    '.cm-activeLine': { backgroundColor: '#2a2a3d33' },
    '.cm-cursor': { borderLeftColor: '#cdd6f4' },
    '.cm-selectionBackground': { backgroundColor: '#45475a66' },
}, { dark: true })

const lightHighlightStyle = HighlightStyle.define([
    { tag: tags.keyword, color: '#0550ae', fontWeight: '600' },
    { tag: tags.string, color: '#0a3069' },
    { tag: tags.number, color: '#0550ae' },
    { tag: tags.comment, color: '#6e7781', fontStyle: 'italic' },
    { tag: tags.typeName, color: '#0550ae' },
    { tag: tags.operator, color: '#0550ae' },
    { tag: tags.bracket, color: '#0550ae' },
    { tag: tags.function(tags.variableName), color: '#8250df' },
    { tag: tags.variableName, color: '#0550ae' },
    { tag: tags.bool, color: '#0550ae' },
    { tag: tags.null, color: '#0550ae' },
])

function getEditorTheme() {
    return currentTheme.value === 'dark' ? darkEditorTheme : lightEditorTheme
}

const sqlCompartment = new Compartment()
const themeCompartment = new Compartment()
const highlightCompartment = new Compartment()

// SQL 方言定义仅随编辑器按需加载，避免 dbSchema store 在经典视图首屏被连带引入
function resolveSqlDialect(schema: string) {
    const kind = dbSchemaProxy.getDialectName(schema)
    if (kind === 'mysql') return MySQL
    if (kind === 'oracle') return PLSQL
    return StandardSQL
}

// ── Props / Emits ──
const props = defineProps<{
    tabId: string
    connId: string
    schema: string
    schemaPath: string
    tableName?: string
    dbType?: string
    connName?: string
}>()

const emit = defineEmits<{
    openTableManager: [payload: any]
    openDataBrowser: [payload: any]
    viewTableInfo: [payload: any]
}>()

const connIdRef = computed(() => props.connId)
const schemaRef = computed(() => props.schema)

// ── 主容器状态 ──
const editorView = shallowRef<EditorView>()
const sqlAreaRef: any = ref(null)
const codemirror = ref()
const maxLine = ref('200')
const canModify = ref(false)
const roleForbidModify = ref(false)
const refreshingSchema = ref(false)
const snippetVisible = ref(false)
const exportDialogVisible = ref(false)
const historyPanelVisible = ref(false)
const dataDetailsDialogVisible = ref(false)
const onDataSaving = ref(false)
const rowData: any = ref({})
let originRowData: any = {}
const ctrlHeld = ref(false)
const tableNameUnderCursor = ref('')
const lastMousePos = ref({ x: -1, y: -1 })

const effectiveDbType = computed(() => props.dbType || dbSchemaProxy.getDbType(props.schema) || '')

const tableList = computed(() => {
    try {
        return dbSchemaProxy.getTable(props.schema).map((t: any) => t.label)
    } catch {
        return []
    }
})

// ── 辅助函数（composable 依赖） ──
function getEditorView() {
    return editorView.value
}

function getSqlKey() {
    return 'go-web-sql-' + props.tabId
}

function getSqlLang(): SqlLanguage {
    return getSqlDialect(dbSchemaProxy.getDbType(props.schema) || '')
}

const getEditorDoc = (): string => {
    try {
        return (editorView.value as EditorView)?.state?.doc?.toString() || ''
    } catch {
        return ''
    }
}

// ── Composables ──
const {
    result, rawColumns, tableKeys, canEdit, sqlError, executionTime, exectingSql,
    isBatchMode, activeResultTab, currentSelectTable, batchDisplayTabs, canInlineEdit,
    hasMoreResults, loadingMore, loadMoreResults,
    exec, execSmart, refreshResult, execFile, onBatchTabChange, handleExportResult,
} = useSqlExecution({
    connId: connIdRef, schema: schemaRef, maxLine, getEditorView, canModify, effectiveDbType,
})

const { optimizePanelVisible, optimizeSql, formatSql, toggleOptimizePanel } = useSqlFormat({
    getEditorView, getSqlLang,
})

const { backupData, backupDataDrawerShow, showBackupData, exportBackupData } = useSqlHistory({
    connId: props.connId, schema: props.schema,
})

// ── 编辑器右键菜单（计划 3.1） ──
// 菜单项：复制选中 / 格式化 / 执行选中或当前语句 / 执行 EXPLAIN。
// 不依赖 CodeMirror 扩展，避免与自定义 keymap 和主题耦合。
const editorMenu = ref({ visible: false, x: 0, y: 0 })

function openEditorMenu(e: MouseEvent) {
    editorMenu.value = { visible: true, x: e.clientX, y: e.clientY }
}

function closeEditorMenu() {
    editorMenu.value.visible = false
}

/** 取编辑器当前选中文本（无选区时返回空串） */
function editorSelection(): string {
    const view = editorView.value
    if (!view) return ''
    const { from, to } = view.state.selection.main
    if (from === to) return ''
    return view.state.sliceDoc(from, to)
}

function menuCopy() {
    closeEditorMenu()
    const text = editorSelection() || getEditorDoc()
    if (!text) {
        ElMessage({ message: '编辑器没有可复制的内容', type: 'warning' })
        return
    }
    navigator.clipboard
        .writeText(text)
        .then(() => ElMessage({ message: '已复制', type: 'success' }))
        .catch(() => ElMessage({ message: '复制失败，请检查浏览器剪贴板权限', type: 'error' }))
}

function menuFormat() {
    closeEditorMenu()
    formatSql()
}

function menuExec() {
    closeEditorMenu()
    execSmart()
}

function menuExplain() {
    closeEditorMenu()
    const text = (editorSelection() || getEditorDoc()).trim()
    if (!text) {
        ElMessage({ message: '请先输入或选中 SQL', type: 'warning' })
        return
    }
    const db = String(effectiveDbType.value || '').toLowerCase()
    if (db === 'oracle') {
        // Oracle 的 EXPLAIN PLAN FOR 会写入 PLAN_TABLE，不适合一键执行
        ElMessage({ message: 'Oracle 请用工具栏「优化」面板查看执行计划', type: 'info' })
        return
    }
    const stmt = text.replace(/[;\s]+$/, '')
    exec(false, 'EXPLAIN ' + stmt)
}

// ── 编辑器实例管理 ──
function createEditor(editorContainer: any, doc: any) {
    if (editorView.value) {
        editorView.value.destroy()
    }
    if (editorContainer.value) {
        editorContainer.value.innerHTML = ''
    }
    const isDark = currentTheme.value === 'dark'
    const cleanKeymap = standardKeymap.filter(
        k => k.key !== 'Mod-z' && k.key !== 'Mod-Shift-z' && k.key !== 'Mod-y'
    )
    const extensions = [
        keymap.of([
            ...cleanKeymap,
            { key: 'Mod-z', run: undo, preventDefault: true },
            { key: 'Mod-y', run: redo, preventDefault: true },
            { key: 'Mod-Shift-z', run: redo, preventDefault: true },
            { key: 'Tab', run: insertTab, preventDefault: true },
        ]),
        sqlCompartment.of(sql({
            dialect: resolveSqlDialect(props.schema),
            schema: JSON.parse(JSON.stringify(dbSchemaProxy.getAll(props.schema) || {})),
        })),
        history(),
        lineNumbers(),
        highlightActiveLineGutter(),
        autocompletion(),
        EditorView.editable.of(true),
        themeCompartment.of(getEditorTheme()),
        highlightCompartment.of(syntaxHighlighting(isDark ? oneDarkHighlightStyle : lightHighlightStyle, { fallback: true })),
    ]
    editorView.value = new EditorView({
        state: EditorState.create({ doc, extensions }),
        parent: editorContainer.value,
    })
}

function reconfigureSql() {
    if (!editorView.value) return
    const schemaData = dbSchemaProxy.getAll(props.schema)
    const plainSchema = schemaData ? JSON.parse(JSON.stringify(schemaData)) : {}
    editorView.value.dispatch({
        effects: sqlCompartment.reconfigure(sql({
            dialect: resolveSqlDialect(props.schema),
            schema: plainSchema,
        }))
    })
}

function reconfigureTheme() {
    if (!editorView.value) return
    const isDark = currentTheme.value === 'dark'
    editorView.value.dispatch({
        effects: [
            themeCompartment.reconfigure(getEditorTheme()),
            highlightCompartment.reconfigure(syntaxHighlighting(isDark ? oneDarkHighlightStyle : lightHighlightStyle, { fallback: true })),
        ]
    })
}

function refreshSchema() {
    refreshingSchema.value = true
    const targetConnId = props.connId
    const targetSchema = props.schema
    showTree({ connId: targetConnId, key: targetSchema, type: 'schema', level: 2, schema: targetSchema })
        .then((resp) => {
            if (resp.data.data) {
                dbSchemaProxy.addTable(targetSchema, effectiveDbType.value, resp.data.data, targetConnId)
            }
            ElMessage({ message: '补全信息已刷新', type: 'success' })
        })
        .catch((err) => {
            console.error('[SQLEditor] refreshSchema failed:', err)
            if (!isUnauthorizedError(err)) ElMessage({ message: '刷新失败', type: 'error' })
        })
        .finally(() => {
            refreshingSchema.value = false
        })
}

// ── 编辑器交互 ──
let saveTimer: ReturnType<typeof setTimeout> | null = null

function onKeyup(e: KeyboardEvent) {
    onEditorKeyup(e)
    if (saveTimer) clearTimeout(saveTimer)
    saveTimer = setTimeout(() => {
        try {
            storage.setItem(getSqlKey(), getEditorDoc())
        } catch {
            // localStorage may be full
        }
    }, 1000)
}

function onEditorKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault()
        return
    }
    if (e.key === 'Control' || e.key === 'Meta') {
        ctrlHeld.value = true
        detectTableAtMouse()
    }
}

function onEditorKeyup(e: KeyboardEvent) {
    if (e.key === 'Control' || e.key === 'Meta') {
        ctrlHeld.value = false
        tableNameUnderCursor.value = ''
    }
}

function onGlobalKeyup(e: KeyboardEvent) {
    if (e.key === 'Control' || e.key === 'Meta') {
        ctrlHeld.value = false
        tableNameUnderCursor.value = ''
    }
}

function onGlobalKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape') return
    if (maximizeMode.value === 'none') return
    // 存在打开中的弹窗/抽屉时，ESC 交给弹层自己关闭
    const hasVisibleOverlay = Array.from(document.querySelectorAll<HTMLElement>('.el-overlay'))
        .some(el => el.style.display !== 'none')
    if (hasVisibleOverlay) return
    maximizeMode.value = 'none'
    nextTick(() => editorView.value?.requestMeasure())
}

function extractTablesFromSql(sql: string): string[] {
    const tables: string[] = []
    const normalized = sql.replace(/--.*$/gm, '').replace(/\/\*[\s\S]*?\*\//g, '')
    const pattern = /(?:^|\s)(?:from|join|inner\s+join|left\s+(?:outer\s+)?join|right\s+(?:outer\s+)?join|full\s+(?:outer\s+)?join|cross\s+join)\s+([a-zA-Z_][a-zA-Z0-9_$#]*)/gi
    let match: RegExpExecArray | null
    while ((match = pattern.exec(normalized)) !== null) {
        tables.push(match[1])
    }
    return tables
}

function detectTableAtPosition(clientX: number, clientY: number) {
    if (!editorView.value) return
    const pos = editorView.value.posAtCoords({ x: clientX, y: clientY })
    if (pos === null) {
        tableNameUnderCursor.value = ''
        return
    }
    const word = editorView.value.state.wordAt(pos)
    if (!word) {
        tableNameUnderCursor.value = ''
        return
    }
    const state = editorView.value.state
    let from = word.from
    let to = word.to
    const doc = state.doc
    while (from > 0 && /[a-zA-Z0-9_$#]/.test(doc.sliceString(from - 1, from))) from--
    while (to < doc.length && /[a-zA-Z0-9_$#]/.test(doc.sliceString(to, to + 1))) to++
    const wordText = state.sliceDoc(from, to)
    if (tableList.value.some((t: string) => t.toLowerCase() === wordText.toLowerCase())) {
        tableNameUnderCursor.value = wordText
    } else {
        const sqlTables = extractTablesFromSql(state.doc.toString())
        if (sqlTables.some(t => t.toLowerCase() === wordText.toLowerCase())) {
            tableNameUnderCursor.value = wordText
        } else {
            tableNameUnderCursor.value = ''
        }
    }
}

function detectTableAtMouse() {
    if (lastMousePos.value.x < 0) return
    detectTableAtPosition(lastMousePos.value.x, lastMousePos.value.y)
}

function onEditorMousemove(e: MouseEvent) {
    lastMousePos.value = { x: e.clientX, y: e.clientY }
    if (!ctrlHeld.value) {
        if (tableNameUnderCursor.value) tableNameUnderCursor.value = ''
        return
    }
    detectTableAtPosition(e.clientX, e.clientY)
}

function onEditorClick(e: MouseEvent) {
    if (!ctrlHeld.value || !tableNameUnderCursor.value) return
    e.preventDefault()
    e.stopPropagation()
    const tableName = tableNameUnderCursor.value
    tableNameUnderCursor.value = ''
    ctrlHeld.value = false
    emit('openDataBrowser', { connId: props.connId, schema: props.schema, tableName, dbType: props.dbType })
}

// ── 数据详情弹窗 ──
function openDataDetails(rowIndex: number) {
    dataDetailsDialogVisible.value = true
    rowData.value = result.value[rowIndex]
    originRowData = JSON.parse(JSON.stringify(result.value[rowIndex]))
}

function saveData(rowData: any) {
    const changedKeys = Object.keys(originRowData).filter((key) => originRowData[key] != rowData[key])
    if (changedKeys.length === 0 && canEdit.value) {
        ElMessage({ message: '数据未修改', type: 'warning' })
        return
    }
    // 列类型用于生成 SET/WHERE：Oracle 日期字面量与 MySQL JSON 比较都依赖列类型
    const columnTypes: Record<string, string> = {}
    rawColumns.value.forEach((c: any) => {
        columnTypes[c.name] = c.type
    })
    const updateColumnSets = changedKeys.map((key) => quoteId(key, effectiveDbType.value) + ' = ' + fmtVal(rowData[key], effectiveDbType.value, columnTypes[key]))
    const allWhereCols = [...tableKeys.value, ...changedKeys.filter((k: string) => !tableKeys.value.includes(k))]
    const whereColumns = allWhereCols.map((key: string) => buildWhereCondition(key, originRowData[key], effectiveDbType.value, columnTypes[key]))
    let effiectiveSql = 'update ' + currentSelectTable.value + ' set '
    effiectiveSql += updateColumnSets.join(', ') + ' where '
    effiectiveSql += whereColumns.join(' and ')
    onDataSaving.value = true
    execSQL({ connId: props.connId, schema: props.schema, sql: effiectiveSql, maxLine: maxLine.value, tableName: currentSelectTable.value })
        .then((resp) => {
            onDataSaving.value = false
            const sqlResult = resp.data.data as SQLResult
            if (!sqlResult.msg) {
                dataDetailsDialogVisible.value = false
            }
            const respConlumn = sqlResult.columns![0].name
            const respData = (sqlResult.data as Record<string, unknown>[])[0]
            ElMessage({ message: sqlResult.msg ? '操作失败，请检查 SQL 语句' : '修改了 ' + respData[respConlumn] + ' 条数据', type: sqlResult.msg ? 'error' : 'success' })
        }).catch((error) => {
            console.error(error)
        })
}

// ── Snippet / History ──
function applySqlFromHistory(sql: string) {
    if (!sql) return
    const editorState = editorView.value?.state as EditorState
    if (editorState) {
        const doc = editorState.doc.toString()
        editorView.value?.dispatch({
            changes: { from: doc.length, insert: '\n' + sql }
        })
    }
    historyPanelVisible.value = false
    ElMessage({ message: '已填入编辑器', type: 'success' })
}

function onApplySnippet(sql: string) {
    if (!sql) return
    const editorState = editorView.value?.state as EditorState
    if (editorState) {
        const doc = editorState.doc.toString()
        editorView.value?.dispatch({
            changes: { from: doc.length, insert: '\n' + sql }
        })
    }
    ElMessage({ message: '已填入编辑器', type: 'success' })
}

// ── 分栏布局 / 最大化 / 自动恢复结果区 ──
const COLLAPSED_HEIGHT = 28

const maximizeMode = ref<'none' | 'editor' | 'result'>('none')
const splitHostRef = ref<HTMLElement | null>(null)
const splitContainerHeight = ref(0)

const splitRatio = sqlSplitRatio

const editorPaneSize = computed(() => {
    if (maximizeMode.value === 'editor') {
        return splitContainerHeight.value > 0
            ? `${Math.max(splitContainerHeight.value - COLLAPSED_HEIGHT, 60)}px`
            : '100%'
    }
    if (maximizeMode.value === 'result') return '0px'
    return `${(splitRatio.value * 100).toFixed(2)}%`
})

const resultPaneSize = computed(() => {
    if (maximizeMode.value === 'editor') return `${COLLAPSED_HEIGHT}px`
    if (maximizeMode.value === 'result') return '100%'
    return `${((1 - splitRatio.value) * 100).toFixed(2)}%`
})

const editorMinSize = computed(() => (maximizeMode.value === 'none' ? 80 : 0))
const resultMinSize = computed(() => (maximizeMode.value === 'none' ? 60 : 0))

function onSplitResizeEnd(_index: number, sizes: number[]) {
    if (maximizeMode.value !== 'none') return
    const total = (sizes[0] || 0) + (sizes[1] || 0)
    if (total <= 0) return
    setSqlSplitRatio(sizes[0] / total)
}

function onSplitHostDblClick(e: MouseEvent) {
    const target = e.target as HTMLElement | null
    if (!target?.closest('.el-splitter-bar')) return
    resetSplit()
}

function resetSplit() {
    maximizeMode.value = 'none'
    resetSqlSplitRatio()
}

function toggleEditorMaximize() {
    maximizeMode.value = maximizeMode.value === 'editor' ? 'none' : 'editor'
    nextTick(() => editorView.value?.requestMeasure())
}

function toggleResultMaximize() {
    maximizeMode.value = maximizeMode.value === 'result' ? 'none' : 'result'
    nextTick(() => editorView.value?.requestMeasure())
}

/** 结果区折叠 / 过低时，执行成功返回行自动恢复到上次非零比例 */
function restoreResultAreaIfNeeded() {
    const resultTooSmall = 1 - splitRatio.value < 0.15 || splitRatio.value > 0.85
    if (maximizeMode.value !== 'editor' && !resultTooSmall) return
    maximizeMode.value = 'none'
    setSqlSplitRatio(getLastGoodSplitRatio())
    nextTick(() => editorView.value?.requestMeasure())
}

watch(result, (rows) => {
    if (Array.isArray(rows) && rows.length > 0) {
        restoreResultAreaIfNeeded()
    }
})

function openTableManager() {
    emit('openTableManager', {
        connId: props.connId,
        connName: props.connName || '',
        schema: props.schema,
        dbType: props.dbType || '',
        schemaPath: props.schemaPath,
    })
}

// ── 对外方法（供父级填充 SQL / 聚焦编辑器） ──
function setContent(sql: string) {
    const view = editorView.value
    if (!view) return
    view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: sql },
    })
    view.focus()
    try {
        storage.setItem(getSqlKey(), sql)
    } catch {
        // ignore
    }
}

function focusEditor() {
    editorView.value?.focus()
}

defineExpose({
    getContent: getEditorDoc,
    setContent,
    focus: focusEditor,
})

let splitObserver: ResizeObserver | null = null
let editorObserver: ResizeObserver | null = null

// ── 生命周期 ──
onMounted(() => {
    window.addEventListener('keyup', onGlobalKeyup)
    window.addEventListener('keydown', onGlobalKeydown)
    dbSchemaProxy.registLsn((changedSchema: any) => {
        if (changedSchema === props.schema) {
            reconfigureSql()
        }
    })
    const doc = localStorage.getItem(getSqlKey()) || '\n\n\n\n\n'
    createEditor(codemirror, doc)
    editorView.value?.focus()
    const schemaPathLower = String(props.schemaPath || '').toLowerCase()
    const schemaCanModify = schemaPathLower.indexOf('_test') != -1 || schemaPathLower.indexOf('_uat') != -1 || schemaPathLower.indexOf('_dev') != -1 || schemaPathLower.indexOf('_read') != -1
    canModifyData().then(resp => {
        const allowed = resp.data.data?.allowed !== false
        if (!allowed) {
            roleForbidModify.value = true
            canModify.value = false
        } else {
            canModify.value = schemaCanModify
        }
    }).catch(() => {
        canModify.value = schemaCanModify
    })

    if (typeof ResizeObserver !== 'undefined') {
        if (splitHostRef.value) {
            splitContainerHeight.value = Math.round(splitHostRef.value.getBoundingClientRect().height)
            splitObserver = new ResizeObserver((entries) => {
                const h = entries[0]?.contentRect?.height || 0
                splitContainerHeight.value = Math.round(h)
                editorView.value?.requestMeasure()
            })
            splitObserver.observe(splitHostRef.value)
        }
        if (sqlAreaRef.value) {
            editorObserver = new ResizeObserver(() => {
                editorView.value?.requestMeasure()
            })
            editorObserver.observe(sqlAreaRef.value)
        }
    }
})

onBeforeUnmount(() => {
    window.removeEventListener('keyup', onGlobalKeyup)
    window.removeEventListener('keydown', onGlobalKeydown)
    if (saveTimer) {
        clearTimeout(saveTimer)
        saveTimer = null
    }
    splitObserver?.disconnect()
    splitObserver = null
    editorObserver?.disconnect()
    editorObserver = null
    editorView.value?.destroy()
    editorView.value = undefined
})

watch(currentTheme, () => {
    reconfigureTheme()
})

watch(canModify, (can) => {
    if (roleForbidModify.value && can) {
        canModify.value = false
        ElMessage({ message: '当前角色禁止修改数据，请联系管理员开通', type: 'warning' })
        return
    }
    const schemaPathLower = String(props.schemaPath || '').toLowerCase()
    if (can && !(schemaPathLower.indexOf('_test') != -1 || schemaPathLower.indexOf('_uat') != -1 || schemaPathLower.indexOf('_dev') != -1 || schemaPathLower.indexOf('_read') != -1)) {
        ElMessage({ message: '当前可能为生产库，请谨慎修改。', type: 'error' })
    }
})
</script>

<style lang="css" scoped>
.sql-editor-panel {
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
}

.sql-split-host {
    flex: 1;
    min-height: 0;
    width: 100%;
    overflow: hidden;
}

/* 结果区最大化时隐藏分栏拖拽条，结果区占满整个面板 */
.sql-editor-panel.is-result-maximized .el-splitter-bar {
    display: none;
}

.sql-split-pane {
    height: 100%;
    min-height: 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
}

.sql-area {
    position: relative;
    flex: 1;
    min-height: 0;
    padding: 0;
    overflow: hidden;
}

.editor-max-btn {
    position: absolute;
    top: 6px;
    right: 10px;
    z-index: 5;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    padding: 0;
    border: 1px solid var(--border-primary);
    border-radius: 5px;
    background: var(--bg-primary);
    color: var(--text-tertiary);
    cursor: pointer;
    opacity: 0.75;
    transition: opacity 0.12s ease, color 0.12s ease, border-color 0.12s ease;
}

.editor-max-btn:hover,
.editor-max-btn:focus-visible {
    opacity: 1;
    color: var(--accent-color);
    border-color: var(--accent-color);
}

/* CodeMirror 的 DOM 由 JS 动态创建，不带 scoped 属性，需用 :deep 命中 */
.codemirror :deep(.cm-editor) {
    height: 100%;
    width: 100%;
    font-size: 15px;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
}

.codemirror :deep(.cm-editor .cm-content) {
    padding: 2px 0;
}

.codemirror {
    height: 100%;
    min-height: 0;
}

/* 编辑器右键菜单 */
.editor-ctx-mask {
    position: fixed;
    inset: 0;
    z-index: 3000;
}

.editor-ctx-menu {
    position: fixed;
    z-index: 3001;
    min-width: 190px;
    padding: 4px 0;
    background: var(--bg-secondary, #fff);
    border: 1px solid var(--border-primary, #dcdfe6);
    border-radius: 4px;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
    font-size: 13px;
}

.editor-ctx-item {
    padding: 6px 14px;
    cursor: pointer;
    white-space: nowrap;
}

.editor-ctx-item:hover {
    background: var(--bg-toolbar, #f5f7fa);
}

.table-link-cursor :deep(.cm-editor) {
    cursor: pointer;
}

/* ── Data Details Dialog ── */
.el-dialog .el-form-item {
    margin-bottom: 12px;
}

.data-details-dialog {
    height: 750px !important;
}

.data-details-dialog .el-dialog__body {
    height: calc(100% - 140px);
    overflow-y: auto;
}

.data-details-dialog .dialog-scroll-body {
    min-height: 100%;
}

.el-drawer__header {
    margin-bottom: -20px;
}
</style>
