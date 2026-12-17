<template>
  <div class="tab-bar">
    <div ref="scrollRef" class="tab-scroll" role="tablist" aria-label="已打开页签" @wheel="onWheel">
      <div
        v-for="tab in tabs"
        :key="tab.tabId"
        class="tab-item"
        :class="{ 'is-active': tab.tabId === activeTabId }"
        role="tab"
        :aria-selected="tab.tabId === activeTabId"
        tabindex="0"
        :title="tabTooltip(tab)"
        @click="$emit('update:active-tab-id', tab.tabId)"
        @keyup.enter="$emit('update:active-tab-id', tab.tabId)"
        @mouseup.middle.prevent="$emit('close', tab.tabId)"
        @contextmenu.prevent="openCtxMenu($event, tab)"
      >
        <el-icon :size="14" class="tab-type-icon"><component :is="tabIcon(tab.kind)" /></el-icon>
        <span class="tab-title">{{ tab.title }}</span>
        <span
          v-if="tab.connId"
          class="tab-dot"
          :style="{ background: colorOf(tab.connId) }"
        ></span>
        <button
          type="button"
          class="tab-close"
          :aria-label="`关闭 ${tab.title}`"
          @click.stop="$emit('close', tab.tabId)"
        >
          <el-icon :size="12"><Close /></el-icon>
        </button>
      </div>
    </div>

    <el-tooltip
      :content="connections.length ? '新建 SQL 查询' : '暂无可用连接'"
      placement="bottom"
      :show-after="400"
    >
      <button
        ref="addBtnRef"
        type="button"
        class="tab-add-btn"
        :disabled="connections.length === 0"
        :aria-expanded="pickerVisible"
        aria-haspopup="dialog"
        aria-label="新建 SQL 查询"
        @click="onAddClick"
      >
        <el-icon :size="14"><Plus /></el-icon>
      </button>
    </el-tooltip>

    <SchemaPickerPopover
      :visible="pickerVisible"
      :anchor="pickerAnchor"
      :connections="connections"
      :current-conn-id="scope.connId"
      :current-schema="scope.schema"
      :schemas-by-conn="schemasByConn"
      :schemas-loading-by-conn="schemasLoadingByConn"
      :schemas-error-by-conn="schemasErrorByConn"
      @select="onPickScope"
      @close="pickerVisible = false"
      @load-schemas="(connId, force) => $emit('load-schemas', connId, force)"
    />

    <el-dropdown v-if="tabs.length > 0" trigger="click" placement="bottom-end" @command="onOverflowCommand">
      <button type="button" class="tab-overflow-btn" aria-label="全部页签" title="全部页签">
        <el-icon :size="13"><ArrowDown /></el-icon>
      </button>
      <template #dropdown>
        <el-dropdown-menu class="tab-overflow-menu">
          <el-dropdown-item
            v-for="tab in tabs"
            :key="tab.tabId"
            :command="tab.tabId"
            :class="{ 'is-current-tab': tab.tabId === activeTabId }"
          >
            <el-icon :size="13" style="margin-right: 6px"><component :is="tabIcon(tab.kind)" /></el-icon>
            <span class="overflow-title">{{ tab.title }}</span>
          </el-dropdown-item>
        </el-dropdown-menu>
      </template>
    </el-dropdown>

    <!-- 页签右键菜单 -->
    <div
      v-if="ctx.visible"
      class="tab-ctx-mask"
      @mousedown.self="closeCtxMenu"
      @contextmenu.prevent="closeCtxMenu"
    ></div>
    <div
      v-if="ctx.visible"
      class="tab-ctx-menu"
      :style="{ left: ctx.x + 'px', top: ctx.y + 'px' }"
      role="menu"
    >
      <button type="button" class="tab-ctx-item" role="menuitem" @click="runCtx('close')">关闭</button>
      <button type="button" class="tab-ctx-item" role="menuitem" @click="runCtx('close-others')">关闭其他</button>
      <button type="button" class="tab-ctx-item" role="menuitem" @click="runCtx('close-right')">关闭右侧</button>
      <button type="button" class="tab-ctx-item" role="menuitem" @click="runCtx('close-all')">关闭全部</button>
      <div class="tab-ctx-divider"></div>
      <button type="button" class="tab-ctx-item" role="menuitem" @click="runCtx('copy-name')">复制名称</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  ArrowDown,
  Close,
  EditPen,
  Grid,
  Plus,
  SetUp,
  Share,
} from '@element-plus/icons-vue'
import { useTheme } from '@/utils/useTheme'
import SchemaPickerPopover from './SchemaPickerPopover.vue'
import { connectionColor } from '../utils/connectionColor'
import type { ClassicalTab } from '../composables/useClassicalTabs'
import type {
  ClassicalConnection,
  ClassicalScope,
  SchemaOption,
} from '../composables/useClassicalWorkspace'

