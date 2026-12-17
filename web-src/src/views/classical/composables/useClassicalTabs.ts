import { computed, ref } from 'vue'
import { useStorage } from '@/composables/useStorage'
import type { ClassicalConnection, ClassicalScope } from './useClassicalWorkspace'

export type ClassicalTabKind = 'sql' | 'databrowser' | 'tablemgr' | 'erdiagram'

export interface ClassicalTab {
  tabId: string
  kind: ClassicalTabKind
  title: string
  connId: string
  connName: string
  schema: string
  dbType: string
  tableName?: string
  loading?: boolean
  [key: string]: any
}

const TABS_KEY = 'editableTabs'
const ACTIVE_KEY = 'editableTabsValue'
const VALID_KINDS: ClassicalTabKind[] = ['sql', 'databrowser', 'tablemgr', 'erdiagram']

function isValidKind(kind: any): kind is ClassicalTabKind {
  return typeof kind === 'string' && (VALID_KINDS as string[]).includes(kind)
}

function normalizeStoredTab(raw: any): ClassicalTab | null {
  if (!raw || typeof raw !== 'object') return null
  if (!raw.tabId || typeof raw.tabId !== 'string') return null
  // 不兼容缺少 kind 的旧页签记录
  if (!isValidKind(raw.kind)) return null
  const tab: ClassicalTab = {
    tabId: raw.tabId,
    kind: raw.kind,
    title: String(raw.title || ''),
    connId: String(raw.connId || ''),
    connName: String(raw.connName || ''),
    schema: String(raw.schema || ''),
    dbType: String(raw.dbType || ''),
  }
  if (raw.tableName) tab.tableName = String(raw.tableName)
  if (!tab.title) {
    if (tab.kind === 'sql') tab.title = tab.schema || 'SQL'
    else if (tab.kind === 'databrowser') tab.title = tab.tableName || '数据浏览'
    else if (tab.kind === 'tablemgr') tab.title = tab.schema ? `表管理 · ${tab.schema}` : '表管理'
    else if (tab.kind === 'erdiagram') tab.title = tab.schema ? `ER · ${tab.schema}` : 'ER'
  }
  return tab
}

