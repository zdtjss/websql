package monitor

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/conn"
	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/pkg/safego"
	"websql/internal/pkg/sanitize"

	"github.com/jmoiron/sqlx"
)

// execWithRetry 带 SQLite 忙重试的写执行（原 monitor/db.go 中的辅助函数）。
func execWithRetry(query string, args ...any) error {
	return database.RetryOnBusy(func() error {
		_, err := dbaccess.Get().Exec(query, args...)
		return err
	}, 3, 50*time.Millisecond)
}

// 监控指标名常量，对应 t_monitor_metric.metric_name 字段
const (
	MetricQPS               = "qps"
	MetricTPS               = "tps"
	MetricConnections       = "connections"
	MetricBufferPoolHitRate = "buffer_pool_hit_rate"
	MetricSlowQueries       = "slow_queries"
	MetricLockWaits         = "lock_waits"
)

// allowedMetrics 指标名白名单，用于校验查询参数，防止通过 metric 名注入
var allowedMetrics = map[string]bool{
	MetricQPS:               true,
	MetricTPS:               true,
	MetricConnections:       true,
	MetricBufferPoolHitRate: true,
	MetricSlowQueries:       true,
	MetricLockWaits:         true,
}

type MetricsSnapshot struct {
	Timestamp         string  `json:"timestamp"`
	Connections       int     `json:"connections"`
	ActiveConnections int     `json:"activeConnections"`
	QPS               float64 `json:"qps"`
	TPS               float64 `json:"tps"`
	SlowQueries       int     `json:"slowQueries"`
	LockWaits         int     `json:"lockWaits"`
	ThreadsRunning    int     `json:"threadsRunning"`
	ThreadsConnected  int     `json:"threadsConnected"`
	BytesReceived     int64   `json:"bytesReceived"`
	BytesSent         int64   `json:"bytesSent"`
	Uptime            int64   `json:"uptime"`
	Questions         int64   `json:"questions"`
	ComSelect         int64   `json:"comSelect"`
	ComInsert         int64   `json:"comInsert"`
	ComUpdate         int64   `json:"comUpdate"`
	ComDelete         int64   `json:"comDelete"`
}

type ResourceSnapshot struct {
	Timestamp          string  `json:"timestamp"`
	DBName             string  `json:"dbName"`
	DataSize           int64   `json:"dataSize"`
	IndexSize          int64   `json:"indexSize"`
	TableCount         int     `json:"tableCount"`
	TotalRows          int64   `json:"totalRows"`
	BufferPoolSize     int64   `json:"bufferPoolSize"`
	BufferPoolUsed     int64   `json:"bufferPoolUsed"`
	BufferPoolHitRate  float64 `json:"bufferPoolHitRate"`
	DiskUsage          int64   `json:"diskUsage"`
	QCacheHitRate      float64 `json:"qCacheHitRate"`
	InnodbRowsRead     int64   `json:"innodbRowsRead"`
	InnodbRowsInserted int64   `json:"innodbRowsInserted"`
	InnodbRowsUpdated  int64   `json:"innodbRowsUpdated"`
	InnodbRowsDeleted  int64   `json:"innodbRowsDeleted"`
}

type ProcessInfo struct {
	Id      int    `json:"id"`
	User    string `json:"user"`
	Host    string `json:"host"`
	Db      string `json:"db"`
	Command string `json:"command"`
	Time    int    `json:"time"`
	State   string `json:"state"`
	Info    string `json:"info"`
}

// 注：原 metricsCache（内存环形缓冲）已移除。
// 历史趋势查询统一走 GetMetricHistory（从 t_monitor_metric 表读取），
// 内存版本与 DB 版本功能重叠且不被前端调用，属于冗余设计。

