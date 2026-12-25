import http from './index'
import type { AxiosRequestConfig, AxiosResponse } from 'axios'
import type { ApiResponse } from './auth'

/** 数据库连接配置 */
export interface Connection {
  id?: string
  name?: string
  dbType?: string
  parentId?: string
  host?: string
  port?: number | string
  username?: string
  password?: string
  database?: string
  remark?: string
  [key: string]: unknown
}

/** 连接列表查询参数 */
export interface ListConnParams {
  name?: string
  parentId?: string
  page?: number
  pageSize?: number
}

/** 分页列表结果 */
export interface PageResult<T> {
  data: T[]
  total: number
}

/** 目录树节点 */
export interface DirTreeNode {
  id: string
  label: string
  value: string
  type?: string
  children?: DirTreeNode[]
  checked?: boolean
  [key: string]: unknown
}

/** showTree 查询参数 */
export interface ShowTreeParams {
  connId: string
  key: string
  type: string
  level: number | string
  schema?: string
}

/** 树节点（showTree 返回的数据库对象节点） */
export interface TreeNode {
  id?: string
  label?: string
  type?: string
  data?: unknown
  isLeaf?: boolean
  [key: string]: unknown
}

/** 表信息 */
export interface TableInfo {
  name: string
  comment?: string
  schema?: string
  [key: string]: unknown
}

/** listTableNames schema 引用 */
export interface SchemaRef {
  connId: string
  schema: string
}

/** 列出连接，对应 GET /listConn2（管理员专属） */
export function listConn(params: ListConnParams): Promise<AxiosResponse<ApiResponse<PageResult<Connection>> | ApiResponse>> {
  return http.get('/listConn2', { params })
}

/** 当前用户有权限的连接（非管理员可用），对应 GET /listUserConn */
export interface UserConn {
  connId: string
  name?: string
  dbType?: string
  dbSchema?: string | null
  dbVersion?: string | null
  dirName?: string | null
}

export function listUserConn(config?: AxiosRequestConfig): Promise<AxiosResponse<ApiResponse<UserConn[]>>> {
  return http.get('/listUserConn', config)
}

/** 保存连接，对应 POST /saveConn */
export function saveConn(row: Connection, config?: AxiosRequestConfig): Promise<AxiosResponse<ApiResponse<Connection> | ApiResponse>> {
  return http.post('/saveConn', row, config)
}

/** 测试数据库连接，对应 POST /testDbConn */
export function testDbConn(row: Connection, config?: AxiosRequestConfig): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/testDbConn', row, config)
}

/** 删除连接，对应 POST /delConn */
export function delConn(id: string): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/delConn', null, { params: { id } })
}

/** 列出目录树，对应 GET /listDirTree */
export function listDirTree(): Promise<AxiosResponse<ApiResponse<DirTreeNode[]>>> {
  return http.get('/listDirTree')
}

/** 删除目录树节点，对应 POST /delTreeNode */
export function delTreeNode(id: string): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/delTreeNode', null, { params: { id } })
}

/** 保存目录树，对应 POST /saveTree */
export function saveTree(treeData: DirTreeNode[]): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/saveTree', treeData)
}

/** 拖动调整连接所属目录与同目录顺序，对应 POST /saveConnParent
 *  只改 t_conn.parent_id / sort_no，不校验/重建连接，离线库也能调整。 */
export function saveConnParent(items: { id: string; parentId: string; sortNo?: number }[]): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/saveConnParent', items)
}

/** 浏览数据库对象树，对应 GET /showTree */
export function showTree(params: ShowTreeParams): Promise<AxiosResponse<ApiResponse<TreeNode[]>>> {
  return http.get('/showTree', { params })
}

/** 当前用户对指定表的有效访问级别（full / column / none） */
export interface TableAccessResult {
  level: 'full' | 'column' | 'none'
  allowedColumns: string[]
}

/** 查询表访问级别，对应 GET /tableAccess */
export function getTableAccess(params: {
  connId: string
  schema: string
  table: string
}): Promise<AxiosResponse<ApiResponse<TableAccessResult>>> {
  return http.get('/tableAccess', { params })
}

/** 列出表，对应 GET /listTable */
export function listTable(connId: string, schema: string): Promise<AxiosResponse> {
  return http.get('/listTable', { params: { connId, schema } })
}

