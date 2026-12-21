package system

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	connpkg "websql/internal/app/conn"
	"websql/internal/config"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/response"

	"github.com/jmoiron/sqlx"
)

// 管理概览聚合接口：仅返回聚合数据，不返回 SQL 文本、用户名、连接地址、apiKey 等敏感信息；
// 不包含应用版本字段（仅返回 Go 运行时版本 goVersion 与管理库官方版本 dbVersion）。
// 使用情况统计来自共享管理库，多实例部署下天然汇总全部实例数据；
// 运行状态摘要为本次响应请求实例的视角，instances[] 为全部实例心跳聚合。

type overviewRuntime struct {
	Status          string    `json:"status"`
	DB              string    `json:"db"`
	DBLatencyMs     int64     `json:"dbLatencyMs"`
	DBType          string    `json:"dbType"`
	DBVersion       string    `json:"dbVersion"`
	DBPool          *PoolStat `json:"dbPool,omitempty"`
	Mode            string    `json:"mode"`
	IsDesktop       bool      `json:"isDesktop"`
	GoVersion       string    `json:"goVersion"`
	InstanceID      string    `json:"instanceId"`
	StartedAt       string    `json:"startedAt"`
	UptimeSeconds   int64     `json:"uptimeSeconds"`
	InstancesTotal  int       `json:"instancesTotal"`
	InstancesOnline int       `json:"instancesOnline"`
}

type overviewTypeCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type overviewTrendPoint struct {
	Date        string `json:"date" db:"date"`
	Count       int    `json:"count" db:"count"`
	ActiveUsers int    `json:"activeUsers" db:"active_users"`
}

type overviewUsage struct {
	Users          int                  `json:"users"`
	Admins         int                  `json:"admins"`
	Roles          int                  `json:"roles"`
	Connections    int                  `json:"connections"`
	AISessions     int                  `json:"aiSessions"`
	Prompts        int                  `json:"prompts"`
	AuditTotal     int                  `json:"auditTotal"`
	AuditLast24h   int                  `json:"auditLast24h"`
	AuditLast7d    int                  `json:"auditLast7d"`
	AuditFailed    int                  `json:"auditFailed"`
	ActiveUsers24h int                  `json:"activeUsers24h"`
	ByType         []overviewTypeCount  `json:"byType"`
	Trend7d        []overviewTrendPoint `json:"trend7d"`
}

type overviewAI struct {
	Configured      bool   `json:"configured"`
	ModelCount      int    `json:"modelCount"`
	SelectedModelID string `json:"selectedModelId"`
}

// adminRoleCondition 判定角色是否为管理员（Admins 统计与审计过滤共用口径）。
const adminRoleCondition = `r.is_admin = 1 OR lower(r.name) IN ('admin', 'administrator', '管理员')`

// nonAdminAuditFilter 驾驶舱使用统计只反映普通用户操作，排除管理员用户产生的审计记录；
// COALESCE 兜底 user_id 为空的历史记录（无归属用户，视为非管理员保留计入）。
const nonAdminAuditFilter = `COALESCE(user_id, '') NOT IN (
	SELECT u.id FROM t_user u
	JOIN t_user_role ur ON ur.user_id = u.id
	JOIN t_role r ON r.id = ur.role_id
	WHERE ` + adminRoleCondition + `
)`

type adminOverviewResponse struct {
	Runtime     overviewRuntime    `json:"runtime"`
	Instances   []SnapshotInstance `json:"instances"`
	Usage       overviewUsage      `json:"usage"`
	AI          overviewAI         `json:"ai"`
	GeneratedAt string             `json:"generatedAt"`
}

// GetAdminOverviewHandler 管理驾驶舱概览接口（注册在 requireAdmin 路由组内）。
func GetAdminOverviewHandler(w http.ResponseWriter, r *http.Request) {
	response.WriteOK(w, buildAdminOverview())
}

