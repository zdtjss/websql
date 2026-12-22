import http from './index'
import type { AxiosResponse } from 'axios'
import type { ApiResponse } from './auth'

/** 单实例运行指标（不支持/无权限的字段为 null） */
export interface InstanceMetrics {
  cpuPercent: number
  systemCpuPercent: number
  load1: number | null
  load5: number | null
  load15: number | null
  memAllocBytes: number
  memSysBytes: number
  goroutines: number
  /** 进程启动以来 Goroutine 峰值（旧版本心跳可能缺失） */
  goroutinesPeak?: number
  gcCount: number
  ioReadBps: number | null
  ioWriteBps: number | null
  netRxUtilPercent: number | null
  netTxUtilPercent: number | null
}

/** 单个数据库连接池的运行快照（等待次数/耗时为最近一个采样周期的增量） */
export interface PoolStat {
  id: string
  name: string
  /** 数据库官方类型：mysql / mariadb / oracle / sqlite */
  dbType: string
  /** 数据库官方版本（如 8.0.36 / 10.11.6） */
  dbVersion?: string
  /** 连接所属目录（连接树目录名） */
  dirName?: string
  maxOpen: number
  open: number
  inUse: number
  idle: number
  waitCount: number
  waitDurationMs: number
}

/** 实例数据库连接池快照（连接池分属不同连接，不做跨池聚合；top 包含全部连接池，按使用率降序） */
export interface PoolSnapshot {
  poolCount: number
  top: PoolStat[]
}

/** 实例心跳快照（不含应用版本字段，仅含 Go 运行时版本） */
export interface InstanceInfo {
  instanceId: string
  hostname: string
  addr: string
  pid: number
  mode: string
  isCurrent: boolean
  online: boolean
  startedAt: string
  lastSeenAt: string
  uptimeSeconds: number
  metrics: InstanceMetrics
  /** 数据库连接池快照（旧版本心跳可能缺失） */
  pools?: PoolSnapshot
  /** Go 运行时版本（旧版本心跳可能缺失） */
  goVersion?: string
}

/** 近 7 日趋势条目（操作数 + 当日活跃用户数） */
export interface OverviewTrendPoint {
  date: string
  count: number
  activeUsers: number
}

/** 系统使用情况统计（来自共享管理库，多实例下天然汇总） */
export interface AdminOverviewUsage {
  users: number
  admins: number
  roles: number
  connections: number
  aiSessions: number
  prompts: number
  auditTotal: number
  auditLast24h: number
  auditLast7d: number
  auditFailed: number
  activeUsers24h: number
  trend7d: OverviewTrendPoint[]
}

/** 运行状态摘要（本次响应请求实例视角，管理库为多实例共享资源） */
export interface AdminOverviewRuntime {
  status: string
  db: string
  dbLatencyMs: number
  /** 管理库官方类型：mysql / mariadb / oracle / sqlite */
  dbType: string
  /** 管理库官方版本 */
  dbVersion: string
  /** 管理库连接池状态（当前响应实例） */
  dbPool?: PoolStat
  mode: string
  isDesktop: boolean
  goVersion: string
  instanceId: string
  startedAt: string
  uptimeSeconds: number
  instancesTotal: number
  instancesOnline: number
}

/** AI 模型配置摘要（不含 apiKey/BaseURL） */
export interface AdminOverviewAI {
  configured: boolean
  modelCount: number
  selectedModelId: string
}

/** 管理驾驶舱概览响应 */
export interface AdminOverview {
  runtime: AdminOverviewRuntime
  instances: InstanceInfo[]
  usage: AdminOverviewUsage
  ai: AdminOverviewAI
  generatedAt: string
}

/** 获取管理驾驶舱概览，对应 GET /admin/overview（管理员） */
export function getAdminOverview(): Promise<AxiosResponse<ApiResponse<AdminOverview>>> {
  return http.get('/admin/overview')
}

/** 运行趋势时间范围 */
export type OverviewHistoryRange = '1h' | '6h' | '24h' | '7d'

/** 运行指标趋势点（按时间桶聚合后的平均值） */
export interface OverviewHistoryMetricsPoint {
  /** 时间桶起始时间（epoch 毫秒） */
  t: number
  cpuPercent: number
  systemCpuPercent: number
  load1: number | null
  load5: number | null
  load15: number | null
  memAllocBytes: number
  memSysBytes: number
  goroutines: number
  ioReadBps: number | null
  ioWriteBps: number | null
  netRxUtilPercent: number | null
  netTxUtilPercent: number | null
}

/** 连接池使用趋势点（使用中/空闲/打开为平均值，等待次数为桶内合计） */
export interface OverviewHistoryPoolPoint {
  t: number
  inUse: number
  idle: number
  open: number
  maxOpen: number
  waitCount: number
  waitDurationMs: number
}

/** 单个连接池的趋势序列（接口返回全部连接池，按平均使用率降序） */
export interface OverviewHistoryPoolSeries {
  id: string
  name: string
  dbType: string
  dbVersion?: string
  dirName?: string
  points: OverviewHistoryPoolPoint[]
}

/** 管理驾驶舱运行趋势历史响应 */
export interface AdminOverviewHistory {
  instanceId: string
  range: OverviewHistoryRange
  from: number
  to: number
  bucketMs: number
  metrics: OverviewHistoryMetricsPoint[]
  poolSeries: OverviewHistoryPoolSeries[]
  managementPool: OverviewHistoryPoolPoint[]
}

/** 获取实例运行指标与高占比连接池趋势，对应 GET /admin/overview/history（管理员） */
export function getAdminOverviewHistory(params: {
  instanceId?: string
  range: OverviewHistoryRange
}): Promise<AxiosResponse<ApiResponse<AdminOverviewHistory>>> {
  return http.get('/admin/overview/history', { params })
}
