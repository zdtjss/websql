<template>
  <!-- 轻量模式：轨道 hover 自动展开的连接列表 -->
  <div
    v-if="visible && mode === 'hover'"
    class="conn-hover-panel"
    :style="hoverStyle"
    role="menu"
    aria-label="连接列表"
    @mouseenter="$emit('panel-enter')"
    @mouseleave="$emit('panel-leave')"
  >
    <div
      v-for="conn in hoverList"
      :key="conn.id"
      class="conn-hover-item"
      :class="{ 'is-active': conn.id === activeConnId, 'is-hovered': conn.id === hoveredConnId }"
      role="menuitem"
      tabindex="0"
      :title="connTooltip(conn)"
      @mouseenter="$emit('hover-item', conn.id)"
      @mouseleave="$emit('hover-item', null)"
      @click="pick(conn)"
      @keyup.enter="pick(conn)"
    >
      <span class="conn-dot" :style="{ background: colorOf(conn.id) }"></span>
      <span class="conn-name">{{ conn.name || conn.id }}</span>
      <span class="conn-dbtype">{{ conn.dbType }}</span>
      <el-icon v-if="isPinned(conn.id)" class="conn-star" :size="12"><StarFilled /></el-icon>
    </div>
    <div v-if="hoverList.length === 0" class="conn-hint">暂无可用连接</div>
    <div v-else class="conn-hint">点击切换 · 移入浮层保持展开</div>
  </div>

  <!-- 完整模式：点击固定的连接切换浮层（搜索 / 置顶 / 目录分组） -->
  <template v-if="visible && mode === 'full'">
    <div class="conn-switcher-mask" @mousedown.self="$emit('close')"></div>
    <div
      class="conn-switcher-panel"
      :style="fullStyle"
      role="dialog"
      aria-label="切换连接"
    >
      <div class="switcher-search">
        <el-input
          ref="searchInputRef"
          v-model="keyword"
          size="small"
          placeholder="搜索连接…"
          clearable
          aria-label="搜索连接"
          @keydown.esc.stop="$emit('close')"
        >
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
      </div>
      <div class="switcher-list">
        <template v-if="filteredPinned.length">
          <div class="switcher-section">置顶</div>
          <div
            v-for="conn in filteredPinned"
            :key="'pin-' + conn.id"
            class="switcher-item"
            :class="{ 'is-active': conn.id === activeConnId }"
            role="menuitem"
            tabindex="0"
            @click="pick(conn)"
            @keyup.enter="pick(conn)"
          >
            <span class="conn-dot" :style="{ background: colorOf(conn.id) }"></span>
            <span class="conn-name">{{ conn.name || conn.id }}</span>
            <span class="conn-meta">{{ conn.dbType }}<template v-if="conn.dirName"> · {{ conn.dirName }}</template></span>
            <button
              class="switcher-star is-pinned"
              :aria-label="`取消置顶 ${conn.name || conn.id}`"
              @click.stop="$emit('togglePin', conn.id)"
            >
              <el-icon :size="13"><StarFilled /></el-icon>
            </button>
          </div>
        </template>

        <template v-if="groupedConnections.length">
          <div class="switcher-section">全部连接</div>
          <template v-for="group in groupedConnections" :key="group.dirName">
            <div v-if="group.dirName !== '未分组'" class="switcher-dir">{{ group.dirName }}</div>
            <div
              v-for="conn in group.items"
              :key="conn.id"
              class="switcher-item"
              :class="{ 'is-active': conn.id === activeConnId }"
              role="menuitem"
              tabindex="0"
              @click="pick(conn)"
              @keyup.enter="pick(conn)"
            >
              <span class="conn-dot" :style="{ background: colorOf(conn.id) }"></span>
              <span class="conn-name">{{ conn.name || conn.id }}</span>
              <span class="conn-meta">{{ conn.dbType }}</span>
              <button
                class="switcher-star"
                :class="{ 'is-pinned': isPinned(conn.id) }"
                :aria-label="isPinned(conn.id) ? `取消置顶 ${conn.name || conn.id}` : `置顶 ${conn.name || conn.id}`"
                @click.stop="$emit('togglePin', conn.id)"
              >
                <el-icon :size="13"><StarFilled v-if="isPinned(conn.id)" /><Star v-else /></el-icon>
              </button>
            </div>
          </template>
        </template>

        <div v-if="!filteredPinned.length && !groupedConnections.length" class="switcher-empty">
          {{ keyword.trim() ? '没有匹配的连接' : '暂无可用的连接' }}
        </div>
      </div>
      <div class="switcher-footer">
        <button type="button" class="switcher-manage" @click="$emit('manage')">
          <el-icon :size="14"><Setting /></el-icon>
          <span>管理连接（跳转系统设置）</span>
        </button>
      </div>
    </div>
  </template>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { Search, Setting, Star, StarFilled } from '@element-plus/icons-vue'
