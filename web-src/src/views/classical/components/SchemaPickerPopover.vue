<template>
  <template v-if="visible">
    <div
      class="sp-mask"
      @mousedown.self="$emit('close')"
      @contextmenu.prevent="$emit('close')"
    ></div>
    <div
      class="sp-panel"
      :style="panelStyle"
      role="dialog"
      aria-label="选择连接与 Schema 新建 SQL 查询"
    >
      <div class="sp-head">
        <span class="sp-title">新建 SQL 查询</span>
        <span class="sp-tip">请选择连接与 Schema 打开 SQL 查询</span>
      </div>

      <div class="sp-body">
        <div class="sp-pane sp-conns" :style="{ width: connPaneWidth + 'px' }">
          <div class="sp-search">
            <el-input
              ref="connSearchInputRef"
              v-model="connKeyword"
              size="small"
              placeholder="搜索连接…"
              clearable
              aria-label="搜索连接"
              @keydown="onConnKeydown"
            >
              <template #prefix><el-icon :size="12"><Search /></el-icon></template>
            </el-input>
          </div>
          <div ref="connListRef" class="sp-conns-scroll" role="listbox" aria-label="连接列表">
            <div v-if="connections.length === 0" class="sp-state">暂无可用连接</div>
            <div v-else-if="connFiltered.length === 0" class="sp-state">无匹配连接</div>
            <template v-else>
              <button
                v-for="(conn, idx) in connFiltered"
                :key="conn.id"
                type="button"
                tabindex="-1"
                class="sp-conn-item"
                :class="{
                  'is-selected': conn.id === selectedConnId,
                  'is-highlighted': idx === connActiveIndex,
                }"
                role="option"
                :aria-selected="conn.id === selectedConnId"
                :data-cidx="idx"
                :title="`${conn.name || conn.id}${conn.dirName ? ' · ' + conn.dirName : ''}`"
                @mouseenter="connActiveIndex = idx"
                @click="selectConnection(conn)"
              >
                <span class="sp-conn-dot" :style="{ background: colorOf(conn.id) }"></span>
                <span class="sp-conn-name">{{ conn.name || conn.id }}</span>
                <el-icon v-if="conn.id === selectedConnId" :size="11" class="sp-conn-check"><Check /></el-icon>
              </button>
            </template>
          </div>
        </div>

        <div
          class="sp-resizer"
          :class="{ 'is-dragging': resizing }"
          role="separator"
          aria-orientation="vertical"
          aria-label="调整连接列表宽度"
          @mousedown.prevent="startResize"
        ></div>

        <div class="sp-pane sp-schemas">
          <div class="sp-search">
            <el-input
              ref="searchInputRef"
              v-model="keyword"
              size="small"
              placeholder="搜索 Schema…"
              clearable
              aria-label="搜索 Schema"
              @keydown="onSearchKeydown"
            >
              <template #prefix><el-icon :size="12"><Search /></el-icon></template>
            </el-input>
          </div>
          <div ref="listRef" class="sp-list" role="listbox" aria-label="Schema 列表">
            <div v-if="connLoading && connSchemas.length === 0" class="sp-state">
              <el-icon class="is-loading" :size="13"><Loading /></el-icon>
              <span>加载中…</span>
            </div>
            <button
              v-else-if="connError && connSchemas.length === 0"
              type="button"
              class="sp-state sp-state-error"
              @click="$emit('load-schemas', selectedConnId, true)"
            >
              加载失败，点击重试
            </button>
            <div v-else-if="filtered.length === 0" class="sp-state">
              {{ keyword.trim() ? '无匹配 Schema' : '当前连接下暂无 Schema' }}
            </div>
            <template v-else>
              <button
                v-for="(s, idx) in filtered"
                :key="s.label"
                type="button"
                tabindex="-1"
                class="sp-item"
                :class="{
                  'is-current': isCurrentSchema(s),
                  'is-highlighted': idx === activeIndex,
                }"
                role="option"
                :aria-selected="isCurrentSchema(s)"
                :data-idx="idx"
                :title="s.label"
                @mouseenter="activeIndex = idx"
                @click="pick(s)"
              >
                <el-icon :size="13" class="sp-item-icon"><Coin /></el-icon>
                <span class="sp-item-label">{{ s.label }}</span>
                <span v-if="isCurrentSchema(s)" class="sp-current-tag">当前</span>
              </button>
            </template>
          </div>
        </div>
      </div>
    </div>
  </template>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Check, Coin, Loading, Search } from '@element-plus/icons-vue'
