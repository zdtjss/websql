import { describe, expect, it } from 'vitest'
import { readStoredUser, resolveLandingPath } from '../landing'

describe('resolveLandingPath', () => {
  it('远程管理员默认进入管理驾驶舱', () => {
    expect(resolveLandingPath({ isAdmin: true, isRemote: true, defaultHomepage: 'ai' })).toBe('/admin')
    expect(resolveLandingPath({ isAdmin: true, isRemote: true, defaultHomepage: 'classical' })).toBe('/admin')
  })

  it('远程普通用户按 defaultHomepage 落地', () => {
    expect(resolveLandingPath({ isAdmin: false, isRemote: true, defaultHomepage: 'ai' })).toBe('/ai')
    expect(resolveLandingPath({ isAdmin: false, isRemote: true, defaultHomepage: 'classical' })).toBe('/classical')
  })

  it('本地/桌面模式管理员仍按默认首页落地（不强制切驾驶舱）', () => {
    expect(resolveLandingPath({ isAdmin: true, isRemote: false, defaultHomepage: 'ai' })).toBe('/ai')
    expect(resolveLandingPath({ isAdmin: true, isRemote: false, defaultHomepage: 'classical' })).toBe('/classical')
  })

  it('未知或空默认首页回落到 /ai（深链/配置缺失场景）', () => {
    expect(resolveLandingPath({ isAdmin: false, isRemote: true, defaultHomepage: '' })).toBe('/ai')
    expect(resolveLandingPath({ isAdmin: false, isRemote: true, defaultHomepage: 'unknown' })).toBe('/ai')
  })
})

describe('readStoredUser', () => {
  it('解析 sessionStorage 中的 currentUser', () => {
    const storage = { getItem: (key: string) => (key === 'currentUser' ? JSON.stringify({ id: 'u1', name: '管理员', isAdmin: true }) : null) }
    expect(readStoredUser(storage)).toEqual({ id: 'u1', name: '管理员', isAdmin: true })
  })

  it('缺失或损坏时返回空对象，不抛异常', () => {
    expect(readStoredUser({ getItem: () => null })).toEqual({})
    expect(readStoredUser({ getItem: () => '{bad json' })).toEqual({})
    expect(readStoredUser({ getItem: () => 'null' })).toEqual({})
  })
})
