<template>
  <div class="admin-scope settings-layout">
    <!-- 顶栏：标题 / 徽标 / 多实例提示 / 导出 / 右上角操作 -->
    <header class="settings-header">
      <div class="header-left">
        <button type="button" class="header-back" title="返回管理驾驶舱" aria-label="返回管理驾驶舱" @click="goDashboard">
          <el-icon :size="16"><ArrowLeft /></el-icon>
        </button>
        <h1 class="header-title">系统设置</h1>
        <span v-if="isRemote && currentUser?.isAdmin" class="role-badge role-badge--admin">管理员</span>
        <span v-else-if="!isRemote" class="deploy-tag">本地模式</span>
        <span class="deploy-note">
          {{ multiInstance ? '远程模式：保存后当前实例立即生效，其他实例将在数秒内同步' : '单实例模式：保存后立即生效' }}
        </span>
      </div>
      <div class="header-actions">
        <el-tooltip content="导出系统设置、提示词、目录、连接、审计配置、收藏为 SQL 文件" placement="bottom" :show-after="300">
          <el-dropdown trigger="click" :disabled="exporting" @command="handleExportConfig">
            <el-button size="small" :loading="exporting" class="export-btn">
              <el-icon><Download /></el-icon>
              导出配置(SQL)
              <el-icon class="el-icon--right"><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="sqlite">SQLite 方言（桌面/本地库）</el-dropdown-item>
                <el-dropdown-item command="mysql">MySQL/MariaDB 方言（跨方言迁移用）</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </el-tooltip>
        <AdminTopActions :show-dashboard="true" :show-settings="false" variant="plain" />
      </div>
    </header>

    <div class="settings-body">
      <!-- 左侧垂直导航（窄屏折叠为顶部横向滚动） -->
      <aside class="settings-nav" aria-label="系统设置导航">
        <router-link
          v-for="item in visibleNavItems"
          :key="item.path"
          :to="item.path"
          class="nav-item"
          :class="{ 'is-active': isNavActive(item.path) }"
        >
          <el-icon :size="15"><component :is="item.icon" /></el-icon>
          <span class="nav-label">{{ item.title }}</span>
        </router-link>
      </aside>

      <main class="settings-content">
        <router-view />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  ArrowDown,
  ArrowLeft,
  ChatLineSquare,
  Connection,
  DataBoard,
  Document,
  Download,
  Link,
  Monitor,
  Setting,
  Tickets,
  User,
  UserFilled,
} from '@element-plus/icons-vue'
import { exportUserConfigSql, type UserConfigExportDialect } from '@/api/system'
import { getSysMode } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import AdminTopActions from '@/views/admin/components/AdminTopActions.vue'

interface NavItem {
  path: string
  title: string
  icon: Component
  remoteOnly?: boolean
}

const router = useRouter()
const route = useRoute()
const authStore = useAuthStore()

const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const exporting = ref(false)

const currentUser = computed(() => authStore.currentUser)
const multiInstance = computed(() => isRemote.value && sessionStorage.getItem('isDesktop') !== 'true')

const navItems: NavItem[] = [
  { path: '/admin', title: '概览', icon: DataBoard },
  { path: '/admin/settings/general', title: '通用', icon: Setting },
  { path: '/admin/settings/ai', title: 'AI 模型', icon: Monitor },
  { path: '/admin/settings/external', title: '外部认证', icon: Link, remoteOnly: true },
  { path: '/admin/settings/roles', title: '角色', icon: UserFilled, remoteOnly: true },
  { path: '/admin/settings/users', title: '用户', icon: User, remoteOnly: true },
  { path: '/admin/settings/prompts', title: '提示词', icon: ChatLineSquare },
  { path: '/admin/settings/connections', title: '连接', icon: Connection },
  { path: '/admin/settings/audit-log', title: '审计日志', icon: Document },
  { path: '/admin/settings/audit-config', title: '审计配置', icon: Tickets },
]

const visibleNavItems = computed(() => navItems.filter((item) => !item.remoteOnly || isRemote.value))

function isNavActive(path: string): boolean {
  return route.path === path
}