/** 列出表名（单连接单 schema），对应 GET /listTableNames */
export function listTableNames(connId: string, schema: string): Promise<AxiosResponse<ApiResponse<TableInfo[] | string[]>>> {
  return http.get('/listTableNames', { params: { connId, schema: schema || '' } })
}

/** 列出表名（多 schema），对应 GET /listTableNames，schemas 为 JSON 字符串 */
export function listTableNamesBySchemas(schemas: SchemaRef[]): Promise<AxiosResponse<ApiResponse<TableInfo[]>>> {
  return http.get('/listTableNames', { params: { schemas: JSON.stringify(schemas) } })
}

/** 数据同步 - 获取同步目标（schema/table 列表），对应 GET /sync/targets */
export function getSyncTargets(connId: string): Promise<AxiosResponse> {
  return http.get('/sync/targets', { params: { connId } })
}

/** 数据同步 - 比较表结构，对应 POST /sync/compareSchema */
export function compareSyncSchema(formData: FormData): Promise<AxiosResponse> {
  return http.post('/sync/compareSchema', formData)
}

/** 数据同步 - 比较表数据，对应 POST /sync/compareData */
export function compareSyncData(formData: FormData): Promise<AxiosResponse> {
  return http.post('/sync/compareData', formData)
}

/** 数据同步 - 生成同步 SQL，对应 POST /sync/generateSyncSQL */
export function generateSyncSQL(formData: FormData): Promise<AxiosResponse> {
  return http.post('/sync/generateSyncSQL', formData)
}

/** 数据同步 - 分块比较数据，对应 POST /sync/compareDataChunked，支持 AbortSignal */
export function compareDataChunked(formData: FormData, signal?: AbortSignal): Promise<AxiosResponse> {
  const config = signal ? { signal } : undefined
  return http.post('/sync/compareDataChunked', formData, config)
}

/** 数据同步 - 应用结构差异，对应 POST /sync/applySchemaDiff */
export function applySchemaDiff(formData: FormData): Promise<AxiosResponse> {
  return http.post('/sync/applySchemaDiff', formData)
}

/** 数据同步 - 应用数据同步，对应 POST /sync/applyDataSync，支持 AbortSignal */
export function applyDataSync(formData: FormData, signal?: AbortSignal): Promise<AxiosResponse> {
  const config = signal ? { signal } : undefined
  return http.post('/sync/applyDataSync', formData, config)
}

/** 数据同步 - Dry-Run 试运行，对应 POST /sync/dryRun
 *  不执行写操作，返回预估影响行数与示例 SQL。 */
export function dryRunSync(formData: FormData): Promise<AxiosResponse> {
  return http.post('/sync/dryRun', formData)
}

/** 数据同步 - 获取回滚日志，对应 GET /sync/rollbackLog
 *  返回指定会话的撤销 SQL 列表，供用户确认后回滚。 */
export function getRollbackLog(sessionId: string): Promise<AxiosResponse> {
  return http.get('/sync/rollbackLog', { params: { sessionId } })
}

/** 数据同步 - 执行回滚，对应 POST /sync/rollback
 *  按逆序执行撤销 SQL，需对目标连接有写权限。 */
export function rollbackSync(sessionId: string): Promise<AxiosResponse> {
  const formData = new FormData()
  formData.append('sessionId', sessionId)
  return http.post('/sync/rollback', formData)
}

/** 数据同步 - 导出报告，对应 POST /sync/exportReport
 *  payload 包含同步结果与元信息；format 为 'html' 或 'csv'。
 *  返回 { filename, url, format }，url 可经 /exports/<filename> 下载。 */
export function exportSyncReport(payload: Record<string, unknown>): Promise<AxiosResponse> {
  return http.post('/sync/exportReport', payload)
}

/** 监控 - 获取指标，对应 GET /monitor/metrics */
export function getMonitorMetrics(connId: string): Promise<AxiosResponse> {
  return http.get('/monitor/metrics', { params: { connId } })
}

/** 监控 - 获取资源，对应 GET /monitor/resources */
export function getMonitorResources(connId: string, schema: string): Promise<AxiosResponse> {
  return http.get('/monitor/resources', { params: { connId, schema } })
}

/** 监控 - 获取进程列表，对应 GET /monitor/processes */
export function getMonitorProcesses(connId: string): Promise<AxiosResponse> {
  return http.get('/monitor/processes', { params: { connId } })
}