const props = defineProps<{
  tabs: ClassicalTab[]
  activeTabId: string
  scope: ClassicalScope
  connections: ClassicalConnection[]
  schemasByConn: Record<string, SchemaOption[]>
  schemasLoadingByConn: Record<string, boolean>
  schemasErrorByConn: Record<string, string>
}>()

const emit = defineEmits<{
  'update:active-tab-id': [tabId: string]
  create: [scope: ClassicalScope]
  'load-schemas': [connId: string, force: boolean]
  close: [tabId: string]
  'close-others': [tabId: string]
  'close-right': [tabId: string]
  'close-all': []
}>()

const { currentTheme } = useTheme()
const scrollRef = ref<HTMLElement | null>(null)
const addBtnRef = ref<HTMLElement | null>(null)
const pickerVisible = ref(false)
const pickerAnchor = ref<{ left: number; top: number; right: number; bottom: number } | null>(null)
const colorOf = (connId: string) => connectionColor(connId, currentTheme.value === 'dark')

function onAddClick() {
  if (!props.connections.length) return
  if (pickerVisible.value) {
    pickerVisible.value = false
    return
  }
  const rect = addBtnRef.value?.getBoundingClientRect()
  pickerAnchor.value = rect
    ? { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom }
    : null
  pickerVisible.value = true
}

function onPickScope(scope: ClassicalScope) {
  pickerVisible.value = false
  if (!scope?.connId || !scope?.schema) return
  emit('create', scope)
}

function tabIcon(kind: string) {
  switch (kind) {
    case 'databrowser':
      return Grid
    case 'tablemgr':
      return SetUp
    case 'erdiagram':
      return Share
    default:
      return EditPen
  }
}

function tabTooltip(tab: ClassicalTab) {
  const parts = [tab.connName, tab.schema, tab.tableName].filter(Boolean)
  return parts.length ? parts.join(' / ') : tab.title
}

function onWheel(e: WheelEvent) {
  const el = scrollRef.value
  if (!el) return
  if (el.scrollWidth <= el.clientWidth) return
  e.preventDefault()
  el.scrollLeft += e.deltaY || e.deltaX
}

function scrollActiveIntoView() {
  const el = scrollRef.value
  if (!el) return
  const activeEl = el.querySelector('.tab-item.is-active') as HTMLElement | null
  if (!activeEl) return
  const left = activeEl.offsetLeft
  const right = left + activeEl.offsetWidth
  if (left < el.scrollLeft) {
    el.scrollLeft = left
  } else if (right > el.scrollLeft + el.clientWidth) {
    el.scrollLeft = right - el.clientWidth
  }
}

watch(
  () => [props.activeTabId, props.tabs.length],
  () => nextTick(scrollActiveIntoView)
)

function onOverflowCommand(tabId: string) {
  emit('update:active-tab-id', tabId)
}

// ── 右键菜单 ──
const ctx = ref({ visible: false, x: 0, y: 0, tabId: '' })