// collectMetricsSnapshot 采集核心监控指标快照（QPS/TPS/连接数/慢查询/锁等待等）。
// 抽取自 GetMetrics，供 HTTP 接口与后台采集器复用；查询失败仅记录日志、返回部分快照。
func collectMetricsSnapshot(conn *sqlx.DB, dbType string) MetricsSnapshot {
	snapshot := MetricsSnapshot{
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
	}

	if dbType == "mysql" || dbType == "mariadb" {

		// SHOW GLOBAL STATUS 固定返回 Variable_name/Value 两列，此处用 StructScan 安全；
		// 但不要再向该结构体加"依赖服务端新增列"的字段（约束见 rowscan.go）。
		type statusRow struct {
			Name  string `db:"Variable_name"`
			Value int64  `db:"Value"`
		}
		var statusList []statusRow
		err := conn.Select(&statusList, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Questions','Uptime','Com_select','Com_insert','Com_update','Com_delete','Bytes_received','Bytes_sent','Slow_queries','Threads_connected','Threads_running')")
		if err != nil {
			logger.Errorf("获取状态变量失败: %v", err)
		}

		for _, s := range statusList {
			switch s.Name {
			case "Questions":
				snapshot.Questions = s.Value
			case "Uptime":
				snapshot.Uptime = s.Value
			case "Com_select":
				snapshot.ComSelect = s.Value
			case "Com_insert":
				snapshot.ComInsert = s.Value
			case "Com_update":
				snapshot.ComUpdate = s.Value
			case "Com_delete":
				snapshot.ComDelete = s.Value
			case "Bytes_received":
				snapshot.BytesReceived = s.Value
			case "Bytes_sent":
				snapshot.BytesSent = s.Value
			case "Slow_queries":
				snapshot.SlowQueries = int(s.Value)
			case "Threads_connected":
				snapshot.ThreadsConnected = int(s.Value)
			case "Threads_running":
				snapshot.ThreadsRunning = int(s.Value)
			}
		}

		var threadCount int
		conn.Get(&threadCount, "SELECT COUNT(*) FROM information_schema.PROCESSLIST")
		snapshot.Connections = threadCount

		var activeCount int
		conn.Get(&activeCount, "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE Command != 'Sleep'")
		snapshot.ActiveConnections = activeCount

		if snapshot.Uptime > 0 {
			snapshot.QPS = float64(snapshot.Questions) / float64(snapshot.Uptime)
		}

		var innodbRows []statusRow
		conn.Select(&innodbRows, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Com_commit','Com_rollback')")
		var commits, rollbacks int64
		for _, s := range innodbRows {
			if s.Name == "Com_commit" {
				commits = s.Value
			}
			if s.Name == "Com_rollback" {
				rollbacks = s.Value
			}
		}
		if snapshot.Uptime > 0 {
			snapshot.TPS = float64(commits+rollbacks) / float64(snapshot.Uptime)
		}

		snapshot.LockWaits = countLockWaits(conn)
	} else if dbType == "oracle" {
		var sessions int
		conn.Get(&sessions, "SELECT COUNT(*) FROM v$session")
		snapshot.Connections = sessions

		var activeSessions int
		conn.Get(&activeSessions, "SELECT COUNT(*) FROM v$session WHERE status='ACTIVE'")
		snapshot.ActiveConnections = activeSessions
	}

	return snapshot
}

// bufferPoolStats 缓冲池统计结果，供 GetResources 与后台采集器复用。
type bufferPoolStats struct {
	Size         int64
	Used         int64
	HitRate      float64
	RowsRead     int64
	RowsInserted int64
	RowsUpdated  int64
	RowsDeleted  int64
}

// collectBufferPoolStats 采集 InnoDB 缓冲池大小/使用/命中率与行操作计数（仅 MySQL/MariaDB）。
// 抽取自 GetResources，供 HTTP 接口与后台采集器复用；查询失败返回零值结构并记录日志。
func collectBufferPoolStats(conn *sqlx.DB, dbType string) bufferPoolStats {
	var s bufferPoolStats
	if dbType != "mysql" && dbType != "mariadb" {
		return s
	}
	type bufferRow struct {
		Name  string `db:"Variable_name"`
		Value int64  `db:"Value"`
	}
	var bufferVars []bufferRow
	if err := conn.Select(&bufferVars, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Innodb_buffer_pool_pages_total','Innodb_buffer_pool_pages_free','Innodb_buffer_pool_read_requests','Innodb_buffer_pool_reads','Innodb_rows_read','Innodb_rows_inserted','Innodb_rows_updated','Innodb_rows_deleted')"); err != nil {
		logger.Errorf("获取缓冲池状态失败: %v", err)
		return s
	}
	var totalPages, freePages, readReqs, reads int64
	for _, v := range bufferVars {
		switch v.Name {
		case "Innodb_buffer_pool_pages_total":
			totalPages = v.Value
		case "Innodb_buffer_pool_pages_free":
			freePages = v.Value
		case "Innodb_buffer_pool_read_requests":
			readReqs = v.Value
		case "Innodb_buffer_pool_reads":
			reads = v.Value
		case "Innodb_rows_read":
			s.RowsRead = v.Value
		case "Innodb_rows_inserted":
			s.RowsInserted = v.Value
		case "Innodb_rows_updated":
			s.RowsUpdated = v.Value
		case "Innodb_rows_deleted":
			s.RowsDeleted = v.Value
		}
	}
	pageSize := int64(16384)
	s.Size = totalPages * pageSize
	s.Used = (totalPages - freePages) * pageSize
	if readReqs > 0 {
		s.HitRate = float64(readReqs-reads) / float64(readReqs) * 100
	}
	return s
}

// GetMetrics 返回当前数据库的核心监控指标快照，并异步持久化到 t_monitor_metric。
func GetMetrics(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)

	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	snapshot := collectMetricsSnapshot(conn, dbType)

	// 异步将指标持久化到 t_monitor_metric 表，不阻塞 API 响应
	// 历史趋势查询走 GetMetricHistory（从 DB 读取），无需再维护内存缓存
	persistMetrics(connId, snapshot, dbType)

	response.WriteOK(w, snapshot)
}

func countLockWaits(conn *sqlx.DB) int {
	var count int
	err := conn.Get(&count, "SELECT COUNT(*) FROM information_schema.INNODB_LOCK_WAITS")
	if err != nil {
		return 0
	}
	return count
}

// 注：原 GetMetricsHistory（内存版历史）已移除，前端统一使用
// GET /monitor/history（GetMetricHistory，DB 持久化版本）查询历史趋势。

func GetResources(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")

	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	snapshot := ResourceSnapshot{
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
		DBName:    schema,
	}

	if dbType == "mysql" || dbType == "mariadb" {
		if schema != "" {
			var dataSize, indexSize float64
			err := conn.Get(&dataSize, "SELECT COALESCE(SUM(DATA_LENGTH),0) FROM information_schema.TABLES WHERE TABLE_SCHEMA=?", schema)
			if err == nil {
				snapshot.DataSize = int64(dataSize)
			}
			err = conn.Get(&indexSize, "SELECT COALESCE(SUM(INDEX_LENGTH),0) FROM information_schema.TABLES WHERE TABLE_SCHEMA=?", schema)
			if err == nil {
				snapshot.IndexSize = int64(indexSize)
			}

			var tableCount int
			conn.Get(&tableCount, "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA=?", schema)
			snapshot.TableCount = tableCount
		}

		bp := collectBufferPoolStats(conn, dbType)
		snapshot.BufferPoolSize = bp.Size
		snapshot.BufferPoolUsed = bp.Used
		snapshot.BufferPoolHitRate = bp.HitRate
		snapshot.InnodbRowsRead = bp.RowsRead
		snapshot.InnodbRowsInserted = bp.RowsInserted
		snapshot.InnodbRowsUpdated = bp.RowsUpdated
		snapshot.InnodbRowsDeleted = bp.RowsDeleted

		var qCacheHits, qCacheInserts int64
		conn.Get(&qCacheHits, "SHOW GLOBAL STATUS LIKE 'Qcache_hits'")
		conn.Get(&qCacheInserts, "SHOW GLOBAL STATUS LIKE 'Qcache_inserts'")
		if qCacheHits+qCacheInserts > 0 {
			snapshot.QCacheHitRate = float64(qCacheHits) / float64(qCacheHits+qCacheInserts) * 100
		}

		var totalRows int64
		conn.Get(&totalRows, "SELECT COALESCE(SUM(TABLE_ROWS),0) FROM information_schema.TABLES WHERE TABLE_SCHEMA=?", schema)
		snapshot.TotalRows = totalRows
	} else if dbType == "oracle" {
		if schema != "" {
			var tables int
			conn.Get(&tables, "SELECT COUNT(*) FROM user_tables")
			snapshot.TableCount = tables
		}
	}

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	// 异步持久化缓冲池命中率指标（仅 MySQL/MariaDB 有此指标）
	if dbType == "mysql" || dbType == "mariadb" {
		persistSingleMetric(connId, MetricBufferPoolHitRate, snapshot.BufferPoolHitRate)
	}

	response.WriteOK(w, map[string]any{
		"dbResources":    snapshot,
		"appMemoryAlloc": memStats.Alloc,
		"appMemoryTotal": memStats.Sys,
		"appGoroutines":  runtime.NumGoroutine(),
		"appHeapObjects": memStats.HeapObjects,
	})
}

func GetProcesses(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)

	authorization := appctx.GetAuthorization(r)
	dbConn := conn.GetConn(connId, authorization)
	if dbConn == nil {
		response.WriteErr(w, 200, 500, "数据库连接不可用")
		return
	}
	dbType := dbConn.DriverName()

	processes := make([]ProcessInfo, 0)

	if dbType == "mysql" || dbType == "mariadb" {
		// 不使用 StructScan：SHOW FULL PROCESSLIST 的输出列由服务端决定，
		// 云厂商/新版本会追加扩展列（详见 rowscan.go 注释），一遇未声明列就整批失败。
		rows, err := dbConn.Queryx("SHOW FULL PROCESSLIST")
		if err != nil {
			logger.Errorf("获取进程列表失败 - dbType=%s, connId=%s, err=%v", dbType, connId, err)
			response.WriteErr(w, 200, 500, processListErrMessage(err))
			return
		}
		parsed, columns, scanErr := parseProcessRows(rows)
		rows.Close()
		if scanErr != nil {
			// 列名仅用于排障，不含业务数据
			logger.Errorf("解析进程列表失败 - dbType=%s, connId=%s, columns=%v, err=%v", dbType, connId, columns, scanErr)
			response.WriteErr(w, 200, 500, "获取进程列表失败：服务端返回的结果集结构无法解析")
			return
		}
		processes = parsed
	} else if dbType == "oracle" {
		rows, err := dbConn.Queryx("SELECT sid, serial#, username, status, machine, program FROM v$session WHERE type!='BACKGROUND'")
		if err != nil {
			logger.Errorf("获取 Oracle 会话列表失败 - connId=%s, err=%v", connId, err)
			response.WriteErr(w, 200, 500, "获取 Oracle 会话列表失败（可能缺少 v$session 查询权限）: "+err.Error())
			return
		}
		defer rows.Close()
		for rows.Next() {
			var sid, serial, username, status, machine, program string
			if err := rows.Scan(&sid, &serial, &username, &status, &machine, &program); err != nil {
				log.Printf("扫描行失败: %v", err)
				continue
			}
			processes = append(processes, ProcessInfo{
				Id:      parseStrToInt(sid),
				User:    username,
				Host:    machine,
				State:   status,
				Command: program,
			})
		}
	}

	response.WriteOK(w, map[string]any{
		"processes": processes,
		"count":     len(processes),
	})
}