/** 监控 - 服务器变量/状态项 */
export interface MonitorVarItem {
  name: string
  value: string
}

/** 监控 - 服务器变量/状态完整列表返回结构 */
export interface MonitorVarListResult {
  items: MonitorVarItem[]
  count: number
  supported: boolean
  unsupportedMessage?: string
  /** 后端方言适配时回传的数据库类型（如 mysql / oracle），供前端 AI 分析使用 */
  dbType?: string
  /** 后端回传的数据库版本号 */
  version?: string
}

/** 监控 - 获取完整服务器变量列表（带方言适配），对应 GET /monitor/variables/all
 *  scope: global | session
 *  返回 { items, count, supported, unsupportedMessage } */
export function getMonitorAllVariables(connId: string, scope: 'global' | 'session'): Promise<AxiosResponse<ApiResponse<MonitorVarListResult>>> {
  return http.get('/monitor/variables/all', { params: { connId, scope } })
}

/** 监控 - 获取完整状态指标列表（带方言适配），对应 GET /monitor/status/all
 *  返回 { items, count, supported, unsupportedMessage } */
export function getMonitorAllStatus(connId: string): Promise<AxiosResponse<ApiResponse<MonitorVarListResult>>> {
  return http.get('/monitor/status/all', { params: { connId } })
}

/** 监控历史指标点 */
export interface MonitorHistoryPoint {
  timestamp: string
  value: number
}

/** 监控 - 获取历史趋势，对应 GET /monitor/history
 *  interval 取值：raw（原始）/ 5min（5分钟均值）/ 1hour（1小时均值）
 *  返回 { points: [{ timestamp, value }] } */
export function getMonitorHistory(
  connId: string,
  metric: string,
  from: string,
  to: string,
  interval: 'raw' | '5min' | '1hour'
): Promise<AxiosResponse<ApiResponse<{ points: MonitorHistoryPoint[] }>>> {
  return http.get('/monitor/history', { params: { connId, metric, from, to, interval } })
}

/** 监控 - 获取锁与事务等待，对应 GET /monitor/locks */
export function getLocks(connId: string): Promise<AxiosResponse> {
  return http.get('/monitor/locks', { params: { connId } })
}

/** 监控 - 慢查询明细（MySQL 取自 performance_schema digest，Oracle 取自 v$sql） */
export interface MonitorSlowQuery {
  digestText: string
  avgMs: number
  totalMs?: number
  cpuMs?: number
  execCount: number
  rowsExamined?: number
  rowsSent?: number
  rowsAffected?: number
  noIndexUsed?: number
  bufferGets?: number
  diskReads?: number
  firstSeen?: string
  lastSeen?: string
  sqlId?: string
  schemaName?: string
  module?: string
}

/** 监控 - 慢查询明细查询参数 */
export interface MonitorSlowQueryParams {
  page?: number
  pageSize?: number
  /** SQL 文本模糊匹配关键字 */
  keyword?: string
  /** 发生时间（最后出现时间）起点，格式 YYYY-MM-DD HH:mm:ss */
  startTime?: string
  /** 发生时间（最后出现时间）终点，格式 YYYY-MM-DD HH:mm:ss */
  endTime?: string
}

/** 监控 - 慢查询分析返回结构 */
export interface MonitorSlowQueryResult {
  queries: MonitorSlowQuery[]
  count: number
  /** 过滤后的总条数（分页用） */
  total?: number
  page?: number
  pageSize?: number
  supported: boolean
  reason?: string
}

/** 监控 - 获取慢查询分析（支持分页与过滤），对应 GET /monitor/slow-queries */
export function getSlowQueries(
  connId: string,
  params: MonitorSlowQueryParams = {}
): Promise<AxiosResponse<ApiResponse<MonitorSlowQueryResult>>> {
  return http.get('/monitor/slow-queries', { params: { connId, ...params } })
}

// ===== 数据库用户与库管理（仅 MySQL/MariaDB/Oracle；非本地模式仅管理员） =====

/** 数据库用户信息 */
export interface DbUserItem {
  username: string
  host?: string
}

/** 数据库用户列表响应：restricted=true 表示连接账号无系统表权限，仅返回当前账号 */
export interface DbUserListResult {
  users: DbUserItem[]
  restricted: boolean
}

/** 创建/重置数据库用户密码参数 */
export interface DbUserSaveParams {
  connId: string
  username: string
  /** MySQL 主机模式，如 localhost、%，仅 MySQL/MariaDB 使用 */
  host?: string
  password: string
}

