import { ref, computed, toValue, type Ref, type ComputedRef, type MaybeRef } from 'vue'
import { ElMessage, ElLoading } from 'element-plus'
import { cancelSql, execSQL, newRequestId, pageQuery } from '@/api/sql'
import { isCancel } from '@/api'
import { exportToCsv, exportToJson, exportToCsvMulti } from '@/utils/exportHelper'
import excel from '@/utils/excel'
import copyToClipboard from '@/utils/copy-to-clipboard'
import { buildWhereCondition, fmtVal, quoteId, stripBigNumberMarker } from '@/utils/sqlHelper'
import type { EditorView } from '@codemirror/view'

export interface UseSqlExecutionOptions {
    connId: MaybeRef<string>
    schema: MaybeRef<string>
    maxLine: Ref<string>
    getEditorView: () => EditorView | undefined
    canModify: Ref<boolean>
    effectiveDbType: ComputedRef<string>
}

// SQL 语句起始关键字（不区分大小写）
const SQL_STATEMENT_KEYWORDS = new Set([
    'SELECT', 'INSERT', 'UPDATE', 'DELETE', 'CREATE', 'ALTER', 'DROP',
    'TRUNCATE', 'GRANT', 'REVOKE', 'COMMIT', 'ROLLBACK', 'SAVEPOINT',
    'SET', 'SHOW', 'DESC', 'DESCRIBE', 'EXPLAIN', 'USE', 'WITH',
    'MERGE', 'CALL', 'EXEC', 'EXECUTE', 'PREPARE', 'DEALLOCATE',
    'LOCK', 'UNLOCK', 'OPTIMIZE', 'ANALYZE', 'CHECK', 'REFRESH',
    'REPLACE', 'COMMENT', 'HANDLER', 'LOAD', 'FLUSH', 'RESET', 'DO',
    'VALUES', 'START', 'RELEASE'
])

/**
 * SQL 执行相关状态与逻辑：
 * - 管理结果集、列定义（原始元数据）、批量结果、错误、执行耗时
 * - 提供 exec / execSmart / execBatch / execFile / stopExec 等方法
 * - 提供结果导出（xlsx / csv / json / insert / update）
 *
 * 注意：列的渲染（cellRenderer）和内联编辑由 SqlResultPanel 组件负责，
 * 本 composable 只维护原始列元数据（rawColumns）。
 */