// processListErrMessage 把会话列表查询错误转换为面向用户的提示。
// 驱动原文只写服务端日志，不回传前端（避免泄露主机名、库名等连接细节）。
func processListErrMessage(err error) string {
	if err == nil {
		return "获取进程列表失败"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "access denied"), strings.Contains(msg, "process privilege"):
		return "获取进程列表失败：当前账号缺少 PROCESS 权限，无法查看会话列表"
	case strings.Contains(msg, "unknown column"):
		return "获取进程列表失败：服务端返回了未知列，请升级到最新版本"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return "获取进程列表失败：数据库响应超时，请稍后重试"
	default:
		return "获取进程列表失败，请查看服务端日志排查（已记录连接与错误详情）"
	}
}

func GetServerVariables(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)

	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	variables := make(map[string]string)

	if dbType == "mysql" || dbType == "mariadb" {
		type varRow struct {
			Name  string `db:"Variable_name"`
			Value string `db:"Value"`
		}
		keyVars := []string{"max_connections", "innodb_buffer_pool_size", "version", "character_set_server", "collation_server"}

		for _, key := range keyVars {
			var v varRow
			err := conn.Get(&v, "SHOW GLOBAL VARIABLES WHERE Variable_name=?", key)
			if err == nil {
				variables[key] = v.Value
			}
		}
	}

	response.WriteOK(w, map[string]any{
		"variables": variables,
	})
}

// ===== 完整服务器变量 / 状态指标（带方言适配 + 版本检测） =====

// VarInfo 服务器变量/状态指标的统一项
type VarInfo struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// VarListResult 服务器变量/状态指标返回结构
type VarListResult struct {
	Items              []VarInfo `json:"items"`
	Count              int       `json:"count"`
	Supported          bool      `json:"supported"`
	UnsupportedMessage string    `json:"unsupportedMessage,omitempty"`
	DbType             string    `json:"dbType,omitempty"`
	Version            string    `json:"version,omitempty"`
}

// versionRe 用于从版本字符串中提取 "主版本.次版本"
var versionRe = regexp.MustCompile(`(\d+)\.(\d+)`)