func buildAdminOverview() adminOverviewResponse {
	cfg := config.Get()
	mode := CurrentInstanceMode()
	isDesktop := cfg != nil && cfg.IsDesktop

	db := dbaccess.GetOrNil()
	dbStatus, dbLatencyMs := pingManagementDB(db)
	dbInfo := getManagementDBInfo(db)

	runtimeStatus := "ok"
	if dbStatus != "ok" {
		runtimeStatus = "degraded"
	}

	current := buildCurrentInstanceSnapshot()
	instances := collectOverviewInstances(current)

	onlineCount := 0
	for _, inst := range instances {
		if inst.Online {
			onlineCount++
		}
	}

	usage := collectOverviewUsage(db)
	aiInfo := collectOverviewAI(db)

	return adminOverviewResponse{
		Runtime: overviewRuntime{
			Status:          runtimeStatus,
			DB:              dbStatus,
			DBLatencyMs:     dbLatencyMs,
			DBType:          dbInfo.Type,
			DBVersion:       dbInfo.Version,
			DBPool:          currentManagementPoolStat(),
			Mode:            mode,
			IsDesktop:       isDesktop,
			GoVersion:       instanceGoVersion(),
			InstanceID:      current.InstanceID,
			StartedAt:       processStartTime.Format(time.RFC3339),
			UptimeSeconds:   current.UptimeSeconds,
			InstancesTotal:  len(instances),
			InstancesOnline: onlineCount,
		},
		Instances:   instances,
		Usage:       usage,
		AI:          aiInfo,
		GeneratedAt: time.Now().Format(time.RFC3339),
	}
}

// collectOverviewInstances 合并当前实例内存快照与心跳表记录，在线实例优先置顶，
// 同状态内按 hostname/instanceId 稳定排序（isCurrent 仅作标记不置顶，避免负载均衡下顺序抖动）。
func collectOverviewInstances(current SnapshotInstance) []SnapshotInstance {
	merged := make(map[string]SnapshotInstance)
	for _, inst := range loadHeartbeatInstances() {
		if inst.InstanceID == "" {
			continue
		}
		merged[inst.InstanceID] = inst
	}
	// 当前实例始终以本进程内存快照为准且始终在线
	merged[current.InstanceID] = current

	instances := make([]SnapshotInstance, 0, len(merged))
	for _, inst := range merged {
		instances = append(instances, inst)
	}
	sort.Slice(instances, func(i, j int) bool {
		if instances[i].Online != instances[j].Online {
			return instances[i].Online
		}
		if instances[i].Hostname != instances[j].Hostname {
			return instances[i].Hostname < instances[j].Hostname
		}
		return instances[i].InstanceID < instances[j].InstanceID
	})
	return instances
}

// collectOverviewUsage 并发执行使用情况计数（限制并发、整体 3 秒超时，单项失败保持 0）。
func collectOverviewUsage(db *sqlx.DB) overviewUsage {
	usage := overviewUsage{
		ByType:  []overviewTypeCount{},
		Trend7d: []overviewTrendPoint{},
	}
	if db == nil {
		return usage
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	now := time.Now()
	driver := db.DriverName()
	last24h := overviewTimeCutoff(driver, now.Add(-24*time.Hour))
	last7d := overviewTimeCutoff(driver, now.Add(-7*24*time.Hour))

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }()
			sem <- struct{}{}
			defer func() { <-sem }()
			fn()
		}()
	}

	queryCount := func(query string, args ...any) int {
		var count int
		if err := db.GetContext(ctx, &count, query, args...); err != nil {
			return 0
		}
		return count
	}

	run(func() { usage.Users = queryCount("SELECT COUNT(*) FROM t_user") })
	run(func() {
		usage.Admins = queryCount(`SELECT COUNT(DISTINCT u.id) FROM t_user u
			JOIN t_user_role ur ON ur.user_id = u.id
			JOIN t_role r ON r.id = ur.role_id
			WHERE ` + adminRoleCondition)
	})
	run(func() { usage.Roles = queryCount("SELECT COUNT(*) FROM t_role") })
	run(func() { usage.Connections = queryCount("SELECT COUNT(*) FROM t_conn") })
	run(func() { usage.AISessions = queryCount("SELECT COUNT(*) FROM t_ai_session") })
	run(func() { usage.Prompts = queryCount("SELECT COUNT(*) FROM t_prompt") })
	run(func() {
		usage.AuditTotal = queryCount("SELECT COUNT(*) FROM t_audit_log WHERE " + nonAdminAuditFilter)
	})
	run(func() {
		usage.AuditLast24h = queryCount("SELECT COUNT(*) FROM t_audit_log WHERE exec_time >= ? AND "+nonAdminAuditFilter, last24h)
	})
	run(func() {
		usage.AuditLast7d = queryCount("SELECT COUNT(*) FROM t_audit_log WHERE exec_time >= ? AND "+nonAdminAuditFilter, last7d)
	})
	run(func() {
		usage.AuditFailed = queryCount("SELECT COUNT(*) FROM t_audit_log WHERE status = 'failed' AND " + nonAdminAuditFilter)
	})
	run(func() {
		usage.ActiveUsers24h = queryCount(
			"SELECT COUNT(DISTINCT user_id) FROM t_audit_log WHERE exec_time >= ? AND "+nonAdminAuditFilter, last24h)
	})
	run(func() {
		var rows []overviewTypeCount
		// 权限变更与库账号管理为管理员专属操作，驾驶舱口径不含管理员，
		// 显式排除可避免管理员被删除/降权后其历史记录重新混入操作类型分布。
		if err := db.SelectContext(ctx, &rows,
			`SELECT COALESCE(sql_type, '') AS name, COUNT(*) AS count
			 FROM t_audit_log WHERE `+nonAdminAuditFilter+` AND COALESCE(source, '') NOT IN ('permission', 'dbadmin')
			 GROUP BY sql_type ORDER BY count DESC, name ASC`); err == nil && rows != nil {
			usage.ByType = rows
		}
	})
	run(func() {
		usage.Trend7d = queryTrend7d(ctx, db, last7d)
	})

	wg.Wait()
	return usage
}