export function useSqlExecution(options: UseSqlExecutionOptions) {
    const {
        connId,
        schema,
        maxLine,
        getEditorView,
        canModify,
        effectiveDbType,
    } = options

    // ── 响应式状态 ──
    const result = ref<any[]>([])
    /** 原始列元数据（{name, type, comment, width?}），不含渲染函数 */
    const rawColumns = ref<any[]>([])
    const tableKeys = ref<string[]>([])
    const canEdit = ref(false)
    const batchResults = ref<any[]>([])
    const sqlError = ref('')
    const executionTime = ref<number | null>(null)
    const exectingSql = ref(false)
    const isBatchMode = ref(false)
    const activeResultTab = ref('0')
    const currentSelectTable = ref('')

    let abortController: AbortController | null = null
    // 当前执行的 requestId：终止时用于通知服务端取消（释放数据库连接）
    let currentRequestId = ''
    // 结果集分页：「继续加载」与截断提示（缺陷 D7）
    const hasMoreResults = ref(false)
    const loadingMore = ref(false)
    let lastPageSql = ''
    let lastPageSchema = ''
    let lastPageConnId = ''

    // ── 计算属性 ──
    const batchDisplayTabs = computed(() => {
        if (!isBatchMode.value || batchResults.value.length === 0) return []
        const tabs: {
            name: string
            type: string
            modifyCount?: number
            queryNum?: number
            idx?: number
            item?: any
            hasError?: boolean
            hasRollback?: boolean
            allFailed?: boolean
        }[] = []
        const modifyItems = batchResults.value.filter((r: any) => r.type === 'modify')
        if (modifyItems.length > 0) {
            const hasError = modifyItems.some((r: any) => r.status === 'error')
            const hasRollback = modifyItems.some((r: any) => r.status === 'rolled_back')
            const allFailed = modifyItems.every((r: any) => r.status === 'error')
            tabs.push({
                name: 'modify-summary',
                type: 'modify-summary',
                modifyCount: modifyItems.length,
                hasError,
                hasRollback,
                allFailed,
            })
        }
        let queryNum = 0
        batchResults.value.forEach((item: any, idx: number) => {
            if (item.type === 'query') {
                queryNum++
                tabs.push({
                    name: String(idx),
                    type: 'query',
                    queryNum,
                    idx,
                    item,
                })
            }
        })
        return tabs
    })

    const canInlineEdit = computed(
        () => canModify.value && canEdit.value && tableKeys.value.length > 0
    )

    // ── 辅助方法 ──

    /**
     * 按分号拆分 SQL 语句，但忽略字符串字面量内的分号。
     * 支持 '' 两个连续引号转义及反斜杠转义，避免 'DP;已支付' 这类
     * 含分号的值把一条语句错误拆成两条。
     */
    function splitStatements(sql: string): string[] {
        const statements: string[] = []
        let current = ''
        let quote: string | null = null
        for (let i = 0; i < sql.length; i++) {
            const ch = sql[i]
            if (quote) {
                current += ch
                if (ch === '\\') {
                    if (i + 1 < sql.length) {
                        current += sql[i + 1]
                        i++
                    }
                } else if (ch === quote) {
                    // 两个连续引号是字符串内部的转义引号，字符串尚未结束
                    if (i + 1 < sql.length && sql[i + 1] === quote) {
                        current += sql[i + 1]
                        i++
                    } else {
                        quote = null
                    }
                }
            } else if (ch === "'" || ch === '"') {
                quote = ch
                current += ch
            } else if (ch === ';') {
                statements.push(current)
                current = ''
            } else {
                current += ch
            }
        }
        if (current.trim()) {
            statements.push(current)
        }
        return statements
    }

    function extractSqlStatements(sql: string): string[] {
        let cleanSql = sql.replace(/\/\*[\s\S]*?\*\//g, '')
        const lines = cleanSql.split('\n')
        const cleanedLines: string[] = []
        for (const line of lines) {
            const trimmed = line.trim()
            if (trimmed === '' || trimmed.startsWith('--') || trimmed.startsWith('//')) {
                continue
            }
            cleanedLines.push(line.trimEnd())
        }
        cleanSql = cleanedLines.join('\n').trim()
        return splitStatements(cleanSql)
            .map((s: string) => s.trim())
            .filter((s: string) => s.length > 0)
    }

    function extractEffectiveSql(sql: string) {
        let relSql = sql.trimStart()
        const sqlArr = relSql.split('\n')
        const nsql: string[] = []
        for (let i = 0; i < sqlArr.length; i++) {
            let row = sqlArr[i].trim()
            if (row === '' || row.startsWith('--') || row.startsWith('//') || row.startsWith('/*')) {
                continue
            }
            row = row.trimEnd()
            if (row.endsWith(';')) {
                nsql.push(row.substring(0, row.length - 1))
            } else {
                nsql.push(row)
            }
        }
        relSql = nsql.join('\n')
        relSql = relSql.trimEnd()
        if (relSql.endsWith(';')) {
            return relSql.substring(0, relSql.length - 1)
        }
        return relSql
    }

    function extractTableName(sqlExec: string) {
        let table = ''
        if (sqlExec.trim().startsWith('select ') || sqlExec.trim().startsWith('select\n')) {
            let fromIdx = sqlExec.toLowerCase().indexOf(' from ') + 6
            if (fromIdx === 5) {
                fromIdx = sqlExec.toLowerCase().indexOf('\nfrom\n') + 6
            }
            const tableNameArr: string[] = []
            for (let i = fromIdx; i < sqlExec.length; i++) {
                if (sqlExec.charAt(i) !== ' ' && sqlExec.charAt(i) !== '\n') {
                    tableNameArr.push(sqlExec.charAt(i))
                } else if (tableNameArr.length !== 0 && (sqlExec.charAt(i) === ' ' || sqlExec.charAt(i) === '\n')) {
                    break
                }
            }
            table = tableNameArr.join('')
        }
        return table
    }

    function checkSql(sql: string) {
        let hasInvalid = false
        const sqlArr = splitStatements(sql)
        for (let i = 0; i < sqlArr.length; i++) {
            const sqlLowerCase = sqlArr[i].toLowerCase().trimStart()
            if (
                !canModify.value &&
                (sqlLowerCase.startsWith('update ') ||
                    sqlLowerCase.startsWith('delete ') ||
                    sqlLowerCase.startsWith('alter ') ||
                    sqlLowerCase.startsWith('insert ') ||
                    sqlLowerCase.startsWith('drop ') ||
                    sqlLowerCase.startsWith('create ') ||
                    sqlLowerCase.startsWith('truncate '))
            ) {
                ElMessage.warning('当前模式不允许修改')
                hasInvalid = true
                break
            }
            if (
                (sqlLowerCase.startsWith('update ') || sqlLowerCase.startsWith('delete ')) &&
                !hasWhereClause(sqlLowerCase)
            ) {
                hasInvalid = true
                ElMessage.warning('请明确 where 条件')
                break
            }
        }
        return hasInvalid
    }

    /**
     * 去除字符串字面量、反引号标识符与注释，仅保留 SQL 结构用于关键字判断。
     */
    function stripSqlLiteralsAndComments(sql: string): string {
        let out = ''
        for (let i = 0; i < sql.length; i++) {
            const ch = sql[i]
            if (ch === "'" || ch === '"' || ch === '`') {
                const quote = ch
                out += ' '
                i++
                while (i < sql.length) {
                    if (quote !== '`' && sql[i] === '\\') {
                        i += 2
                        continue
                    }
                    if (sql[i] === quote) {
                        if (sql[i + 1] === quote) {
                            i += 2
                            continue
                        }
                        break
                    }
                    i++
                }
                continue
            }
            if ((ch === '-' && sql[i + 1] === '-') || ch === '#') {
                while (i < sql.length && sql[i] !== '\n') i++
                out += ' '
                continue
            }
            if (ch === '/' && sql[i + 1] === '*') {
                i += 2
                while (i < sql.length && !(sql[i] === '*' && sql[i + 1] === '/')) i++
                i++
                out += ' '
                continue
            }
            out += ch
        }
        return out
    }

    /**
     * 检测顶层是否存在 JOIN ... ON/USING 关联条件。
     * 子查询中的 JOIN 不计入，避免无条件全表 UPDATE/DELETE 借子查询绕过校验。
     */
    function hasTopLevelJoinCondition(sql: string): boolean {
        let depth = 0
        let sawJoin = false
        let word = ''
        let matched = false
        const handleWord = () => {
            if (!word) return
            if (depth === 0) {
                if (word === 'join') {
                    sawJoin = true
                } else if (sawJoin && (word === 'on' || word === 'using')) {
                    matched = true
                }
            }
            word = ''
        }
        for (let i = 0; i < sql.length && !matched; i++) {
            const ch = sql[i]
            if (/[a-z0-9_$]/.test(ch)) {
                word += ch
                continue
            }
            handleWord()
            if (ch === '(') {
                depth++
            } else if (ch === ')' && depth > 0) {
                depth--
            }
        }
        if (!matched) handleWord()
        return matched
    }

    /**
     * 检测 UPDATE/DELETE 是否有显式行限定条件：
     * - WHERE 子句
     * - 多表语法的顶层 JOIN ... ON/USING（如 UPDATE a JOIN b ON ... SET ...、
     *   DELETE a FROM a JOIN b ON ...），关联条件本身限定了受影响行
     */
    function hasWhereClause(sqlLowerCase: string): boolean {
        const cleaned = stripSqlLiteralsAndComments(sqlLowerCase)
        if (/(?:^|\s)where(?:\s|$)/m.test(cleaned)) {
            return true
        }
        return hasTopLevelJoinCondition(cleaned)
    }

    function formatDuration(ms: number): string {
        if (ms < 1000) return `${ms}ms`
        if (ms < 60000) return `${(ms / 1000).toFixed(2)}s`
        const minutes = Math.floor(ms / 60000)
        const seconds = Math.round((ms % 60000) / 1000)
        return `${minutes}m ${seconds}s`
    }

    function getSqlPreview(sql: string): string {
        if (!sql) return ''
        const firstLine = sql.split('\n')[0].trim()
        if (firstLine.length > 30) {
            return firstLine.substring(0, 30) + '...'
        }
        return firstLine
    }

    function statementKeywordAt(doc: string, pos: number): string | null {
        let end = pos
        while (end < doc.length && /[A-Za-z0-9_]/.test(doc[end])) {
            end++
        }
        if (end === pos) return null
        const keyword = doc.substring(pos, end).toUpperCase()
        return SQL_STATEMENT_KEYWORDS.has(keyword) ? keyword : null
    }

    /**
     * 判断行首关键字是否只是当前语句的续行子句（如 UPDATE ... SET、INSERT ... VALUES），
     * 避免按行首关键字切分时把一条语句截断。
     */
    function isClauseContinuation(keyword: string, currentStatementKeyword: string | null): boolean {
        if (!currentStatementKeyword) return false
        if (keyword === 'SET') {
            return (
                currentStatementKeyword === 'UPDATE' ||
                currentStatementKeyword === 'INSERT' ||
                currentStatementKeyword === 'REPLACE'
            )
        }
        if (keyword === 'VALUES') {
            return currentStatementKeyword === 'INSERT' || currentStatementKeyword === 'REPLACE'
        }
        return false
    }

    /** 获取光标所在位置的 SQL 语句（通过状态机扫描文档，正确处理字符串和注释） */
    function getCurrentStatement(): { text: string; from: number; to: number } | null {
        const view = getEditorView()
        if (!view) return null
        const doc = view.state.doc.toString()
        if (!doc) return null
        const cursorPos = view.state.selection.main.head

        let state: 'normal' | 'single' | 'double' | 'line' | 'block' = 'normal'
        const stmtStarts: number[] = []
        const semicolons: number[] = []
        let atLineStart = true
        let currentStmtKeyword: string | null = null

        for (let i = 0; i < doc.length; i++) {
            const ch = doc[i]
            const next = doc[i + 1]

            if (ch === '\n') {
                if (state === 'line') state = 'normal'
                atLineStart = true
                continue
            }

            if (state === 'normal') {
                if (atLineStart) {
                    if (ch === ' ' || ch === '\t' || ch === '\r') {
                        // 行首空白
                    } else {
                        const keyword = statementKeywordAt(doc, i)
                        if (keyword && !isClauseContinuation(keyword, currentStmtKeyword)) {
                            stmtStarts.push(i)
                            currentStmtKeyword = keyword
                        }
                        atLineStart = false
                    }
                }
                if (ch === ';') {
                    semicolons.push(i)
                    currentStmtKeyword = null
                }
                if (ch === "'") state = 'single'
                else if (ch === '"') state = 'double'
                else if (ch === '-' && next === '-') state = 'line'
                else if (ch === '/' && next === '/') state = 'line'
                else if (ch === '/' && next === '*') state = 'block'
            } else if (state === 'single') {
                if (ch === "'") {
                    if (next === "'") i++
                    else state = 'normal'
                }
            } else if (state === 'double') {
                if (ch === '"') {
                    if (next === '"') i++
                    else state = 'normal'
                }
            } else if (state === 'block') {
                if (ch === '*' && next === '/') {
                    state = 'normal'
                    i++
                }
            }
        }

        if (stmtStarts.length === 0) {
            const text = doc.trim()
            if (!text) return null
            return { text, from: 0, to: doc.length }
        }

        const ranges: { from: number; to: number }[] = []
        for (let i = 0; i < stmtStarts.length; i++) {
            const from = stmtStarts[i]
            let to = doc.length
            if (i + 1 < stmtStarts.length) {
                to = Math.min(to, stmtStarts[i + 1])
            }
            for (const sc of semicolons) {
                if (sc >= from) {
                    to = Math.min(to, sc + 1)
                    break
                }
            }
            ranges.push({ from, to })
        }

        for (const r of ranges) {
            if (cursorPos >= r.from && cursorPos < r.to) {
                const text = doc.substring(r.from, r.to).trim()
                if (text) return { text, from: r.from, to: r.to }
            }
        }

        if (cursorPos < ranges[0].from) {
            const r = ranges[0]
            const text = doc.substring(r.from, r.to).trim()
            if (text) return { text, from: r.from, to: r.to }
        }

        const last = ranges[ranges.length - 1]
        if (cursorPos >= last.to) {
            const text = doc.substring(last.from, last.to).trim()
            if (text) return { text, from: last.from, to: last.to }
        }

        for (const r of ranges) {
            if (r.from > cursorPos) {
                const text = doc.substring(r.from, r.to).trim()
                if (text) return { text, from: r.from, to: r.to }
            }
        }

        return null
    }

    function stripPrecisionMarkers(rows: any[]) {
        const columnTypes = new Map<string, string>(
            (rawColumns.value || []).map((c: any) => [c.name, c.type] as [string, string])
        )
        rows.forEach((row: any) => {
            Object.keys(row).forEach((k) => {
                row[k] = stripBigNumberMarker(row[k], columnTypes.get(k))
            })
        })
    }

    // ── 结果应用到 UI（仅设置原始数据，列渲染由组件处理） ──

    function applyResultToUI(data: any) {
        canEdit.value = data.canEdit || false
        tableKeys.value = data.keys || []
        rawColumns.value = data.columns || []
        result.value = data.data || []
        stripPrecisionMarkers(result.value)
        result.value.forEach((row: any, idx: number) => {
            row['col-idx'] = idx + 1
        })
    }

    function displayBatchResult(idx: number) {
        const item = batchResults.value[idx]
        if (!item) return

        if (item.status === 'error') {
            sqlError.value = item.error
            rawColumns.value = []
            result.value = []
            canEdit.value = false
            tableKeys.value = []
            return
        }

        sqlError.value = ''
        currentSelectTable.value = extractTableName(item.sql || '')
        applyResultToUI(item)
        if (item.status === 'rolled_back') {
            canEdit.value = false
        }
    }

    function displayModifySummary() {
        sqlError.value = ''
        currentSelectTable.value = ''
        const modifyItems = batchResults.value.filter((item: any) => item.type === 'modify')
        if (modifyItems.length === 0) return

        const summaryColumns: any[] = [
            { name: 'SQL', type: 'VARCHAR', comment: '', width: 300 },
            { name: '状态', type: 'VARCHAR', comment: '' },
            { name: '受影响行数', type: 'BIGINT', comment: '' },
            { name: '备注', type: 'VARCHAR', comment: '', width: 200 },
        ]

        const summaryData = modifyItems.map((item: any) => ({
            SQL: item.sql,
            状态: item.status === 'success' ? '成功' : item.status === 'rolled_back' ? '已回滚' : '失败',
            受影响行数: item.affected || 0,
            备注: item.error || (item.status === 'rolled_back' ? '事务回滚' : ''),
        }))

        canEdit.value = false
        tableKeys.value = []
        rawColumns.value = summaryColumns
        result.value = summaryData
        result.value.forEach((row: any, idx: number) => {
            row['col-idx'] = idx + 1
        })
    }

    function onBatchTabChange(tabName: string | number) {
        const name = String(tabName)
        if (name === 'modify-summary') {
            displayModifySummary()
            return
        }
        const idx = parseInt(name)
        if (!isNaN(idx)) {
            displayBatchResult(idx)
        }
    }

    // ── 执行方法 ──

    function exec(silent = false, overrideSql?: string) {
        const sqlExec = overrideSql ?? getSelection()?.toString()
        if (!sqlExec) {
            if (!silent) ElMessage({ message: '请先选择SQL', type: 'error' })
            return
        }

        const statements = extractSqlStatements(sqlExec)
        if (statements.length > 1) {
            execBatch(statements)
            return
        }

        const effiectiveSql = extractEffectiveSql(sqlExec)
        if (checkSql(effiectiveSql)) {
            return
        }
        // 记录分页上下文：语句自身带 LIMIT 时不再提供「继续加载」
        lastPageSql = effiectiveSql
        lastPageSchema = toValue(schema)
        lastPageConnId = toValue(connId)
        hasMoreResults.value = false
        currentSelectTable.value = extractTableName(sqlExec)
        isBatchMode.value = false
        batchResults.value = []
        exectingSql.value = true
        executionTime.value = null
        sqlError.value = ''
        const startTime = performance.now()
        abortController = new AbortController()
        currentRequestId = newRequestId()
        execSQL(
            {
                connId: toValue(connId),
                schema: toValue(schema),
                sql: effiectiveSql,
                maxLine: maxLine.value,
                tableName: currentSelectTable.value,
                requestId: currentRequestId,
            },
            abortController.signal
        )
            .then((resp) => {
                executionTime.value = Math.round(performance.now() - startTime)
                applyResultToUI(resp.data.data)
                // 行数达上限 → 视为可能被截断，允许继续加载（语句自带 LIMIT 时除外）
                const cap = Number(maxLine.value)
                const rowCount = Array.isArray(resp.data.data?.data) ? resp.data.data.data.length : 0
                hasMoreResults.value =
                    cap > 0 && rowCount >= cap && !/\blimit\b/i.test(effiectiveSql)
                exectingSql.value = false
                abortController = null
            })
            .catch((error) => {
                if (isCancel(error)) {
                    sqlError.value = '执行已终止'
                } else {
                    sqlError.value = error.message || '执行失败'
                }
                rawColumns.value = []
                result.value = []
                exectingSql.value = false
                abortController = null
            })
    }

    function execBatch(statements: string[]) {
        for (const stmt of statements) {
            if (checkSql(stmt)) {
                return
            }
        }

        isBatchMode.value = true
        exectingSql.value = true
        executionTime.value = null
        sqlError.value = ''
        batchResults.value = []
        activeResultTab.value = '0'
        rawColumns.value = []
        result.value = []

        const startTime = performance.now()
        const fullSql = statements.join(';')

        abortController = new AbortController()
        currentRequestId = newRequestId()
        execSQL({ connId: toValue(connId), schema: toValue(schema), sql: fullSql, maxLine: maxLine.value, batch: 'true', requestId: currentRequestId }, abortController.signal)
            .then((resp) => {
                executionTime.value = Math.round(performance.now() - startTime)
                batchResults.value = resp.data.data.results || []
                if (batchDisplayTabs.value.length > 0) {
                    const firstTab = batchDisplayTabs.value[0]
                    activeResultTab.value = firstTab.name
                    if (firstTab.type === 'modify-summary') {
                        displayModifySummary()
                    } else if (firstTab.idx !== undefined) {
                        displayBatchResult(firstTab.idx)
                    }
                }
                exectingSql.value = false
                abortController = null
            })
            .catch((error) => {
                if (isCancel(error)) {
                    sqlError.value = '执行已终止'
                } else {
                    sqlError.value = error.message || '执行失败'
                }
                rawColumns.value = []
                result.value = []
                exectingSql.value = false
                abortController = null
            })
    }

    function executeCurrentStatement() {
        if (exectingSql.value) return
        const stmt = getCurrentStatement()
        if (!stmt) {
            ElMessage({ message: '光标处未找到可执行的 SQL 语句', type: 'warning' })
            return
        }
        exec(false, stmt.text)
    }

    /** 统一执行入口：有选中内容时执行选中内容，否则执行光标所在语句 */
    function execSmart() {
        if (exectingSql.value) {
            stopExec()
            return
        }
        const view = getEditorView()
        if (view) {
            const { from, to } = view.state.selection.main
            if (from !== to) {
                exec(false, view.state.sliceDoc(from, to))
                return
            }
        }
        executeCurrentStatement()
    }

    /** 刷新结果：优先重跑上次执行的查询，避免光标移动后刷新成别的语句 */
    function refreshResult() {
        if (exectingSql.value) {
            stopExec()
            return
        }
        if (!isBatchMode.value && lastPageSql) {
            exec(false, lastPageSql)
            return
        }
        execSmart()
    }

    // loadMoreResults 结果集「继续加载」：按当前 offset 向 /query/page 拉取下一页并追加。
    async function loadMoreResults() {
        if (!hasMoreResults.value || loadingMore.value || !lastPageSql) return
        loadingMore.value = true
        try {
            const cap = Number(maxLine.value) > 0 ? Number(maxLine.value) : 200
            const resp = await pageQuery({
                connId: lastPageConnId,
                schema: lastPageSchema,
                sql: lastPageSql,
                offset: result.value.length,
                limit: cap,
            })
            const page = resp?.data?.data
            if (!page || page.canPage === false) {
                hasMoreResults.value = false
                if (!page) ElMessage({ message: '当前语句不支持分页加载', type: 'warning' })
                return
            }
            const names = (page.columns || []).map(c => c.name)
            const appended = (page.rows || []).map((rowArr: unknown[]) => {
                const obj: Record<string, any> = {}
                names.forEach((name, idx) => { obj[name] = rowArr[idx] ?? null })
                return obj
            })
            stripPrecisionMarkers(appended)
            result.value = [...result.value, ...appended]
            hasMoreResults.value = !!page.hasMore
            if (appended.length === 0) {
                ElMessage({ message: '已无更多数据', type: 'info' })
            }
        } catch (e: any) {
            hasMoreResults.value = false
            sqlError.value = e?.message || '加载更多失败'
        } finally {
            loadingMore.value = false
        }
    }

    function stopExec() {
        if (abortController) {
            abortController.abort()
            abortController = null
        }
        // 仅 abort 浏览器请求不足以让数据库停下：服务端同步取消，及时释放连接
        if (currentRequestId) {
            cancelSql(currentRequestId).catch(() => {})
            currentRequestId = ''
        }
        exectingSql.value = false
        sqlError.value = '执行已终止'
        rawColumns.value = []
        result.value = []
    }

    async function execFile(options: any) {
        const file = options.file
        const text = await file.text()

        if (!text.trim()) {
            ElMessage({ message: '文件中没有可执行的 SQL', type: 'warning' })
            return
        }

        ElMessage({ message: `正在执行文件: ${file.name}...`, type: 'info' })
        exectingSql.value = true
        executionTime.value = null
        sqlError.value = ''
        rawColumns.value = []
        result.value = []

        const startTime = performance.now()
        abortController = new AbortController()
        currentRequestId = newRequestId()
        execSQL(
            { connId: toValue(connId), schema: toValue(schema), sql: text, maxLine: maxLine.value, batch: 'true', isFile: 'true', requestId: currentRequestId },
            abortController.signal
        )
            .then((resp) => {
                executionTime.value = Math.round(performance.now() - startTime)
                const data = resp.data.data as any
                const results = data.results || []
                const errorItems = results.filter((r: any) => r.status === 'error')
                const successItems = results.filter((r: any) => r.status === 'success')
                const rolledBackItems = results.filter((r: any) => r.status === 'rolled_back')

                if (errorItems.length === 0) {
                    ElMessage({ message: `全部 ${successItems.length} 条执行成功`, type: 'success' })
                    const lastQuery = [...results].reverse().find((r: any) => r.type === 'query' && r.status === 'success')
                    if (lastQuery) {
                        applyResultToUI(lastQuery)
                    } else {
                        const lastModify = [...results]
                            .reverse()
                            .find((r: any) => r.type === 'modify' && r.status === 'success')
                        if (lastModify) {
                            applyResultToUI(lastModify)
                        }
                    }
                } else {
                    const firstError = errorItems[0]
                    const errorDetail =
                        errorItems.length === 1
                            ? firstError.error
                            : `第 ${results.indexOf(firstError) + 1} 条起，共 ${errorItems.length} 条失败。首条错误: ${firstError.error}`
                    sqlError.value = errorDetail
                    ElMessage({
                        message: `${successItems.length} 成功, ${errorItems.length} 失败${
                            rolledBackItems.length > 0 ? ', ' + rolledBackItems.length + ' 条已回滚' : ''
                        }`,
                        type: 'warning',
                        duration: 6000,
                    })
                }
                exectingSql.value = false
                abortController = null
            })
            .catch((error) => {
                if (isCancel(error)) {
                    sqlError.value = '执行已终止'
                } else {
                    sqlError.value = error.message || '文件执行失败'
                }
                exectingSql.value = false
                abortController = null
            })
    }

    // ── 导出 ──

    /** 收集批量执行中所有成功的查询结果集（编号与结果集 tab 的 queryNum 对齐） */
    function collectQueryResultSets() {
        const sets: {
            name: string
            columns: string[]
            comments: string[]
            rows: any[]
        }[] = []
        let queryNum = 0
        for (const item of batchResults.value) {
            if (item.type !== 'query') continue
            queryNum++
            if (item.status !== 'success') continue
            const columns: any[] = item.columns || []
            sets.push({
                name: `结果集${queryNum}`,
                columns: columns.map((c: any) => c.name),
                comments: columns.map((c: any) => c.comment),
                rows: item.data || [],
            })
        }
        return sets
    }

    /** 将多个结果集导出到同一个文件（xlsx 多 Sheet / csv 分节） */
    function exportAllResultSets(
        command: 'xlsx' | 'csv',
        sets: ReturnType<typeof collectQueryResultSets>
    ) {
        const filename = 'query_result'
        if (command === 'xlsx') {
            excel.exportSheetsToExcel(
                sets.map((s) => ({ name: s.name, key: s.columns, data: s.rows })),
                filename
            )
        } else {
            exportToCsvMulti(
                sets.map((s) => ({ name: s.name, columns: s.columns, rows: s.rows, comments: s.comments })),
                filename
            )
        }
        ElMessage({ message: '导出成功', type: 'success' })
    }

    function handleExportResult(command: string) {
        // 批量执行产生多个结果集时，xlsx / csv 合并导出为同一个文件
        if (command === 'xlsx' || command === 'csv') {
            const sets = isBatchMode.value ? collectQueryResultSets() : []
            if (sets.length > 1) {
                exportAllResultSets(command, sets)
                return
            }
        }

        if (result.value.length === 0) {
            ElMessage({ message: '请先执行查询', type: 'warning' })
            return
        }

        if (command === 'insert') {
            exportCurrentToSqlInsert()
        } else if (command === 'update') {
            exportCurrentToSqlUpdate()
        } else if (command === 'xlsx') {
            exportCurrentToXlsx()
        } else if (command === 'csv') {
            const cols = rawColumns.value.map((col: any) => col.name)
            exportToCsv(cols, result.value, currentSelectTable.value || 'query_result')
            ElMessage({ message: '已导出 CSV', type: 'success' })
        } else if (command === 'json') {
            exportToJson(result.value, currentSelectTable.value || 'query_result')
            ElMessage({ message: '已导出 JSON', type: 'success' })
        }
    }

    function exportCurrentToXlsx() {
        if (result.value.length === 0) {
            ElMessage({ message: '请先执行查询，在导出', type: 'warning' })
            return
        }

        const rowCount = result.value.length
        const loading = ElLoading.service({
            lock: true,
            text: `正在导出 ${rowCount} 行数据到 Excel...`,
            background: 'rgba(0, 0, 0, 0.7)',
        })

        setTimeout(() => {
            try {
                const header: any = {}
                const keys: any = []
                rawColumns.value.forEach((col: any) => {
                    keys.push(col.name)
                    header[col.name] = col.name
                })

                const obj = {
                    header,
                    title: '',
                    key: keys,
                    data: [...result.value].map((row) => {
                        const copy = { ...row }
                        delete copy['col-idx']
                        return copy
                    }),
                    filename: currentSelectTable.value,
                    autoWidth: false,
                }
                excel.exportJsonToExcel(obj)
            } finally {
                loading.close()
            }
        }, 50)
    }

    function exportCurrentToSqlInsert() {
        if (result.value.length === 0) {
            ElMessage({ message: '请先执行查询，在导出SQL', type: 'warning' })
            return
        }
        const sqlArr: string[] = []
        const columnArr: any[] = []
        let sql = `insert into ${currentSelectTable.value} (`
        for (let i = 0; i < rawColumns.value.length; i++) {
            columnArr.push(rawColumns.value[i].name)
        }
        for (let j = 0; j < result.value.length; j++) {
            const rowVal: string[] = []
            const valueArr: string[] = []
            for (let i = 0; i < rawColumns.value.length; i++) {
                const val = result.value[j][rawColumns.value[i].name]
                rowVal.push(fmtVal(val, effectiveDbType.value, rawColumns.value[i].type))
            }
            valueArr.push(rowVal.join(','))
            sqlArr.push(sql + columnArr.join(',') + ') values (' + valueArr.join(',') + ')')
        }

        copyToClipboard(
            sqlArr.length > 0 ? sqlArr.join(';\n') + ';' : '',
            () => ElMessage({ message: '已复制到粘贴板', type: 'success' }),
            () => ElMessage({ message: '导出失败', type: 'error' })
        )
    }

    function exportCurrentToSqlUpdate() {
        if (result.value.length === 0) {
            ElMessage({ message: '请先执行查询，在导出SQL', type: 'warning' })
            return
        }
        const sqlArr: string[] = []
        // 列类型用于生成 WHERE：MySQL JSON 列必须 CAST 成 JSON 才能参与比较
        const colTypes: Record<string, string> = {}
        rawColumns.value.forEach((c: any) => {
            colTypes[c.name] = c.type
        })
        let sql = `update ${currentSelectTable.value} set `
        for (let j = 0; j < result.value.length; j++) {
            const rowVal: string[] = []
            // 跳过第一个列（通常是主键，作为 where 条件）
            for (let i = 1; i < rawColumns.value.length; i++) {
                const column = rawColumns.value[i].name
                const val = result.value[j][column]
                rowVal.push(quoteId(column, effectiveDbType.value) + ' = ' + fmtVal(val, effectiveDbType.value, rawColumns.value[i].type))
            }

            const conditionVal: string[] = []
            for (let i = 0; i < tableKeys.value.length; i++) {
                conditionVal.push(
                    buildWhereCondition(tableKeys.value[i], result.value[j][tableKeys.value[i]], effectiveDbType.value, colTypes[tableKeys.value[i]])
                )
            }

            sqlArr.push(sql + rowVal.join(', ') + ' where ' + conditionVal.join(' and '))
        }

        copyToClipboard(
            sqlArr.length > 0 ? sqlArr.join(';\n') + ';' : '',
            () => ElMessage({ message: '已复制到粘贴板', type: 'success' }),
            () => ElMessage({ message: '导出失败', type: 'error' })
        )
    }

    // ── 内联编辑保存由 SqlResultPanel 组件处理 ──

    return {
        // state
        result,
        rawColumns,
        tableKeys,
        canEdit,
        batchResults,
        sqlError,
        executionTime,
        exectingSql,
        isBatchMode,
        activeResultTab,
        currentSelectTable,
        // computed
        batchDisplayTabs,
        canInlineEdit,
        // 分页
        hasMoreResults,
        loadingMore,
        loadMoreResults,
        // methods
        exec,
        execSmart,
        refreshResult,
        execBatch,
        executeCurrentStatement,
        stopExec,
        execFile,
        applyResultToUI,
        displayBatchResult,
        displayModifySummary,
        onBatchTabChange,
        handleExportResult,
        // helpers
        extractSqlStatements,
        extractEffectiveSql,
        extractTableName,
        checkSql,
        formatDuration,
        getSqlPreview,
    }
}
