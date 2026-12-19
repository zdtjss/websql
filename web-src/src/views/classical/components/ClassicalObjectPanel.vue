<template>
  <section class="object-panel" aria-label="对象面板">
    <!-- 头部 34px：连接芯片 / 工具箱 / 刷新 -->
    <div class="panel-head">
      <button
        type="button"
        class="conn-chip"
        :title="chipTitle"
        aria-label="切换连接"
        @click="onChipClick"
      >
        <span class="conn-dot" :style="{ background: colorOf(scope.connId) }"></span>
        <span class="conn-chip-name">{{ scope.connName || '选择连接' }}</span>
        <span v-if="scope.dbType" class="conn-chip-type">· {{ dbTypeText }}</span>
        <el-icon :size="12" class="conn-chip-caret"><ArrowDown /></el-icon>
      </button>
      <div class="panel-head-actions">
        <el-popover
          v-model:visible="toolboxVisible"
          placement="bottom-end"
          :width="300"
          trigger="click"
          :show-arrow="false"
          popper-class="cv-toolbox-popper"
        >
          <template #reference>
            <button type="button" class="icon-btn" title="工具箱" aria-label="工具箱" data-toolbox-trigger>
              <el-icon :size="15"><Tools /></el-icon>
            </button>
          </template>
          <ClassicalToolboxPopover
            :scope="scope"
            :can-manage-db="canManageDb"
            :can-open-settings="canOpenSettings"
            @open="onToolOpen"
          />
        </el-popover>
        <el-tooltip content="刷新当前连接 / Schema" placement="bottom" :show-after="400">
          <button
            type="button"
            class="icon-btn"
            :class="{ 'is-loading': refreshing || loading }"
            aria-label="刷新当前连接"
            :disabled="refreshing"
            @click="$emit('refresh')"
          >
            <el-icon :size="15"><Refresh /></el-icon>
          </button>
        </el-tooltip>
        <span class="head-divider" aria-hidden="true"></span>
        <el-tooltip :content="currentTheme === 'dark' ? '切换到浅色模式' : '切换到深色模式'" placement="bottom" :show-after="400">
          <button
            type="button"
            class="icon-btn"
            :aria-label="currentTheme === 'dark' ? '切换到浅色模式' : '切换到深色模式'"
            @click="emit('toggleTheme')"
          >
            <el-icon :size="15"><component :is="currentTheme === 'dark' ? Sunny : Moon" /></el-icon>
          </button>
        </el-tooltip>
        <template v-if="isRemote && !loginSucc && showLoginBtn">
          <el-tooltip content="登录" placement="bottom" :show-after="400">
            <button type="button" class="icon-btn" aria-label="登录" @click="emit('login')">
              <el-icon :size="15"><User /></el-icon>
            </button>
          </el-tooltip>
        </template>
        <el-dropdown
          v-else-if="isRemote && loginSucc"
          trigger="click"
          placement="bottom-end"
          popper-class="cv-user-menu-popper"
          @command="onUserCommand"
        >
          <button
            type="button"
            class="icon-btn user-menu-btn"
            :title="`${currentUser?.name || ''}`"
            aria-label="用户菜单"
          >
            <el-icon :size="15"><User /></el-icon>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <div class="user-menu-head">
                <span class="user-menu-avatar" aria-hidden="true">{{ userInitial }}</span>
                <span class="user-menu-meta">
                  <span class="user-menu-name">{{ currentUser?.name || '用户' }}</span>
                  <span class="user-menu-sub">
                    <span v-if="showAdminBadge" class="role-badge role-badge--admin">管理员</span>
                    <template v-else>远程模式 · 已登录</template>
                  </span>
                </span>
              </div>
              <div class="user-menu-divider" role="separator"></div>
              <el-dropdown-item command="changePassword">
                <el-icon :size="14"><Lock /></el-icon>
                <span>修改密码</span>
              </el-dropdown-item>
              <el-dropdown-item command="bio">
                <el-icon :size="14"><Key /></el-icon>
                <span>生物识别</span>
              </el-dropdown-item>
              <el-dropdown-item command="logout" class="user-menu-item--danger">
                <el-icon :size="14"><SwitchButton /></el-icon>
                <span>退出登录</span>
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-dropdown v-else-if="!isRemote" trigger="click" placement="bottom-end" popper-class="cv-user-menu-popper">
          <button type="button" class="icon-btn" title="本地模式" aria-label="用户菜单">
            <el-icon :size="15"><User /></el-icon>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <div class="user-menu-head">
                <span class="user-menu-avatar" aria-hidden="true">本</span>
                <span class="user-menu-meta">
                  <span class="user-menu-name">本地模式</span>
                  <span class="user-menu-sub">无需登录 · 即开即用</span>
                </span>
              </div>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </div>

    <!-- 第二行 28px：Schema 下拉 / ＋查询 / 表管理 -->
    <div class="panel-row schema-row">
      <el-select
        :model-value="scope.schema"
        size="small"
        filterable
        placeholder="选择 Schema"
        class="schema-select"
        :loading="schemasLoading"
        :disabled="!scope.connId"
        aria-label="选择 Schema"
        @update:model-value="(val) => $emit('update:schema', val)"
      >
        <el-option v-for="s in schemas" :key="s.label" :label="s.label" :value="s.label" />
      </el-select>
      <el-tooltip :content="scope.schema ? '新建查询' : '请先选择数据库 / schema'" placement="bottom" :show-after="400">
        <button
          type="button"
          class="row-btn"
          :disabled="!scope.connId || !scope.schema"
          aria-label="新建查询"
          @click="$emit('new-query')"
        >
          <el-icon :size="13"><Plus /></el-icon><span>查询</span>
        </button>
      </el-tooltip>
      <el-tooltip :content="scope.schema ? '表管理' : '请先选择数据库 / schema'" placement="bottom" :show-after="400">
        <button
          type="button"
          class="row-btn icon-only"
          :disabled="!scope.connId || !scope.schema"
          aria-label="表管理"
          @click="$emit('open-table-manager')"
        >
          <el-icon :size="14"><Tickets /></el-icon>
        </button>
      </el-tooltip>
    </div>

    <!-- 第三行 28px：筛选 -->
    <div class="panel-row filter-row">
      <el-input
        v-model="keyword"
        size="small"
        placeholder="筛选表 / 视图…"
        clearable
        class="filter-input"
        aria-label="筛选表或视图"
        @keydown.esc.stop="keyword = ''"
      >
        <template #prefix><el-icon :size="13"><Search /></el-icon></template>
      </el-input>
    </div>

    <div class="panel-body">
      <!-- 未选择连接：引导 -->
      <div v-if="!scope.connId" class="panel-guide">请先在左侧选择连接</div>
      <template v-else>
        <!-- 最近访问（当前连接最多 6 条） -->
        <template v-if="recentObjects.length && !keyword.trim()">
          <div class="section-title recent-title">
            <span>最近访问</span>
            <button
              type="button"
              class="recent-clear"
              title="清空当前连接的最近访问"
              @click="emit('clear-recent')"
            >
              清空
            </button>
          </div>
          <div
            v-for="recent in recentObjects"
            :key="`${recent.connId}::${recent.schema}::${recent.tableName}`"
            class="recent-row"
            role="button"
            tabindex="0"
            :title="`${recent.schema}.${recent.tableName}`"
            @click="onRecentClick(recent, $event)"
            @keyup.enter="openRecent(recent)"
          >
            <el-icon :size="14" class="obj-icon"><Grid /></el-icon>
            <span class="obj-name">{{ recent.tableName }}</span>
            <span v-if="recent.schema !== scope.schema" class="obj-comment">{{ recent.schema }}</span>
            <div class="recent-actions" @click.stop @keydown.stop>
              <el-tooltip content="移除" placement="top" :show-after="400">
                <button
                  type="button"
                  class="obj-act recent-remove"
                  aria-label="移除最近访问"
                  @click.stop="emit('remove-recent', recent)"
                  @keyup.enter.stop
                >
                  <el-icon :size="12"><Close /></el-icon>
                </button>
              </el-tooltip>
            </div>
          </div>
          <div class="section-divider"></div>
        </template>

        <div v-if="schemasLoading && schemas.length === 0" class="panel-guide">正在加载 Schema…</div>
        <div
          v-else-if="schemasError && schemas.length === 0"
          class="panel-error"
          role="button"
          tabindex="0"
          @click="$emit('refresh')"
          @keyup.enter="$emit('refresh')"
        >
          加载失败，点击重试
        </div>
        <div v-else-if="!scope.schema" class="panel-guide">
          {{ scope.connName ? '请先选择数据库 / schema' : '请先在左侧选择连接' }}
        </div>
        <template v-else>
          <div v-if="loading" class="panel-loading">
            <el-icon class="is-loading" :size="14"><Loading /></el-icon>
            <span>正在加载对象…</span>
          </div>
          <div
            v-else-if="error"
            class="panel-error"
            role="button"
            tabindex="0"
            @click="retry()"
            @keyup.enter="retry()"
          >
            加载失败，点击重试
          </div>
          <div v-else-if="noObjects" class="panel-guide">当前 schema 下没有对象</div>
          <template v-else>
            <div v-for="g in groupConfig" :key="g.objType" class="obj-group">
              <button
                type="button"
                class="group-row"
                :aria-expanded="isGroupOpen(g.objType)"
                @click="toggleGroup(g.objType)"
              >
                <el-icon :size="12" class="group-caret" :class="{ 'is-open': isGroupOpen(g.objType) }"><CaretRight /></el-icon>
                <el-icon :size="14" class="group-icon"><component :is="groupIcon(g.objType)" /></el-icon>
                <span class="group-label">{{ g.label }}</span>
                <span v-if="groupLoaded[g.objType]" class="group-count">{{ groupItems(g.objType).length }}</span>
              </button>
              <div v-show="isGroupOpen(g.objType)" class="group-body">
                <div
                  v-if="g.objType !== 'table' && g.objType !== 'view' && groupLoading[g.objType]"
                  class="group-hint"
                >
                  加载中…
                </div>
                <div
                  v-else-if="g.objType !== 'table' && g.objType !== 'view' && groupErrors[g.objType]"
                  class="group-error"
                  role="button"
                  tabindex="0"
                  @click="retryGroup(g.objType)"
                  @keyup.enter="retryGroup(g.objType)"
                >
                  加载失败，点击重试
                </div>
                <template v-else>
                  <div
                    v-for="item in filteredItems(g.objType)"
                    :key="g.objType + '::' + item.name"
                    :ref="(el) => setRowRef(g.objType + '::' + item.name, el)"
                    class="obj-row"
                    :class="{ 'is-active': isActiveTable(item) }"
                    role="button"
                    tabindex="0"
                    :title="item.comment || item.name"
                    @click="onRowClick(item, $event)"
                    @keyup.enter="onRowClick(item)"
                  >
                    <el-icon :size="14" class="obj-icon"><component :is="groupIcon(g.objType)" /></el-icon>
                    <span class="obj-name">
                      <template v-for="(seg, si) in splitSegments(item.name, keywordTrimmed)" :key="si">
                        <mark v-if="seg.match" class="match-hit">{{ seg.text }}</mark>
                        <span v-else>{{ seg.text }}</span>
                      </template>
                    </span>
                    <span v-if="item.comment" class="obj-comment">{{ item.comment }}</span>
                    <div class="obj-actions" @click.stop>
                      <el-tooltip
                        v-if="item.objType === 'table' || item.objType === 'view'"
                        content="生成查询"
                        placement="top"
                        :show-after="400"
                      >
                        <button
                          type="button"
                          class="obj-act"
                          aria-label="生成查询"
                          @click.stop="$emit('generate-query', item)"
                        >
                          <el-icon :size="13"><DocumentAdd /></el-icon>
                        </button>
                      </el-tooltip>
                      <el-dropdown trigger="click" @command="(cmd) => onItemCommand(cmd, item)">
                        <button
                          type="button"
                          class="obj-act"
                          title="更多操作"
                          aria-label="更多操作"
                          @click.stop
                        >
                          <el-icon :size="13"><MoreFilled /></el-icon>
                        </button>
                        <template #dropdown>
                          <el-dropdown-menu>
                            <template v-if="item.objType === 'table'">
                              <el-dropdown-item command="viewTableInfo">查看表结构</el-dropdown-item>
                              <el-dropdown-item command="viewObjectDdl">查看 DDL</el-dropdown-item>
                            </template>
                            <template v-else-if="item.objType === 'view'">
                              <el-dropdown-item command="viewViewInfo">查看视图</el-dropdown-item>
                              <el-dropdown-item command="viewObjectDdl">查看 DDL</el-dropdown-item>
                            </template>
                            <template v-else>
                              <el-dropdown-item command="viewObjectDdl">查看 DDL</el-dropdown-item>
                            </template>
                          </el-dropdown-menu>
                        </template>
                      </el-dropdown>
                    </div>
                  </div>
                  <div v-if="keywordTrimmed && filteredItems(g.objType).length === 0" class="group-hint">无匹配</div>
                </template>
              </div>
            </div>
            <div v-if="keywordTrimmed && !hasAnyMatch" class="panel-guide">没有匹配的对象，按 Ctrl+P 跨范围查找</div>
          </template>
        </template>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  ArrowDown,
  CaretRight,
  Close,
  DocumentAdd,
  Grid,
  Key,
  Loading,
  Lock,
  Moon,
  MoreFilled,
  Operation,
  Plus,
  Pointer,
  Refresh,
  Search,
  SetUp,
  Sunny,
  SwitchButton,
  Tickets,
  Timer,
  Tools,
  User,
  View,
} from '@element-plus/icons-vue'
import ClassicalToolboxPopover from './ClassicalToolboxPopover.vue'
import { connectionColor } from '../utils/connectionColor'
import { dbTypeLabel } from '@/utils/dbType'
import { useTheme } from '@/utils/useTheme'
import {
  getObjectGroups,
  OBJECT_GROUP_CONFIG,
  type ClassicalObjectItem,
  type ClassicalObjectType,
  type ClassicalObjectsController,
} from '../composables/useClassicalObjects'
import type {
  ClassicalScope,
  RecentObject,
  SchemaOption,
} from '../composables/useClassicalWorkspace'

