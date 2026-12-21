import { computed, reactive, ref } from 'vue'
import { showTree } from '@/api/conn'
import { loadConnections as loadConnectionsApi } from '@/utils/dbMetadata'
import { useStorage } from '@/composables/useStorage'
import { isUnauthorizedError } from '@/utils/errorHandler'

export interface ClassicalConnection {
  id: string
  name: string
  dbType: string
  host: string
  dirName: string
  dbSchema?: string | null
  dbVersion?: string | null
  [key: string]: any
}

export interface ClassicalScope {
  connId: string
  connName: string
  dbType: string
  dbVersion?: string
  schema: string
}

export interface SchemaOption {
  label: string
  dbType: string
}

export interface RecentObject {
  connId: string
  schema: string
  tableName: string
  time: number
}

const ACTIVE_CONN_KEY = 'classicalActiveConnId'
const LAST_SCHEMA_KEY = 'classicalLastSchemaByConn'
const RECENT_KEY = 'classicalRecentObjects'
const PIN_KEY = 'pinnedConns'
const MRU_KEY = 'classicalMruConns'
const MAX_RECENT = 12
const MAX_MRU = 8

function parseStringArray(raw: string | null): string[] {
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) return parsed.map(String)
  } catch {
    // 兼容历史上被拼接成逗号串的存储值
  }
  return raw.split(',').map((s) => s.trim()).filter(Boolean)
}

function parseRecord(raw: string | null): Record<string, string> {
  if (!raw) return {}
  try {
    const parsed = JSON.parse(raw)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const out: Record<string, string> = {}
      Object.keys(parsed).forEach((k) => { out[k] = String(parsed[k] ?? '') })
      return out
    }
  } catch {
    // ignore
  }
  return {}
}

function parseRecent(raw: string | null): RecentObject[] {
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item) => item && item.connId && item.schema && item.tableName)
      .map((item) => ({
        connId: String(item.connId),
        schema: String(item.schema),
        tableName: String(item.tableName),
        time: Number(item.time) || 0,
      }))
      .slice(0, MAX_RECENT)
  } catch {
    return []
  }
}

