/** 登录落地与路由守卫共享的落地路径解析 */

export interface LandingContext {
  isAdmin: boolean
  isRemote: boolean
  defaultHomepage: 'ai' | 'classical' | string
}

/**
 * 解析登录后的落地路径：
 * - 仅远程管理员默认进入管理驾驶舱 /admin；
 * - 普通用户与本地/桌面模式按 defaultHomepage 落地（ai / classical）。
 */
export function resolveLandingPath(ctx: LandingContext): string {
  if (ctx.isAdmin && ctx.isRemote) return '/admin'
  return ctx.defaultHomepage === 'classical' ? '/classical' : '/ai'
}

export interface StoredSessionUser {
  id?: string
  name?: string
  isAdmin?: boolean
}

/** 统一解析 sessionStorage 中的 currentUser，避免各处重复 JSON.parse 与异常崩溃。 */
export function readStoredUser(storage: Pick<Storage, 'getItem'> = sessionStorage): StoredSessionUser {
  try {
    const raw = storage.getItem('currentUser')
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}