const props = defineProps<{
  scope: ClassicalScope
  schemas: SchemaOption[]
  schemasLoading: boolean
  schemasError: string
  objects: ClassicalObjectsController
  recentObjects: RecentObject[]
  activeTableKey: string
  canManageDb: boolean
  canOpenSettings: boolean
  refreshing: boolean
  currentUser?: { id?: string; name?: string; isAdmin?: boolean }
  isRemote: boolean
  loginSucc: boolean
  showLoginBtn: boolean
}>()

const emit = defineEmits<{
  'open-connection-switcher': [rect: { left: number; top: number; right: number; bottom: number }]
  'update:schema': [schema: string]
  'new-query': []
  'open-table-manager': []
  refresh: []
  'open-data-browser': [payload: { connId: string; connName?: string; schema: string; tableName: string; dbType: string }]
  'remove-recent': [item: RecentObject]
  'clear-recent': []
  'generate-query': [item: ClassicalObjectItem]
  'view-table-info': [item: ClassicalObjectItem]
  'view-view-info': [item: ClassicalObjectItem]
  'view-object-ddl': [item: ClassicalObjectItem]
  tool: [key: string]
  toggleTheme: []
  login: []
  logout: []
  changePassword: []
  bio: []
}>()

const {
  loading,
  error,
  tables,
  views,
  others,
  groupLoading,
  groupErrors,
  groupLoaded,
  ensureGroup,
  retryGroup,
  retry,
  ensureAllLoaded,
} = props.objects