import { useTheme } from '@/utils/useTheme'
import { connectionColor } from '../utils/connectionColor'
import type {
  ClassicalConnection,
  ClassicalScope,
  SchemaOption,
} from '../composables/useClassicalWorkspace'

const PANEL_WIDTH = 320
const MIN_CONN_WIDTH = 80
const MIN_SCHEMA_WIDTH = 130

const props = defineProps<{
  visible: boolean
  anchor: { left: number; top: number; right: number; bottom: number } | null
  connections: ClassicalConnection[]
  currentConnId: string
  currentSchema: string
  schemasByConn: Record<string, SchemaOption[]>
  schemasLoadingByConn: Record<string, boolean>
  schemasErrorByConn: Record<string, string>
}>()

const emit = defineEmits<{
  select: [scope: ClassicalScope]
  close: []
  'load-schemas': [connId: string, force: boolean]
}>()

const { currentTheme } = useTheme()
const colorOf = (connId: string) => connectionColor(connId, currentTheme.value === 'dark')

const selectedConnId = ref('')
const connKeyword = ref('')
const connActiveIndex = ref(0)
const keyword = ref('')
const activeIndex = ref(0)
const connSearchInputRef = ref<any>(null)
const searchInputRef = ref<any>(null)
const connListRef = ref<HTMLElement | null>(null)
const listRef = ref<HTMLElement | null>(null)
const connPaneWidth = ref(120)
const resizing = ref(false)
let resizeStartX = 0
let resizeStartWidth = 0

const selectedConn = computed(
  () => props.connections.find((c) => c.id === selectedConnId.value) || null
)
const connSchemas = computed(() => props.schemasByConn[selectedConnId.value] || [])
const connLoading = computed(() => !!props.schemasLoadingByConn[selectedConnId.value])
const connError = computed(() => props.schemasErrorByConn[selectedConnId.value] || '')

const connFiltered = computed(() => {
  const kw = connKeyword.value.trim().toLowerCase()
  if (!kw) return props.connections
  return props.connections.filter((c) => {
    const text = [c.name, c.id, c.dbType].filter(Boolean).join(' ').toLowerCase()
    return text.includes(kw)
  })
})

const panelWidth = computed(() => Math.min(PANEL_WIDTH, Math.max(240, window.innerWidth - 16)))

const panelStyle = computed(() => {
  const vw = window.innerWidth
  const vh = window.innerHeight
  const a = props.anchor
  let left = a ? a.left : 16
  const top = a ? a.bottom + 4 : 48
  const width = panelWidth.value
  if (left + width > vw - 8) left = vw - width - 8
  left = Math.max(8, left)
  const maxHeight = Math.max(160, Math.min(260, vh - top - 10))
  return {
    left: `${left}px`,
    top: `${top}px`,
    width: `${width}px`,
    maxHeight: `${maxHeight}px`,
  }
})

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return connSchemas.value
  return connSchemas.value.filter((s) => s.label.toLowerCase().includes(kw))
})

function isCurrentSchema(s: SchemaOption) {
  return selectedConnId.value === props.currentConnId && s.label === props.currentSchema
}

function resetConnHighlight() {
  const list = connFiltered.value
  const idx = list.findIndex((c) => c.id === selectedConnId.value)
  connActiveIndex.value = idx >= 0 ? idx : 0
}

function resetHighlight() {
  const list = filtered.value
  let idx = 0
  if (selectedConnId.value === props.currentConnId) {
    const cur = list.findIndex((s) => s.label === props.currentSchema)
    if (cur >= 0) idx = cur
  }
  activeIndex.value = idx
}

