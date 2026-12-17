<template>
    <div class="sql-toolbar" @dblclick="onToolbarDblClick">
        <div class="toolbar-left">
            <el-button :type="exectingSql ? 'danger' : 'primary'" size="small" class="tb-btn tb-btn-exec"
                @click="emit('exec')"
                :title="exectingSql ? '终止执行' : 'F9 执行选中内容或光标所在语句'">
                <el-icon class="tb-btn-icon">
                    <Loading v-if="exectingSql" />
                    <VideoPlay v-else />
                </el-icon>{{ exectingSql ? '终止' : '执行' }}
            </el-button>
            <el-button size="small" class="tb-btn" @click="emit('format')" title="Ctrl + Shift + F">美化</el-button>
            <el-button size="small" class="tb-btn" @click="emit('optimize')" title="AI SQL优化建议">优化</el-button>
            <el-divider direction="vertical" />
            <el-button size="small" class="tb-btn" @click="emit('showHistory')" title="执行历史">历史</el-button>
            <el-button size="small" class="tb-btn" @click="emit('showSnippet')" title="SQL 收藏夹">收藏</el-button>
            <el-dropdown trigger="click" @command="onMoreCommand">
                <el-button size="small" class="tb-btn tb-more-btn" title="更多" aria-label="更多操作">
                    <el-icon :size="14"><MoreFilled /></el-icon>
                </el-button>
                <template #dropdown>
                    <el-dropdown-menu>
                        <el-dropdown-item command="execFile">执行 SQL 文件</el-dropdown-item>
                        <el-dropdown-item command="refreshSchema">刷新补全信息</el-dropdown-item>
                        <el-dropdown-item command="openTableManager">表管理</el-dropdown-item>
                    </el-dropdown-menu>
                </template>
            </el-dropdown>
            <input ref="fileInputRef" type="file" accept=".sql" class="hidden-file-input" @change="onFileChange" />
        </div>

        <div class="toolbar-right">
            <span class="max-rows-label">行数上限</span>
            <el-input :model-value="maxLine" style="width: 44px;" size="small" class="max-rows-input"
                @update:model-value="(v: string) => emit('update:maxLine', v)" />
        </div>
    </div>
</template>

<script lang="ts" setup>
import { ref } from 'vue'
import { Loading, MoreFilled, VideoPlay } from '@element-plus/icons-vue'

defineProps<{
    exectingSql: boolean
    maxLine: string
    refreshingSchema: boolean
}>()

const emit = defineEmits<{
    exec: []
    format: []
    optimize: []
    showHistory: []
    showSnippet: []
    execFile: [options: any]
    refreshSchema: []
    openTableManager: []
    toggleMaximize: []
    'update:maxLine': [value: string]
}>()

const fileInputRef = ref<HTMLInputElement | null>(null)

// ── 双击工具栏空白处切换编辑器最大化（忽略按钮/输入框等交互控件） ──
function onToolbarDblClick(e: MouseEvent) {
    const target = e.target as HTMLElement | null
    if (target?.closest('button, input, .el-dropdown')) return
    emit('toggleMaximize')
}

// ── 更多菜单 ──
function onMoreCommand(command: string) {
    if (command === 'execFile') {
        fileInputRef.value?.click()
    } else if (command === 'refreshSchema') {
        emit('refreshSchema')
    } else if (command === 'openTableManager') {
        emit('openTableManager')
    }
}

function onFileChange(e: Event) {
    const input = e.target as HTMLInputElement
    const file = input.files?.[0]
    if (file) emit('execFile', { file })
    input.value = ''
}
</script>

<style scoped>
.sql-toolbar {
    height: 28px;
    flex: 0 0 28px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 8px;
    background: var(--bg-toolbar);
    border-bottom: 1px solid var(--border-primary);
    gap: 4px;
    box-sizing: border-box;
    min-width: 0;
}

.sql-toolbar .toolbar-left {
    display: flex;
    align-items: center;
    gap: 2px;
    min-width: 0;
}

.sql-toolbar .toolbar-right {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
}

.sql-toolbar .tb-btn {
    height: 22px;
    padding: 0 7px;
    font-size: 12px;
    border-radius: 4px;
    margin-left: 0 !important;
}

.sql-toolbar .tb-btn-exec {
    padding: 0 9px;
}

.tb-btn-icon {
    margin-right: 3px;
}

.sql-toolbar .tb-more-btn {
    width: 24px;
    padding: 0;
    justify-content: center;
}

.sql-toolbar .el-divider--vertical {
    margin: 0 3px;
    height: 12px;
}

.hidden-file-input {
    display: none;
}

.max-rows-label {
    font-size: 12px;
    color: var(--text-tertiary);
    white-space: nowrap;
}

.max-rows-input :deep(.el-input__wrapper) {
    min-height: 20px;
    padding: 0 4px;
}

.max-rows-input :deep(.el-input__inner) {
    font-size: 12px;
    text-align: center;
}

</style>
