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
  gcCount: number
  ioReadBps: number | null
  ioWriteBps: number | null
  netRxUtilPercent: number | null
  netTxUtilPercent: number | null
}

/** 实例心跳快照（不含任何版本字段） */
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
}

/** 操作类型分布条目 */
export interface OverviewTypeCount {
  name: string
  count: number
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
  byType: OverviewTypeCount[]
  trend7d: OverviewTrendPoint[]
}

/** 运行状态摘要（本次响应请求实例视角） */
export interface AdminOverviewRuntime {
  status: string
  db: string
  dbLatencyMs: number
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
