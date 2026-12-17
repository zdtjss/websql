/**
 * 输入框「@ 引用表」的候选构建与模糊匹配（纯函数，便于单测）。
 *
 * 候选范围始终是当前已选 Schema 下的全部表（tableList）；
 * 已选中的表在候选项中带「已选」标识，并允许重复选中。
 */

export interface MentionTable {
  name: string
  comment?: string
  schema?: string
  label?: string
}

export interface MentionTableOption {
  /** 插入输入框的文本与 selectedTables 使用的键（label || name） */
  value: string
  /** ElMention 选项显示键 */
  label: string
  name: string
  comment: string
  schema: string
  /** 是否已在 selectedTables 中（用于展示「已选」标识） */
  selected: boolean
}

/** 表在选择器 / tableContext 中的统一键：多 Schema 时为 schema.name，否则为 name */
export function tableKey(table: MentionTable): string {
  return table.label || table.name
}

/** 将当前 Schema 下的表列表转换为 ElMention 选项（保留原始字段用于自定义渲染） */
export function buildMentionOptions(
  tables: MentionTable[],
  selectedTables: string[] = [],
): MentionTableOption[] {
  if (!Array.isArray(tables) || tables.length === 0) return []
  const selected = new Set(Array.isArray(selectedTables) ? selectedTables : [])
  return tables.map((table) => {
    const key = tableKey(table)
    return {
      value: key,
      label: key,
      name: table.name,
      comment: table.comment || '',
      schema: table.schema || '',
      selected: selected.has(key),
    }
  })
}

/** 子序列匹配打分（query 已在 text 中按顺序命中时返回正分，未命中返回 0） */
function subsequenceScore(text: string, query: string): number {
  let qi = 0
  let gaps = 0
  let lastMatch = -1
  for (let i = 0; i < text.length && qi < query.length; i++) {
    if (text[i] === query[qi]) {
      if (lastMatch >= 0) gaps += i - lastMatch - 1
      lastMatch = i
      qi++
    }
  }
  if (qi < query.length) return 0
  // 命中越紧凑、越靠前分数越高；最低 1 分保证子序列命中的表仍可展示
  return Math.max(1, 40 - gaps * 2 - lastMatch)
}

/** 单个字段的匹配得分：完全相等 > 前缀 > 子串 > 子序列 */
function fieldScore(text: string, query: string): number {
  if (!text) return 0
  const lower = text.toLowerCase()
  if (lower === query) return 100
  if (lower.startsWith(query)) return 90
  const index = lower.indexOf(query)
  if (index >= 0) return 70 - Math.min(index, 20)
  return subsequenceScore(lower, query)
}

/** 计算表选项与搜索词的综合匹配得分（0 表示不匹配） */
export function scoreMentionOption(option: MentionTableOption, pattern: string): number {
  const query = (pattern || '').trim().toLowerCase()
  if (!query) return 1
  const nameScore = fieldScore(option.name, query)
  const labelScore = fieldScore(option.label, query)
  const commentScore = fieldScore(option.comment, query)
  const schemaScore = fieldScore(option.schema, query)
  // 名称权重最高，其次 label（含 schema 前缀），注释与 Schema 作为补充命中
  return Math.max(nameScore * 1.2, labelScore, commentScore * 0.7, schemaScore * 0.4)
}

/** 模糊过滤并按相关度降序输出，空查询保持原始顺序；结果最多 maxResults 条 */
export function filterMentionOptions(
  options: MentionTableOption[],
  pattern: string,
  maxResults = 50,
): MentionTableOption[] {
  const query = (pattern || '').trim().toLowerCase()
  if (!query) return options.slice(0, maxResults)
  const scored: { option: MentionTableOption; score: number; index: number }[] = []
  options.forEach((option, index) => {
    const score = scoreMentionOption(option, query)
    if (score > 0) scored.push({ option, score, index })
  })
  scored.sort((a, b) => b.score - a.score || a.index - b.index)
  return scored.slice(0, maxResults).map((item) => item.option)
}