export function useClassicalTabs() {
  const storage = useStorage()
  const editableTabs = ref<ClassicalTab[]>([])
  const editableTabsValue = ref('')

  const activeTab = computed(
    () => editableTabs.value.find((t) => t.tabId === editableTabsValue.value) || null
  )

  function persistTabs() {
    if (editableTabs.value.length === 0) {
      storage.removeItem(TABS_KEY)
      storage.removeItem(ACTIVE_KEY)
      return
    }
    const serialized = editableTabs.value.map((tab) => {
      const copy: any = { ...tab }
      delete copy.loading
      return copy
    })
    try {
      storage.setItem(TABS_KEY, JSON.stringify(serialized))
      storage.setItem(ACTIVE_KEY, editableTabsValue.value)
    } catch {
      // 存储失败不影响当前会话
    }
  }

  function restoreTabs() {
    let rawList: any[] = []
    try {
      const parsed = JSON.parse(storage.getItem(TABS_KEY) || '[]')
      rawList = Array.isArray(parsed) ? parsed : []
    } catch {
      rawList = []
    }
    const seen = new Set<string>()
    const tabs: ClassicalTab[] = []
    let dropped = false
    rawList.forEach((raw) => {
      const tab = normalizeStoredTab(raw)
      if (!tab) {
        dropped = true
        return
      }
      if (seen.has(tab.tabId)) {
        dropped = true
        return
      }
      seen.add(tab.tabId)
      tabs.push(tab)
    })
    editableTabs.value = tabs
    let active = String(storage.getItem(ACTIVE_KEY) || '')
    if (!tabs.some((t) => t.tabId === active)) {
      active = tabs[0]?.tabId || ''
    }
    editableTabsValue.value = active
    if (tabs.length === 0) {
      storage.removeItem(TABS_KEY)
      storage.removeItem(ACTIVE_KEY)
    } else if (dropped) {
      persistTabs()
    } else {
      storage.setItem(ACTIVE_KEY, active)
    }
  }

  function findTab(tabId: string) {
    return editableTabs.value.find((t) => t.tabId === tabId) || null
  }

  function activateTab(tabId: string) {
    if (!tabId) return
    if (!editableTabs.value.some((t) => t.tabId === tabId)) return
    editableTabsValue.value = tabId
    try {
      storage.setItem(ACTIVE_KEY, tabId)
    } catch {
      // ignore
    }
  }

  function nextSqlTitle(schema: string, excludeTabId?: string) {
    const base = schema || 'SQL'
    const titles = new Set(
      editableTabs.value
        .filter((t) => t.kind === 'sql' && t.tabId !== excludeTabId && t.schema === schema)
        .map((t) => t.title)
    )
    if (!titles.has(base)) return base
    let n = 2
    while (titles.has(`${base} ${n}`)) n++
    return `${base} ${n}`
  }

  function generateSqlTabId() {
    const rand = Math.random().toString(36).slice(2, 6)
    return `sql-${Date.now().toString(36)}-${rand}`
  }

  function openSqlTab(
    scope: ClassicalScope,
    options: { loading?: boolean; activate?: boolean } = {}
  ): ClassicalTab {
    const tab: ClassicalTab = {
      tabId: generateSqlTabId(),
      kind: 'sql',
      title: nextSqlTitle(scope.schema),
      connId: scope.connId,
      connName: scope.connName,
      schema: scope.schema,
      dbType: scope.dbType,
      loading: !!options.loading,
    }
    editableTabs.value.push(tab)
    if (options.activate !== false) {
      editableTabsValue.value = tab.tabId
    }
    persistTabs()
    return tab
  }

  function findSqlTabByScope(connId: string, schema: string) {
    return (
      editableTabs.value.find(
        (t) => t.kind === 'sql' && t.connId === String(connId) && t.schema === String(schema)
      ) || null
    )
  }

  function openDataBrowserTab(payload: {
    connId: string
    connName?: string
    schema: string
    tableName: string
    dbType?: string
  }) {
    const connId = String(payload.connId || '')
    const schema = String(payload.schema || '')
    const tableName = String(payload.tableName || '')
    const tabId = `databrowser-${connId}-${schema}-${tableName}`
    const existing = editableTabs.value.find((t) => t.tabId === tabId)
    if (existing) {
      let changed = false
      if (payload.dbType && !existing.dbType) {
        existing.dbType = payload.dbType
        changed = true
      }
      if (payload.connName && !existing.connName) {
        existing.connName = payload.connName
        changed = true
      }
      if (changed) persistTabs()
      activateTab(tabId)
      return { tab: existing, created: false }
    }
    const tab: ClassicalTab = {
      tabId,
      kind: 'databrowser',
      title: tableName,
      connId,
      connName: String(payload.connName || ''),
      schema,
      dbType: String(payload.dbType || ''),
      tableName,
    }
    editableTabs.value.push(tab)
    editableTabsValue.value = tabId
    persistTabs()
    return { tab, created: true }
  }

  function openTableManagerTab(scope: ClassicalScope) {
    const tabId = `tablemgr-${scope.connId}-${scope.schema}`
    const existing = editableTabs.value.find((t) => t.tabId === tabId)
    if (existing) {
      activateTab(tabId)
      return existing
    }
    const tab: ClassicalTab = {
      tabId,
      kind: 'tablemgr',
      title: scope.schema ? `表管理 · ${scope.schema}` : '表管理',
      connId: scope.connId,
      connName: scope.connName,
      schema: scope.schema,
      dbType: scope.dbType,
    }
    editableTabs.value.push(tab)
    editableTabsValue.value = tabId
    persistTabs()
    return tab
  }

  function openErTab(scope: ClassicalScope) {
    const tabId = `erdiagram-${scope.connId}-${scope.schema}`
    const existing = editableTabs.value.find((t) => t.tabId === tabId)
    if (existing) {
      activateTab(tabId)
      return existing
    }
    const tab: ClassicalTab = {
      tabId,
      kind: 'erdiagram',
      title: scope.schema ? `ER · ${scope.schema}` : 'ER 关系图',
      connId: scope.connId,
      connName: scope.connName,
      schema: scope.schema,
      dbType: scope.dbType,
    }
    editableTabs.value.push(tab)
    editableTabsValue.value = tabId
    persistTabs()
    return tab
  }

  function updateTabScope(tabId: string, scope: Partial<ClassicalScope>) {
    const tab = findTab(tabId)
    if (!tab) return null
    if (scope.connId !== undefined) tab.connId = String(scope.connId)
    if (scope.connName !== undefined) tab.connName = String(scope.connName)
    if (scope.dbType !== undefined) tab.dbType = String(scope.dbType)
    if (scope.schema !== undefined) {
      tab.schema = String(scope.schema)
      if (tab.kind === 'sql') tab.title = nextSqlTitle(tab.schema, tab.tabId)
    }
    persistTabs()
    return tab
  }

  function closeTab(tabId: string) {
    const tabs = editableTabs.value
    const index = tabs.findIndex((t) => t.tabId === tabId)
    if (index < 0) return
    if (editableTabsValue.value === tabId) {
      const next = tabs[index + 1] || tabs[index - 1]
      editableTabsValue.value = next ? next.tabId : ''
    }
    editableTabs.value = tabs.filter((t) => t.tabId !== tabId)
    persistTabs()
  }

  function closeOthers(tabId: string) {
    if (!findTab(tabId)) return
    editableTabs.value = editableTabs.value.filter((t) => t.tabId === tabId)
    editableTabsValue.value = tabId
    persistTabs()
  }

  function closeRight(tabId: string) {
    const index = editableTabs.value.findIndex((t) => t.tabId === tabId)
    if (index < 0) return
    const removed = editableTabs.value.slice(index + 1)
    if (removed.length === 0) return
    if (removed.some((t) => t.tabId === editableTabsValue.value)) {
      editableTabsValue.value = tabId
    }
    editableTabs.value = editableTabs.value.slice(0, index + 1)
    persistTabs()
  }

  function closeAll() {
    editableTabs.value = []
    editableTabsValue.value = ''
    persistTabs()
  }

  function patchTabsFromConnections(connections: ClassicalConnection[]) {
    if (!connections?.length) return
    const map: Record<string, ClassicalConnection> = {}
    connections.forEach((c) => { map[c.id] = c })
    let changed = false
    editableTabs.value.forEach((tab) => {
      const conn = map[String(tab.connId)]
      if (!conn) return
      if (!tab.connName && conn.name) {
        tab.connName = conn.name
        changed = true
      }
      if (!tab.dbType && conn.dbType) {
        tab.dbType = conn.dbType
        changed = true
      }
    })
    if (changed) persistTabs()
  }

  return {
    editableTabs,
    editableTabsValue,
    activeTab,
    restoreTabs,
    persistTabs,
    findTab,
    activateTab,
    nextSqlTitle,
    openSqlTab,
    findSqlTabByScope,
    openDataBrowserTab,
    openTableManagerTab,
    openErTab,
    updateTabScope,
    closeTab,
    closeOthers,
    closeRight,
    closeAll,
    patchTabsFromConnections,
  }
}