const { currentTheme } = useTheme()
const colorOf = (connId: string) => connectionColor(connId, currentTheme.value === 'dark')

const dbTypeText = computed(() => dbTypeLabel(props.scope.dbType))
const chipTitle = computed(() => props.scope.dbVersion || props.scope.connName || '选择连接')
const userInitial = computed(() => {
  const name = String(props.currentUser?.name || '').trim()
  return name ? name.slice(0, 1).toUpperCase() : '用'
})
// 用户名本身为「管理员」时不再重复展示同文案徽标
const showAdminBadge = computed(
  () => !!props.currentUser?.isAdmin && String(props.currentUser?.name || '').trim() !== '管理员'
)

const keyword = ref('')
const keywordTrimmed = computed(() => keyword.value.trim())
const toolboxVisible = ref(false)

const groupConfig = computed(() => getObjectGroups(props.scope.dbType))

watch(error, (err) => {
  if (err) ElMessage.warning('加载对象失败，点击重试')
})

watch(
  () => props.schemasError,
  (err) => {
    if (err) ElMessage.warning('加载 Schema 失败，点击重试')
  }
)

function defaultExpanded(): Record<string, boolean> {
  const state: Record<string, boolean> = {}
  OBJECT_GROUP_CONFIG.forEach((g) => {
    state[g.objType] = g.objType === 'table'
  })
  return state
}