// parseMajorMinorVersion 从版本字符串中提取主、次版本号。
// 例如 "Oracle Database 10g Release 10.2.0.5.0" → 10, 2
// "5.5.62-log" → 5, 5；"10.4.12-MariaDB" → 10, 4
func parseMajorMinorVersion(version string) (int, int) {
	match := versionRe.FindStringSubmatch(version)
	if len(match) < 3 {
		return 0, 0
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return major, minor
}

// checkMonitorSupported 检查当前数据库版本是否支持监控功能。
// 支持 Oracle 10g+、MySQL 5.5+、MariaDB 全线、SQLite 部分支持。
// 返回 (supported, unsupportedMessage)。supported=false 时 unsupportedMessage 必非空。
func checkMonitorSupported(dbType, version string) (bool, string) {
	switch dbType {
	case "oracle":
		major, _ := parseMajorMinorVersion(version)
		if major > 0 && major < 10 {
			return false, fmt.Sprintf("当前 Oracle 版本（%s）不支持监控，需 Oracle 10g 及以上版本", version)
		}
	case "mysql":
		major, minor := parseMajorMinorVersion(version)
		if major > 0 && (major < 5 || (major == 5 && minor < 5)) {
			return false, fmt.Sprintf("当前 MySQL 版本（%s）不支持监控，需 MySQL 5.5 及以上版本", version)
		}
	case "mariadb":
		// 全线支持
	case "sqlite":
		// SQLite 部分支持，具体能力在各接口内返回 supported:false
	}
	return true, ""
}

// getConnDbVersion 从 t_conn 表读取已保存的数据库版本号。
// 版本号在连接建立时由 getDbVersionAndSchema 写入，避免每次监控都现查版本。
func getConnDbVersion(connId string) string {
	if dbaccess.Get() == nil || connId == "" {
		return ""
	}
	var version string
	if err := dbaccess.Get().Get(&version, "SELECT db_version FROM t_conn WHERE id = ?", connId); err != nil {
		return ""
	}
	return version
}

// getConnDbTypeAndVersion 从 t_conn 表读取已保存的数据库类型、schema、版本号。
// 用于 AI 分析等需要 dbType/version 上下文但前端未传的场景，避免反复查库。
func getConnDbTypeAndVersion(connId string) (dbType, schema, version string) {
	if dbaccess.Get() == nil || connId == "" {
		return "", "", ""
	}
	type connRow struct {
		DbType    *string `db:"db_type"`
		DbSchema  *string `db:"db_schema"`
		DbVersion *string `db:"db_version"`
	}
	var r connRow
	if err := dbaccess.Get().Get(&r, "SELECT db_type, db_schema, db_version FROM t_conn WHERE id = ?", connId); err != nil {
		return "", "", ""
	}
	deref := func(p *string) string {
		if p != nil {
			return *p
		}
		return ""
	}
	return deref(r.DbType), deref(r.DbSchema), deref(r.DbVersion)
}

// GetAllServerVariables 返回完整的服务器变量列表，按 dbType 适配。
// GET /monitor/variables/all?connId=xxx&scope=global|session
//   - MySQL/MariaDB: SHOW GLOBAL/SESSION VARIABLES
//   - Oracle 10g+: SELECT name, value FROM v$parameter
//   - SQLite: 不支持，返回 supported:false
func GetAllServerVariables(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	scope := httpx.DefaultQuery(r, "scope", "global")

	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()
	version := getConnDbVersion(connId)

	result := VarListResult{Items: []VarInfo{}, DbType: dbType, Version: version}

	if ok, msg := checkMonitorSupported(dbType, version); !ok {
		result.UnsupportedMessage = msg
		response.WriteOK(w, result)
		return
	}

	switch dbType {
	case "mysql", "mariadb":
		result.Supported = true
		query := "SHOW GLOBAL VARIABLES"
		if scope == "session" {
			query = "SHOW SESSION VARIABLES"
		}
		// 按列名取值而非 StructScan：服务端若追加列，不应导致整页不可用（见 rowscan.go）
		rows, err := conn.Queryx(query)
		if err != nil {
			logger.Errorf("获取服务器变量失败: %v", err)
			response.WriteErr(w, 200, 500, "获取服务器变量失败")
			return
		}
		items, columns, scanErr := parseNameValueRows(rows, []string{"variable_name", "name"}, []string{"value"})
		rows.Close()
		if scanErr != nil {
			logger.Errorf("解析服务器变量失败 - connId=%s, columns=%v, err=%v", connId, columns, scanErr)
			response.WriteErr(w, 200, 500, "获取服务器变量失败：结果集结构无法解析")
			return
		}
		result.Items = append(result.Items, items...)
	case "oracle":
		result.Supported = true
		type varRow struct {
			Name  string `db:"name"`
			Value string `db:"value"`
		}
		var rows []varRow
		// v$parameter 包含所有初始化参数（10g+），按名称排序便于前端展示。
		// Oracle 未加引号的列名会以大写返回（NAME/VALUE），而 sqlx 列名匹配区分大小写，
		// 故用带引号的小写别名与结构体 db tag 对齐。
		if err := conn.Select(&rows, `SELECT name AS "name", value AS "value" FROM v$parameter ORDER BY name`); err != nil {
			logger.Errorf("获取 Oracle 参数失败: %v", err)
			response.WriteErr(w, 200, 500, "获取 Oracle 参数失败: "+err.Error())
			return
		}
		for _, r := range rows {
			result.Items = append(result.Items, VarInfo{Name: r.Name, Value: r.Value})
		}
	default:
		result.Supported = false
		result.UnsupportedMessage = "当前数据库类型不支持查看服务器变量"
	}

	result.Count = len(result.Items)
	response.WriteOK(w, result)
}

// GetAllServerStatus 返回完整的状态指标列表，按 dbType 适配。
// GET /monitor/status/all?connId=xxx
//   - MySQL/MariaDB: SHOW GLOBAL STATUS
//   - Oracle 10g+: SELECT name, value FROM v$sysstat
//   - SQLite: 不支持，返回 supported:false
func GetAllServerStatus(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)

	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()
	version := getConnDbVersion(connId)

	result := VarListResult{Items: []VarInfo{}, DbType: dbType, Version: version}

	if ok, msg := checkMonitorSupported(dbType, version); !ok {
		result.UnsupportedMessage = msg
		response.WriteOK(w, result)
		return
	}

	switch dbType {
	case "mysql", "mariadb":
		result.Supported = true
		type varRow struct {
			Name  string `db:"Variable_name"`
			Value string `db:"Value"`
		}
		var rows []varRow
		if err := conn.Select(&rows, "SHOW GLOBAL STATUS"); err != nil {
			logger.Errorf("获取状态指标失败: %v", err)
			response.WriteErr(w, 200, 500, "获取状态指标失败: "+err.Error())
			return
		}
		for _, r := range rows {
			result.Items = append(result.Items, VarInfo{Name: r.Name, Value: r.Value})
		}
	case "oracle":
		result.Supported = true
		type statRow struct {
			Name  string `db:"name"`
			Value string `db:"value"`
		}
		var rows []statRow
		// v$sysstat 包含所有系统统计信息（10g+），按名称排序便于前端展示。
		// 同 v$parameter：用小写别名规避 Oracle 大写列名与 sqlx 大小写敏感匹配冲突。
		if err := conn.Select(&rows, `SELECT name AS "name", value AS "value" FROM v$sysstat ORDER BY name`); err != nil {
			logger.Errorf("获取 Oracle 状态指标失败: %v", err)
			response.WriteErr(w, 200, 500, "获取 Oracle 状态指标失败: "+err.Error())
			return
		}
		for _, r := range rows {
			result.Items = append(result.Items, VarInfo{Name: r.Name, Value: r.Value})
		}
	default:
		result.Supported = false
		result.UnsupportedMessage = "当前数据库类型不支持查看状态指标"
	}

	result.Count = len(result.Items)
	response.WriteOK(w, result)
}

// ===== 增强监控：InnoDB 状态 / 锁 / 慢查询 / 表统计 =====

// InnoDBStatusResult InnoDB 引擎状态返回结构
type InnoDBStatusResult struct {
	Status    string `json:"status"`
	Supported bool   `json:"supported"`
}

// GetInnodbStatus 返回 InnoDB 引擎状态文本（SHOW ENGINE INNODB STATUS），仅 MySQL/MariaDB 支持。
func GetInnodbStatus(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	result := InnoDBStatusResult{}
	if dbType == "mysql" || dbType == "mariadb" {
		result.Supported = true
		// SHOW ENGINE INNODB STATUS 需要 PROCESS 权限；失败仅记录日志，返回空文本。
		// 结果列为 Type/Name/Status（由服务端决定，可能存在扩展列），按列名解析而非 StructScan。
		rows, err := conn.Queryx("SHOW ENGINE INNODB STATUS")
		if err != nil {
			logger.Errorf("获取 InnoDB 引擎状态失败（可能缺少 PROCESS 权限） - connId=%s, dbType=%s, err=%v", connId, dbType, err)
		} else {
			status, columns, scanErr := parseInnodbStatusRows(rows)
			rows.Close()
			if scanErr != nil {
				logger.Errorf("解析 InnoDB 引擎状态失败 - connId=%s, dbType=%s, columns=%v, err=%v", connId, dbType, columns, scanErr)
			} else {
				result.Status = status
			}
		}
	}
	response.WriteOK(w, result)
}

