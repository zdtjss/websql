<template>
  <div class="cv-toolbox" role="menu" aria-label="数据库工具">
    <div class="toolbox-head">
      <span class="toolbox-title">工具箱</span>
      <span class="toolbox-scope">{{ scope.connName || scope.connId || '未选择连接' }}<template v-if="scope.schema"> / {{ scope.schema }}</template></span>
    </div>
    <div v-for="group in visibleGroups" :key="group.title" class="toolbox-group">
      <div class="toolbox-group-title">{{ group.title }}</div>
      <div class="toolbox-items">
        <el-tooltip
          v-for="item in group.items"
          :key="item.key"
          :content="itemDisabled(item) ? '请先选择数据库 / schema' : item.label"
          placement="top"
          :show-after="400"
        >
          <button
            type="button"
            class="toolbox-item"
            role="menuitem"
            :disabled="itemDisabled(item)"
            @click="onOpen(item)"
          >
            <el-icon :size="15"><component :is="item.icon" /></el-icon>
            <span>{{ item.label }}</span>
          </button>
        </el-tooltip>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import {
  Collection,
  FolderOpened,
  Monitor,
  Odometer,
  Operation,
  RefreshRight,
  Setting,
  Share,
  TrendCharts,
  UserFilled,
} from '@element-plus/icons-vue'
import type { ClassicalScope } from '../composables/useClassicalWorkspace'

interface ToolItem {
  key: string
  label: string
  icon: Component
  scope: 'schema' | 'conn' | 'global'
  gate?: 'manageDb' | 'settings'
}

const props = defineProps<{
  scope: ClassicalScope
  canManageDb: boolean
  canOpenSettings: boolean
}>()

const emit = defineEmits<{
  open: [key: string]
}>()

const groups: { title: string; items: ToolItem[] }[] = [
  {
    title: '设计',
    items: [
      { key: 'viewERDiagram', label: 'ER 关系图', icon: Share, scope: 'schema' },
      { key: 'openDictDialog', label: '数据字典', icon: Collection, scope: 'schema' },
      { key: 'openCompareDialog', label: '结构比较', icon: Operation, scope: 'schema' },
    ],
  },
  {
    title: '数据',
    items: [
      { key: 'openSyncDialog', label: '数据同步', icon: RefreshRight, scope: 'schema' },
      { key: 'openBackupDialog', label: '备份恢复', icon: FolderOpened, scope: 'schema' },
    ],
  },
  {
    title: '运维',
    items: [
      { key: 'openMonitorPanel', label: '实时监控', icon: TrendCharts, scope: 'conn' },
      { key: 'viewServerStatus', label: '服务器状态', icon: Monitor, scope: 'conn' },
      { key: 'openDbUserManager', label: '库与用户管理', icon: UserFilled, scope: 'conn', gate: 'manageDb' },
    ],
  },
  {
    title: '系统',
    items: [
      { key: 'openAdminOverview', label: '管理驾驶舱', icon: Odometer, scope: 'global', gate: 'settings' },
      { key: 'openSystemSettings', label: '系统设置', icon: Setting, scope: 'global', gate: 'settings' },
    ],
  },
]

function itemAllowed(item: ToolItem) {
  if (item.gate === 'manageDb') return props.canManageDb
  if (item.gate === 'settings') return props.canOpenSettings
  return true
}

const visibleGroups = computed(() =>
  groups
    .map((group) => ({
      ...group,
      items: group.items.filter(itemAllowed),
    }))
    .filter((group) => group.items.length > 0)
)

function itemDisabled(item: ToolItem) {
  if (!itemAllowed(item)) return true
  if (item.scope === 'schema') return !props.scope.schema
  if (item.scope === 'conn') return !props.scope.connId
  return false
}

function onOpen(item: ToolItem) {
  if (itemDisabled(item)) return
  emit('open', item.key)
}
</script>

<style scoped>
.cv-toolbox {
  padding: 2px;
  min-width: 280px;
}

.toolbox-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  padding: 4px 6px 8px;
  border-bottom: 1px solid var(--border-secondary);
  margin-bottom: 6px;
}

.toolbox-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.toolbox-scope {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  color: var(--text-tertiary);
  text-align: right;
}

.toolbox-group {
  padding: 4px 0;
}

.toolbox-group-title {
  padding: 2px 6px 4px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-tertiary);
  letter-spacing: 0.4px;
}

.toolbox-items {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.toolbox-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.12s ease, color 0.12s ease, border-color 0.12s ease;
}

.toolbox-item:hover:not(:disabled),
.toolbox-item:focus-visible {
  color: var(--accent-color);
  background: var(--bg-hover);
  border-color: var(--border-inline);
}

.toolbox-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
</style>
