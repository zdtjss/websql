<template>
  <div class="admin-top-actions" :class="`admin-top-actions--${variant}`">
    <el-tooltip v-if="showDashboard" content="返回驾驶舱" placement="bottom" :show-after="300">
      <button type="button" class="ata-btn" aria-label="返回驾驶舱" @click="go('/admin')">
        <el-icon :size="15"><HomeFilled /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip v-if="showSettings" content="系统设置" placement="bottom" :show-after="300">
      <button type="button" class="ata-btn" aria-label="系统设置" @click="go('/admin/settings/general')">
        <el-icon :size="15"><Setting /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip content="经典视图" placement="bottom" :show-after="300">
      <button type="button" class="ata-btn" aria-label="经典视图" @click="go('/classical')">
        <el-icon :size="15"><Grid /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip content="AI 对话" placement="bottom" :show-after="300">
      <button type="button" class="ata-btn" aria-label="AI 对话" @click="go('/ai')">
        <el-icon :size="15"><ChatDotRound /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip v-if="showRefresh" content="刷新" placement="bottom" :show-after="300">
      <button
        type="button"
        class="ata-btn"
        :class="{ 'is-loading': refreshing }"
        :disabled="refreshing"
        aria-label="刷新"
        @click="emit('refresh')"
      >
        <el-icon :size="15"><Refresh /></el-icon>
      </button>
    </el-tooltip>
  </div>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'
import { ChatDotRound, Grid, HomeFilled, Refresh, Setting } from '@element-plus/icons-vue'

const props = withDefaults(
  defineProps<{
    showRefresh?: boolean
    refreshing?: boolean
    showSettings?: boolean
    showDashboard?: boolean
    /** bar：深紫渐变身份条上的半透明描边按钮；plain：浅色/深色页面顶栏 */
    variant?: 'bar' | 'plain'
  }>(),
  {
    showRefresh: false,
    refreshing: false,
    showSettings: true,
    showDashboard: false,
    variant: 'plain',
  },
)

const emit = defineEmits<{
  refresh: []
}>()

const router = useRouter()

function go(path: string) {
  if (router.currentRoute.value.path !== path) router.push(path)
}

// 供模板使用，避免 props 未使用告警
void props
</script>

<style scoped>
.admin-top-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.ata-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--admin-accent-border);
  background: var(--bg-primary);
  color: var(--admin-accent);
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease, opacity 0.15s ease;
}

.ata-btn:hover:not(:disabled) {
  background: var(--admin-accent-soft);
  border-color: var(--admin-accent);
}

.ata-btn:disabled {
  cursor: default;
  opacity: 0.65;
}

.ata-btn.is-loading .el-icon {
  animation: ata-spin 1s linear infinite;
}

@keyframes ata-spin {
  to {
    transform: rotate(360deg);
  }
}

/* 深紫渐变身份条上的半透明描边按钮 */
.admin-top-actions--bar .ata-btn {
  background: rgba(255, 255, 255, 0.1);
  border-color: rgba(255, 255, 255, 0.28);
  color: #ffffff;
}

.admin-top-actions--bar .ata-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.22);
  border-color: rgba(255, 255, 255, 0.52);
}

@media (max-width: 768px) {
  .ata-btn {
    padding: 0 8px;
  }
}
</style>