const expanded = reactive<Record<string, boolean>>(defaultExpanded())

watch(
  () => [props.scope.connId, props.scope.schema],
  () => {
    Object.keys(expanded).forEach((k) => delete expanded[k])
    Object.assign(expanded, defaultExpanded())
    keyword.value = ''
  }
)

function groupItems(objType: ClassicalObjectType): ClassicalObjectItem[] {
  if (objType === 'table') return tables.value
  if (objType === 'view') return views.value
  return others[objType] || []
}

function filteredItems(objType: ClassicalObjectType): ClassicalObjectItem[] {
  const kw = keywordTrimmed.value.toLowerCase()
  const items = groupItems(objType)
  if (!kw) return items
  return items.filter((item) => item.name.toLowerCase().includes(kw))
}

function isGroupOpen(objType: ClassicalObjectType): boolean {
  if (expanded[objType]) return true
  return !!keywordTrimmed.value && filteredItems(objType).length > 0
}

function toggleGroup(objType: ClassicalObjectType) {
  const next = !expanded[objType]
  expanded[objType] = next
  if (next && objType !== 'table' && objType !== 'view') {
    ensureGroup(objType)
  }
}

const hasAnyMatch = computed(() => {
  if (!keywordTrimmed.value) return true
  return groupConfig.value.some((g) => filteredItems(g.objType).length > 0)
})

