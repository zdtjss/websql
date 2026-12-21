import { reactive, ref, watch, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { showTree } from '@/api/conn'
import { listDbObjects, type DbObjectType } from '@/api/sql'
import { useDbSchemaStore } from '@/stores/dbSchema'
import { isUnauthorizedError } from '@/utils/errorHandler'
import type { ClassicalScope } from './useClassicalWorkspace'

export type ClassicalObjectType = DbObjectType

export interface ClassicalObjectItem {
  name: string
  objType: ClassicalObjectType
  comment: string
  raw?: any
}

export interface ObjectGroupConfig {
  objType: ClassicalObjectType
  label: string
  types: string[]
}

/**
 * 对象类型分类配置：每种类型仅在指定数据库类型下显示。
 * SQLite 不支持存储过程/函数/事件；Oracle 不支持事件；表/视图/触发器四种数据库均支持。
 */
export const OBJECT_GROUP_CONFIG: ObjectGroupConfig[] = [
  { objType: 'table', label: '表', types: ['mysql', 'mariadb', 'oracle', 'sqlite'] },
  { objType: 'view', label: '视图', types: ['mysql', 'mariadb', 'oracle', 'sqlite'] },
  { objType: 'procedure', label: '存储过程', types: ['mysql', 'mariadb', 'oracle'] },
  { objType: 'function', label: '函数', types: ['mysql', 'mariadb', 'oracle'] },
  { objType: 'trigger', label: '触发器', types: ['mysql', 'mariadb', 'oracle', 'sqlite'] },
  { objType: 'event', label: '事件', types: ['mysql', 'mariadb'] },
]

export function getObjectGroups(dbType: string): ObjectGroupConfig[] {
  const dt = String(dbType || '').toLowerCase()
  if (!dt) return OBJECT_GROUP_CONFIG
  return OBJECT_GROUP_CONFIG.filter((g) => g.types.includes(dt))
}

function cacheKey(connId: string, schema: string) {
  return `${connId}::${schema}`
}

function groupKey(connId: string, schema: string, objType: string) {
  return `${connId}::${schema}::${objType}`
}

// 从后端原始行数据中按候选字段名提取值(大小写不敏感)，兼容不同数据库的列名差异
function pickField(row: any, keys: string[]): any {
  if (!row) return ''
  for (const k of keys) {
    if (row[k] != null && row[k] !== '') return row[k]
  }
  const lowerKeys = keys.map((k) => k.toLowerCase())
  for (const rk of Object.keys(row)) {
    if (lowerKeys.includes(rk.toLowerCase()) && row[rk] != null && row[rk] !== '') return row[rk]
  }
  return ''
}

// 将后端返回的原始行归一化为统一的字段结构
function normalizeRow(row: any, objType: ClassicalObjectType) {
  switch (objType) {
    case 'table':
      return {
        name: pickField(row, ['TABLE_NAME']),
        type: pickField(row, ['TABLE_TYPE']),
        comment: pickField(row, ['table_comment', 'TABLE_COMMENT']),
      }
    case 'view':
      return {
        name: pickField(row, ['VIEW_NAME', 'TABLE_NAME']),
        definition: pickField(row, ['VIEW_DEFINITION']),
        updatable: pickField(row, ['IS_UPDATABLE']),
      }
    case 'procedure':
    case 'function':
      return { name: pickField(row, ['ROUTINE_NAME', 'OBJECT_NAME']) }
    case 'trigger':
      return {
        name: pickField(row, ['TRIGGER_NAME']),
        tableName: pickField(row, ['EVENT_OBJECT_TABLE', 'TABLE_NAME']),
        timing: pickField(row, ['ACTION_TIMING', 'TRIGGER_TYPE']),
        event: pickField(row, ['EVENT_MANIPULATION', 'TRIGGERING_EVENT']),
      }
    case 'event':
      return {
        name: pickField(row, ['EVENT_NAME']),
        type: pickField(row, ['EVENT_TYPE']),
        status: pickField(row, ['STATUS']),
      }
    default:
      return { name: pickField(row, ['NAME']) }
  }
}

function normalizeTreeObject(node: any): ClassicalObjectItem | null {
  const name = String(node?.label || '')
  if (!name) return null
  const objType: ClassicalObjectType = node?.type === 'view' ? 'view' : 'table'
  return {
    name,
    objType,
    comment: String(node?.data?.text || ''),
    raw: node,
  }
}

function normalizeListObject(row: any, objType: ClassicalObjectType): ClassicalObjectItem | null {
  const n = normalizeRow(row, objType)
  const name = String(n?.name || '')
  if (!name) return null
  let comment = ''
  if (objType === 'trigger') {
    comment = [n.tableName, n.timing, n.event].filter(Boolean).join(' ')
  } else if (objType === 'event') {
    comment = [n.type, n.status].filter(Boolean).join(' ')
  }
  return {
    name,
    objType,
    comment,
    raw: row,
  }
}

/**
 * 当前 schema 对象加载、缓存与分组状态。
 * 缓存键统一使用 `connId::schema`，避免多连接同名 schema 串数据。
 */
export function useClassicalObjects(scope: Ref<ClassicalScope>) {
  const dbSchemaProxy = useDbSchemaStore()

  const loading = ref(false)
  const error = ref('')
  const tables = ref<ClassicalObjectItem[]>([])
  const views = ref<ClassicalObjectItem[]>([])
  const others = reactive<Record<string, ClassicalObjectItem[]>>({
    procedure: [],
    function: [],
    trigger: [],
    event: [],
  })
  const groupLoading = reactive<Record<string, boolean>>({})
  const groupErrors = reactive<Record<string, string>>({})
  const groupLoaded = reactive<Record<string, boolean>>({})
  const loadedKey = ref('')

  // 普通 Map 避免 Vue 深度代理 Promise
  const treeCache = new Map<string, Promise<any[]>>()
  const treeResolved = new Map<string, any[]>()
  const treeCachedSet = new Set<string>()
  const groupCache = new Map<string, Promise<ClassicalObjectItem[]>>()
  const groupResolved = new Map<string, ClassicalObjectItem[]>()

  function resetGroupState() {
    Object.keys(others).forEach((k) => {
      others[k] = []
      groupLoading[k] = false
      groupErrors[k] = ''
      groupLoaded[k] = false
    })
  }

  function getTreePromise(connId: string, schema: string): Promise<any[]> {
    const key = cacheKey(connId, schema)
    const cached = treeCache.get(key)
    if (cached) return cached
    const request = showTree({ connId, key: schema, type: 'schema', level: 2, schema })
      .then((resp) => {
        const nodes = resp.data?.data || []
        treeResolved.set(key, nodes)
        return nodes
      })
      .catch((err) => {
        treeCache.delete(key)
        throw err
      })
    treeCache.set(key, request)
    return request
  }

  async function loadGroupItems(
    connId: string,
    schema: string,
    objType: Exclude<ClassicalObjectType, 'table' | 'view'>
  ): Promise<ClassicalObjectItem[]> {
    const gk = groupKey(connId, schema, objType)
    if (groupResolved.has(gk)) return groupResolved.get(gk)!
    if (groupCache.has(gk)) return groupCache.get(gk)!
    const request = (async () => {
      const resp = await listDbObjects({ connId, schema, type: objType })
      const rawList = resp.data?.data || []
      return rawList
        .map((row: any) => normalizeListObject(row, objType))
        .filter((item: ClassicalObjectItem | null): item is ClassicalObjectItem => !!item)
    })()
    groupCache.set(gk, request)
    try {
      const items = await request
      groupResolved.set(gk, items)
      return items
    } catch (err) {
      groupCache.delete(gk)
      throw err
    }
  }

  /**
   * 确保当前 schema 表 / 视图已加载，并回填 dbSchemaProxy 供 SQL 自动补全。
   */
  async function ensureSchemaLoaded(connId: string, schema: string, dbType: string) {
    const key = cacheKey(connId, schema)
    const nodes = await getTreePromise(connId, schema)
    const resolvedType = dbType || ''
    if (!treeCachedSet.has(key)) {
      if (nodes && nodes.length) {
        dbSchemaProxy.addTable(schema, resolvedType, nodes, connId)
      }
      treeCachedSet.add(key)
    }
    const tableItems: ClassicalObjectItem[] = []
    const viewItems: ClassicalObjectItem[] = []
    nodes.forEach((n: any) => {
      const item = normalizeTreeObject(n)
      if (!item) return
      if (item.objType === 'view') viewItems.push(item)
      else tableItems.push(item)
    })
    return { tables: tableItems, views: viewItems }
  }

  let loadToken = 0

  async function loadSchemaObjects() {
    const s = scope.value
    const token = ++loadToken
    resetGroupState()
    if (!s.connId || !s.schema) {
      loadedKey.value = ''
      loading.value = false
      error.value = ''
      tables.value = []
      views.value = []
      return { tables: [], views: [] }
    }
    const key = cacheKey(s.connId, s.schema)
    loadedKey.value = key
    loading.value = true
    error.value = ''
    try {
      const result = await ensureSchemaLoaded(s.connId, s.schema, s.dbType)
      if (token !== loadToken) return result
      tables.value = result.tables
      views.value = result.views
      groupLoaded.table = true
      groupLoaded.view = true
      // 表 / 视图为空时后台加载其余分组，确保空态判断与数量展示准确
      if (result.tables.length === 0 && result.views.length === 0) {
        ensureRemainingGroups(token)
      }
      return result
    } catch (e) {
      if (token !== loadToken) return { tables: [], views: [] }
      console.error('[ClassicalObjects] load schema objects failed:', e)
      // 登录过期由请求层统一提示，不再置业务错误态（避免叠加“加载对象失败”提示）
      error.value = isUnauthorizedError(e) ? '' : '加载失败'
      tables.value = []
      views.value = []
      groupLoaded.table = true
      groupLoaded.view = true
      return { tables: [], views: [] }
    } finally {
      if (token === loadToken) loading.value = false
    }
  }

  function ensureRemainingGroups(token?: number) {
    const s = scope.value
    if (!s.connId || !s.schema) return Promise.resolve()
    const groups = getObjectGroups(s.dbType).filter(
      (g) => g.objType !== 'table' && g.objType !== 'view'
    )
    return Promise.all(
      groups.map(async (g) => {
        const objType = g.objType as Exclude<ClassicalObjectType, 'table' | 'view'>
        try {
          const items = await loadGroupItems(s.connId, s.schema, objType)
          if (token !== undefined && token !== loadToken) return
          if (loadedKey.value !== cacheKey(s.connId, s.schema)) return
          others[objType] = items
          groupLoaded[objType] = true
          groupErrors[objType] = ''
        } catch (e) {
          if (loadedKey.value !== cacheKey(s.connId, s.schema)) return
          groupLoaded[objType] = true
          groupErrors[objType] = isUnauthorizedError(e) ? '' : '加载失败'
        }
      })
    ).then(() => undefined)
  }

  async function ensureGroup(objType: ClassicalObjectType, options: { force?: boolean } = {}) {
    const s = scope.value
    if (!s.connId || !s.schema) return
    if (objType === 'table' || objType === 'view') {
      if (!tables.value.length && !views.value.length && error.value) {
        await loadSchemaObjects()
      }
      return
    }
    if (groupLoading[objType]) return
    const key = cacheKey(s.connId, s.schema)
    const gk = groupKey(s.connId, s.schema, objType)
    if (options.force) {
      groupCache.delete(gk)
      groupResolved.delete(gk)
    }
    if (groupResolved.has(gk) && !options.force) {
      others[objType] = groupResolved.get(gk)!
      groupLoaded[objType] = true
      groupErrors[objType] = ''
      return
    }
    groupLoading[objType] = true
    groupErrors[objType] = ''
    try {
      const items = await loadGroupItems(
        s.connId,
        s.schema,
        objType as Exclude<ClassicalObjectType, 'table' | 'view'>
      )
      if (loadedKey.value !== key) return
      others[objType] = items
      groupLoaded[objType] = true
    } catch (e) {
      if (loadedKey.value !== key) return
      console.error('[ClassicalObjects] load group failed:', objType, e)
      groupLoaded[objType] = true
      // 登录过期由请求层统一提示，不再叠加业务错误提示
      if (isUnauthorizedError(e)) return
      groupErrors[objType] = '加载失败'
      const label = OBJECT_GROUP_CONFIG.find((g) => g.objType === objType)?.label || objType
      ElMessage.warning(`加载「${label}」失败，点击重试`)
    } finally {
      if (loadedKey.value === key) groupLoading[objType] = false
    }
  }

  async function retryGroup(objType: ClassicalObjectType) {
    groupErrors[objType] = ''
    await ensureGroup(objType, { force: true })
  }

  async function retry() {
    error.value = ''
    await loadSchemaObjects()
  }

  async function reloadCurrent() {
    const s = scope.value
    if (!s.connId || !s.schema) return
    const key = cacheKey(s.connId, s.schema)
    treeCache.delete(key)
    treeResolved.delete(key)
    treeCachedSet.delete(key)
    ;['table', 'view', 'procedure', 'function', 'trigger', 'event'].forEach((objType) => {
      const gk = groupKey(s.connId, s.schema, objType)
      groupCache.delete(gk)
      groupResolved.delete(gk)
    })
    await loadSchemaObjects()
  }

  /** 清空某连接下的全部对象缓存（刷新当前连接时使用，不影响其他连接缓存） */
  function clearConnectionCache(connId: string) {
    const prefix = `${connId}::`
    const pruneMap = (map: Map<string, any>) => {
      Array.from(map.keys()).forEach((k) => {
        if (k.startsWith(prefix)) map.delete(k)
      })
    }
    pruneMap(treeCache)
    pruneMap(treeResolved)
    pruneMap(groupCache)
    pruneMap(groupResolved)
    Array.from(treeCachedSet).forEach((k) => {
      if (k.startsWith(prefix)) treeCachedSet.delete(k)
    })
  }

  /** 确保当前 schema（或指定连接 + schema）全部对象分组已加载，供查找面板使用 */
  async function ensureAllLoaded(connId?: string, schema?: string, dbType?: string) {
    const s = scope.value
    const targetConnId = connId ?? s.connId
    const targetSchema = schema ?? s.schema
    const targetDbType = dbType ?? s.dbType
    if (!targetConnId || !targetSchema) return
    try {
      await ensureSchemaLoaded(targetConnId, targetSchema, targetDbType)
    } catch {
      return
    }
    const groups = getObjectGroups(targetDbType).filter(
      (g) => g.objType !== 'table' && g.objType !== 'view'
    )
    await Promise.all(
      groups.map(async (g) => {
        try {
          await loadGroupItems(
            targetConnId,
            targetSchema,
            g.objType as Exclude<ClassicalObjectType, 'table' | 'view'>
          )
        } catch {
          // 单分组失败不影响其余结果
        }
      })
    )
  }

  /** 读取已加载缓存中的对象（非响应式，调用方需在加载完成后刷新） */
  function getLoadedObjects(connId: string, schema: string) {
    if (!connId || !schema) {
      return { tables: [] as ClassicalObjectItem[], views: [] as ClassicalObjectItem[], others: {} as Record<string, ClassicalObjectItem[]> }
    }
    const key = cacheKey(connId, schema)
    const nodes = treeResolved.get(key) || []
    const tableItems: ClassicalObjectItem[] = []
    const viewItems: ClassicalObjectItem[] = []
    nodes.forEach((n: any) => {
      const item = normalizeTreeObject(n)
      if (!item) return
      if (item.objType === 'view') viewItems.push(item)
      else tableItems.push(item)
    })
    const otherMap: Record<string, ClassicalObjectItem[]> = {}
    ;['procedure', 'function', 'trigger', 'event'].forEach((objType) => {
      const cached = groupResolved.get(groupKey(connId, schema, objType))
      if (cached) otherMap[objType] = cached
    })
    return { tables: tableItems, views: viewItems, others: otherMap }
  }

  function clearAllCache() {
    treeCache.clear()
    treeResolved.clear()
    treeCachedSet.clear()
    groupCache.clear()
    groupResolved.clear()
  }

  /** 退出登录时仅重置本地状态，并作废仍在途的加载请求 */
  function reset() {
    loadToken++
    clearAllCache()
    resetGroupState()
    loading.value = false
    error.value = ''
    tables.value = []
    views.value = []
    loadedKey.value = ''
  }

  function objectsForCurrentScope() {
    const s = scope.value
    const { tables: t, views: v, others: o } = getLoadedObjects(s.connId, s.schema)
    return { tables: t, views: v, others: o }
  }

  watch(
    () => [scope.value.connId, scope.value.schema],
    () => {
      loadSchemaObjects()
    },
    { immediate: true }
  )

  return {
    // state
    loading,
    error,
    tables,
    views,
    others,
    groupLoading,
    groupErrors,
    groupLoaded,
    loadedKey,
    // actions
    ensureSchemaLoaded,
    ensureGroup,
    retryGroup,
    retry,
    reloadCurrent,
    clearConnectionCache,
    clearAllCache,
    reset,
    ensureAllLoaded,
    getLoadedObjects,
    objectsForCurrentScope,
    loadSchemaObjects,
  }
}

export type ClassicalObjectsController = ReturnType<typeof useClassicalObjects>