import { useTheme } from '@/utils/useTheme'
import { connectionColor } from '../utils/connectionColor'
import type { ClassicalConnection } from '../composables/useClassicalWorkspace'

const props = withDefaults(defineProps<{
  visible: boolean
  mode?: 'hover' | 'full'
  connections: ClassicalConnection[]
  activeConnId: string
  pinnedIds: string[]
  hoveredConnId?: string
  left?: number
  top?: number
}>(), {
  mode: 'full',
  hoveredConnId: '',
  left: 52,
  top: 60,
})

const emit = defineEmits<{
  select: [connId: string]
  togglePin: [connId: string]
  manage: []
  close: []
  'panel-enter': []
  'panel-leave': []
  'hover-item': [connId: string | null]
}>()

const { currentTheme } = useTheme()
const keyword = ref('')
const searchInputRef = useTemplateRef('searchInputRef')

const colorOf = (connId: string) => connectionColor(connId, currentTheme.value === 'dark')
const isPinned = (connId: string) => props.pinnedIds.includes(String(connId))

const hoverStyle = computed(() => ({
  left: `${props.left}px`,
  top: `${props.top}px`,
}))

const fullStyle = computed(() => ({
  left: `${props.left}px`,
  top: `${props.top}px`,
  width: '320px',
}))

function connTooltip(conn: ClassicalConnection) {
  return [conn.name || conn.id, conn.dbType, conn.host].filter(Boolean).join(' · ')
}

const orderedConnections = computed<ClassicalConnection[]>(() => {
  const list = props.connections || []
  const order = props.pinnedIds || []
  const pinned: ClassicalConnection[] = []
  const rest: ClassicalConnection[] = []
  const seen = new Set<string>()
  order.forEach((id) => {
    const conn = list.find((c) => c.id === id)
    if (conn && !seen.has(id)) {
      pinned.push(conn)
      seen.add(id)
    }
  })
  list.forEach((conn) => {
    if (!seen.has(conn.id)) {
      rest.push(conn)
      seen.add(conn.id)
    }
  })
  return [...pinned, ...rest]
})

const hoverList = computed(() => orderedConnections.value)

function matchesKeyword(conn: ClassicalConnection, kw: string) {
  if (!kw) return true
  const text = [conn.name, conn.id, conn.dbType, conn.dirName, conn.host]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return text.includes(kw)
}

const filteredConnections = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return orderedConnections.value.filter((c) => matchesKeyword(c, kw))
})

const filteredPinned = computed(() =>
  filteredConnections.value.filter((c) => isPinned(c.id))
)

const groupedConnections = computed(() => {
  const rest = filteredConnections.value.filter((c) => !isPinned(c.id))
  const groups = new Map<string, ClassicalConnection[]>()
  rest.forEach((conn) => {
    const dir = conn.dirName || '未分组'
    if (!groups.has(dir)) groups.set(dir, [])
    groups.get(dir)!.push(conn)
  })
  return Array.from(groups.entries())
    .sort((a, b) => {
      if (a[0] === '未分组') return 1
      if (b[0] === '未分组') return -1
      return a[0].localeCompare(b[0])
    })
    .map(([dirName, items]) => ({ dirName, items }))
})