/** 创建库/schema 参数 */
export interface DbSchemaCreateParams {
  connId: string
  schema: string
  /** Oracle 创建 schema 等价于创建用户，需指定密码 */
  password?: string
  /** MySQL 字符集，可空 */
  charset?: string
  /** MySQL 排序规则，可空 */
  collation?: string
  /** Oracle 默认表空间，可空（默认 users） */
  tableSpace?: string
}

/** 列出连接内数据库用户，对应 GET /db/admin/users */
export function listDbUsers(connId: string): Promise<AxiosResponse<ApiResponse<DbUserListResult>>> {
  return http.get('/db/admin/users', { params: { connId } })
}

/** 创建数据库用户，对应 POST /db/admin/user/save */
export function createDbUser(params: DbUserSaveParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/user/save', params, { params: { mode: 'create' } })
}

/** 重置数据库用户密码，对应 POST /db/admin/user/save?mode=resetpwd */
export function resetDbUserPassword(params: DbUserSaveParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/user/save', params, { params: { mode: 'resetpwd' } })
}

/** 删除数据库用户，对应 POST /db/admin/user/drop */
export function dropDbUser(params: DbUserSaveParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/user/drop', params)
}

/** 列出连接内所有库/schema（管理员视角，不过滤），对应 GET /db/admin/schemas */
export function listAdminSchemas(connId: string, config?: AxiosRequestConfig): Promise<AxiosResponse<ApiResponse<string[]>>> {
  return http.get('/db/admin/schemas', { params: { connId }, ...config })
}

/** 创建库/schema，对应 POST /db/admin/schema/create */
export function createDbSchema(params: DbSchemaCreateParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/schema/create', params)
}

/** 删除库/schema，对应 POST /db/admin/schema/drop */
export function dropDbSchema(connId: string, schema: string): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/schema/drop', { connId, schema })
}

// ===== 数据库用户权限管理 =====

/** 用户权限条目 */
export interface DbUserPrivilege {
  /** 权限名，如 SELECT、INSERT；Oracle 角色权限时为角色名 */
  privilege: string
  /** 权限对象：*.* / db.* / db.table；Oracle 系统权限为空、角色权限为 [ROLE] */
  object: string
  /** 是否可转授 */
  grantOption: boolean
}

/** 用户权限列表响应 */
export interface DbUserPrivilegeListResult {
  privileges: DbUserPrivilege[]
}

/** 授予/撤销权限参数 */
export interface DbUserPrivilegeParams {
  connId: string
  username: string
  host?: string
  /** 逗号分隔的权限列表，如 "SELECT,INSERT,UPDATE" */
  privileges: string
  /** 权限对象：*.* / db.* / db.table；Oracle 系统权限为空、角色权限为 [ROLE] */
  object?: string
  /** MySQL 是否 WITH GRANT OPTION */
  grantOption?: boolean
}

/** 列出用户权限，对应 GET /db/admin/user/privileges */
export function listDbUserPrivileges(connId: string, username: string, host?: string): Promise<AxiosResponse<ApiResponse<DbUserPrivilegeListResult>>> {
  return http.get('/db/admin/user/privileges', { params: { connId, username, host } })
}

/** 授予用户权限，对应 POST /db/admin/user/privilege/grant */
export function grantDbUserPrivilege(params: DbUserPrivilegeParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/user/privilege/grant', params)
}

/** 撤销用户权限，对应 POST /db/admin/user/privilege/revoke */
export function revokeDbUserPrivilege(params: DbUserPrivilegeParams): Promise<AxiosResponse<ApiResponse>> {
  return http.post('/db/admin/user/privilege/revoke', params)
}

/** 只读连接：临时开启写入窗口（仅当前进程有效） */
export function unlockConnWrite(params: { connId: string; durationSecs: number }): Promise<AxiosResponse<ApiResponse<{ unlockRemaining: number }>>> {
  return http.post('/conn/readonly/unlock', params)
}

/** 只读连接：查询当前是否可写与解锁剩余时间 */
export function getConnReadOnlyState(connId: string): Promise<AxiosResponse<ApiResponse<{ readOnly: boolean; unlockRemaining: number; allowed: boolean }>>> {
  return http.get('/conn/readonly/state', { params: { connId } })
}