const noObjects = computed(() => {
  if (loading.value || error.value) return false
  if (tables.value.length || views.value.length) return false
  const otherGroups = groupConfig.value.filter(
    (g) => g.objType !== 'table' && g.objType !== 'view'
  )
  if (otherGroups.length === 0) return true
  return otherGroups.every(
    (g) => groupLoaded[g.objType] && (others[g.objType]?.length || 0) === 0
  )
})

watch(
  () => noObjects.value,
  (isEmpty) => {
    if (!isEmpty) return
    if (!props.scope.connId || !props.scope.schema) return
    // 表 / 视图为空时确保其余分组加载完成，避免误判空态
    ensureAllLoaded(props.scope.connId, props.scope.schema, props.scope.dbType)
  }
)

function groupIcon(objType: ClassicalObjectType) {
  switch (objType) {
    case 'table':
      return Grid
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

function splitSegments(text: string, kw: string): { text: string; match: boolean }[] {
  if (!kw) return [{ text, match: false }]
  const lower = text.toLowerCase()
  const k = kw.toLowerCase()
  const parts: { text: string; match: boolean }[] = []
  let pos = 0
  while (pos < text.length) {
    const idx = lower.indexOf(k, pos)
    if (idx < 0) {
      parts.push({ text: text.slice(pos), match: false })
      break
    }
    if (idx > pos) parts.push({ text: text.slice(pos, idx), match: false })
    parts.push({ text: text.slice(idx, idx + k.length), match: true })
    pos = idx + k.length
  }
  if (parts.length === 0) parts.push({ text, match: false })
  return parts
}

function isActiveTable(item: ClassicalObjectItem) {
  if (!props.activeTableKey) return false
  return props.activeTableKey === `${props.scope.connId}::${props.scope.schema}::${item.name}`
}

const rowRefs = new Map<string, HTMLElement>()
function setRowRef(key: string, el: any) {
  if (el) rowRefs.set(key, el as HTMLElement)
  else rowRefs.delete(key)
}

function scrollActiveIntoView() {
  if (!props.activeTableKey) return
  const [connId, schema, tableName] = String(props.activeTableKey).split('::')
  if (connId !== props.scope.connId || schema !== props.scope.schema) return
  const inTables = tables.value.some((t) => t.name === tableName)
  const inViews = views.value.some((v) => v.name === tableName)
  if (!inTables && !inViews) return
  const objType: ClassicalObjectType = inTables ? 'table' : 'view'
  expanded[objType] = true
  nextTick(() => {
    rowRefs.get(`${objType}::${tableName}`)?.scrollIntoView({ block: 'nearest' })
  })
}

watch(
  () => [props.activeTableKey, tables.value, views.value],
  () => scrollActiveIntoView(),
  { immediate: true }
)

function onChipClick(e: MouseEvent) {
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  emit('open-connection-switcher', {
    left: rect.left,
    top: rect.bottom + 4,
    right: rect.right,
    bottom: rect.bottom,
  })
}

function onToolOpen(key: string) {
  toolboxVisible.value = false
  emit('tool', key)
}

function onUserCommand(command: string) {
  if (command === 'changePassword') emit('changePassword')
  else if (command === 'bio') emit('bio')
  else if (command === 'logout') emit('logout')
}

function openRecent(recent: RecentObject) {
  emit('open-data-browser', {
    connId: recent.connId,
    schema: recent.schema,
    tableName: recent.tableName,
    dbType: props.scope.dbType,
  })
}

function onRecentClick(recent: RecentObject, e: MouseEvent) {
  if (hasTextSelectionIn(e.currentTarget as HTMLElement | null)) return
  openRecent(recent)
}

function hasTextSelectionIn(el: HTMLElement | null): boolean {
  const sel = window.getSelection()
  if (!sel || sel.isCollapsed || !sel.toString().trim()) return false
  return !!el && sel.containsNode(el, true)
}

function onRowClick(item: ClassicalObjectItem, e?: MouseEvent) {
  // 拖选对象名复制时，不当作单击打开
  if (e && hasTextSelectionIn(e.currentTarget as HTMLElement | null)) return
  if (item.objType === 'table' || item.objType === 'view') {
    emit('open-data-browser', {
      connId: props.scope.connId,
      connName: props.scope.connName,
      schema: props.scope.schema,
      tableName: item.name,
      dbType: props.scope.dbType,
    })
  } else {
    emit('view-object-ddl', item)
  }
}

function onItemCommand(command: string, item: ClassicalObjectItem) {
  switch (command) {
    case 'viewTableInfo':
      emit('view-table-info', item)
      break
    case 'viewViewInfo':
      emit('view-view-info', item)
      break
    case 'viewObjectDdl':
      emit('view-object-ddl', item)
      break
  }
}

/** 供命令面板「打开工具箱」调用 */
function openToolbox() {
  toolboxVisible.value = true
}

defineExpose({ openToolbox })
</script>

<style scoped>
.object-panel {
  flex: 0 0 auto;
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--cv-panel-bg, #f8fafd);
  border-right: 1px solid var(--cv-border, var(--border-primary));
  box-sizing: border-box;
  overflow: hidden;
}

.panel-head {
  height: 34px;
  flex: 0 0 34px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  padding: 0 4px 0 8px;
  border-bottom: 1px solid var(--cv-border, var(--border-primary));
}

/* 用户菜单弹层（挂载到 body，需用 :global + popper-class 限定） */
:global(.cv-user-menu-popper.el-popper) {
  border: 1px solid var(--border-primary);
  border-radius: 12px;
  background: var(--bg-primary);
  box-shadow: 0 12px 32px rgba(15, 23, 42, 0.16), 0 2px 6px rgba(15, 23, 42, 0.06);
  overflow: hidden;
}

:global(.cv-user-menu-popper .el-popper__arrow::before) {
  border-color: var(--border-primary);
  background: var(--bg-primary);
}

:global(.cv-user-menu-popper .el-dropdown-menu) {
  min-width: 196px;
  padding: 6px;
  border-radius: 12px;
  background: var(--bg-primary);
}

:global(.cv-user-menu-popper .user-menu-head) {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 8px 10px;
  white-space: nowrap;
}

:global(.cv-user-menu-popper .user-menu-avatar) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--accent-color);
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  line-height: 1;
}