// LockInfo 锁与事务等待信息（统一字段，跨数据库通用）
type LockInfo struct {
	WaitingID   string `json:"waitingId"`   // 等待事务/会话标识（MySQL: trx_id；Oracle: sid）
	BlockingID  string `json:"blockingId"`  // 阻塞会话标识（MySQL: 阻塞 trx_id；Oracle: blocking_session）
	LockType    string `json:"lockType"`    // 锁类型/等待事件
	WaitSeconds int64  `json:"waitSeconds"` // 等待时长（秒）
	TableName   string `json:"tableName"`   // 涉及表名
	Query       string `json:"query"`       // 当前 SQL
}

// GetLocks 返回当前锁等待与阻塞事务列表。
// MySQL: information_schema.INNODB_TRX（LOCK WAIT）+ INNODB_LOCK_WAITS 阻塞映射（best-effort）；
// Oracle: v$session WHERE blocking_session IS NOT NULL；SQLite: 不支持，返回空。
func GetLocks(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	locks := make([]LockInfo, 0)

	if dbType == "mysql" || dbType == "mariadb" {
		// 阻塞映射：requesting_trx_id -> blocking_trx_id（best-effort，表缺失则忽略）
		blockerMap := map[string]string{}
		type waitRow struct {
			Requesting string `db:"requesting_trx_id"`
			Blocking   string `db:"blocking_trx_id"`
		}
		var waits []waitRow
		_ = conn.Select(&waits, "SELECT requesting_trx_id, blocking_trx_id FROM information_schema.INNODB_LOCK_WAITS")
		for _, w := range waits {
			blockerMap[w.Requesting] = w.Blocking
		}

		type trxRow struct {
			TrxID       string  `db:"trx_id"`
			ThreadID    int64   `db:"trx_mysql_thread_id"`
			Query       *string `db:"trx_query"`
			WaitSeconds int64   `db:"wait_seconds"`
		}
		var rows []trxRow
		// 仅取 LOCK WAIT 状态事务，等待时长由 TIMESTAMPDIFF 计算
		err := conn.Select(&rows, `SELECT trx_id, trx_mysql_thread_id, trx_query,
			TIMESTAMPDIFF(SECOND, trx_wait_started, NOW()) AS wait_seconds
			FROM information_schema.INNODB_TRX
			WHERE trx_state = 'LOCK WAIT' AND trx_wait_started IS NOT NULL
			ORDER BY trx_wait_started`)
		if err != nil {
			logger.Errorf("获取锁等待事务失败: %v", err)
		} else {
			for _, r := range rows {
				q := ""
				if r.Query != nil {
					q = *r.Query
				}
				locks = append(locks, LockInfo{
					WaitingID:   r.TrxID,
					BlockingID:  blockerMap[r.TrxID],
					LockType:    "InnoDB Record Lock",
					WaitSeconds: r.WaitSeconds,
					Query:       q,
				})
			}
		}
	} else if dbType == "oracle" {
		type sessRow struct {
			SID             int64   `db:"sid"`
			Username        *string `db:"username"`
			Event           *string `db:"event"`
			SecondsInWait   int64   `db:"seconds_in_wait"`
			BlockingSession *int64  `db:"blocking_session"`
			SQLID           *string `db:"sql_id"`
		}
		var rows []sessRow
		// Oracle 列名大写，用小写别名匹配结构体 db tag（同 GetAllServerStatus）
		err := conn.Select(&rows, `SELECT sid AS "sid", username AS "username", event AS "event",
			seconds_in_wait AS "seconds_in_wait", blocking_session AS "blocking_session", sql_id AS "sql_id"
			FROM v$session
			WHERE blocking_session IS NOT NULL
			ORDER BY seconds_in_wait DESC`)
		if err != nil {
			logger.Errorf("获取 Oracle 阻塞会话失败: %v", err)
		} else {
			for _, r := range rows {
				evt := ""
				if r.Event != nil {
					evt = *r.Event
				}
				blk := ""
				if r.BlockingSession != nil {
					blk = strconv.FormatInt(*r.BlockingSession, 10)
				}
				sqlID := ""
				if r.SQLID != nil {
					sqlID = *r.SQLID
				}
				locks = append(locks, LockInfo{
					WaitingID:   strconv.FormatInt(r.SID, 10),
					BlockingID:  blk,
					LockType:    evt,
					WaitSeconds: r.SecondsInWait,
					Query:       sqlID,
				})
			}
		}
	}

	response.WriteOK(w, map[string]any{
		"locks":     locks,
		"count":     len(locks),
		"supported": dbType == "mysql" || dbType == "mariadb" || dbType == "oracle",
	})
}

// SlowQueryInfo 慢查询统计信息
type SlowQueryInfo struct {
	DigestText   string  `json:"digestText"`
	AvgMs        float64 `json:"avgMs"`
	ExecCount    int64   `json:"execCount"`
	RowsExamined int64   `json:"rowsExamined"`
	LastSeen     string  `json:"lastSeen"`
}

