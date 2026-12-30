import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import http from '@/api/index'
import { useDbSchemaStore } from '@/stores/dbSchema'
import { buildCountSQL, buildSelectSQL, getDatePickerKind, isBinaryOrLobColumnType, quoteId, stripBigNumberMarker } from '@/utils/sqlHelper.ts'
import type { Ref } from 'vue'

export interface DataColumn {
  name: string
  comment: string
  type: string
}

export interface DataQueryParams {
  connId: () => string | undefined
  schema: () => string | undefined
  tableName: () => string | undefined
  dbType: () => string | undefined
  schemaPath: () => string | undefined
}

/**
 * Encapsulates all data-query business logic for the DataBrowser:
 * - DB type resolution
 * - Pagination state
 * - Loading rows / total count
 * - Sorting
 * - Filter expression + per-column filter conditions
 * - Primary key inference / row key generation
 *
 * The composable owns the canonical `rows`, `dataColumns`, `pkColumns`,
 * `filterExpr`, `sortColumn`, `sortOrder` and pagination refs. Other
 * components (inline edit, range selection, export) consume these refs
 * and may mutate `rows` in place (e.g. for inline edits / new rows).
 */
export function useDataQuery(params: DataQueryParams) {
  const dbSchemaProxy = useDbSchemaStore()
  const resolvedDbType = ref('')
  const effectiveDbType = computed(
    () =>
      params.dbType() ||
      dbSchemaProxy.getDbType(params.schema() || '') ||
      resolvedDbType.value ||
      '',
  )

  const loading = ref(false)
  const currentPage = ref(1)
  const pageSize = ref(20)
  const total = ref(0)
  const dataColumns: Ref<DataColumn[]> = ref([])
  const rows: Ref<Record<string, any>[]> = ref([])

  // Filter & sort state
  const filterExpr = ref('')
  const sortColumn = ref('')
  const sortOrder = ref<'ascending' | 'descending' | null>(null)

  // Primary key columns (inferred from query result keys or fallback to first column)
  const pkColumns: Ref<string[]> = ref([])

  // Per-column filter conditions: { [colName]: { operator, value } }
  const columnFilterConditions = ref<Record<string, { operator: string; value: string }>>({})

  async function resolveDbType() {
    if (params.dbType() || dbSchemaProxy.getDbType(params.schema() || '')) return
    try {
      // 用 /listUserConn（仅返回本人有权限的连接）而不是管理员专属的 /listConn2，
      // 否则普通用户每次打开数据页签都会收到 403「无权访问」。
      const resp = await http.get('/listUserConn', { skipGlobalError: true })
      const connList = resp.data?.data || []
      const conn = connList.find(
        (c: any) => String(c.connId) === String(params.connId()),
      )
      if (conn && conn.dbType) {
        resolvedDbType.value = conn.dbType
      }
    } catch {
      /* ignore */
    }
  }

  function getRowKey(row: Record<string, any>): string {
    if (row._rowUid) return '_new_' + row._rowUid
    if (pkColumns.value.length > 0) {
      // 用 JSON 序列化主键值，避免值里含分隔符导致不同行撞键
      return JSON.stringify(pkColumns.value.map((k) => row[k] ?? null))
    }
    if (row._rowKey) return row._rowKey
    return JSON.stringify(row)
  }

  function isDateColumn(colName: string): boolean {
    const col = dataColumns.value.find((c) => c.name === colName)
    if (!col) return false
    // 带时区的 TIMESTAMP 用文本编辑，避免选择器丢掉时区偏移
    return getDatePickerKind(col.type, effectiveDbType.value) !== ''
  }

  function isDateOnlyColumn(colName: string): boolean {
    const col = dataColumns.value.find((c) => c.name === colName)
    return !!col && getDatePickerKind(col.type, effectiveDbType.value) === 'date'
  }

  function isBinaryColumn(colName: string): boolean {
    const col = dataColumns.value.find((c) => c.name === colName)
    return isBinaryOrLobColumnType(col?.type)
  }

  async function fetchTotal() {
    const sql = buildCountSQL(
      params.tableName() || '',
      effectiveDbType.value,
      filterExpr.value.trim() || undefined,
    )
    const urlParams = new URLSearchParams()
    urlParams.append('connId', params.connId() || '')
    urlParams.append('schema', params.schema() || '')
    urlParams.append('tableName', params.tableName() || '')
    urlParams.append('sql', sql)
    urlParams.append('maxLine', '1')
    const resp = await http.post('/execSQL', urlParams)
    const data = resp.data.data
    if (data && data.data && data.data.length > 0) {
      const firstRow = data.data[0]
      const firstValue = Object.values(firstRow)[0]
      total.value = Number(firstValue ?? 0)
    }
  }

  async function fetchData() {
    const offset = (currentPage.value - 1) * pageSize.value
    let orderBy = ''
    if (sortColumn.value && sortOrder.value) {
      const dir = sortOrder.value === 'descending' ? 'DESC' : 'ASC'
      orderBy = quoteId(sortColumn.value, effectiveDbType.value) + ' ' + dir
    }
    const sql = buildSelectSQL(params.tableName() || '', effectiveDbType.value, {
      where: filterExpr.value.trim() || undefined,
      orderBy: orderBy || undefined,
      limit: pageSize.value,
      offset: offset,
    })
    const urlParams = new URLSearchParams()
    urlParams.append('connId', params.connId() || '')
    urlParams.append('schema', params.schema() || '')
    urlParams.append('tableName', params.tableName() || '')
    urlParams.append('sql', sql)
    const resp = await http.post('/execSQL', urlParams)
    const data = resp.data.data

    if (data && data.columns) {
      dataColumns.value = data.columns
        .filter((col: any) => col.name !== 'RN')
        .map((col: any) => ({
          name: col.name,
          comment: col.comment || '',
          type: col.type || '',
        }))
      // 只认真实主键；无主键表保持为空，保存/删除时改用整行原始值定位（不能拿第一列冒充主键）
      pkColumns.value = data.keys && data.keys.length > 0 ? data.keys : []
    }

    const rawRows = data?.data ?? []
    const columnTypes = new Map(dataColumns.value.map((c) => [c.name, c.type]))
    rows.value = rawRows.map((row: Record<string, any>, idx: number) => {
      const filtered = { ...row }
      delete filtered.RN
      // 后端大数/高精度数值带有 "s:" 精度标记，落库与展示前必须剥离
      Object.keys(filtered).forEach((k) => {
        filtered[k] = stripBigNumberMarker(filtered[k], columnTypes.get(k))
      })
      // 无主键表用稳定的非枚举行键做 row-key / changedRows 键，不参与 Object.keys / 展开
      Object.defineProperty(filtered, '_rowKey', {
        value: '__rk_' + idx,
        enumerable: false,
        writable: true,
        configurable: true,
      })
      return filtered
    })
  }

  async function loadData() {
    if (!params.connId() || !params.schema() || !params.tableName()) return
    await resolveDbType()
    loading.value = true
    try {
      await fetchTotal()
      await fetchData()
    } catch (err) {
      console.error('[DataBrowser] 加载数据失败:', err)
      ElMessage({ message: '加载数据失败', type: 'error' })
    } finally {
      loading.value = false
    }
  }

  function onPageChange() {
    loadData()
  }

  function onSizeChange() {
    currentPage.value = 1
    loadData()
  }

  function handleSort(colName: string) {
    if (sortColumn.value === colName) {
      if (sortOrder.value === null) {
        sortOrder.value = 'ascending'
      } else if (sortOrder.value === 'ascending') {
        sortOrder.value = 'descending'
      } else {
        sortColumn.value = ''
        sortOrder.value = null
      }
    } else {
      sortColumn.value = colName
      sortOrder.value = 'ascending'
    }
    loadData()
  }

  function getSortIcon(colName: string) {
    if (sortColumn.value !== colName) {
      return 'Sort'
    }
    return sortOrder.value === 'ascending' ? 'ArrowUp' : 'ArrowDown'
  }

  function isColumnFiltered(colName: string): boolean {
    if (!filterExpr.value.trim()) return false
    const escapedColName = colName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    const q =
      effectiveDbType.value === 'mysql' || effectiveDbType.value === 'mariadb'
        ? '`'
        : '"'
    const escapedQ = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    const pattern = new RegExp(
      `${escapedQ}${escapedColName}${escapedQ}|(?<![a-zA-Z0-9_])${escapedColName}(?![a-zA-Z0-9_])`,
      'i',
    )
    return pattern.test(filterExpr.value)
  }

  function clearAllFilters() {
    filterExpr.value = ''
    columnFilterConditions.value = {}
    currentPage.value = 1
    loadData()
  }

  const rowIndexOffset = computed(
    () => (currentPage.value - 1) * pageSize.value + 1,
  )

  // Reload when the target table changes
  watch(
    () => [params.connId(), params.schema(), params.tableName()],
    () => {
      currentPage.value = 1
      loadData()
    },
  )

  return {
    // db type
    effectiveDbType,
    resolveDbType,
    // query state
    loading,
    currentPage,
    pageSize,
    total,
    dataColumns,
    rows,
    filterExpr,
    sortColumn,
    sortOrder,
    pkColumns,
    columnFilterConditions,
    rowIndexOffset,
    // query methods
    loadData,
    fetchTotal,
    fetchData,
    onPageChange,
    onSizeChange,
    handleSort,
    getSortIcon,
    isColumnFiltered,
    isDateColumn,
    isDateOnlyColumn,
    isBinaryColumn,
    getRowKey,
    clearAllFilters,
  }
}
