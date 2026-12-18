<template>
  <div ref="listRef" class="quick-open-list" role="listbox" aria-label="快速跳转结果">
    <template v-for="row in rows" :key="row.key">
      <div v-if="row.type === 'header'" class="qo-section">{{ row.label }}</div>
      <div
        v-else
        class="qo-item"
        :class="{ 'is-selected': row.index === selectedIndex }"
        role="option"
        :aria-selected="row.index === selectedIndex"
        @mouseenter="selectedIndex = row.index"
        @click="onClick(row.index)"
      >
        <el-icon :size="14" class="qo-icon"><component :is="itemIcon(row.item)" /></el-icon>
        <span class="qo-name">
          <template v-for="(seg, si) in splitSegments(row.item.label, row.item.indices)" :key="si">
            <mark v-if="seg.match" class="qo-hit">{{ seg.text }}</mark>
            <span v-else>{{ seg.text }}</span>
          </template>
        </span>
        <span class="qo-sub">{{ row.item.sublabel }}</span>
        <span class="qo-enter" aria-hidden="true">↵</span>
      </div>
    </template>
    <div v-if="items.length === 0" class="qo-empty">
      {{ emptyHint }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import {
  Connection,
  Grid,
  Operation,
  Pointer,
  SetUp,
  Timer,
  View,
} from '@element-plus/icons-vue'
import type {
  ClassicalConnection,
  ClassicalScope,
  RecentObject,
} from '../composables/useClassicalWorkspace'
import type {
  ClassicalObjectItem,
  ClassicalObjectType,
  ClassicalObjectsController,
} from '../composables/useClassicalObjects'
import { dbTypeLabel } from '@/utils/dbType'

export interface QuickObjectPayload {
  connId: string
  connName?: string
  schema: string
  tableName: string
  dbType: string
  objType?: string
}

interface QuickItem {
  kind: 'object' | 'recent' | 'conn' | 'command'
  key: string
  label: string
  sublabel: string
  section?: string
  objType?: string
  connId?: string
  connName?: string
  schema?: string
  tableName?: string
  dbType?: string
  command?: string
  indices: number[]
}

interface RowEntry {
  type: 'header'
  key: string
  label: string
}

interface ItemEntry {
  type: 'item'
  key: string
  index: number
  item: QuickItem
}

const props = defineProps<{
  query: string
  scope: ClassicalScope
  connections: ClassicalConnection[]
  recentObjects: RecentObject[]
  objects: ClassicalObjectsController
}>()

const emit = defineEmits<{
  'open-data-browser': [payload: QuickObjectPayload]
  'generate-query': [payload: QuickObjectPayload]
  'open-structure': [payload: QuickObjectPayload]
  'select-connection': [connId: string]
  'run-command': [command: string]
}>()

const COMMANDS = [
  { command: 'new-query', label: '新建查询' },
  { command: 'toggle-theme', label: '切换主题' },
  { command: 'toggle-panel', label: '折叠 / 展开对象面板' },
  { command: 'refresh-connection', label: '刷新当前连接' },
  { command: 'toggle-focus', label: '进入 / 退出专注模式' },
  { command: 'open-toolbox', label: '打开工具箱' },
  { command: 'open-global-search', label: '打开全局搜索' },
  { command: 'open-settings', label: '打开设置' },
]

const OBJ_TYPE_LABEL: Record<string, string> = {
  table: '表',
  view: '视图',
  procedure: '存储过程',
  function: '函数',
  trigger: '触发器',
  event: '事件',
}

const listRef = ref<HTMLElement | null>(null)
const selectedIndex = ref(0)
const loadTick = ref(0)

const trimmedQuery = computed(() => String(props.query || '').trim())
const mode = computed<'conn' | 'command' | 'object'>(() => {
  if (trimmedQuery.value.startsWith('@')) return 'conn'
  if (trimmedQuery.value.startsWith('>')) return 'command'
  return 'object'
})
const keyword = computed(() =>
  mode.value === 'object' ? trimmedQuery.value : trimmedQuery.value.slice(1).trim()
)

function range(start: number, length: number) {
  return Array.from({ length }, (_, i) => start + i)
}

function fuzzyMatch(text: string, query: string): { score: number; indices: number[] } | null {
  const t = String(text || '').toLowerCase()
  const q = String(query || '').toLowerCase()
  if (!q) return { score: 0, indices: [] }
  if (t.startsWith(q)) {
    return { score: 1000 - (t.length - q.length) * 0.1, indices: range(0, q.length) }
  }
  const idx = t.indexOf(q)
  if (idx >= 0) {
    return { score: 500 - idx * 2 - (t.length - q.length) * 0.1, indices: range(idx, q.length) }
  }
  const indices: number[] = []
  let qi = 0
  for (let i = 0; i < t.length && qi < q.length; i++) {
    if (t[i] === q[qi]) {
      indices.push(i)
      qi++
    }
  }
  if (qi < q.length) return null
  const first = indices[0]
  const last = indices[indices.length - 1]
  return {
    score: 100 - first * 2 - (last - first) * 0.5 - (t.length - q.length) * 0.1,
    indices,
  }
}

function connOf(connId: string) {
  return props.connections.find((c) => c.id === connId) || null
}

function connNameOf(connId: string) {
  return connOf(connId)?.name || props.scope.connName || ''
}

function connDbTypeOf(connId: string) {
  return connOf(connId)?.dbType || (connId === props.scope.connId ? props.scope.dbType : '') || ''
}

function payloadOf(item: {
  connId?: string
  connName?: string
  schema?: string
  tableName?: string
  dbType?: string
  objType?: string
}): QuickObjectPayload {
  return {
    connId: item.connId || props.scope.connId,
    connName: item.connName || '',
    schema: item.schema || props.scope.schema,
    tableName: item.tableName || '',
    dbType: item.dbType || props.scope.dbType,
    objType: item.objType,
  }
}

const loadedObjects = computed(() => {
  void loadTick.value
  return props.objects.objectsForCurrentScope()
})

const connItems = computed<QuickItem[]>(() => {
  const kw = keyword.value
  const entries: { conn: ClassicalConnection; score: number; indices: number[] }[] = []
  props.connections.forEach((conn) => {
    if (!kw) {
      entries.push({ conn, score: 0, indices: [] })
      return
    }
    const byName = fuzzyMatch(conn.name || conn.id, kw)
    if (byName) {
      entries.push({ conn, score: byName.score, indices: byName.indices })
      return
    }
    const byType = fuzzyMatch(conn.dbType || '', kw)
    if (byType) {
      entries.push({ conn, score: byType.score, indices: [] })
    }
  })
  entries.sort((a, b) => b.score - a.score)
  return entries.map(({ conn, indices }) => ({
    kind: 'conn',
    key: `conn-${conn.id}`,
    label: conn.name || conn.id,
    sublabel: [dbTypeLabel(conn.dbType), conn.dirName, conn.host].filter(Boolean).join(' · '),
    connId: conn.id,
    indices,
  }))
})

const commandItems = computed<QuickItem[]>(() => {
  const kw = keyword.value
  const entries: { command: string; label: string; score: number; indices: number[] }[] = []
  COMMANDS.forEach((cmd) => {
    if (!kw) {
      entries.push({ ...cmd, score: 0, indices: [] })
      return
    }
    const matched = fuzzyMatch(cmd.label, kw)
    if (matched) entries.push({ ...cmd, score: matched.score, indices: matched.indices })
  })
  entries.sort((a, b) => b.score - a.score)
  return entries.map((cmd) => ({
    kind: 'command',
    key: `cmd-${cmd.command}`,
    label: cmd.label,
    sublabel: '命令',
    command: cmd.command,
    indices: cmd.indices,
  }))
})

const objectItems = computed<QuickItem[]>(() => {
  const kw = keyword.value
  const scope = props.scope

  const currentObjects: { item: ClassicalObjectItem; indices: number[]; score: number }[] = []
  if (kw) {
    const loaded = loadedObjects.value
    const all: ClassicalObjectItem[] = [
      ...loaded.tables,
      ...loaded.views,
      ...Object.values(loaded.others).flat(),
    ]
    all.forEach((item) => {
      const matched = fuzzyMatch(item.name, kw)
      if (matched) currentObjects.push({ item, indices: matched.indices, score: matched.score })
    })
    currentObjects.sort((a, b) => {
      if (b.score !== a.score) return b.score - a.score
      return a.item.name.length - b.item.name.length
    })
    return currentObjects.map(({ item, indices }) => ({
      kind: 'object',
      key: `obj-${item.objType}-${item.name}`,
      label: item.name,
      sublabel: [scope.schema, OBJ_TYPE_LABEL[item.objType] || item.objType, item.comment]
        .filter(Boolean)
        .join(' · '),
      section: '匹配',
      objType: item.objType,
      connId: scope.connId,
      connName: scope.connName,
      schema: scope.schema,
      tableName: item.name,
      dbType: scope.dbType,
      indices,
    }))
  }

  // 空输入：先展示全部连接的最近访问，其次当前 schema 常用对象
  const items: QuickItem[] = []
  const recentKeys = new Set<string>()
  const knownConnIds = new Set(props.connections.map((c) => c.id))
  props.recentObjects.forEach((recent) => {
    if (knownConnIds.size > 0 && !knownConnIds.has(recent.connId)) return
    const key = `${recent.connId}::${recent.schema}::${recent.tableName}`
    if (recentKeys.has(key)) return
    recentKeys.add(key)
    const cName = connNameOf(recent.connId)
    items.push({
      kind: 'recent',
      key: `recent-${key}`,
      label: recent.tableName,
      sublabel: [cName, recent.schema].filter(Boolean).join(' · '),
      section: '最近',
      objType: 'table',
      connId: recent.connId,
      connName: cName,
      schema: recent.schema,
      tableName: recent.tableName,
      dbType: connDbTypeOf(recent.connId),
      indices: [],
    })
  })

  const loaded = loadedObjects.value
  const allCurrent: ClassicalObjectItem[] = [
    ...loaded.tables,
    ...loaded.views,
    ...Object.values(loaded.others).flat(),
  ]
  allCurrent.forEach((item) => {
    const key = `${scope.connId}::${scope.schema}::${item.name}`
    if (recentKeys.has(key)) return
    recentKeys.add(key)
    items.push({
      kind: 'object',
      key: `obj-${item.objType}-${item.name}`,
      label: item.name,
      sublabel: [scope.schema, OBJ_TYPE_LABEL[item.objType] || item.objType, item.comment]
        .filter(Boolean)
        .join(' · '),
      section: '当前对象',
      objType: item.objType,
      connId: scope.connId,
      connName: scope.connName,
      schema: scope.schema,
      tableName: item.name,
      dbType: scope.dbType,
      indices: [],
    })
  })
  return items
})

const items = computed<QuickItem[]>(() => {
  if (mode.value === 'conn') return connItems.value
  if (mode.value === 'command') return commandItems.value
  return objectItems.value
})

const rows = computed<(RowEntry | ItemEntry)[]>(() => {
  const out: (RowEntry | ItemEntry)[] = []
  let lastSection = ''
  items.value.forEach((item, index) => {
    const section = mode.value === 'object' ? item.section || '' : ''
    if (section && section !== lastSection) {
      out.push({ type: 'header', key: `h-${section}`, label: section })
      lastSection = section
    }
    out.push({ type: 'item', key: `i-${item.key}`, index, item })
  })
  return out
})

const emptyHint = computed(() => {
  if (mode.value === 'object' && keyword.value) {
    return '没有找到，按 Ctrl+K 跨连接全局搜索'
  }
  if (mode.value === 'conn' && keyword.value) return '没有匹配的连接'
  if (mode.value === 'command' && keyword.value) return '没有匹配的命令'
  if (mode.value === 'object' && !props.scope.connId) return '请先选择连接'
  return '没有找到匹配项'
})

function itemIcon(item: QuickItem) {
  if (item.kind === 'conn') return Connection
  if (item.kind === 'command') return Operation
  const type = (item.objType || 'table') as ClassicalObjectType
  switch (type) {
    case 'view':
      return View
    case 'procedure':
      return Operation
    case 'function':
      return SetUp
    case 'trigger':
      return Pointer
    case 'event':
      return Timer
    default:
      return Grid
  }
}

function splitSegments(text: string, indices: number[]): { text: string; match: boolean }[] {
  if (!indices || indices.length === 0) return [{ text, match: false }]
  const set = new Set(indices)
  const parts: { text: string; match: boolean }[] = []
  let buf = ''
  let curMatch = false
  for (let i = 0; i < text.length; i++) {
    const m = set.has(i)
    if (i === 0) {
      curMatch = m
      buf = text[i]
      continue
    }
    if (m === curMatch) {
      buf += text[i]
    } else {
      parts.push({ text: buf, match: curMatch })
      buf = text[i]
      curMatch = m
    }
  }
  if (buf) parts.push({ text: buf, match: curMatch })
  return parts
}

function scrollSelected() {
  nextTick(() => {
    const el = listRef.value?.querySelector('.qo-item.is-selected') as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function moveSelection(delta: number) {
  const len = items.value.length
  if (len === 0) return
  selectedIndex.value = (selectedIndex.value + delta + len) % len
  scrollSelected()
}

function activate(modifiers: { ctrl?: boolean; meta?: boolean; shift?: boolean } = {}) {
  const item = items.value[selectedIndex.value]
  if (!item) return
  if (item.kind === 'command') {
    emit('run-command', item.command || '')
    return
  }
  if (item.kind === 'conn') {
    emit('select-connection', item.connId || '')
    return
  }
  const payload = payloadOf(item)
  if (modifiers.ctrl || modifiers.meta) {
    emit('generate-query', payload)
    return
  }
  if (modifiers.shift) {
    emit('open-structure', payload)
    return
  }
  emit('open-data-browser', payload)
}

function onClick(index: number) {
  selectedIndex.value = index
  activate({})
}

async function refreshLoaded() {
  const s = props.scope
  if (!s.connId || !s.schema) return
  await props.objects.ensureAllLoaded(s.connId, s.schema, s.dbType)
  loadTick.value++
}

watch(
  () => props.query,
  () => {
    selectedIndex.value = 0
  }
)

watch(
  () => [props.scope.connId, props.scope.schema, props.scope.dbType],
  () => refreshLoaded()
)

watch(
  () => [
    props.objects.tables.value,
    props.objects.views.value,
    props.objects.others.procedure,
    props.objects.others.function,
    props.objects.others.trigger,
    props.objects.others.event,
  ],
  () => {
    loadTick.value++
  }
)

watch(
  () => items.value.length,
  (len) => {
    if (selectedIndex.value >= len) selectedIndex.value = 0
  }
)

onMounted(() => {
  refreshLoaded()
})

defineExpose({ moveSelection, activate })
</script>

<style scoped>
.quick-open-list {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  padding: 6px;
}

.qo-section {
  flex-shrink: 0;
  padding: 8px 8px 4px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-tertiary);
  letter-spacing: 0.4px;
}

.qo-item {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 8px;
  border-radius: 6px;
  cursor: pointer;
  transition: background-color 0.12s ease;
}

.qo-item:hover {
  background: var(--bg-hover);
}

.qo-item.is-selected {
  background: var(--bg-active);
}

.qo-icon {
  color: var(--text-tertiary);
  flex-shrink: 0;
}

.qo-item.is-selected .qo-icon {
  color: var(--accent-color);
}

.qo-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  color: var(--text-primary);
}

.qo-hit {
  background: rgba(64, 158, 255, 0.24);
  color: inherit;
  border-radius: 2px;
  padding: 0 1px;
}

.qo-sub {
  flex-shrink: 1;
  min-width: 0;
  max-width: 55%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
  color: var(--text-tertiary);
}

.qo-enter {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-placeholder);
  opacity: 0;
}

.qo-item.is-selected .qo-enter {
  opacity: 1;
  color: var(--accent-color);
}

.qo-empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 12px;
  text-align: center;
  font-size: 12.5px;
  color: var(--text-tertiary);
}
</style>
