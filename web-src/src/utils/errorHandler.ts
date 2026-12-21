/**
 * 错误处理工具
 *
 * 提供：
 * 1. 从任意错误对象中提取原始消息
 * 2. 过滤堆栈/日志前缀等噪声
 * 3. 从 axios 错误中提取后端业务消息
 * 4. 统一错误处理（展示 + 返回消息）
 */

// 匹配 Go/通用堆栈行、panic、fatal 等
const STACK_LINE_PATTERN = /^\s*(goroutine\s+\d+|runtime\/|stack\s+trace|panic\s+recovered|fatal\s+error|panic\(|\.go:\d+\s*$)/i
// 匹配日志前缀，如 2024/01/01 12:00:00
const LOG_PREFIX_PATTERN = /^\d{4}\/\d{2}\/\d{2}\s+\d{2}:\d{2}:\d{2}\s+/
// 匹配十六进制地址（如 0xc000010028）
const HEX_ADDR_PATTERN = /0x[0-9a-fA-F]+/g

// 服务器文件路径脱敏
const FILE_PATH_PATTERN = /(\/tmp\/|\/var\/|\/home\/|[A-Z]:\\|\\Users\\)[^\s]*/gi

/** axios 错误响应结构（仅声明需要使用的字段） */
export interface AxiosErrorResponse {
  data?: unknown
  status: number
  statusText?: string
  headers?: unknown
  config?: unknown
}

/** 类 axios 错误对象结构（仅取需要访问的字段） */
interface AxiosLikeError {
  response?: AxiosErrorResponse
  code?: string | number
  message?: string
  /** 请求层已统一走过登录过期流程的标记 */
  __sessionExpired?: boolean
}

/** handleError 的可选配置 */
export interface HandleErrorOptions {
  /** 是否静默处理（不弹出 ElMessage 提示） */
  silent?: boolean
}

/** 判断值是否为普通对象（非 null） */
function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null
}

/**
 * 从任意错误对象中提取原始消息字符串
 * @param err 错误对象（任意类型）
 * @returns 原始消息字符串
 */
function extractRawMsg(err: unknown): string {
  if (!err) return ''
  if (err instanceof Error) return err.message || ''
  if (typeof err === 'string') return err
  if (isPlainObject(err)) {
    const msg = err.message
    if (msg) return String(msg)
  }
  try { return String(err) } catch { return '' }
}

/** 对消息中的服务器文件路径进行脱敏 */
function redactFilePaths(msg: string): string {
  return msg.replace(FILE_PATH_PATTERN, '***')
}

/**
 * 清理原始消息：去除堆栈行、日志前缀、十六进制地址，
 * 最终返回用户可读的错误消息
 * @param msg 原始消息
 * @returns 清理后的消息
 */
function extractErrorMsg(msg: string): string {
  msg = (msg || '').trim()
  if (!msg) return '系统错误'

  const lines = msg.split('\n')
  const meaningfulLines: string[] = []

  for (const line of lines) {
    let trimmed = line.trim()
    if (!trimmed) continue

    if (STACK_LINE_PATTERN.test(trimmed)) continue

    let cleaned = trimmed.replace(LOG_PREFIX_PATTERN, '').trim()
    if (!cleaned) continue

    if (STACK_LINE_PATTERN.test(cleaned)) continue

    if (cleaned.startsWith('PANIC:')) {
      cleaned = cleaned.slice(6).trim()
      if (!cleaned || STACK_LINE_PATTERN.test(cleaned)) continue
    }

    cleaned = cleaned.replace(HEX_ADDR_PATTERN, '').trim()
    if (cleaned) meaningfulLines.push(cleaned)
  }

  if (meaningfulLines.length === 0) return '系统内部错误'

  let result = meaningfulLines.join('; ')
  result = redactFilePaths(result)

  if (result.length > 500) {
    result = result.substring(0, 500) + '...'
  }

  return result
}

/**
 * 清理错误对象为可读字符串
 * @param err 错误对象
 * @returns 清理后的错误消息
 */
export function sanitizeError(err: unknown): string {
  const rawMsg = extractRawMsg(err)
  return extractErrorMsg(rawMsg)
}

/**
 * 拼接前缀与清理后的错误消息
 * @param prefix 前缀文本
 * @param err 错误对象
 * @returns 拼接后的消息
 */
export function sanitizeErrMsg(prefix: string, err: unknown): string {
  return prefix + sanitizeError(err)
}

/**
 * 从 axios 错误中提取后端返回的业务错误消息
 * @param err axios 错误对象
 * @returns 用户可读的错误消息
 */
function extractAxiosErrorMsg(err: unknown): string {
  const e = (isPlainObject(err) ? err : {}) as AxiosLikeError
  // 网络错误（无响应）
  if (!e.response) {
    if (e.code === 'ECONNABORTED' || e.message?.includes('timeout')) {
      return '请求超时，请检查网络或稍后重试'
    }
    if (e.message?.includes('Network Error')) {
      return '网络连接失败，请检查网络'
    }
    return sanitizeError(err)
  }
  // 有 HTTP 响应
  const resp = e.response
  const respData = resp.data
  // 后端统一响应格式 { code, msg, data, errCode?, hint? }
  if (respData && typeof respData === 'object') {
    const dataObj = respData as { msg?: unknown; hint?: unknown; errCode?: unknown }
    if (dataObj.msg) {
      const base = extractErrorMsg(String(dataObj.msg))
      const hint = typeof dataObj.hint === 'string' ? dataObj.hint.trim() : ''
      // 服务端已做分类时带上修复建议（errCode 用于埋点/引导，不直接展示）
      return hint && !base.includes(hint) ? `${base}（${hint}）` : base
    }
    // blob 错误体
    if (respData instanceof Blob) {
      return `请求失败 (HTTP ${resp.status})`
    }
  }
  // 纯文本
  if (typeof respData === 'string' && respData) {
    return extractErrorMsg(respData)
  }
  return `请求失败 (HTTP ${resp.status})`
}

/**
 * 标记该错误已由请求层统一走登录过期流程，
 * 调用方据此跳过业务级错误提示（避免会话过期时堆积多条提示）。
 */
export function markSessionExpiredError<T>(err: T): T {
  if (isPlainObject(err)) {
    ;(err as Record<string, unknown>).__sessionExpired = true
  }
  return err
}

/**
 * 判断是否为未授权（401）错误：统一由请求层 session-expired 流程提示，
 * 调用方不再重复弹窗（避免退出登录/会话过期时堆积多条错误提示）。
 */
export function isUnauthorizedError(err: unknown): boolean {
  if (!isPlainObject(err)) return false
  const e = err as AxiosLikeError
  if (e.__sessionExpired) return true
  if (e.response?.status === 401) return true
  return e.code === 401 || e.code === '401'
}

/**
 * 统一错误处理：从 axios 错误中提取业务消息并展示给用户
 * @param err 错误对象（通常是 axios 错误）
 * @param context 操作上下文描述，如"加载备份列表"
 * @param options 可选配置 { silent: false }
 * @returns 提取出的错误消息
 */
export function handleError(
  err: unknown,
  context: string = '',
  options: HandleErrorOptions = {}
): string {
  const msg = extractAxiosErrorMsg(err) || sanitizeError(err)
  const display = context ? `${context}失败: ${msg}` : msg
  if (!options.silent && !isUnauthorizedError(err)) {
    // 动态导入避免循环依赖
    import('element-plus').then(({ ElMessage }) => {
      ElMessage.error(display)
    })
  }
  return display
}