export function useClassicalWorkspace() {
  const storage = useStorage()

  const connections = ref<ClassicalConnection[]>([])
  const connectionsLoading = ref(false)
  const connectionsError = ref('')
  const activeConnId = ref(String(storage.getItem(ACTIVE_CONN_KEY) || ''))
  const currentSchema = ref('')

  const schemasByConn = reactive<Record<string, SchemaOption[]>>({})
  const schemasLoadingByConn = reactive<Record<string, boolean>>({})
  const schemasErrorByConn = reactive<Record<string, string>>({})
  const schemaRequests = new Map<string, Promise<SchemaOption[]>>()
  const schemasLoading = computed(() => !!schemasLoadingByConn[activeConnId.value])
  const schemasError = computed(() => schemasErrorByConn[activeConnId.value] || '')

  const lastSchemaMap = ref<Record<string, string>>(
    parseRecord(storage.getItem(LAST_SCHEMA_KEY))
  )
  const recentObjects = ref<RecentObject[]>(parseRecent(storage.getItem(RECENT_KEY)))
  const pinnedConnIds = ref<string[]>(parseStringArray(storage.getItem(PIN_KEY)))
  const mruConnIds = ref<string[]>(parseStringArray(storage.getItem(MRU_KEY)))

  const connectionsById = computed<Record<string, ClassicalConnection>>(() => {
    const map: Record<string, ClassicalConnection> = {}
    connections.value.forEach((c) => { map[c.id] = c })
    return map
  })

  const currentConn = computed<ClassicalConnection | null>(
    () => connectionsById.value[activeConnId.value] || null
  )

  const scope = computed<ClassicalScope>(() => {
    const conn = currentConn.value
    const connId = conn ? conn.id : String(activeConnId.value || '')
    const schemaOptions = schemasByConn[connId] || []
    const schemaOption = schemaOptions.find((s) => s.label === currentSchema.value)
    const dbType = String(conn?.dbType || schemaOption?.dbType || schemaOptions[0]?.dbType || '')
    return {
      connId,
      connName: conn?.name || '',
      dbType,
      dbVersion: String(conn?.dbVersion || ''),
      schema: currentSchema.value || '',
    }
  })

  const currentSchemas = computed<SchemaOption[]>(
    () => schemasByConn[activeConnId.value] || []
  )
  const allPinned = computed(() => pinnedConnIds.value)
  const pinnedSet = computed(() => new Set(pinnedConnIds.value))

  function persistActiveConn() {
    try {
      storage.setItem(ACTIVE_CONN_KEY, String(activeConnId.value || ''))
    } catch {
      // ignore
    }
  }

  function persistLastSchema() {
    try {
      storage.setItem(LAST_SCHEMA_KEY, JSON.stringify(lastSchemaMap.value))
    } catch {
      // ignore
    }
  }

  function persistRecent() {
    try {
      storage.setItem(RECENT_KEY, JSON.stringify(recentObjects.value))
    } catch {
      // ignore
    }
  }

  function persistPinned() {
    try {
      storage.setItem(PIN_KEY, JSON.stringify(pinnedConnIds.value))
    } catch {
      // ignore
    }
  }

  function persistMru() {
    try {
      storage.setItem(MRU_KEY, JSON.stringify(mruConnIds.value))
    } catch {
      // ignore
    }
  }

  function setLastSchema(connId: string, schema: string) {
    if (!connId || !schema) return
    if (lastSchemaMap.value[connId] === schema) return
    lastSchemaMap.value = { ...lastSchemaMap.value, [connId]: schema }
    persistLastSchema()
  }

  function getLastSchema(connId: string): string {
    return lastSchemaMap.value[String(connId)] || ''
  }

  function pushMru(connId: string) {
    const id = String(connId || '')
    if (!id) return
    const next = [id, ...mruConnIds.value.filter((x) => x !== id)].slice(0, MAX_MRU)
    if (next.join(',') === mruConnIds.value.join(',')) return
    mruConnIds.value = next
    persistMru()
  }

  function fetchSchemas(connId: string, force = false): Promise<SchemaOption[]> {
    if (!connId) return Promise.resolve([])
    if (!force && schemasByConn[connId]) {
      schemasErrorByConn[connId] = ''
      return Promise.resolve(schemasByConn[connId])
    }
    if (!force && schemaRequests.has(connId)) return schemaRequests.get(connId)!
    const conn = connectionsById.value[connId]
    schemasLoadingByConn[connId] = true
    schemasErrorByConn[connId] = ''
    const request = showTree({ connId, key: conn?.name || '', type: 'conn', level: 1 })
      .then((resp) => {
        const nodes = resp.data?.data || []
        const list: SchemaOption[] = nodes
          .map((n: any) => ({
            label: String(n?.label || ''),
            dbType: String(n?.data?.dbType || conn?.dbType || ''),
          }))
          .filter((s: SchemaOption) => s.label)
        schemasByConn[connId] = list
        return list
      })
      .catch((err) => {
        // 登录过期由请求层统一提示，避免叠加业务错误提示
        if (!isUnauthorizedError(err)) schemasErrorByConn[connId] = '加载 Schema 失败'
        throw err
      })
      .finally(() => {
        schemaRequests.delete(connId)
        schemasLoadingByConn[connId] = false
      })
    schemaRequests.set(connId, request)
    return request
  }

  function loadSchemas(connId = activeConnId.value, force = false) {
    return fetchSchemas(String(connId || ''), force)
  }

  async function refreshSchemas(connId: string) {
    const id = String(connId || '')
    if (!id) return []
    delete schemasByConn[id]
    delete schemasErrorByConn[id]
    schemaRequests.delete(id)
    const list = await fetchSchemas(id, true)
    if (activeConnId.value === id) {
      if (!currentSchema.value || !list.some((s) => s.label === currentSchema.value)) {
        currentSchema.value = list[0]?.label || ''
        if (currentSchema.value) setLastSchema(id, currentSchema.value)
      }
    }
    return list
  }

  function resetSchemaCache() {
    Object.keys(schemasByConn).forEach((k) => delete schemasByConn[k])
    Object.keys(schemasLoadingByConn).forEach((k) => delete schemasLoadingByConn[k])
    Object.keys(schemasErrorByConn).forEach((k) => delete schemasErrorByConn[k])
    schemaRequests.clear()
  }

  /** 退出登录时仅重置本地状态，不触发任何需要鉴权的请求或持久化写入 */
  function reset() {
    resetSchemaCache()
    connections.value = []
    connectionsLoading.value = false
    connectionsError.value = ''
    activeConnId.value = ''
    currentSchema.value = ''
  }

  let switchSeq = 0

  async function switchConnection(connId: string, options: { loadSchema?: boolean } = {}) {
    const id = String(connId || '')
    if (!id) return
    const seq = ++switchSeq
    activeConnId.value = id
    persistActiveConn()
    pushMru(id)
    schemasErrorByConn[id] = ''
    let schemas: SchemaOption[] = schemasByConn[id] || []
    try {
      if (options.loadSchema !== false) {
        schemas = await fetchSchemas(id)
      }
    } catch {
      if (seq === switchSeq) currentSchema.value = ''
      return
    }
    if (seq !== switchSeq) return
    const saved = getLastSchema(id)
    const picked = saved && schemas.some((s) => s.label === saved) ? saved : (schemas[0]?.label || '')
    currentSchema.value = picked
    if (picked) setLastSchema(id, picked)
  }

  function switchSchema(schema: string) {
    const next = String(schema || '')
    currentSchema.value = next
    if (next && activeConnId.value) setLastSchema(activeConnId.value, next)
  }

  /**
   * 激活页签时同步作用域到页签绑定值。
   * 只改对象面板与后续新建操作的作用域，不改写页签本身。
   */
  function syncFromTab(tab: { connId?: string; schema?: string }) {
    const connId = String(tab?.connId || '')
    const schema = String(tab?.schema || '')
    if (!connId) return
    const connChanged = activeConnId.value !== connId
    if (connChanged) {
      activeConnId.value = connId
      persistActiveConn()
      pushMru(connId)
    }
    if (schema) {
      currentSchema.value = schema
      setLastSchema(connId, schema)
    } else if (connChanged) {
      currentSchema.value = getLastSchema(connId) || ''
    }
    if (!schemasByConn[connId]) {
      fetchSchemas(connId).catch(() => {})
    }
  }

  async function loadConnections(force = false) {
    if (connectionsLoading.value) return connections.value
    if (!force && connections.value.length > 0) return connections.value
    connectionsLoading.value = true
    connectionsError.value = ''
    try {
      const list = await loadConnectionsApi({ pageSize: 1000 })
      const normalized: ClassicalConnection[] = list
        .map((c: any) => ({
          ...c,
          id: String(c.id ?? c.connId ?? ''),
          name: String(c.name || c.id || c.connId || ''),
          dbType: String(c.dbType || ''),
          host: String(c.host || ''),
          dirName: String(c.dirName || ''),
          dbSchema: c.dbSchema ?? null,
          dbVersion: c.dbVersion ?? '',
        }))
        .filter((c: ClassicalConnection) => !!c.id)
      connections.value = normalized
      // 首次使用无 MRU 记录时，用连接列表前 5 个初始化轨道显示（后续按实际使用更新 MRU）
      if (mruConnIds.value.length === 0 && normalized.length > 1) {
        mruConnIds.value = normalized.slice(0, 5).map((c) => c.id)
        persistMru()
      }
    } catch (e) {
      if (!isUnauthorizedError(e)) connectionsError.value = '加载连接失败'
      console.error('[ClassicalWorkspace] loadConnections failed:', e)
      return connections.value
    } finally {
      connectionsLoading.value = false
    }

    if (!connections.value.some((c) => c.id === activeConnId.value)) {
      activeConnId.value = connections.value.length ? connections.value[0].id : ''
      persistActiveConn()
      currentSchema.value = ''
    }
    if (activeConnId.value) {
      await switchConnection(activeConnId.value)
    }
    return connections.value
  }

  function togglePinConn(connId: string): boolean {
    const id = String(connId || '')
    if (!id) return false
    const pinned = pinnedConnIds.value.includes(id)
    pinnedConnIds.value = pinned
      ? pinnedConnIds.value.filter((x) => x !== id)
      : [id, ...pinnedConnIds.value.filter((x) => x !== id)]
    persistPinned()
    return !pinned
  }

  function isPinnedConn(connId: string): boolean {
    return pinnedSet.value.has(String(connId || ''))
  }

  function addRecentObject(item: { connId: string; schema: string; tableName: string }) {
    if (!item?.connId || !item?.schema || !item?.tableName) return
    const nextItem: RecentObject = {
      connId: String(item.connId),
      schema: String(item.schema),
      tableName: String(item.tableName),
      time: Date.now(),
    }
    const rest = recentObjects.value.filter(
      (r) => !(r.connId === nextItem.connId && r.schema === nextItem.schema && r.tableName === nextItem.tableName)
    )
    recentObjects.value = [nextItem, ...rest].slice(0, MAX_RECENT)
    persistRecent()
  }

  function removeRecentObject(item: { connId: string; schema: string; tableName: string }) {
    if (!item?.connId || !item?.schema || !item?.tableName) return
    const next = recentObjects.value.filter(
      (r) => !(r.connId === item.connId && r.schema === item.schema && r.tableName === item.tableName)
    )
    if (next.length === recentObjects.value.length) return
    recentObjects.value = next
    persistRecent()
  }

  function clearRecentObjects(connId?: string) {
    const next = connId
      ? recentObjects.value.filter((r) => r.connId !== connId)
      : []
    if (next.length === recentObjects.value.length) return
    recentObjects.value = next
    persistRecent()
  }

  const recentForCurrentConn = computed<RecentObject[]>(() =>
    recentObjects.value.filter((r) => r.connId === activeConnId.value).slice(0, 6)
  )

  function getConnName(connId: string): string {
    return connectionsById.value[String(connId)]?.name || ''
  }

  function getConnDbType(connId: string): string {
    return connectionsById.value[String(connId)]?.dbType || ''
  }

  function resolveSchemaForConn(connId: string): string {
    const id = String(connId || '')
    if (id === activeConnId.value && currentSchema.value) return currentSchema.value
    const saved = getLastSchema(id)
    if (saved) return saved
    return schemasByConn[id]?.[0]?.label || ''
  }

  return {
    // state
    connections,
    connectionsLoading,
    connectionsError,
    activeConnId,
    currentSchema,
    schemasByConn,
    currentSchemas,
    schemasLoading,
    schemasError,
    schemasLoadingByConn,
    schemasErrorByConn,
    lastSchemaMap,
    recentObjects,
    recentForCurrentConn,
    pinnedConnIds,
    allPinned,
    pinnedSet,
    mruConnIds,
    // computed
    connectionsById,
    currentConn,
    scope,
    // actions
    loadConnections,
    loadSchemas,
    refreshSchemas,
    resetSchemaCache,
    reset,
    switchConnection,
    switchSchema,
    syncFromTab,
    setLastSchema,
    getLastSchema,
    getConnName,
    getConnDbType,
    resolveSchemaForConn,
    togglePinConn,
    isPinnedConn,
    addRecentObject,
    removeRecentObject,
    clearRecentObjects,
  }
}
