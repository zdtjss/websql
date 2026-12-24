import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useStorage } from '@/composables/useStorage'
import { readStoredUser, resolveLandingPath } from './landing'

const routes: RouteRecordRaw[] = [
  {
    // 首页不再直接渲染 ChatView：守卫统一解析远程管理员 → /admin，其余按 defaultHomepage 落地
    path: '/',
    name: 'AIChat',
    component: () => import('@/views/ai/ChatView.vue')
  },
  {
    path: '/admin',
    name: 'AdminOverview',
    component: () => import('@/views/admin/AdminOverview.vue'),
    meta: { title: '管理驾驶舱', requiresAdmin: true }
  },
  {
    path: '/admin/audit-log',
    name: 'SQLAuditLog',
    component: () => import('@/views/admin/components/SQLAuditLog.vue'),
    meta: { title: 'SQL 审计日志', requiresAdmin: true }
  },
  {
    path: '/admin/settings/audit-log',
    redirect: '/admin/audit-log'
  },
  {
    path: '/admin/settings',
    component: () => import('@/views/system/SettingsLayout.vue'),
    meta: { title: '系统设置', requiresAdmin: true },
    redirect: '/admin/settings/general',
    children: [
      {
        path: 'general',
        name: 'GeneralSettings',
        component: () => import('@/views/system/settings/GeneralSettings.vue'),
        meta: { title: '通用设置' }
      },
      {
        path: 'ai',
        name: 'AIModelSettings',
        component: () => import('@/views/system/settings/AIModelSettings.vue'),
        meta: { title: 'AI 模型' }
      },
      {
        path: 'external',
        name: 'ExternalAuthSettings',
        component: () => import('@/views/system/settings/ExternalAuthSettings.vue'),
        meta: { title: '外部认证', remoteOnly: true }
      },
      {
        path: 'roles',
        name: 'RolePermission',
        component: () => import('@/views/system/RolePermission.vue'),
        meta: { title: '角色权限', remoteOnly: true }
      },
      {
        path: 'users',
        name: 'UserManagement',
        component: () => import('@/views/system/UserManagement.vue'),
        meta: { title: '用户管理', remoteOnly: true }
      },
      {
        path: 'prompts',
        name: 'PromptManagement',
        component: () => import('@/views/system/PromptManagement.vue'),
        meta: { title: '提示词管理' }
      },
      {
        path: 'connections',
        name: 'ConnManagement',
        component: () => import('@/views/system/ConnManagement.vue'),
        meta: { title: '连接与目录' }
      },
      {
        path: 'audit-config',
        name: 'AuditConfig',
        component: () => import('@/views/system/AuditConfig.vue'),
        meta: { title: '审计配置' }
      }
    ]
  },
  {
    // 兼容旧链接/书签：旧系统管理页重定向到设置默认子页
    path: '/system-management',
    redirect: '/admin/settings/general'
  },
  {
    path: '/ai',
    name: 'ChatExplicit',
    component: () => import('@/views/ai/ChatView.vue'),
    meta: { title: 'AI 对话' }
  },
  {
    path: '/classical',
    name: 'ClassicalView',
    component: () => import('@/views/classical/ClassicalView.vue'),
    meta: { title: '经典视图', requiresClassicView: true }
  }
]

const router = createRouter({
  history: createWebHistory(),
  routes
})

const storage = useStorage()

let cachedDefaultHomepage: string | null = null

export function resetDefaultHomepageCache() {
  cachedDefaultHomepage = null
}

async function getDefaultHomepage(): Promise<string> {
  if (cachedDefaultHomepage !== null) return cachedDefaultHomepage
  const stored = localStorage.getItem('defaultHomepage')
  if (stored) {
    cachedDefaultHomepage = stored
    return stored
  }
  try {
    const auth = sessionStorage.getItem('authentication') || ''
    const apiBase = import.meta.env.VITE_API_URL || ''
    const resp = await fetch(apiBase + '/system/config/public', {
      headers: { 'Authorization': auth }
    })
    if (resp.ok) {
      const data = await resp.json()
      const homepage = data.data?.defaultHomepage || 'ai'
      cachedDefaultHomepage = homepage
      storage.setItem('defaultHomepage', homepage)
      return homepage
    }
  } catch { /* ignore */ }
  cachedDefaultHomepage = 'ai'
  storage.setItem('defaultHomepage', 'ai')
  return 'ai'
}

