import http from './index'
import type { AxiosResponse } from 'axios'
import type { ApiResponse } from './auth'

/** 单实例运行指标（不支持/无权限的字段为 null） */
export interface InstanceMetrics {
  cpuPercent: number
  /** 容器模式为配额占用率（0-100），宿主模式为宿主 CPU 使用率 */
  systemCpuPercent: number
  load1: number | null
  load5: number | null
  load15: number | null
  memAllocBytes: number
  memSysBytes: number
  /** 宿主或容器内存已用字节数（旧版本心跳可能缺失） */
  systemMemUsedBytes: number | null
  /** 宿主或容器内存总量字节数（旧版本心跳可能缺失） */
  systemMemTotalBytes: number | null
  goroutines: number
  /** 进程启动以来 Goroutine 峰值（旧版本心跳可能缺失） */
  goroutinesPeak?: number
  gcCount: number
  ioReadBps: number | null
  ioWriteBps: number | null
  netRxUtilPercent: number | null
  netTxUtilPercent: number | null
  /** 指标采集口径：container 为容器 cgroup，host/缺省为宿主机（旧版本心跳缺失） */
  scope?: 'host' | 'container'
  /** 容器实际消耗 CPU 核数 */
  cpuUsageCores?: number
  /** 容器有效 CPU 上限核数（配额/可用核数） */
  cpuLimitCores?: number
  /** 是否设置了 CPU 配额硬上限 */
  cpuLimited?: boolean
  /** 最近采样周期被限流次数 */
  cpuThrottledCount?: number
  /** 最近采样周期被限流时长（毫秒） */
  cpuThrottledMs?: number
  /** 内存总量是否为容器内存上限（false 表示无上限，总量取宿主总量） */
  memLimited?: boolean
  /** 网络接收速率（字节/秒，旧版本心跳缺失） */
  netRxBps?: number | null
  /** 网络发送速率（字节/秒，旧版本心跳缺失） */
  netTxBps?: number | null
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
  systemMemUsedBytes: number | null
  systemMemTotalBytes: number | null
  goroutines: number
  ioReadBps: number | null
  ioWriteBps: number | null
  netRxUtilPercent: number | null
  netTxUtilPercent: number | null
  /** 容器有效 CPU 上限核数（旧版本采样缺失为 null） */
  cpuLimitCores: number | null
  /** 时间桶内被限流次数合计 */
  cpuThrottledCount: number
  /** 时间桶内被限流时长合计（毫秒） */
  cpuThrottledMs: number
  /** 网络接收速率均值（字节/秒，旧版本采样缺失为 null） */
  netRxBps: number | null
  /** 网络发送速率均值（字节/秒，旧版本采样缺失为 null） */
  netTxBps: number | null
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