// GetSlowQueries 返回按平均耗时排序的慢查询列表。
// MySQL: performance_schema.events_statements_summary_by_digest（AVG_TIMER_WAIT 单位皮秒，转 ms）；
// Oracle: v$sql（elapsed_time 单位微秒，转 ms）；SQLite: 不支持，返回空。
func GetSlowQueries(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	authorization := appctx.GetAuthorization(r)
	dbConn := conn.GetConn(connId, authorization)
	if dbConn == nil {
		response.WriteErr(w, 200, 500, "数据库连接不可用")
		return
	}
	dbType := dbConn.DriverName()

	limit := parseLimit(httpx.Query(r, "limit"), 20)
	queries := make([]SlowQueryInfo, 0)
	supported := false
	reason := ""

	if dbType == "mysql" || dbType == "mariadb" {
		supported = true
		// 先诊断 performance_schema 是否可用
		var psEnabled int
		diagErr := dbConn.Get(&psEnabled, "SELECT COUNT(*) FROM performance_schema.setup_consumers WHERE NAME = 'events_statements_summary_by_digest' AND ENABLED = 'YES'")
		if diagErr != nil {
			reason = "performance_schema 不可用或当前用户无 SELECT 权限，请检查：1) performance_schema 是否启用（SHOW VARIABLES LIKE 'performance_schema'）；2) 当前用户是否拥有 performance_schema 的 SELECT 权限（GRANT SELECT ON performance_schema.* TO user）"
			logger.Errorf("performance_schema 诊断失败: %v", diagErr)
		} else if psEnabled == 0 {
			reason = "performance_schema 已启用但 events_statements_summary_by_digest 消费者未开启，请执行：UPDATE performance_schema.setup_consumers SET ENABLED='YES' WHERE NAME='events_statements_summary_by_digest'"
		} else {
			type slowRow struct {
				DigestText      string  `db:"DIGEST_TEXT"`
				AvgTimerWait    int64   `db:"AVG_TIMER_WAIT"`
				CountStar       int64   `db:"COUNT_STAR"`
				SumRowsExamined int64   `db:"SUM_ROWS_EXAMINED"`
				LastSeen        *string `db:"LAST_SEEN"`
			}
			var rows []slowRow
			err := dbConn.Select(&rows, `SELECT DIGEST_TEXT, AVG_TIMER_WAIT, COUNT_STAR, SUM_ROWS_EXAMINED, LAST_SEEN
				FROM performance_schema.events_statements_summary_by_digest
				WHERE DIGEST_TEXT IS NOT NULL
				ORDER BY AVG_TIMER_WAIT DESC
				LIMIT ?`, limit)
			if err != nil {
				reason = "查询 performance_schema.events_statements_summary_by_digest 失败"
				logger.Errorf("获取慢查询摘要失败: %v", err)
			} else {
				for _, r := range rows {
					last := ""
					if r.LastSeen != nil {
						last = *r.LastSeen
					}
					queries = append(queries, SlowQueryInfo{
						DigestText:   r.DigestText,
						AvgMs:        float64(r.AvgTimerWait) / 1e9, // 皮秒 → 毫秒
						ExecCount:    r.CountStar,
						RowsExamined: r.SumRowsExamined,
						LastSeen:     last,
					})
				}
			}
		}
	} else if dbType == "oracle" {
		supported = true
		type sqlRow struct {
			SQLID       string  `db:"sql_id"`
			SQLText     *string `db:"sql_text"`
			ElapsedTime int64   `db:"elapsed_time"`
			Executions  int64   `db:"executions"`
		}
		var rows []sqlRow
		// limit 已在 parseLimit 钳制为 [1,100] 整数，内联安全；go-ora 占位符约定不一，避免 bind 参数
		// Oracle 列名大写，用小写别名匹配结构体 db tag
		err := dbConn.Select(&rows, fmt.Sprintf(`SELECT * FROM (
			SELECT sql_id AS "sql_id", sql_text AS "sql_text", elapsed_time AS "elapsed_time", executions AS "executions"
			FROM v$sql ORDER BY elapsed_time DESC
		) WHERE ROWNUM <= %d`, limit))
		if err != nil {
			reason = "查询 v$sql 失败"
			logger.Errorf("获取 Oracle 慢查询失败: %v", err)
		} else {
			for _, r := range rows {
				txt := ""
				if r.SQLText != nil {
					txt = *r.SQLText
				}
				queries = append(queries, SlowQueryInfo{
					DigestText: txt,
					AvgMs:      float64(r.ElapsedTime) / 1000, // 微秒 → 毫秒
					ExecCount:  r.Executions,
					LastSeen:   r.SQLID,
				})
			}
		}
	}

	result := map[string]any{
		"queries":   queries,
		"count":     len(queries),
		"supported": supported,
	}
	if reason != "" {
		result["reason"] = reason
	}
	response.WriteOK(w, result)
}

// TopTableInfo 表统计信息
type TopTableInfo struct {
	TableName string `json:"tableName"`
	Engine    string `json:"engine"`
	TableRows int64  `json:"tableRows"`
	DataSize  int64  `json:"dataSize"`
	IndexSize int64  `json:"indexSize"`
	DataFree  int64  `json:"dataFree"`
}

// GetTopTables 返回按总大小排序的 TOP N 表统计。
// MySQL/MariaDB: information_schema.TABLES（按 DATA_LENGTH+INDEX_LENGTH DESC）；
// Oracle: user_segments（按 bytes DESC）；SQLite: 不支持，返回空。
func GetTopTables(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	authorization := appctx.GetAuthorization(r)
	conn := conn.GetConn(connId, authorization)
	dbType := conn.DriverName()

	schema := httpx.Query(r, "schema")
	limit := parseLimit(httpx.Query(r, "limit"), 20)
	tables := make([]TopTableInfo, 0)

	if dbType == "mysql" || dbType == "mariadb" {
		type tblRow struct {
			TableName   string  `db:"TABLE_NAME"`
			Engine      *string `db:"ENGINE"`
			TableRows   int64   `db:"TABLE_ROWS"`
			DataLength  int64   `db:"DATA_LENGTH"`
			IndexLength int64   `db:"INDEX_LENGTH"`
			DataFree    int64   `db:"DATA_FREE"`
		}
		var rows []tblRow
		var err error
		if schema != "" {
			err = conn.Select(&rows, `SELECT TABLE_NAME, ENGINE, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH, DATA_FREE
				FROM information_schema.TABLES
				WHERE TABLE_SCHEMA = ?
				ORDER BY (DATA_LENGTH + INDEX_LENGTH) DESC
				LIMIT ?`, schema, limit)
		} else {
			// 未指定 schema：排除系统库
			err = conn.Select(&rows, `SELECT TABLE_NAME, ENGINE, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH, DATA_FREE
				FROM information_schema.TABLES
				WHERE TABLE_SCHEMA NOT IN ('information_schema','mysql','performance_schema','sys')
				ORDER BY (DATA_LENGTH + INDEX_LENGTH) DESC
				LIMIT ?`, limit)
		}
		if err != nil {
			logger.Errorf("获取表统计失败: %v", err)
		} else {
			for _, r := range rows {
				eng := ""
				if r.Engine != nil {
					eng = *r.Engine
				}
				tables = append(tables, TopTableInfo{
					TableName: r.TableName,
					Engine:    eng,
					TableRows: r.TableRows,
					DataSize:  r.DataLength,
					IndexSize: r.IndexLength,
					DataFree:  r.DataFree,
				})
			}
		}
	} else if dbType == "oracle" {
		type segRow struct {
			SegmentName string `db:"segment_name"`
			Bytes       int64  `db:"bytes"`
		}
		var rows []segRow
		// limit 已钳制为 [1,100] 整数，内联安全；Oracle 列名大写，用小写别名匹配结构体 db tag
		err := conn.Select(&rows, fmt.Sprintf(`SELECT * FROM (
			SELECT segment_name AS "segment_name", bytes AS "bytes" FROM user_segments ORDER BY bytes DESC
		) WHERE ROWNUM <= %d`, limit))
		if err != nil {
			logger.Errorf("获取 Oracle 表段统计失败: %v", err)
		} else {
			for _, r := range rows {
				tables = append(tables, TopTableInfo{
					TableName: r.SegmentName,
					Engine:    "ORACLE",
					DataSize:  r.Bytes,
				})
			}
		}
	}

	response.WriteOK(w, map[string]any{
		"tables":    tables,
		"count":     len(tables),
		"supported": dbType == "mysql" || dbType == "mariadb" || dbType == "oracle",
	})
}