:global(.cv-user-menu-popper .user-menu-meta) {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

:global(.cv-user-menu-popper .user-menu-name) {
  max-width: 132px;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--text-primary);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.2;
}

:global(.cv-user-menu-popper .user-menu-sub) {
  display: inline-flex;
  align-items: center;
  color: var(--text-tertiary);
  font-size: 11px;
  line-height: 1.2;
}

:global(.cv-user-menu-popper .user-menu-sub .role-badge) {
  height: 17px;
  padding: 0 6px;
  font-size: 10px;
}

:global(.cv-user-menu-popper .user-menu-divider) {
  height: 1px;
  margin: 0 4px 5px;
  background: var(--border-secondary);
}

:global(.cv-user-menu-popper .el-dropdown-menu__item) {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  margin: 1px 0;
  padding: 0 10px;
  border-radius: 8px;
  color: var(--text-primary);
  font-size: 13px;
  line-height: 34px;
  transition: background-color 0.15s ease, color 0.15s ease;
}

:global(.cv-user-menu-popper .el-dropdown-menu__item .el-icon) {
  color: var(--text-tertiary);
  transition: color 0.15s ease;
}

:global(.cv-user-menu-popper .el-dropdown-menu__item:not(.is-disabled):hover) {
  background: var(--bg-hover);
  color: var(--accent-color);
}

