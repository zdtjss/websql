<template>
  <Teleport to="body">
    <Transition name="finder">
      <div v-if="visible" class="finder-mask" @mousedown.self="close">
        <div
          ref="panelRef"
          class="finder-panel"
          :class="{ 'is-dragging': dragging }"
          :style="panelStyle"
          role="dialog"
          aria-modal="true"
          aria-label="查找"
          @click.capture="onPanelClickCapture"
        >
          <div class="finder-head" @mousedown="onHeadMouseDown">
            <div class="finder-tabs" role="tablist" aria-label="查找类型">
              <button
                type="button"
                class="finder-tab"
                :class="{ 'is-active': activeTab === 'jump' }"
                role="tab"
                :aria-selected="activeTab === 'jump'"
                @click="switchTab('jump')"
              >
                跳转
              </button>
              <button
                type="button"
                class="finder-tab"
                :class="{ 'is-active': activeTab === 'global' }"
                role="tab"
                :aria-selected="activeTab === 'global'"
                @click="switchTab('global')"
              >
                全局搜索
              </button>
            </div>

            <div v-if="activeTab === 'jump'" class="finder-search">
              <el-icon :size="15" class="finder-search-icon"><Search /></el-icon>
              <el-input
                ref="inputRef"
                v-model="keyword"
                class="finder-input"
                placeholder="搜索表 / 视图，输入 @ 切换连接，> 执行命令…"
                clearable
                aria-label="快速跳转搜索"
                @keydown="onInputKeydown"
              />
            </div>
            <div v-else class="finder-head-desc">跨连接搜索表、视图、列与索引</div>

            <button type="button" class="finder-esc" aria-label="关闭" title="关闭 (Esc)" @click="close">
              <el-icon :size="14"><Close /></el-icon>
            </button>
          </div>

          <div v-if="activeTab === 'jump'" class="finder-body">
            <QuickOpenList
              ref="quickRef"
              :query="keyword"
              :scope="scope"
              :connections="connections"
              :recent-objects="recentObjects"
              :objects="objects"
              @open-data-browser="onOpenDataBrowser"
              @generate-query="onGenerateQuery"
              @open-structure="onOpenStructure"
              @select-connection="onSelectConnection"
              @run-command="onRunCommand"
            />
          </div>
          <div v-else class="finder-body finder-global-body">
            <GlobalSearchDialog
              v-model="globalVisible"
              :conn-id="scope.connId"
              :schema="scope.schema"
              @select="onGlobalSelect"
            />
          </div>

          <div class="finder-foot">
            <template v-if="activeTab === 'jump'">
              <span>↑↓ 选择 · Enter 浏览数据 · Ctrl+Enter 生成查询 · Shift+Enter 结构</span>
              <span>@ 切换连接 · &gt; 命令 · Ctrl+K 全局搜索</span>
            </template>
            <template v-else>
              <span>Enter 搜索 · 选择连接 / Schema 缩小范围</span>
              <span>Ctrl+K 全局搜索</span>
            </template>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Close, Search } from '@element-plus/icons-vue'
import GlobalSearchDialog from '@/components/db-tools/GlobalSearchDialog.vue'
import QuickOpenList, { type QuickObjectPayload } from './QuickOpenList.vue'
import type {
  ClassicalConnection,
  ClassicalScope,
  RecentObject,
} from '../composables/useClassicalWorkspace'
import type { ClassicalObjectsController } from '../composables/useClassicalObjects'

const props = withDefaults(defineProps<{
  visible: boolean
  initialTab?: 'jump' | 'global'
  scope: ClassicalScope
  connections: ClassicalConnection[]
  recentObjects: RecentObject[]
  objects: ClassicalObjectsController
}>(), {
  initialTab: 'jump',
})

const emit = defineEmits<{
  'update:visible': [visible: boolean]
  'select-connection': [connId: string]
  'open-data-browser': [payload: QuickObjectPayload]
  'generate-query': [payload: QuickObjectPayload]
  'open-structure': [payload: QuickObjectPayload]
  'run-command': [command: string]
  'global-select': [obj: any]
}>()

const activeTab = ref<'jump' | 'global'>('jump')
const keyword = ref('')
const globalVisible = ref(false)
const inputRef = ref<any>(null)
const quickRef = ref<InstanceType<typeof QuickOpenList> | null>(null)
const panelRef = ref<HTMLElement | null>(null)

