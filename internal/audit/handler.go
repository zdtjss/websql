package audit

import (
	"net/http"
	"strconv"
	"time"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

// adminChecker 由 admin 包在 init 时通过 SetAdminChecker 注入，避免 audit → admin 循环依赖。
// 返回 false 表示当前请求不具备管理员权限（实现方负责写入 403 响应）。
var adminChecker func(http.ResponseWriter, *http.Request) bool

// SetAdminChecker 注册管理员权限校验函数，应由 admin 包在初始化时调用
func SetAdminChecker(fn func(http.ResponseWriter, *http.Request) bool) {
	adminChecker = fn
}

// requireAdmin 校验管理员权限：本地/桌面模式直接放行（由 CheckAdminPower 判定），
// 非本地模式仅管理员可通过。未注入校验器时按拒绝处理（fail-closed）。
func requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if adminChecker == nil {
		response.WriteAuthErr(w, "无权访问")
		return false
	}
	return adminChecker(w, r)
}

// OpFromContext 构造带请求上下文的操作审计：
// 用户标识取自 AuthMiddleware 注入的用户信息（无需依赖 admin 包类型）。
func OpFromContext(r *http.Request, source, toolName, sqlType, riskLevel string) *OpContext {
	op := &OpContext{Source: source, ToolName: toolName, SQLType: sqlType, RiskLevel: riskLevel}
	if r == nil {
		return op
	}
	op.UserID = appctx.GetUserID(r)
	op.UserName = appctx.GetUserName(r)
	return op
}

func HandleGetAuditLogs(w http.ResponseWriter, r *http.Request) {
	// 审计日志包含全部用户的 SQL 文本与操作轨迹，仅管理员可读（防止横向越权读取他人操作记录）
	if !requireAdmin(w, r) {
		return
	}
	page, _ := strconv.Atoi(httpx.DefaultQuery(r, "page", "1"))
	pageSize, _ := strconv.Atoi(httpx.DefaultQuery(r, "pageSize", "20"))
	if pageSize > 200 {
		pageSize = 200
	}
	if page < 1 {
		page = 1
	}

	userID := httpx.Query(r, "userId")
	startTime := httpx.Query(r, "startTime")
	endTime := httpx.Query(r, "endTime")
	connID := httpx.Query(r, "connId")
	sqlType := httpx.Query(r, "sqlType")
	riskLevel := httpx.Query(r, "riskLevel")
	source := httpx.Query(r, "source")
	sessionID := httpx.Query(r, "sessionId")
	keyword := httpx.Query(r, "keyword")

	logs, total, err := queryAuditLogs(userID, connID, sessionID, sqlType, riskLevel, source, startTime, endTime, keyword, page, pageSize)
	if err != nil {
		response.WriteErr(w, 200, 500, "查询审计日志失败")
		return
	}
	if logs == nil {
		logs = []AuditLog{}
	}
	response.WriteOK(w, map[string]any{"data": logs, "total": total})
}

func HandleGetAuditConfig(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	svc := GetAuditService()
	svc.ReloadConfig()
	response.WriteOK(w, svc.GetConfig())
}

func HandleSaveAuditConfig(w http.ResponseWriter, r *http.Request) {
	// 必须校验返回值：仅调用校验器而不判断结果，会让非管理员继续改写审计配置
	if !requireAdmin(w, r) {
		return
	}
	cfg := &AuditConfig{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	SaveAuditConfigToDB(cfg)
	GetAuditService().ReloadConfig()
	response.WriteOK(w, "审计配置已保存")
}

func HandleGetAuditStats(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	stats := make(map[string]any)

	db := dbaccess.GetOrNil()
	if db == nil {
		response.WriteOK(w, stats)
		return
	}

	// 时间下界由 Go 计算并参数化传入，避免 SQLite 专用 datetime('now') 在 MySQL 下报错。
	// SQLite 驱动把 time.Time 存为 RFC3339 文本，下界使用同结构前缀保证字典序正确。
	now := time.Now()
	cutoffFormat := "2006-01-02 15:04:05"
	switch db.DriverName() {
	case "sqlite", "sqlite3":
		cutoffFormat = "2006-01-02T15:04:05"
	}
	last24h := now.Add(-24 * time.Hour).Format(cutoffFormat)
	last7d := now.Add(-7 * 24 * time.Hour).Format(cutoffFormat)

	statQueries := []struct {
		key   string
		query string
		args  []any
	}{
		{"totalLast24h", "SELECT COUNT(*) FROM t_audit_log WHERE exec_time >= ?", []any{last24h}},
		{"totalLast7d", "SELECT COUNT(*) FROM t_audit_log WHERE exec_time >= ?", []any{last7d}},
		{"failedCount", "SELECT COUNT(*) FROM t_audit_log WHERE status = 'failed'", nil},
		{"uniqueUsers", "SELECT COUNT(DISTINCT user_id) FROM t_audit_log", nil},
	}
	for _, q := range statQueries {
		var count int
		if err := db.Get(&count, q.query, q.args...); err == nil {
			stats[q.key] = count
		}
	}

	type typeCount struct {
		SQLType string `db:"sql_type" json:"sqlType"`
		Count   int    `db:"cnt" json:"count"`
	}
	var typeCounts []typeCount
	err := db.Select(&typeCounts,
		"SELECT sql_type, COUNT(*) as cnt FROM t_audit_log GROUP BY sql_type ORDER BY cnt DESC")
	if err == nil {
		stats["byType"] = typeCounts
	}

	var sourceCounts []typeCount
	err = db.Select(&sourceCounts,
		`SELECT source as sql_type, COUNT(*) as cnt FROM t_audit_log GROUP BY source ORDER BY cnt DESC`)
	if err == nil {
		stats["bySource"] = sourceCounts
	}

	response.WriteOK(w, stats)
}