function goDashboard() {
  router.push('/admin')
}

async function handleExportConfig(dialect: UserConfigExportDialect) {
  exporting.value = true
  try {
    await exportUserConfigSql(dialect)
    ElMessage.success('配置已导出')
  } catch {
    ElMessage.error('导出失败')
  } finally {
    exporting.value = false
  }
}

function handleSessionExpired(event: Event) {
  const message = (event as CustomEvent).detail?.message || '登录已过期，请重新登录'
  ElMessage.warning(message)
  router.push('/')
}

onMounted(() => {
  authStore.refreshUser()
  // 部署模式兜底：以 /sysMode 结果为准，仅决定导航显隐与提示，不作为权限边界
  getSysMode().then((resp) => {
    const data = (resp.data as any)?.data ?? resp.data
    if (data && typeof data.isRemote !== 'undefined') {
      isRemote.value = !!data.isRemote
      sessionStorage.setItem('isRemote', String(!!data.isRemote))
      authStore.setRemote(!!data.isRemote)
    }
  }).catch(() => { /* 保持现有值 */ })
  window.addEventListener('session-expired', handleSessionExpired)
})

onBeforeUnmount(() => {
  window.removeEventListener('session-expired', handleSessionExpired)
})
</script>

<style scoped>
.settings-layout {
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-tertiary);
  overflow: hidden;
}

.settings-header {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 18px;
  background: var(--bg-primary);
  border-bottom: 1px solid var(--border-primary);
}

.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex-wrap: wrap;
}

.header-back {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border-radius: 8px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  color: var(--text-secondary);
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.header-back:hover {
  border-color: var(--admin-accent);
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
}

.header-title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  color: var(--text-primary);
  letter-spacing: 0.2px;
}

.deploy-tag {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border-radius: 999px;
  font-size: 11px;
  color: var(--text-tertiary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-primary);
  white-space: nowrap;
}

.deploy-note {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.settings-body {
  flex: 1;
  min-height: 0;
  display: flex;
}

.settings-nav {
  width: 208px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 14px 10px;
  background: var(--bg-primary);
  border-right: 1px solid var(--border-primary);
  overflow-y: auto;
  box-sizing: border-box;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 9px;
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  color: var(--text-secondary);
  font-size: 13px;
  text-decoration: none;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.nav-item:hover {
  background: var(--admin-accent-soft);
  color: var(--admin-accent);
}

.nav-item.is-active {
  background: var(--admin-accent-soft);
  color: var(--admin-accent);
  font-weight: 600;
  box-shadow: inset 2px 0 0 var(--admin-accent);
}

.nav-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.settings-content {
  flex: 1;
  min-width: 0;
  min-height: 0;
  padding: 16px;
  box-sizing: border-box;
  overflow: hidden;
}

/* 旧组件内自带高度/滚动，统一收口到设置内容区 */
.settings-content :deep(.role-permission-page) {
  height: 100%;
  background: transparent;
}

.settings-content :deep(.role-permission-page .page-content) {
  padding: 0;
}

.settings-content :deep(.prompt-management-page) {
  height: 100%;
}

.settings-content :deep(.conn-dir-management) {
  height: 100%;
  padding: 0;
}

.settings-content :deep(.audit-log-container) {
  height: 100%;
  padding: 0;
}

.settings-content :deep(.audit-config-container) {
  padding: 0;
  overflow-y: auto;
  height: 100%;
  box-sizing: border-box;
}

.settings-content :deep(.user-management) {
  height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  padding: 0;
}

@media (max-width: 900px) {
  .settings-body {
    flex-direction: column;
  }

  .settings-nav {
    width: 100%;
    flex-direction: row;
    gap: 4px;
    padding: 8px 12px;
    border-right: none;
    border-bottom: 1px solid var(--border-primary);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .nav-item {
    flex-shrink: 0;
    height: 30px;
    padding: 0 10px;
  }

  .nav-item.is-active {
    box-shadow: inset 0 -2px 0 var(--admin-accent);
  }

  .deploy-note {
    display: none;
  }
}
</style>