func queryTrend7d(ctx context.Context, db *sqlx.DB, cutoff string) []overviewTrendPoint {
	result := []overviewTrendPoint{}
	if db == nil {
		return result
	}
	var dateExpr string
	switch db.DriverName() {
	case "sqlite", "sqlite3":
		// SQLite 驱动以 RFC3339Nano 文本存储 time.Time（SQLite date() 无法解析 7 位小数），
		// 取前 10 位日期（本地墙钟日期）兼容 RFC3339 与 "YYYY-MM-DD HH:MM:SS" 两种存储格式。
		dateExpr = "substr(CAST(exec_time AS TEXT), 1, 10)"
	case "mysql", "mariadb":
		dateExpr = "CAST(DATE(exec_time) AS CHAR)"
	case "oracle":
		dateExpr = "TO_CHAR(TRUNC(exec_time), 'YYYY-MM-DD')"
	default:
		// 无法识别驱动时返回空数组，不影响其他指标
		return result
	}
	query := `SELECT ` + dateExpr + ` AS date, COUNT(*) AS count, COUNT(DISTINCT user_id) AS active_users
		FROM t_audit_log WHERE exec_time >= ? AND ` + nonAdminAuditFilter + ` GROUP BY ` + dateExpr + ` ORDER BY ` + dateExpr
	var rows []overviewTrendPoint
	if err := db.SelectContext(ctx, &rows, query, cutoff); err != nil || rows == nil {
		return result
	}
	return rows
}

// overviewTimeCutoff 按管理库方言生成时间下界参数：
// SQLite 驱动存储 time.Time 为 RFC3339 文本，使用 "YYYY-MM-DDTHH:MM:SS" 保证字典序与时间序一致；
// MySQL/MariaDB/Oracle 使用标准 DATETIME 字符串。
func overviewTimeCutoff(driver string, t time.Time) string {
	switch driver {
	case "sqlite", "sqlite3":
		return t.Format("2006-01-02T15:04:05")
	default:
		return t.Format("2006-01-02 15:04:05")
	}
}

// managementDBInfo 共享管理库的固定展示信息：官方类型与版本。
type managementDBInfo struct {
	Type    string
	Version string
}

var (
	mgmtDBInfoMu    sync.Mutex
	mgmtDBInfoValue *managementDBInfo
)

// getManagementDBInfo 返回管理库官方类型/版本；信息固定，成功采集一次后进程内缓存复用。
func getManagementDBInfo(db *sqlx.DB) managementDBInfo {
	if db == nil {
		return managementDBInfo{}
	}
	mgmtDBInfoMu.Lock()
	defer mgmtDBInfoMu.Unlock()
	if mgmtDBInfoValue != nil {
		return *mgmtDBInfoValue
	}
	info := collectManagementDBInfo(db)
	if info.Version != "" {
		mgmtDBInfoValue = &info
	}
	return info
}

// collectManagementDBInfo 复用连接模块的 GetDbVersionAndSchema 识别官方类型与版本。
// 采集失败时对应字段留空，不影响概览其余内容返回。
func collectManagementDBInfo(db *sqlx.DB) managementDBInfo {
	if db == nil {
		return managementDBInfo{}
	}
	driver := strings.ToLower(strings.TrimSpace(db.DriverName()))
	dbType := driver
	if dbType == "sqlite3" {
		dbType = "sqlite"
	}
	_, version, actualType := connpkg.GetDbVersionAndSchema(db, dbType)
	if actualType != "" {
		dbType = actualType
	}
	return managementDBInfo{
		Type:    dbType,
		Version: strings.TrimSpace(version),
	}
}

func collectOverviewAI(db *sqlx.DB) overviewAI {
	if db == nil {
		return overviewAI{}
	}
	models := GetAIModelList()
	selected := GetSelectedModelId()
	return overviewAI{
		Configured:      len(models) > 0,
		ModelCount:      len(models),
		SelectedModelID: selected,
	}
}
