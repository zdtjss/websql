/**
 * 连接主题色：按 connId 稳定映射到 6 色调色板。
 * 亮 / 暗主题各一套，仅用于色点、轨道激活描边、页签色点。
 */
export const CONNECTION_COLORS_LIGHT = [
  '#4f7cff',
  '#2ea88f',
  '#9b6dff',
  '#e08a3c',
  '#37a4c9',
  '#d96b9a',
]

export const CONNECTION_COLORS_DARK = [
  '#7b9bff',
  '#4fc3ab',
  '#b591ff',
  '#f0a865',
  '#5fbfdd',
  '#e889b1',
]

export function connectionHash(connId: string): number {
  const text = String(connId ?? '')
  let hash = 0
  for (let i = 0; i < text.length; i++) {
    hash = (hash * 31 + text.charCodeAt(i)) >>> 0
  }
  return hash
}

export function connectionColorIndex(connId: string): number {
  return connectionHash(connId) % CONNECTION_COLORS_LIGHT.length
}

export function connectionColor(connId: string, dark = false): string {
  const palette = dark ? CONNECTION_COLORS_DARK : CONNECTION_COLORS_LIGHT
  return palette[connectionColorIndex(connId)]
}
