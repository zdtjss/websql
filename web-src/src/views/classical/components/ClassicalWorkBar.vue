<template>
  <header class="cv-workbar">
    <div class="workbar-left">
      <ViewModeSwitch active="classical" compact />
      <span class="workbar-sep" aria-hidden="true"></span>
      <ClassicalTabBar
        :tabs="tabs"
        :active-tab-id="activeTabId"
        :scope="scope"
        :connections="connections"
        :schemas-by-conn="schemasByConn"
        :schemas-loading-by-conn="schemasLoadingByConn"
        :schemas-error-by-conn="schemasErrorByConn"
        @update:active-tab-id="$emit('update:active-tab-id', $event)"
        @create="$emit('create', $event)"
        @load-schemas="(connId, force) => $emit('load-schemas', connId, force)"
        @close="$emit('close', $event)"
        @close-others="$emit('close-others', $event)"
        @close-right="$emit('close-right', $event)"
        @close-all="$emit('close-all')"
      />
    </div>
    <div class="workbar-right">
      <button
        type="button"
        class="finder-chip"
        title="查找表 / 对象（Ctrl+P）"
        aria-label="查找表或对象"
        @click="$emit('open-finder', 'jump')"
      >
        <el-icon :size="13"><Search /></el-icon>
        <span>查找</span>
        <kbd>Ctrl+P</kbd>
      </button>
      <el-tooltip v-if="!focusMode" content="专注模式 Ctrl+Shift+M" placement="bottom" :show-after="400">
        <button
          type="button"
          class="workbar-btn"
          aria-label="进入专注模式"
          @click="$emit('toggle-focus')"
        >
          <el-icon :size="15"><FullScreen /></el-icon>
        </button>
      </el-tooltip>
      <el-tooltip v-else content="退出专注 Ctrl+Shift+M" placement="bottom" :show-after="400">
        <button
          type="button"
          class="focus-exit-btn"
          aria-label="退出专注模式"
          @click="$emit('toggle-focus')"
        >
          <el-icon :size="14"><ScaleToOriginal /></el-icon>
          <span>退出专注</span>
        </button>
      </el-tooltip>
    </div>
  </header>
</template>

<script setup lang="ts">
import { FullScreen, ScaleToOriginal, Search } from '@element-plus/icons-vue'
import ViewModeSwitch from '@/components/common/ViewModeSwitch.vue'
import ClassicalTabBar from './ClassicalTabBar.vue'
import type { ClassicalTab } from '../composables/useClassicalTabs'
import type {
  ClassicalConnection,
  ClassicalScope,
  SchemaOption,
} from '../composables/useClassicalWorkspace'

defineProps<{
  tabs: ClassicalTab[]
  activeTabId: string
  scope: ClassicalScope
  connections: ClassicalConnection[]
  schemasByConn: Record<string, SchemaOption[]>
  schemasLoadingByConn: Record<string, boolean>
  schemasErrorByConn: Record<string, string>
  focusMode: boolean
}>()

defineEmits<{
  'update:active-tab-id': [tabId: string]
  create: [scope: ClassicalScope]
  'load-schemas': [connId: string, force: boolean]
  close: [tabId: string]
  'close-others': [tabId: string]
  'close-right': [tabId: string]
  'close-all': []
  'open-finder': [tab: 'jump' | 'global']
  'toggle-focus': []
}>()
</script>

<style scoped>
.cv-workbar {
  height: 34px;
  flex: 0 0 34px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 8px;
  background: var(--cv-chrome-bg, var(--bg-toolbar));
  border-bottom: 1px solid var(--cv-border, var(--border-primary));
  box-sizing: border-box;
  min-width: 0;
}

.workbar-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex: 1;
  height: 100%;
}

.workbar-sep {
  width: 1px;
  height: 16px;
  background: var(--border-primary);
  flex-shrink: 0;
}

.workbar-right {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.finder-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--border-primary);
  border-radius: 6px;
  background: var(--bg-primary);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.12s ease, color 0.12s ease;
}

.finder-chip:hover,
.finder-chip:focus-visible {
  color: var(--accent-color);
  border-color: var(--accent-color);
}

.finder-chip kbd {
  font-family: inherit;
  font-size: 10.5px;
  color: var(--text-tertiary);
  padding: 0 3px;
  border-radius: 3px;
  background: var(--bg-tertiary);
}

.finder-chip:hover kbd {
  color: var(--accent-color);
}

.workbar-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
}

.workbar-btn:hover,
.workbar-btn:focus-visible {
  color: var(--accent-color);
  background: var(--bg-hover);
}

.focus-exit-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 9px;
  border: 1px solid var(--accent-color);
  border-radius: 6px;
  background: var(--bg-active);
  color: var(--accent-color);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.focus-exit-btn:hover {
  background: var(--bg-hover);
}
</style>
