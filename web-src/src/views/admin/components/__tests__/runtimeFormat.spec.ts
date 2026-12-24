import { describe, expect, it } from 'vitest'
import { fmtCores, isContainerScope } from '../runtimeFormat'

describe('runtimeFormat container helpers', () => {
  it('isContainerScope 仅 container 口径返回 true', () => {
    expect(isContainerScope({ scope: 'container' })).toBe(true)
    expect(isContainerScope({ scope: 'host' })).toBe(false)
    expect(isContainerScope({})).toBe(false)
    expect(isContainerScope(null)).toBe(false)
    expect(isContainerScope(undefined)).toBe(false)
  })

  it('fmtCores 格式化大核数与小配额并去掉多余 0', () => {
    expect(fmtCores(8)).toBe('8')
    expect(fmtCores(1.5)).toBe('1.5')
    expect(fmtCores(0.01)).toBe('0.01')
    expect(fmtCores(0.0072)).toBe('0.0072')
    expect(fmtCores(0)).toBe('0')
    expect(fmtCores(120)).toBe('120')
    expect(fmtCores(null)).toBe('—')
    expect(fmtCores(undefined)).toBe('—')
  })
})
