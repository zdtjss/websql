<template>
  <div class="empty-workspace">
    <div class="empty-hero">
      <div class="empty-icon">
        <el-icon :size="42"><Coin /></el-icon>
      </div>
      <div class="empty-title">开始你的数据库工作</div>
      <div class="empty-subtitle">
        <template v-if="scope.connId && scope.schema">
          当前作用域：{{ scope.connName || scope.connId }} / {{ scope.schema }}
        </template>
        <template v-else>请先在左侧选择连接与 Schema</template>
      </div>

      <div class="empty-actions">
        <el-tooltip
          :content="canCreate ? '使用当前作用域新建 SQL 查询' : '请先选择连接与 Schema'"
          placement="bottom"
          :show-after="400"
        >
          <el-button type="primary" class="empty-primary-btn" :disabled="!canCreate" @click="$emit('new-query')">
            <el-icon style="margin-right: 6px"><Plus /></el-icon>
            新建 SQL 查询
          </el-button>
        </el-tooltip>
        <el-button class="empty-secondary-btn" @click="$emit('open-finder')">
          <el-icon style="margin-right: 6px"><Search /></el-icon>
          查找表
          <kbd class="empty-kbd">Ctrl+P</kbd>
        </el-button>
      </div>

      <div v-if="recentObjects.length > 0" class="empty-recent">
        <div class="empty-recent-title">最近访问的表</div>
        <div class="empty-recent-list">
          <button
            v-for="recent in recentObjects"
            :key="`${recent.connId}::${recent.schema}::${recent.tableName}`"
            type="button"
            class="empty-recent-item"
            :title="`${recent.connName ? recent.connName + ' / ' : ''}${recent.schema} / ${recent.tableName}`"
            @click="$emit('open-data-browser', recent)"
          >
            <el-icon :size="14"><Grid /></el-icon>
            <span class="empty-recent-name">{{ recent.tableName }}</span>
            <span class="empty-recent-schema">{{ recent.schema }}</span>
          </button>
        </div>
      </div>

      <el-button text class="empty-ai-btn" @click="$emit('open-ai')">
        <el-icon style="margin-right: 6px"><MagicStick /></el-icon>
        打开 AI 对话
      </el-button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Coin, Grid, MagicStick, Plus, Search } from '@element-plus/icons-vue'
import type { ClassicalScope } from '../composables/useClassicalWorkspace'

defineProps<{
  scope: ClassicalScope
  canCreate: boolean
  recentObjects: Array<{
    connId: string
    connName: string
    schema: string
    tableName: string
    dbType: string
  }>
}>()

defineEmits<{
  'new-query': []
  'open-finder': []
  'open-data-browser': [payload: { connId: string; connName?: string; schema: string; tableName: string; dbType: string }]
  'open-ai': []
}>()
</script>

<style scoped>
.empty-workspace {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  box-sizing: border-box;
  overflow-y: auto;
}

.empty-hero {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  max-width: 560px;
  width: 100%;
  text-align: center;
}

.empty-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 72px;
  height: 72px;
  border-radius: 18px;
  background: var(--bg-tertiary);
  color: var(--accent-color);
  opacity: 0.9;
}

.empty-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--text-primary);
}

.empty-subtitle {
  font-size: 12.5px;
  color: var(--text-tertiary);
  margin-top: -6px;
}

.empty-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 6px;
}

.empty-primary-btn {
  height: 34px;
  padding: 0 18px;
  border-radius: 8px;
  font-weight: 500;
}

.empty-secondary-btn {
  height: 34px;
  padding: 0 14px;
  border-radius: 8px;
  color: var(--text-secondary);
}

.empty-kbd {
  margin-left: 8px;
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--bg-tertiary);
  color: var(--text-tertiary);
  font-size: 10.5px;
  font-family: inherit;
}

.empty-recent {
  width: 100%;
  margin-top: 14px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--bg-secondary);
  border: 1px solid var(--border-secondary);
  text-align: left;
  box-sizing: border-box;
}

.empty-recent-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-tertiary);
  margin-bottom: 6px;
}

.empty-recent-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: 4px;
}

.empty-recent-item {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12.5px;
  cursor: pointer;
  text-align: left;
  min-width: 0;
}

.empty-recent-item:hover,
.empty-recent-item:focus-visible {
  background: var(--bg-hover);
  color: var(--accent-color);
}

.empty-recent-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.empty-recent-schema {
  margin-left: auto;
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-tertiary);
}

.empty-ai-btn {
  margin-top: 4px;
  color: var(--text-secondary);
}

.empty-ai-btn:hover {
  color: var(--accent-color);
}
</style>
