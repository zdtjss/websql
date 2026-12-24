import type { Component } from 'vue'
import MonitorOverviewTab from './MonitorOverviewTab.vue'
import MonitorSessionsTab from './MonitorSessionsTab.vue'
import MonitorPerformanceTab from './MonitorPerformanceTab.vue'
import MonitorVariablesTab from './MonitorVariablesTab.vue'
import MonitorStatusTab from './MonitorStatusTab.vue'
import MonitorInnodbTab from './MonitorInnodbTab.vue'
import MonitorLocksTab from './MonitorLocksTab.vue'
import MonitorSlowTab from './MonitorSlowTab.vue'
import MonitorTopTablesTab from './MonitorTopTablesTab.vue'

/** 单个监控页签定义 */
export interface MonitorTabDef {
  name: string
  label: string
  component: Component
  /** 是否需要透传 schema（资源统计 / 表统计 / Kill 等） */
  schema?: boolean
  /** 支持的数据库类型（小写）；未声明表示所有数据库类型均展示 */
  dbTypes?: string[]
}

/**
 * 数据库监控页签清单：对话框（DatabaseMonitorPanel）与管理员驾驶舱（AdminDbMonitor）共用，
 * 新增页签只需在此登记一次，避免两处维护顺序与标签不一致。
 */
export const MONITOR_TABS: MonitorTabDef[] = [
  { name: 'overview', label: '概览', component: MonitorOverviewTab, schema: true },
  { name: 'sessions', label: '会话与进程', component: MonitorSessionsTab, schema: true },
  { name: 'performance', label: '性能趋势', component: MonitorPerformanceTab, schema: true },
  { name: 'variables', label: '服务器变量', component: MonitorVariablesTab },
  { name: 'status', label: '状态指标', component: MonitorStatusTab, schema: true },
  { name: 'innodb', label: 'InnoDB状态', component: MonitorInnodbTab, dbTypes: ['mysql', 'mariadb'] },
  { name: 'locks', label: '锁与等待', component: MonitorLocksTab },
  { name: 'slow', label: '慢查询分析', component: MonitorSlowTab },
  { name: 'topTables', label: '表统计', component: MonitorTopTablesTab, schema: true },
]

/**
 * 按数据库类型筛选可见页签；dbType 未知时返回全部页签，避免元数据缺失导致功能入口消失。
 */
export function getVisibleMonitorTabs(dbType?: string): MonitorTabDef[] {
  const type = String(dbType || '').trim().toLowerCase()
  if (!type) return MONITOR_TABS
  return MONITOR_TABS.filter((tab) => !tab.dbTypes || tab.dbTypes.includes(type))
}