function ensureLoaded(connId: string) {
  if (!connId) return
  if (props.schemasByConn[connId] !== undefined) return
  if (props.schemasLoadingByConn[connId] || props.schemasErrorByConn[connId]) return
  emit('load-schemas', connId, false)
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
      const currentExists = props.connections.some((c) => c.id === props.currentConnId)
      const initial = currentExists ? props.currentConnId : props.connections[0]?.id || ''
      selectedConnId.value = initial
      connKeyword.value = ''
      keyword.value = ''
      resetConnHighlight()
      resetHighlight()
      ensureLoaded(initial)
      nextTick(() => searchInputRef.value?.focus?.())
    } else {
      connKeyword.value = ''
      keyword.value = ''
      stopResize()
    }
  }
)

watch(connKeyword, () => {
  resetConnHighlight()
})

watch(keyword, () => {
  resetHighlight()
})

watch(connSchemas, () => {
  if (props.visible) resetHighlight()
})

watch([connActiveIndex, connKeyword], () => {
  nextTick(() => {
    const el = connListRef.value?.querySelector(`[data-cidx="${connActiveIndex.value}"]`) as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest' })
  })
})

watch([activeIndex, selectedConnId, keyword], () => {
  nextTick(() => {
    const el = listRef.value?.querySelector(`[data-idx="${activeIndex.value}"]`) as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest' })
  })
})

function onResizeMove(e: MouseEvent) {
  const maxWidth = Math.max(MIN_CONN_WIDTH, panelWidth.value - MIN_SCHEMA_WIDTH)
  const next = resizeStartWidth + (e.clientX - resizeStartX)
  connPaneWidth.value = Math.min(maxWidth, Math.max(MIN_CONN_WIDTH, next))
}

function stopResize() {
  if (!resizing.value) return
  resizing.value = false
  document.body.style.userSelect = ''
  window.removeEventListener('mousemove', onResizeMove)
  window.removeEventListener('mouseup', stopResize)
}

function startResize(e: MouseEvent) {
  resizeStartX = e.clientX
  resizeStartWidth = connPaneWidth.value
  resizing.value = true
  document.body.style.userSelect = 'none'
  window.addEventListener('mousemove', onResizeMove)
  window.addEventListener('mouseup', stopResize)
}

function selectConnection(conn: ClassicalConnection) {
  if (!conn?.id) return
  if (selectedConnId.value !== conn.id) {
    selectedConnId.value = conn.id
    keyword.value = ''
  }
  if (connKeyword.value) connKeyword.value = ''
  ensureLoaded(conn.id)
  resetConnHighlight()
  resetHighlight()
  nextTick(() => {
    searchInputRef.value?.focus?.()
  })
}

function pick(s: SchemaOption) {
  const conn = selectedConn.value
  if (!conn || !s?.label) return
  emit('select', {
    connId: conn.id,
    connName: conn.name || conn.id,
    dbType: conn.dbType || s.dbType || '',
    schema: s.label,
  })
}

function onConnKeydown(e: Event | KeyboardEvent) {
  const evt = e as KeyboardEvent
  const list = connFiltered.value
  if (evt.key === 'ArrowDown') {
    evt.preventDefault()
    if (list.length) connActiveIndex.value = (connActiveIndex.value + 1) % list.length
  } else if (evt.key === 'ArrowUp') {
    evt.preventDefault()
    if (list.length) connActiveIndex.value = (connActiveIndex.value - 1 + list.length) % list.length
  } else if (evt.key === 'Enter') {
    evt.preventDefault()
    const target = list[connActiveIndex.value]
    if (target) selectConnection(target)
  }
}

function onSearchKeydown(e: Event | KeyboardEvent) {
  const evt = e as KeyboardEvent
  const list = filtered.value
  if (evt.key === 'ArrowDown') {
    evt.preventDefault()
    if (list.length) activeIndex.value = (activeIndex.value + 1) % list.length
  } else if (evt.key === 'ArrowUp') {
    evt.preventDefault()
    if (list.length) activeIndex.value = (activeIndex.value - 1 + list.length) % list.length
  } else if (evt.key === 'Enter') {
    evt.preventDefault()
    const target = list[activeIndex.value]
    if (target) pick(target)
  }
}