// parseLimit 解析 limit 查询参数，默认 def，钳制到 [1, 100]。
func parseLimit(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def
	}
	if n > 100 {
		return 100
	}
	return n
}

func parseStrToInt(s string) int {
	var n int
	fmt.Sscanf(s, "%d", &n)
	return n
}

// ===== 监控指标持久化 =====

// persistMetrics 异步将指标快照批量写入 t_monitor_metric 表。
// 使用 safego.GoWithName 异步执行，写入失败不影响监控 API 的正常响应。
// connId 为空或管理库未初始化时直接跳过。
func persistMetrics(connId string, snapshot MetricsSnapshot, dbType string) {
	if dbaccess.Get() == nil || connId == "" {
		return
	}
	// 采集时间统一取当前时刻，保证一次快照的多个指标时间一致
	collectedAt := time.Now()
	metrics := []struct {
		name  string
		value float64
	}{
		{MetricQPS, snapshot.QPS},
		{MetricTPS, snapshot.TPS},
		{MetricConnections, float64(snapshot.Connections)},
		{MetricSlowQueries, float64(snapshot.SlowQueries)},
		{MetricLockWaits, float64(snapshot.LockWaits)},
	}
	// Oracle 仅采集到 connections/activeConnections，其余指标为零值；
	// 跳过零值写入避免历史趋势图显示误导性的全 0 折线
	if dbType == "oracle" {
		metrics = []struct {
			name  string
			value float64
		}{
			{MetricConnections, float64(snapshot.Connections)},
		}
	}
	safego.GoWithName("monitor-metric-write", func() {
		insertSQL := `INSERT INTO t_monitor_metric (conn_id, metric_name, metric_value, collected_at) VALUES (?, ?, ?, ?)`
		for _, m := range metrics {
			if err := execWithRetry(insertSQL, connId, m.name, m.value, collectedAt); err != nil {
				// 表不存在时静默跳过（尚未执行初始化脚本），其他错误记录日志
				if !dberr.IsTableNotExist(err) {
					logger.Errorf("监控指标写入失败: metric=%s, err=%v", m.name, err)
				}
				return
			}
		}
	})
}

// persistSingleMetric 异步写入单个指标，用于在 GetResources 中持久化缓冲池命中率等
// 不属于 MetricsSnapshot 的指标。
func persistSingleMetric(connId, metricName string, value float64) {
	if dbaccess.Get() == nil || connId == "" {
		return
	}
	collectedAt := time.Now()
	safego.GoWithName("monitor-metric-write", func() {
		insertSQL := `INSERT INTO t_monitor_metric (conn_id, metric_name, metric_value, collected_at) VALUES (?, ?, ?, ?)`
		if err := execWithRetry(insertSQL, connId, metricName, value, collectedAt); err != nil {
			if !dberr.IsTableNotExist(err) {
				logger.Errorf("监控指标写入失败: metric=%s, err=%v", metricName, err)
			}
		}
	})
}

// ===== 历史趋势查询 =====

// 历史时间点：单条记录
type metricPoint struct {
	Timestamp string  `json:"timestamp"`
	Value     float64 `json:"value"`
}

// GetMetricHistory 查询指标历史趋势，支持按时间范围和降采样粒度查询。
// GET /api/monitor/history?connId=xxx&metric=qps&from=2024-01-01&to=2024-01-02&interval=5min
// interval 取值：raw（原始）/ 5min（5分钟均值）/ 1hour（1小时均值）
// 返回格式：{ points: [{ timestamp, value }] }
func GetMetricHistory(w http.ResponseWriter, r *http.Request) {
	connId := httpx.Query(r, "connId")
	metric := httpx.Query(r, "metric")
	fromStr := httpx.Query(r, "from")
	toStr := httpx.Query(r, "to")
	interval := httpx.DefaultQuery(r, "interval", "raw")

	// 参数校验
	if connId == "" || metric == "" {
		response.WriteErr(w, 200, 400, "缺少必要参数 connId 或 metric")
		return
	}
	// 指标名白名单校验，防止通过 metric 参数注入
	if !allowedMetrics[metric] {
		response.WriteErr(w, 200, 400, "非法的指标名: "+metric)
		return
	}
	// 指标名标识符校验（双重防护：白名单 + sanitize 标识符规则）
	if !sanitize.IsValidIdentifier(metric) {
		response.WriteErr(w, 200, 400, "非法的指标名格式: "+metric)
		return
	}

	// 解析时间范围，默认最近 1 小时
	now := time.Now()
	var ok bool
	from, ok := parseHistoryTime(fromStr, now.Add(-1*time.Hour))
	if !ok {
		response.WriteErr(w, 200, 400, "非法的 from 时间格式，支持 2006-01-02 或 2006-01-02 15:04:05")
		return
	}
	var to time.Time
	to, ok = parseHistoryTime(toStr, now)
	if !ok {
		response.WriteErr(w, 200, 400, "非法的 to 时间格式，支持 2006-01-02 或 2006-01-02 15:04:05")
		return
	}

	if dbaccess.Get() == nil {
		response.WriteOK(w, map[string]any{"points": []metricPoint{}})
		return
	}

	points, err := queryMetricHistory(connId, metric, from, to, interval)
	if err != nil {
		// 表不存在时返回空结果（尚未执行初始化脚本）
		if dberr.IsTableNotExist(err) {
			response.WriteOK(w, map[string]any{"points": []metricPoint{}})
			return
		}
		logger.Errorf("查询监控指标历史失败: metric=%s, err=%v", metric, err)
		response.WriteErr(w, 200, 500, "查询历史指标失败")
		return
	}

	response.WriteOK(w, map[string]any{"points": points})
}

// queryMetricHistory 根据降采样粒度查询历史指标。
// raw: 返回原始数据点；5min/1hour: 按时间桶聚合取平均值。
func queryMetricHistory(connId, metric string, from, to time.Time, interval string) ([]metricPoint, error) {
	dbType := dbaccess.Get().DriverName()
	var query string
	args := []any{connId, metric, from, to}

	switch interval {
	case "5min", "1hour":
		bucketSeconds := 300
		if interval == "1hour" {
			bucketSeconds = 3600
		}
		query = buildDownsampleSQL(dbType, bucketSeconds)
	default:
		// raw：返回原始数据点
		query = `SELECT collected_at, metric_value FROM t_monitor_metric WHERE conn_id = ? AND metric_name = ? AND collected_at >= ? AND collected_at <= ? ORDER BY collected_at`
	}

	rows, err := dbaccess.Get().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]metricPoint, 0)
	for rows.Next() {
		var ts time.Time
		var value float64
		if err := rows.Scan(&ts, &value); err != nil {
			return nil, err
		}
		points = append(points, metricPoint{
			Timestamp: ts.Format("2006-01-02 15:04:05"),
			Value:     value,
		})
	}
	return points, rows.Err()
}

