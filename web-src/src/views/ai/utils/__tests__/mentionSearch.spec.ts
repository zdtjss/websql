import { describe, expect, it } from 'vitest'
import {
  buildMentionOptions,
  filterMentionOptions,
  tableKey,
  type MentionTable,
} from '../mentionSearch'

const tables: MentionTable[] = [
  { name: 'orders', comment: '订单主表', schema: 'sales', label: 'sales.orders' },
  { name: 'order_items', comment: '订单明细', schema: 'sales', label: 'sales.order_items' },
  { name: 'users', comment: '用户表', schema: 'sales', label: 'sales.users' },
  { name: 'products', comment: '产品表', schema: 'sales', label: 'sales.products' },
]

describe('buildMentionOptions', () => {
  it('候选始终包含当前 Schema 下全部表', () => {
    expect(buildMentionOptions(tables)).toHaveLength(4)
  })

  it('已选中的表带 selected 标识，未选中的不带', () => {
    const options = buildMentionOptions(tables, ['sales.orders', 'sales.users'])
    expect(options.filter((o) => o.selected).map((o) => o.name)).toEqual(['orders', 'users'])
    expect(options.filter((o) => !o.selected).map((o) => o.name)).toEqual([
      'order_items',
      'products',
    ])
  })

  it('已选表使用 label 键匹配（单 Schema 时即 name）', () => {
    const singleSchema = [{ name: 'orders' }, { name: 'users', schema: 'main' }]
    const options = buildMentionOptions(singleSchema, ['orders'])
    expect(options.find((o) => o.name === 'orders')?.selected).toBe(true)
    expect(options.find((o) => o.name === 'users')?.selected).toBe(false)
  })

  it('空表列表直接返回空数组', () => {
    expect(buildMentionOptions([], ['sales.orders'])).toEqual([])
  })

  it('选项 value 使用 label 键，可用于回填 selectedTables', () => {
    const option = buildMentionOptions(tables).find((o) => o.name === 'orders')
    expect(option?.value).toBe('sales.orders')
    expect(option?.label).toBe('sales.orders')
  })
})

describe('filterMentionOptions', () => {
  const options = buildMentionOptions(tables)

  it('空查询保持原始顺序并返回全部', () => {
    expect(filterMentionOptions(options, '').map((o) => o.name)).toEqual([
      'orders',
      'order_items',
      'users',
      'products',
    ])
  })

  it('大小写不敏感且支持名称子串', () => {
    expect(filterMentionOptions(options, 'ORDER').map((o) => o.name)).toEqual([
      'orders',
      'order_items',
    ])
  })

  it('前缀匹配优先于普通子串匹配', () => {
    const result = filterMentionOptions(options, 'order')
    // orders 为前缀命中，order_items 也是前缀命中；两者都排在非名称命中的结果之前
    expect(result[0].name).toBe('orders')
    expect(result[1].name).toBe('order_items')
  })

  it('支持按中文注释模糊搜索', () => {
    expect(filterMentionOptions(options, '订单').map((o) => o.name)).toEqual([
      'orders',
      'order_items',
    ])
  })

  it('支持子序列匹配（od 命中 orders / order_items）', () => {
    const names = filterMentionOptions(options, 'od').map((o) => o.name)
    expect(names).toContain('orders')
    expect(names).toContain('order_items')
  })

  it('无匹配时返回空数组', () => {
    expect(filterMentionOptions(options, 'zzzz')).toEqual([])
  })

  it('超出上限时截断而不是丢弃', () => {
    const many = buildMentionOptions(
      Array.from({ length: 80 }, (_, i) => ({ name: `table_${i}` })),
    )
    expect(filterMentionOptions(many, '')).toHaveLength(50)
    expect(filterMentionOptions(many, '')).toHaveLength(50)
  })

  it('过滤后仍保留 selected 标识', () => {
    const withSelected = buildMentionOptions(tables, ['sales.orders'])
    const result = filterMentionOptions(withSelected, 'order')
    expect(result.find((o) => o.name === 'orders')?.selected).toBe(true)
    expect(result.find((o) => o.name === 'order_items')?.selected).toBe(false)
  })
})

describe('tableKey', () => {
  it('优先使用 label，缺省回退 name', () => {
    expect(tableKey({ name: 'orders', label: 'sales.orders' })).toBe('sales.orders')
    expect(tableKey({ name: 'orders' })).toBe('orders')
  })
})