function onWindowKeydown(e: KeyboardEvent) {
  if (!props.visible) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
      window.addEventListener('keydown', onWindowKeydown, true)
    } else {
      window.removeEventListener('keydown', onWindowKeydown, true)
    }
  }
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKeydown, true)
  stopResize()
})
</script>

<style scoped>
.sp-mask {
  position: fixed;
  inset: 0;
  z-index: 2550;
  background: transparent;
}

.sp-panel {
  position: fixed;
  z-index: 2551;
  display: flex;
  flex-direction: column;
  border-radius: 8px;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.16), 0 2px 6px rgba(0, 0, 0, 0.05);
  overflow: hidden;
  transform-origin: top left;
  animation: sp-pop-in 0.14s ease-out;
}

@keyframes sp-pop-in {
  from {
    opacity: 0;
    transform: translateY(-4px) scale(0.98);
  }
  to {
    opacity: 1;
    transform: translateY(0) scale(1);
  }
}

@media (prefers-reduced-motion: reduce) {
  .sp-panel {
    animation: none;
  }
}

.sp-head {
  display: flex;
  align-items: baseline;
  gap: 6px;
  flex-shrink: 0;
  padding: 5px 8px 4px;
  border-bottom: 1px solid var(--border-secondary);
}

.sp-title {
  flex-shrink: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}

.sp-tip {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  color: var(--text-tertiary);
}

.sp-body {
  display: flex;
  flex: 0 1 176px;
  min-height: 96px;
  min-width: 0;
}

.sp-pane {
  display: flex;
  flex-direction: column;
  min-height: 0;
  min-width: 0;
}

.sp-conns {
  flex: 0 0 auto;
  border-right: 1px solid var(--border-secondary);
}

.sp-resizer {
  flex: 0 0 4px;
  width: 4px;
  cursor: col-resize;
  background: transparent;
  transition: background-color 0.12s ease;
}

.sp-resizer:hover {
  background: var(--border-primary);
}

.sp-resizer.is-dragging {
  background: var(--accent-color);
}

.sp-schemas {
  flex: 1;
}

.sp-search {
  flex-shrink: 0;
  padding: 4px 4px 2px;
}

.sp-search :deep(.el-input__wrapper) {
  min-height: 22px;
  padding: 0 5px;
  border-radius: 4px;
  box-sizing: border-box;
}

.sp-search :deep(.el-input__inner) {
  height: 20px;
  line-height: 20px;
  font-size: 11.5px;
}

.sp-conns-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 0 3px 4px;
  scrollbar-width: thin;
}

.sp-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 0 3px 4px;
  scrollbar-width: thin;
}

.sp-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  padding: 10px 4px;
  border: none;
  background: transparent;
  font-size: 11px;
  color: var(--text-tertiary);
  text-align: center;
}

.sp-state-error {
  color: var(--danger-color, #f56c6c);
  cursor: pointer;
}

.sp-state-error:hover {
  text-decoration: underline;
}

.sp-conn-item,
.sp-item {
  display: flex;
  align-items: center;
  gap: 5px;
  width: 100%;
  height: 24px;
  padding: 0 5px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-primary);
  font-size: 11.5px;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.sp-conn-item:hover,
.sp-conn-item:focus-visible,
.sp-conn-item.is-highlighted,
.sp-item.is-highlighted {
  background: var(--bg-hover);
}

.sp-conn-item.is-selected {
  background: var(--bg-active);
  color: var(--accent-color);
  font-weight: 500;
}

.sp-conn-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.sp-conn-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sp-conn-check {
  flex-shrink: 0;
  color: var(--accent-color);
}

.sp-item-icon {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

.sp-item-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sp-item.is-current {
  color: var(--accent-color);
  font-weight: 500;
}

.sp-item.is-current .sp-item-icon {
  color: var(--accent-color);
}

.sp-item.is-current.is-highlighted {
  background: var(--bg-active);
}

.sp-current-tag {
  flex-shrink: 0;
  padding: 0 3px;
  height: 14px;
  line-height: 14px;
  border-radius: 7px;
  background: var(--bg-active);
  color: var(--accent-color);
  font-size: 9.5px;
  font-weight: 400;
}

.sp-item.is-current.is-highlighted .sp-current-tag {
  background: var(--bg-primary);
}
</style>