function pick(conn: ClassicalConnection) {
  emit('select', conn.id)
}

function onWindowKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.visible && props.mode === 'full') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

watch(
  () => [props.visible, props.mode] as const,
  ([visible, mode]) => {
    if (visible && mode === 'full') {
      keyword.value = ''
      window.addEventListener('keydown', onWindowKeydown, true)
      nextTick(() => searchInputRef.value?.focus())
    } else {
      window.removeEventListener('keydown', onWindowKeydown, true)
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKeydown, true)
})
</script>

<style scoped>
.conn-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.conn-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  color: var(--text-primary);
}

.conn-dbtype,
.conn-meta {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  flex-shrink: 0;
}

.conn-star {
  color: var(--warning-color, #e6a23c);
  flex-shrink: 0;
}

/* ── Hover 轻量浮层 ── */
.conn-hover-panel {
  position: fixed;
  z-index: 2400;
  width: 220px;
  max-height: 70vh;
  overflow-y: auto;
  padding: 6px;
  border-radius: 8px;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.16);
}

.conn-hover-item {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px;
  border-radius: 6px;
  cursor: pointer;
  transition: background-color 0.12s ease;
}

.conn-hover-item:hover,
.conn-hover-item.is-hovered {
  background: var(--bg-hover);
}

.conn-hover-item.is-active {
  background: var(--bg-active);
}

.conn-hover-item.is-active .conn-name {
  color: var(--accent-color);
  font-weight: 500;
}

.conn-hint {
  padding: 6px 8px 2px;
  font-size: 11px;
  color: var(--text-tertiary);
  border-top: 1px solid var(--border-secondary);
  margin-top: 4px;
}

/* ── 完整浮层 ── */
.conn-switcher-mask {
  position: fixed;
  inset: 0;
  z-index: 2500;
  background: transparent;
}

.conn-switcher-panel {
  position: fixed;
  z-index: 2501;
  display: flex;
  flex-direction: column;
  max-height: 440px;
  border-radius: 10px;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.2);
  overflow: hidden;
}

.switcher-search {
  padding: 10px 10px 8px;
  border-bottom: 1px solid var(--border-secondary);
}

.switcher-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 4px 6px 6px;
}

.switcher-section {
  padding: 8px 8px 4px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-tertiary);
  letter-spacing: 0.4px;
}

.switcher-dir {
  padding: 6px 8px 2px;
  font-size: 11px;
  color: var(--text-tertiary);
}

.switcher-item {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 8px;
  border-radius: 6px;
  cursor: pointer;
  outline: none;
}

.switcher-item:hover,
.switcher-item:focus-visible {
  background: var(--bg-hover);
}

.switcher-item.is-active {
  background: var(--bg-active);
}

.switcher-item.is-active .conn-name {
  color: var(--accent-color);
  font-weight: 500;
}

.switcher-star {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-placeholder);
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.12s ease, color 0.12s ease;
}

.switcher-item:hover .switcher-star,
.switcher-star:focus-visible,
.switcher-star.is-pinned {
  opacity: 1;
}

.switcher-star.is-pinned {
  color: var(--warning-color, #e6a23c);
}

.switcher-star:hover {
  color: var(--warning-color, #e6a23c);
  background: var(--bg-inline-bar);
}

.switcher-empty {
  padding: 24px 8px;
  text-align: center;
  font-size: 12px;
  color: var(--text-tertiary);
}

.switcher-footer {
  border-top: 1px solid var(--border-secondary);
  padding: 6px;
}

.switcher-manage {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  height: 30px;
  padding: 0 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  text-align: left;
}

.switcher-manage:hover,
.switcher-manage:focus-visible {
  background: var(--bg-hover);
  color: var(--accent-color);
}
</style>
