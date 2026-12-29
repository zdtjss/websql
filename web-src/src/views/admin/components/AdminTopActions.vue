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

    <el-tooltip :content="pendingPath === '/classical' ? '正在进入经典视图…' : '经典视图'" placement="bottom" :show-after="300">
      <button
        type="button"
        class="ata-btn"
        :class="{ 'is-loading': pendingPath === '/classical' }"
        :disabled="!!pendingPath"
        :aria-busy="pendingPath === '/classical'"
        aria-label="经典视图"
        @click="go('/classical')"
        @mouseenter="prefetch('/classical')"
        @focus="prefetch('/classical')"
      >
        <el-icon :size="15"><component :is="pendingPath === '/classical' ? Loading : Grid" /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip v-if="showAuditLog" content="SQL 审计日志" placement="bottom" :show-after="300">
      <button
        type="button"
        class="ata-btn"
        aria-label="SQL 审计日志"
        @click="go('/admin/audit-log')"
        @mouseenter="prefetch('/admin/audit-log')"
        @focus="prefetch('/admin/audit-log')"
      >
        <el-icon :size="15"><DocumentChecked /></el-icon>
      </button>
    </el-tooltip>

    <el-tooltip :content="pendingPath === '/ai' ? '正在进入 AI 对话…' : 'AI 对话'" placement="bottom" :show-after="300">
      <button
        type="button"
        class="ata-btn"
        :class="{ 'is-loading': pendingPath === '/ai' }"
        :disabled="!!pendingPath"
        :aria-busy="pendingPath === '/ai'"
        aria-label="AI 对话"
        @click="go('/ai')"
        @mouseenter="prefetch('/ai')"
        @focus="prefetch('/ai')"
      >
        <el-icon :size="15"><component :is="pendingPath === '/ai' ? Loading : ChatDotRound" /></el-icon>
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

    <!-- 仅远程模式存在登录态，本地/桌面模式无需退出登录 -->
    <template v-if="authStore.isRemote">
      <span class="ata-divider" aria-hidden="true"></span>

      <el-tooltip content="退出登录" placement="bottom" :show-after="300">
        <button
          type="button"
          class="ata-btn ata-btn--danger"
          :class="{ 'is-loading': loggingOut }"
          :disabled="loggingOut"
          :aria-busy="loggingOut"
          aria-label="退出登录"
          @click="handleLogout"
        >
          <el-icon :size="15"><component :is="loggingOut ? Loading : SwitchButton" /></el-icon>
        </button>
      </el-tooltip>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ChatDotRound, DocumentChecked, Grid, HomeFilled, Loading, Refresh, Setting, SwitchButton } from '@element-plus/icons-vue'
import { logout as logoutApi } from '@/api/auth'
import { bioSkipAutoLoginKey } from '@/utils/bioAuth'
import { clearPendingSync } from '@/composables/useStorage'
import { useAuthStore } from '@/stores/auth'
import { preloadRoute, prefetchClassicViewPermission } from '@/router'

const props = withDefaults(
  defineProps<{
    showRefresh?: boolean
    refreshing?: boolean
    showSettings?: boolean
    showDashboard?: boolean
    showAuditLog?: boolean
    /** bar：深紫渐变身份条上的半透明描边按钮；plain：浅色/深色页面顶栏 */
    variant?: 'bar' | 'plain'
  }>(),
  {
    showRefresh: false,
    refreshing: false,
    showSettings: true,
    showDashboard: false,
    showAuditLog: false,
    variant: 'plain',
  },
)

const emit = defineEmits<{
  refresh: []
}>()

const router = useRouter()
const authStore = useAuthStore()

const pendingPath = ref('')
const loggingOut = ref(false)
let idleHandle: number | null = null
let idleTimer: number | null = null

/** 悬停/聚焦或空闲时提前下载目标页面分包，首次点击即可快速进入 */
function prefetch(path: string) {
  preloadRoute(path)
  if (path === '/classical') prefetchClassicViewPermission()
}

function prefetchAll() {
  if (props.showAuditLog) prefetch('/admin/audit-log')
  prefetch('/classical')
  prefetch('/ai')
}

onMounted(() => {
  if (typeof window.requestIdleCallback === 'function') {
    idleHandle = window.requestIdleCallback(
      () => {
        idleHandle = null
        prefetchAll()
      },
      { timeout: 2000 }
    )
  } else {
    idleTimer = window.setTimeout(() => {
      idleTimer = null
      prefetchAll()
    }, 800)
  }
})

onBeforeUnmount(() => {
  if (idleHandle !== null && typeof window.cancelIdleCallback === 'function') {
    window.cancelIdleCallback(idleHandle)
  }
  if (idleTimer !== null) window.clearTimeout(idleTimer)
})

async function go(path: string) {
  if (pendingPath.value || router.currentRoute.value.path === path) return
  pendingPath.value = path
  try {
    await router.push(path)
  } catch {
    // 导航被取消或被守卫重定向时忽略，由 finally 复位状态
  } finally {
    pendingPath.value = ''
  }
}

async function handleLogout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    const resp = await logoutApi()
    ElMessage(resp.data?.data || '已退出登录')
  } catch {
    // 登出接口失败时仍清理本地会话，避免停留在管理员页面
  } finally {
    // 标记显式退出登录：回登录入口只展示密码登录，不自动唤起生物识别
    sessionStorage.setItem(bioSkipAutoLoginKey, '1')
    authStore.clearAuth()
    clearPendingSync()
    loggingOut.value = false
    void router.replace('/')
  }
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
  animation: ata-spin 0.9s linear infinite;
}

.ata-btn--danger:hover:not(:disabled) {
  background: rgba(245, 108, 108, 0.12);
  border-color: var(--danger-color, #f56c6c);
  color: var(--danger-color, #f56c6c);
}

.ata-divider {
  width: 1px;
  height: 18px;
  background: var(--border-primary);
  flex-shrink: 0;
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

.admin-top-actions--bar .ata-divider {
  background: rgba(255, 255, 255, 0.28);
}

@media (max-width: 768px) {
  .ata-btn {
    padding: 0 8px;
  }
}
</style>