function openCtxMenu(e: MouseEvent, tab: ClassicalTab) {
  ctx.value = {
    visible: true,
    x: Math.min(e.clientX, Math.max(8, window.innerWidth - 160)),
    y: Math.min(e.clientY, Math.max(8, window.innerHeight - 220)),
    tabId: tab.tabId,
  }
}

function closeCtxMenu() {
  ctx.value.visible = false
}

function runCtx(action: string) {
  const tabId = ctx.value.tabId
  closeCtxMenu()
  const tab = props.tabs.find((t) => t.tabId === tabId)
  if (!tab) return
  switch (action) {
    case 'close':
      emit('close', tabId)
      break
    case 'close-others':
      emit('close-others', tabId)
      break
    case 'close-right':
      emit('close-right', tabId)
      break
    case 'close-all':
      emit('close-all')
      break
    case 'copy-name':
      navigator.clipboard
        .writeText(tab.title)
        .then(() => ElMessage.success('已复制页签名称'))
        .catch(() => ElMessage.error('复制失败'))
      break
  }
}
</script>

<style scoped>
.tab-bar {
  display: flex;
  align-items: center;
  gap: 2px;
  min-width: 0;
  height: 100%;
}

.tab-scroll {
  position: relative;
  display: flex;
  align-items: center;
  gap: 2px;
  min-width: 0;
  max-width: 100%;
  height: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;
}

.tab-scroll::-webkit-scrollbar {
  display: none;
}

.tab-item {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  max-width: 180px;
  padding: 0 8px 0 10px;
  border-radius: 6px;
  color: var(--text-secondary);
  font-size: 12.5px;
  cursor: pointer;
  flex: 0 0 auto;
  outline: none;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.tab-item:hover,
.tab-item:focus-visible {
  background: var(--bg-hover);
}

.tab-item.is-active {
  background: var(--bg-active);
  color: var(--accent-color);
  font-weight: 500;
}

.tab-item.is-active::before {
  content: '';
  position: absolute;
  left: 8px;
  right: 8px;
  top: 0;
  height: 2px;
  border-radius: 0 0 2px 2px;
  background: var(--accent-color);
}

.tab-type-icon {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

.tab-item.is-active .tab-type-icon {
  color: var(--accent-color);
}

.tab-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tab-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.tab-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  margin-left: 1px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
  opacity: 0;
  flex-shrink: 0;
  transition: opacity 0.12s ease, background-color 0.12s ease, color 0.12s ease;
}

.tab-item:hover .tab-close,
.tab-item:focus-within .tab-close,
.tab-item.is-active .tab-close {
  opacity: 1;
}

.tab-close:hover {
  color: var(--danger-color, #f56c6c);
  background: var(--bg-inline-bar);
}

.tab-add-btn,
.tab-overflow-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
  flex-shrink: 0;
}

.tab-add-btn:hover:not(:disabled),
.tab-overflow-btn:hover {
  color: var(--accent-color);
  background: var(--bg-hover);
}

.tab-add-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

/* 右键菜单 */
.tab-ctx-mask {
  position: fixed;
  inset: 0;
  z-index: 2600;
}

.tab-ctx-menu {
  position: fixed;
  z-index: 2601;
  min-width: 140px;
  padding: 4px 0;
  border-radius: 8px;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.18);
}

.tab-ctx-item {
  display: block;
  width: 100%;
  padding: 6px 12px;
  border: none;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
}

.tab-ctx-item:hover {
  background: var(--bg-hover);
  color: var(--accent-color);
}

.tab-ctx-divider {
  height: 1px;
  margin: 4px 0;
  background: var(--border-secondary);
}

.overflow-title {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  display: inline-block;
  vertical-align: bottom;
}

:deep(.tab-overflow-menu .el-dropdown-menu__item) {
  display: flex;
  align-items: center;
}

:deep(.tab-overflow-menu .el-dropdown-menu__item.is-current-tab) {
  color: var(--accent-color);
  font-weight: 500;
}
</style>
