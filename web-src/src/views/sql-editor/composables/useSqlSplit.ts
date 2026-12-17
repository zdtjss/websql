import { ref } from 'vue'
import { useStorage } from '@/composables/useStorage'

/**
 * SQL 编辑器 / 结果区分栏比例（全局共享，供多个已打开页签沿用同一比例）。
 * 持久化键为 classicalSqlSplit，默认 52 / 48。
 */
const SPLIT_KEY = 'classicalSqlSplit'
export const DEFAULT_SPLIT = 0.52
const MIN_SPLIT = 0.15
const MAX_SPLIT = 0.9
const GOOD_SPLIT_MAX = 0.85

const storage = useStorage()

function readStoredSplit(): number {
  const raw = storage.getItem(SPLIT_KEY)
  const val = raw != null ? Number(raw) : NaN
  if (!Number.isFinite(val) || val < MIN_SPLIT || val > MAX_SPLIT) return DEFAULT_SPLIT
  return val
}

export const sqlSplitRatio = ref<number>(readStoredSplit())

let lastGoodRatio = sqlSplitRatio.value > GOOD_SPLIT_MAX ? DEFAULT_SPLIT : sqlSplitRatio.value

function persist(val: number) {
  try {
    storage.setItem(SPLIT_KEY, String(Number(val.toFixed(4))))
  } catch {
    // ignore
  }
}

/** 更新分栏比例；next 为编辑器区域占比 */
export function setSqlSplitRatio(next: number, options: { persist?: boolean } = {}) {
  const clamped = Math.min(MAX_SPLIT, Math.max(MIN_SPLIT, next))
  sqlSplitRatio.value = clamped
  if (clamped <= GOOD_SPLIT_MAX) lastGoodRatio = clamped
  if (options.persist !== false) persist(clamped)
}

/** 上次非零（结果区未折叠 / 未过低）的编辑器占比 */
export function getLastGoodSplitRatio(): number {
  return lastGoodRatio > MIN_SPLIT && lastGoodRatio <= GOOD_SPLIT_MAX ? lastGoodRatio : DEFAULT_SPLIT
}

export function resetSqlSplitRatio() {
  lastGoodRatio = DEFAULT_SPLIT
  setSqlSplitRatio(DEFAULT_SPLIT)
}