const dragX = ref(0)
const dragY = ref(0)
const dragging = ref(false)
const DRAG_THRESHOLD = 3
const VIEWPORT_MARGIN = 8
let dragStartX = 0
let dragStartY = 0
let dragOriginX = 0
let dragOriginY = 0
let dragBaseLeft = 0
let dragBaseTop = 0
let dragWidth = 0
let dragHeight = 0
let suppressClick = false

const panelStyle = computed(
  () => `--finder-drag-x:${dragX.value}px;--finder-drag-y:${dragY.value}px`
)

function clampOffset(value: number, min: number, max: number) {
  if (min > max) return min
  return Math.min(max, Math.max(min, value))
}

function onHeadMouseDown(e: MouseEvent) {
  if (e.button !== 0) return
  const target = e.target as HTMLElement | null
  // 搜索输入区域保持文本输入/选择行为，不作为拖动手柄
  if (target?.closest('input, textarea, .el-input, .finder-search')) return
  const panel = panelRef.value
  if (!panel) return
  const rect = panel.getBoundingClientRect()
  dragStartX = e.clientX
  dragStartY = e.clientY
  dragOriginX = dragX.value
  dragOriginY = dragY.value
  dragBaseLeft = rect.left - dragX.value
  dragBaseTop = rect.top - dragY.value
  dragWidth = rect.width
  dragHeight = rect.height
  window.addEventListener('mousemove', onDragMove)
  window.addEventListener('mouseup', stopDrag)
}

function onDragMove(e: MouseEvent) {
  const rawX = e.clientX - dragStartX
  const rawY = e.clientY - dragStartY
  if (!dragging.value) {
    if (Math.abs(rawX) < DRAG_THRESHOLD && Math.abs(rawY) < DRAG_THRESHOLD) return
    dragging.value = true
    document.body.style.userSelect = 'none'
    document.body.style.cursor = 'grabbing'
  }
  const minX = VIEWPORT_MARGIN - dragBaseLeft
  const maxX = window.innerWidth - VIEWPORT_MARGIN - dragWidth - dragBaseLeft
  const minY = VIEWPORT_MARGIN - dragBaseTop
  const maxY = window.innerHeight - VIEWPORT_MARGIN - dragHeight - dragBaseTop
  dragX.value = clampOffset(dragOriginX + rawX, minX, maxX)
  dragY.value = clampOffset(dragOriginY + rawY, minY, maxY)
}

function stopDrag() {
  window.removeEventListener('mousemove', onDragMove)
  window.removeEventListener('mouseup', stopDrag)
  if (!dragging.value) return
  dragging.value = false
  document.body.style.userSelect = ''
  document.body.style.cursor = ''
  // 拖动结束后拦截紧随其后的 click，避免误触标签页/按钮
  suppressClick = true
  window.setTimeout(() => {
    suppressClick = false
  }, 0)
}

function onPanelClickCapture(e: MouseEvent) {
  if (!suppressClick) return
  e.preventDefault()
  e.stopPropagation()
  suppressClick = false
}

function resetDrag() {
  stopDrag()
  dragX.value = 0
  dragY.value = 0
}

function close() {
  emit('update:visible', false)
}

function focusInput() {
  nextTick(() => {
    if (activeTab.value === 'jump') inputRef.value?.focus?.()
  })
}

function syncGlobalVisible() {
  const shouldShow = props.visible && activeTab.value === 'global'
  if (globalVisible.value !== shouldShow) globalVisible.value = shouldShow
}

function switchTab(tab: 'jump' | 'global') {
  if (activeTab.value === tab) return
  activeTab.value = tab
  syncGlobalVisible()
  focusInput()
}

function onInputKeydown(evt: Event | KeyboardEvent) {
  const e = evt as KeyboardEvent
  if (e.isComposing) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    quickRef.value?.moveSelection(1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    quickRef.value?.moveSelection(-1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    quickRef.value?.activate({
      ctrl: e.ctrlKey || e.metaKey,
      shift: e.shiftKey,
    })
  } else if (e.key === 'Escape') {
    e.preventDefault()
    close()
  }
}

function onOpenDataBrowser(payload: QuickObjectPayload) {
  emit('open-data-browser', payload)
  close()
}

function onGenerateQuery(payload: QuickObjectPayload) {
  emit('generate-query', payload)
  close()
}

function onOpenStructure(payload: QuickObjectPayload) {
  emit('open-structure', payload)
  close()
}

function onSelectConnection(connId: string) {
  emit('select-connection', connId)
  close()
}

function onRunCommand(command: string) {
  emit('run-command', command)
  close()
}

function onGlobalSelect(obj: any) {
  emit('global-select', obj)
  close()
}

function onWindowKeydown(e: KeyboardEvent) {
  if (!props.visible) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    close()
  }
}