// 经典视图权限缓存：按 token 隔离 + 短期 TTL，避免每次进入 /classical 都同步等待一次网络请求
const CLASSIC_PERMISSION_TTL = 60 * 1000
let classicPermissionCache: { auth: string; at: number } | null = null
let classicPermissionPromise: Promise<boolean> | null = null

async function checkClassicViewPermission(): Promise<boolean> {
  // 桌面模式直接允许（isDesktop 是权威判据）
  if (sessionStorage.getItem('isDesktop') === 'true') {
    return true
  }
  // 本地 Web 模式（明确 isRemote=false）直接允许
  if (sessionStorage.getItem('isRemote') === 'false') {
    return true
  }
  // 远程模式或部署模式未知：必须先有登录态，再向后端确认
  const auth = sessionStorage.getItem('authentication') || ''
  if (!auth) {
    return false
  }
  if (
    classicPermissionCache &&
    classicPermissionCache.auth === auth &&
    Date.now() - classicPermissionCache.at < CLASSIC_PERMISSION_TTL
  ) {
    return true
  }
  if (classicPermissionPromise) return classicPermissionPromise
  classicPermissionPromise = (async () => {
    try {
      const apiBase = import.meta.env.VITE_API_URL || ''
      const resp = await fetch(apiBase + '/canUseClassicView', {
        headers: { 'Authorization': auth }
      })
      if (resp.ok) {
        const data = await resp.json()
        const allowed = !!(data.data && data.data.allowed)
        // 仅缓存允许结果，权限被收回后最多 60 秒内重新向后端确认
        if (allowed) classicPermissionCache = { auth, at: Date.now() }
        return allowed
      }
    } catch { /* ignore */ }
    return false
  })().finally(() => {
    classicPermissionPromise = null
  })
  return classicPermissionPromise
}

/** 查询经典视图使用权限（带正结果短缓存与并发合并），供路由守卫与页面共用 */
export function ensureClassicViewPermission(): Promise<boolean> {
  return checkClassicViewPermission()
}

/** 预取经典视图权限，让首次点击 /classical 时守卫不再等待网络往返 */
export function prefetchClassicViewPermission(): void {
  void checkClassicViewPermission()
}

/** 预取目标路由的异步组件分包（不执行路由守卫，仅提前下载并解析 JS） */
export function preloadRoute(path: string): void {
  const resolved = router.resolve(path)
  for (const record of resolved.matched) {
    const loader = record.components?.default
    if (typeof loader === 'function') {
      void Promise.resolve((loader as () => unknown)()).catch(() => { /* 预取失败静默忽略 */ })
    }
  }
}

/** 统一解析当前会话的落地路径（远程管理员 → /admin；其余按 defaultHomepage，且校验经典视图权限） */
async function resolveCurrentLanding(): Promise<string> {
  const user = readStoredUser()
  const isRemote = sessionStorage.getItem('isRemote') === 'true'
  let homepage = await getDefaultHomepage()
  if (homepage !== 'classical' && homepage !== 'ai') homepage = 'ai'
  const isRemoteAdmin = !!user.isAdmin && isRemote
  if (!isRemoteAdmin && homepage === 'classical') {
    const allowed = await checkClassicViewPermission()
    if (!allowed) homepage = 'ai'
  }
  return resolveLandingPath({ isAdmin: !!user.isAdmin, isRemote, defaultHomepage: homepage })
}

router.beforeEach(async (to) => {
  if (to.path === '/') {
    return await resolveCurrentLanding()
  }
  if (to.meta.requiresAdmin) {
    const user = readStoredUser()
    if (!user.isAdmin) {
      return await resolveCurrentLanding()
    }
  }
  if (to.meta.requiresClassicView) {
    const allowed = await checkClassicViewPermission()
    if (!allowed) {
      const user = readStoredUser()
      const isRemote = sessionStorage.getItem('isRemote') === 'true'
      // 无经典视图权限时回落：远程管理员回驾驶舱，其余回 AI 对话（避免再次落到 /classical 造成循环）
      return resolveLandingPath({ isAdmin: !!user.isAdmin, isRemote, defaultHomepage: 'ai' })
    }
  }
  return true
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} - WebSQL` : 'WebSQL'
})

export default router
