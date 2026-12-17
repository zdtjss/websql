<template>
  <div class="batch-tabs-inline" role="tablist" aria-label="结果集">
    <template v-for="tab in tabs" :key="tab.name">
      <el-tooltip
        v-if="tab.type !== 'modify-summary'"
        :content="tab.item?.sql || ''"
        placement="bottom"
        :show-after="400"
        popper-class="sql-history-tooltip"
      >
        <button
          type="button"
          role="tab"
          class="batch-tab-btn"
          :class="{ 'is-active': isActive(tab.name), 'is-error': tab.item?.status === 'error' }"
          :aria-selected="isActive(tab.name)"
          @click="onSelect(tab.name)"
        >
          <span class="batch-tab-text">结果 {{ tab.queryNum }}</span>
          <span v-if="tab.item?.status === 'error'" class="batch-tag is-danger">错误</span>
          <span v-else-if="tab.item?.status === 'success'" class="batch-tag is-ok">{{ (tab.item?.data || []).length }}行</span>
        </button>
      </el-tooltip>
      <button
        v-else
        type="button"
        role="tab"
        class="batch-tab-btn"
        :class="{ 'is-active': isActive(tab.name), 'is-error': tab.hasError }"
        :aria-selected="isActive(tab.name)"
        @click="onSelect(tab.name)"
      >
        <span class="batch-tab-text">修改汇总</span>
        <span v-if="tab.hasError" class="batch-tag is-danger">{{ tab.allFailed ? '全部失败' : '部分失败' }}</span>
        <span v-else-if="tab.hasRollback" class="batch-tag is-info">已回滚</span>
        <span v-else class="batch-tag is-warn">{{ tab.modifyCount }}条</span>
      </button>
    </template>
  </div>
</template>

<script lang="ts" setup>
const props = defineProps<{
    tabs: any[]
    modelValue: string
}>()

const emit = defineEmits<{
    'update:modelValue': [value: string]
    change: [name: string | number]
}>()

function isActive(name: string | number) {
    return String(name) === String(props.modelValue)
}

function onSelect(name: string | number) {
    emit('update:modelValue', String(name))
    emit('change', name)
}
</script>

<style scoped>
.batch-tabs-inline {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
}

.batch-tabs-inline::-webkit-scrollbar {
    display: none;
}

.batch-tab-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 22px;
    padding: 0 7px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
    white-space: nowrap;
    flex-shrink: 0;
    transition: background-color 0.12s ease, color 0.12s ease;
}

.batch-tab-btn:hover {
    background: var(--bg-hover);
    color: var(--accent-color);
}

.batch-tab-btn.is-active {
    background: var(--bg-active);
    color: var(--accent-color);
    font-weight: 500;
}

.batch-tab-btn.is-error .batch-tab-text {
    color: var(--danger-color, #f56c6c);
}

.batch-tab-text {
    font-variant-numeric: tabular-nums;
}

.batch-tag {
    font-size: 10px;
    line-height: 16px;
    padding: 0 4px;
    border-radius: 3px;
    flex-shrink: 0;
}

.batch-tag.is-ok {
    background: rgba(103, 194, 58, 0.14);
    color: var(--success-color, #67c23a);
}

.batch-tag.is-danger {
    background: rgba(245, 108, 108, 0.14);
    color: var(--danger-color, #f56c6c);
}

.batch-tag.is-info {
    background: var(--bg-inline-bar);
    color: var(--text-tertiary);
}

.batch-tag.is-warn {
    background: rgba(230, 162, 60, 0.16);
    color: var(--warning-color, #e6a23c);
}
</style>