:global(.cv-user-menu-popper .el-dropdown-menu__item:not(.is-disabled):hover .el-icon) {
  color: var(--accent-color);
}

:global(.cv-user-menu-popper .el-dropdown-menu__item.user-menu-item--danger) {
  color: var(--danger-color);
}

:global(.cv-user-menu-popper .el-dropdown-menu__item.user-menu-item--danger .el-icon) {
  color: var(--danger-color);
}

:global(.cv-user-menu-popper .el-dropdown-menu__item.user-menu-item--danger:not(.is-disabled):hover) {
  background: color-mix(in srgb, var(--danger-color) 10%, transparent);
  color: var(--danger-color);
}

.conn-chip {
  flex: 1;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 4px;
  border: none;
  border-radius: 6px;
  background: transparent;
  cursor: pointer;
  text-align: left;
}

.conn-chip:hover {
  background: var(--bg-hover);
}

.conn-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.conn-chip-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.conn-chip-type {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-tertiary);
}

.conn-chip-caret {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

.panel-head-actions {
  display: flex;
  align-items: center;
  gap: 1px;
  flex-shrink: 0;
}

.head-divider {
  width: 1px;
  height: 12px;
  margin: 0 2px;
  flex-shrink: 0;
  background: var(--border-primary);
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
}

.icon-btn.user-menu-btn {
  color: var(--text-secondary);
}

.icon-btn:hover:not(:disabled) {
  color: var(--accent-color);
  background: var(--bg-hover);
}

.icon-btn:disabled {
  cursor: default;
  opacity: 0.6;
}

.icon-btn.is-loading .el-icon {
  animation: cv-spin 1s linear infinite;
}

@keyframes cv-spin {
  to { transform: rotate(360deg); }
}

.panel-row {
  height: 28px;
  flex: 0 0 28px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 6px;
  border-bottom: 1px solid var(--cv-border, var(--border-primary));
}

.schema-select {
  flex: 1;
  min-width: 0;
}

.schema-select :deep(.el-select__wrapper) {
  min-height: 22px;
  padding: 1px 6px;
  box-shadow: none;
  background: transparent;
  border-radius: 4px;
}

.schema-select :deep(.el-select__wrapper:not(.is-disabled)) {
  cursor: pointer;
}

.schema-select :deep(.el-select__wrapper:not(.is-disabled) .el-select__input) {
  cursor: pointer;
}

.schema-select :deep(.el-select__wrapper:not(.is-disabled):hover) {
  background: var(--bg-hover);
}

.schema-select :deep(.el-select__selected-item) {
  font-size: 12px;
  font-weight: 500;
}

.row-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 22px;
  padding: 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  flex-shrink: 0;
}