watch(
  () => [props.visible, props.initialTab] as const,
  ([visible, initialTab]) => {
    if (visible) {
      activeTab.value = initialTab || 'jump'
      keyword.value = ''
      resetDrag()
      syncGlobalVisible()
      focusInput()
      window.addEventListener('keydown', onWindowKeydown, true)
    } else {
      globalVisible.value = false
      resetDrag()
      window.removeEventListener('keydown', onWindowKeydown, true)
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKeydown, true)
  stopDrag()
})
</script>

<style scoped>
.finder-mask {
  position: fixed;
  inset: 0;
  z-index: 2700;
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: 11vh;
  background: rgba(15, 23, 42, 0.32);
  backdrop-filter: blur(2px);
}

.finder-panel {
  width: 680px;
  max-width: 92vw;
  height: 560px;
  max-height: 78vh;
  display: flex;
  flex-direction: column;
  border-radius: 14px;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.24), 0 4px 16px rgba(0, 0, 0, 0.08);
  overflow: hidden;
  transform: translate(var(--finder-drag-x, 0px), var(--finder-drag-y, 0px));
}

.finder-enter-active,
.finder-leave-active {
  transition: opacity 0.16s ease;
}

.finder-enter-active .finder-panel,
.finder-leave-active .finder-panel {
  transition: transform 0.16s ease;
}

.finder-enter-from,
.finder-leave-to {
  opacity: 0;
}

.finder-enter-from .finder-panel,
.finder-leave-to .finder-panel {
  transform: translateY(-8px) scale(0.985);
}

@media (prefers-reduced-motion: reduce) {
  .finder-enter-active,
  .finder-leave-active,
  .finder-enter-active .finder-panel,
  .finder-leave-active .finder-panel {
    transition: none;
  }
}

.finder-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-secondary);
  flex-shrink: 0;
  cursor: grab;
}

.finder-panel.is-dragging .finder-head {
  cursor: grabbing;
}

.finder-head .finder-search {
  cursor: auto;
}

.finder-tabs {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 8px;
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  flex-shrink: 0;
}

.finder-tab {
  height: 24px;
  padding: 0 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.finder-tab:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.finder-tab.is-active {
  background: var(--bg-active);
  color: var(--accent-color);
  font-weight: 600;
  box-shadow: inset 0 0 0 1px rgba(64, 158, 255, 0.18);
}

.finder-search {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 8px 0 10px;
  border-radius: 8px;
  background: var(--bg-secondary);
  border: 1px solid transparent;
  transition: background-color 0.15s ease, border-color 0.15s ease, box-shadow 0.15s ease;
}

.finder-search:focus-within {
  background: var(--bg-primary);
  border-color: var(--accent-color);
  box-shadow: 0 0 0 3px rgba(64, 158, 255, 0.14);
}

.finder-search-icon {
  color: var(--text-tertiary);
  flex-shrink: 0;
  transition: color 0.15s ease;
}

.finder-search:focus-within .finder-search-icon {
  color: var(--accent-color);
}

.finder-input {
  flex: 1;
  min-width: 0;
}

.finder-input :deep(.el-input__wrapper) {
  padding: 0;
  min-height: 28px;
  background: transparent;
  box-shadow: none;
}

.finder-input :deep(.el-input__wrapper.is-focus) {
  box-shadow: none;
}

.finder-input :deep(.el-input__inner) {
  height: 28px;
  line-height: 28px;
  font-size: 13px;
}

.finder-head-desc {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding-left: 2px;
  font-size: 12px;
  color: var(--text-tertiary);
}

.finder-esc {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: 1px solid var(--border-primary);
  border-radius: 6px;
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  cursor: pointer;
  flex-shrink: 0;
  transition: color 0.15s ease, background-color 0.15s ease, border-color 0.15s ease;
}

.finder-esc:hover {
  color: var(--text-secondary);
  background: var(--bg-hover);
  border-color: var(--border-secondary);
}

.finder-body {
  flex: 1;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.finder-global-body {
  padding: 12px;
  overflow-y: auto;
}

.finder-foot {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 14px;
  border-top: 1px solid var(--border-secondary);
  background: var(--bg-secondary);
  font-size: 11px;
  color: var(--text-tertiary);
  flex-wrap: wrap;
  flex-shrink: 0;
}
</style>