// buildDownsampleSQL 构建降采样聚合 SQL，按时间桶分组取平均值。
// 根据管理库类型（MySQL/SQLite）使用不同的时间桶表达式。
func buildDownsampleSQL(dbType string, bucketSeconds int) string {
	switch dbType {
	case "sqlite", "sqlite3":
		// SQLite：用 strftime 将时间转 epoch 秒，整除桶大小后乘回，再转回 datetime
		return fmt.Sprintf(`SELECT datetime((strftime('%%s', collected_at) / %d) * %d, 'unixepoch') AS bucket, AVG(metric_value) FROM t_monitor_metric WHERE conn_id = ? AND metric_name = ? AND collected_at >= ? AND collected_at <= ? GROUP BY bucket ORDER BY bucket`, bucketSeconds, bucketSeconds)
	default:
		// MySQL/MariaDB：用 UNIX_TIMESTAMP 整除桶大小再 FROM_UNIXTIME 还原
		return fmt.Sprintf(`SELECT FROM_UNIXTIME(FLOOR(UNIX_TIMESTAMP(collected_at) / %d) * %d) AS bucket, AVG(metric_value) FROM t_monitor_metric WHERE conn_id = ? AND metric_name = ? AND collected_at >= ? AND collected_at <= ? GROUP BY bucket ORDER BY bucket`, bucketSeconds, bucketSeconds)
	}
}

// parseHistoryTime 解析历史查询的时间参数，支持 "2006-01-02" 和 "2006-01-02 15:04:05" 两种格式
func parseHistoryTime(s string, defaultTime time.Time) (time.Time, bool) {
	if strings.TrimSpace(s) == "" {
		return defaultTime, true
	}
	layouts := []string{"2006-01-02 15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ===== 自动清理 =====

// metricRetentionDays 监控指标保留天数，超过此天数的数据自动删除
const metricRetentionDays = 30

// StartMetricCleaner 启动监控指标自动清理后台任务。
// 每 24 小时清理一次，删除 collected_at 早于 30 天前的数据。
// 启动后立即执行一次清理，之后按周期执行。
func StartMetricCleaner() {
	safego.GoWithName("monitor-metric-cleaner", func() {
		// 启动后先清理一次
		cleanExpiredMetrics()
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			cleanExpiredMetrics()
		}
	})
}

// cleanExpiredMetrics 删除 30 天前的监控指标数据
func cleanExpiredMetrics() {
	if dbaccess.Get() == nil {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -metricRetentionDays)
	result, err := dbaccess.Get().Exec("DELETE FROM t_monitor_metric WHERE collected_at < ?", cutoff)
	if err != nil {
		// 表不存在时静默跳过
		if !dberr.IsTableNotExist(err) {
			log.Printf("[MonitorCleaner] 清理过期监控指标失败 - err=%v\n", err)
		}
		return
	}
	if n, _ := result.RowsAffected(); n > 0 {
		log.Printf("[MonitorCleaner] 已清理 %d 条过期监控指标（保留 %d 天）\n", n, metricRetentionDays)
	}
}

// ===== 后台指标采集器 =====

// metricCollectorInterval 后台采集周期；粒度与典型监控一致，如需更密可调此常量。
const metricCollectorInterval = 60 * time.Second

// StartMetricCollector 启动后台指标采集任务。
// 每 60 秒遍历所有数据库连接，采集核心指标并持久化到 t_monitor_metric，
// 供"性能趋势 → 历史趋势"查询。启动后立即采集一次。
func StartMetricCollector() {
	safego.GoWithName("monitor-metric-collector", func() {
		collectAllMetrics()
		ticker := time.NewTicker(metricCollectorInterval)
		defer ticker.Stop()
		for range ticker.C {
			collectAllMetrics()
		}
	})
}

// collectAllMetrics 枚举所有连接并采集指标。
// SQLite 无 QPS/TPS/缓冲池指标，跳过；连接失败（GetConnNoCheck 返回 nil）跳过。
func collectAllMetrics() {
	if dbaccess.Get() == nil {
		return
	}
	type connRow struct {
		Id     string `db:"id"`
		DbType string `db:"db_type"`
	}
	var list []connRow
	if err := dbaccess.Get().Select(&list, "SELECT id, db_type FROM t_conn"); err != nil {
		// 表不存在时静默跳过（与 cleanExpiredMetrics 一致）
		if !dberr.IsTableNotExist(err) {
			logger.Errorf("采集器查询连接列表失败: %v", err)
		}
		return
	}
	for _, r := range list {
		if r.DbType == "sqlite" {
			continue // SQLite 无 QPS/TPS/缓冲池指标
		}
		if isConnCoolingDown(r.Id) {
			continue // 近期采集失败的连接冷却中，跳过重试避免高频重连刷日志
		}
		collectOneConnMetrics(r.Id, r.DbType)
	}
}

// connFailSkip 记录采集失败连接的冷却截止时间（connId -> 放行时间）。
// 不可达连接的 GetConnNoCheck 会 panic（由下方 recover 捕获），
// 若不冷却，后台任务会每轮（60s）重连失败连接并打印失败日志与堆栈。
var (
	connFailMu    sync.Mutex
	connFailSkip  = make(map[string]time.Time)
	connRetryWait = 10 * time.Minute // 采集失败后的冷却时长
)

func isConnCoolingDown(connId string) bool {
	connFailMu.Lock()
	defer connFailMu.Unlock()
	return time.Now().Before(connFailSkip[connId])
}

// collectOneConnMetrics 采集单个连接的指标。
// GetConnNoCheck 对连接失败会 panic（供 HTTP 中间件透传），
// 此处逐连接 recover 隔离：坏连接仅跳过自身并进入冷却，不中断本轮其余连接的采集。
func collectOneConnMetrics(connId, dbType string) {
	defer func() {
		if r := recover(); r != nil {
			connFailMu.Lock()
			connFailSkip[connId] = time.Now().Add(connRetryWait)
			connFailMu.Unlock()
			// 只打单行日志，不打堆栈：采集失败属预期场景（连接配置失效/网络不通），堆栈无诊断价值
			log.Printf("[monitor] 连接 %s 指标采集失败，%s 后重试: %v", connId, connRetryWait, r)
		}
	}()
	db := conn.GetConnNoCheck(connId)
	if db == nil {
		return
	}
	persistMetrics(connId, collectMetricsSnapshot(db, dbType), dbType)
	if dbType == "mysql" || dbType == "mariadb" {
		bp := collectBufferPoolStats(db, dbType)
		persistSingleMetric(connId, MetricBufferPoolHitRate, bp.HitRate)
	}
	// 采集成功则解除冷却，尽快恢复该连接的指标记录
	connFailMu.Lock()
	delete(connFailSkip, connId)
	connFailMu.Unlock()
}
