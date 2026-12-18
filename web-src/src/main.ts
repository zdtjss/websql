import { createApp } from 'vue'
import { createPinia } from 'pinia'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'

import App from './App.vue'
import router from './router'
import { restoreFromBackend } from './composables/useStorage'

import './assets/main.css'
import './styles/db-tools.css'
import './styles/admin-theme.css'

// 桌面模式任务栏闪烁：AI 回复完成时由 ChatView 调用 window.Flash()，经 /desktop/flash
// 端点触发 Wails 内置 WebviewWindow.Flash 使任务栏图标闪烁。非桌面模式静默 no-op。
declare global {
  interface Window {
    Flash?: () => void
  }
}
window.Flash = () => {
  try {
    if (sessionStorage.getItem('isDesktop') !== 'true') return
    const apiBase = import.meta.env.VITE_API_URL || ''
    void fetch(apiBase + '/desktop/flash', { method: 'POST' })
  } catch {
    // 静默：闪烁失败不应影响业务
  }
}

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)

// 应用挂载前的静默登录引导：在任意组件与路由守卫初始化之前把系统模式与本地会话写入 sessionStorage，
// 彻底消除此前各视图 onMounted 异步 getSysModel 与首屏路由守卫之间的时序竞态。
// - 本地/桌面模式：写入 localToken 与 local 用户，组件 setup 阶段即为已登录态
// - 远程模式：仅写入 isRemote/isDesktop，登录仍由各视图弹框处理
// 任何异常都静默降级，不阻塞挂载（各视图的 getSysModel 作为兜底）。
async function bootstrap() {
  try {
    const apiBase = import.meta.env.VITE_API_URL || ''
    const resp = await fetch(apiBase + '/sysMode')
    if (!resp.ok) return
    const json = await resp.json()
    const data = json?.data ?? json ?? {}
    const isRemote = !!data.isRemote
    const isDesktop = !!data.isDesktop
    sessionStorage.setItem('isRemote', String(isRemote))
    sessionStorage.setItem('isDesktop', String(isDesktop))
    // isDesktop 为权威判据：桌面模式即使 isRemote 误为 true 也静默登录
    if ((isDesktop || !isRemote) && data.localToken) {
      sessionStorage.setItem('authentication', data.localToken)
      sessionStorage.setItem('currentUser', JSON.stringify({ id: 'local', name: 'local', isAdmin: true }))
      // 登录态就绪后从后端恢复用户级存储，确保 localStorage 在 app.mount 前完成填充
      await restoreFromBackend()
    }
  } catch {
    // 静默降级：交由各视图 getSysModel 兜底
  }
}

bootstrap().finally(() => {
  // 路由安装放在 bootstrap 之后：确保首屏守卫读取到已就绪的部署模式与登录态
  app.use(router)
  app.mount('#app')
  const splash = document.getElementById('boot-splash')
  if (splash) splash.remove()
})
