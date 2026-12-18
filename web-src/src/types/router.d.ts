import 'vue-router'

declare module 'vue-router' {
  interface RouteMeta {
    title?: string
    requiresClassicView?: boolean
    requiresAdmin?: boolean
    /** 仅远程模式展示/可用的设置页（布局隐藏导航，权限边界仍由后端保证） */
    remoteOnly?: boolean
  }
}