.row-btn:hover:not(:disabled) {
  color: var(--accent-color);
  background: var(--bg-hover);
}

.row-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.row-btn.icon-only {
  width: 24px;
  justify-content: center;
  padding: 0;
}

.filter-input {
  flex: 1;
}

.filter-input :deep(.el-input__wrapper) {
  min-height: 22px;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--bg-primary);
  box-shadow: 0 0 0 1px var(--border-primary) inset;
}

.filter-input :deep(.el-input__inner) {
  font-size: 12px;
}

.panel-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 2px 0 10px;
}

.panel-guide,
.panel-loading,
.panel-error {
  padding: 18px 12px;
  text-align: center;
  font-size: 12px;
  color: var(--text-tertiary);
}

.panel-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.panel-error,
.group-error {
  color: var(--danger-color, #f56c6c);
  cursor: pointer;
}

.panel-error:hover,
.group-error:hover {
  text-decoration: underline;
}

.section-title {
  padding: 5px 12px 3px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-tertiary);
  letter-spacing: 0.4px;
}

.recent-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.recent-clear {
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 11px;
  font-weight: 400;
  cursor: pointer;
}

.recent-clear:hover {
  color: var(--accent-color);
  text-decoration: underline;
}

.section-divider {
  height: 1px;
  margin: 4px 8px;
  background: var(--border-secondary);
}

.recent-row,
.obj-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 8px 0 12px;
  cursor: pointer;
  outline: none;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.recent-row:hover,
.recent-row:focus-visible,
.obj-row:hover,
.obj-row:focus-visible,
.obj-row:focus-within {
  background: var(--bg-hover);
}

.obj-row.is-active {
  background: var(--bg-active);
}

.obj-row.is-active .obj-name {
  color: var(--accent-color);
  font-weight: 500;
}

.obj-icon {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

.obj-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.obj-comment {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  color: var(--text-tertiary);
}

.match-hit {
  background: rgba(64, 158, 255, 0.22);
  color: inherit;
  border-radius: 2px;
  padding: 0 1px;
}

.obj-actions,
.recent-actions {
  position: absolute;
  right: 4px;
  top: 0;
  bottom: 0;
  display: none;
  align-items: center;
  gap: 1px;
  padding-left: 18px;
  background: linear-gradient(to right, transparent, var(--bg-hover) 18px);
}

.obj-row:hover .obj-actions,
.obj-row:focus-within .obj-actions,
.recent-row:hover .recent-actions,
.recent-row:focus-within .recent-actions {
  display: flex;
}

.obj-act {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
}

.obj-act:hover,
.obj-act:focus-visible {
  color: var(--accent-color);
  background: var(--bg-active);
}

.obj-group {
  margin-bottom: 1px;
}

.group-row {
  display: flex;
  align-items: center;
  gap: 5px;
  width: 100%;
  height: 26px;
  padding: 0 10px 0 8px;
  border: none;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  text-align: left;
}

.group-row:hover {
  background: var(--bg-hover);
}

.group-caret {
  color: var(--text-tertiary);
  transition: transform 0.12s ease;
  flex-shrink: 0;
}

.group-caret.is-open {
  transform: rotate(90deg);
}

.group-icon {
  color: var(--text-tertiary);
  flex-shrink: 0;
}

.group-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.group-count {
  font-size: 11px;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

.group-hint {
  padding: 4px 12px 4px 28px;
  font-size: 11.5px;
  color: var(--text-tertiary);
}

.group-error {
  padding: 4px 12px 4px 28px;
  font-size: 11.5px;
}

@media (prefers-reduced-motion: no-preference) {
  .group-caret {
    transition: transform 0.12s ease;
  }
}
</style>
