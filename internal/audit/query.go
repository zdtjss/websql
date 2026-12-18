package audit

import (
	"strings"

	"websql/internal/logger"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/dberr"
)

func queryAuditLogs(userID, connID, sessionID, sqlType, riskLevel, source, startTime, endTime, keyword string, page, pageSize int) ([]AuditLog, int, error) {
	db := dbaccess.GetOrNil()
	if db == nil {
		return []AuditLog{}, 0, nil
	}
	// SQLite 驱动存储 time.Time 为 RFC3339 文本（含 T 分隔符），前端传入的
	// "YYYY-MM-DD HH:MM:SS" 需转换分隔符，否则同日内的时间比较会失真。
	if driver := db.DriverName(); driver == "sqlite" || driver == "sqlite3" {
		startTime = normalizeSQLiteTimeParam(startTime)
		endTime = normalizeSQLiteTimeParam(endTime)
	}

	// AI 内部安全/清理事件（SEC_*、TOOL_RESULT_*）仅用于内部安全留痕，不属于用户操作，审计日志列表不展示；
	// 兼容 Oracle（空串即 NULL）与历史 sql_type 为空的记录。
	whereClause := " WHERE 1=1 AND (sql_type IS NULL OR NOT (sql_type LIKE 'SEC%' OR sql_type LIKE 'TOOL_RESULT%'))"
	args := []any{}

	if userID != "" {
		whereClause += " AND user_id = ?"
		args = append(args, userID)
	}
	if connID != "" {
		whereClause += " AND conn_id = ?"
		args = append(args, connID)
	}
	if sessionID != "" {
		whereClause += " AND session_id = ?"
		args = append(args, sessionID)
	}
	if sqlType != "" {
		whereClause += " AND sql_type = ?"
		args = append(args, sqlType)
	}
	if riskLevel != "" {
		whereClause += " AND risk_level = ?"
		args = append(args, riskLevel)
	}
	if source != "" {
		whereClause += " AND source = ?"
		args = append(args, source)
	}
	if startTime != "" {
		whereClause += " AND exec_time >= ?"
		args = append(args, startTime)
	}
	if endTime != "" {
		whereClause += " AND exec_time <= ?"
		args = append(args, endTime)
	}
	if keyword != "" {
		whereClause += " AND sql_text LIKE ?"
		args = append(args, "%"+keyword+"%")
	}

	total := 0
	countSQL := "SELECT COUNT(*) FROM t_audit_log" + whereClause
	err := db.Get(&total, countSQL, args...)
	if err != nil {
		if dberr.IsTableNotExist(err) {
			return []AuditLog{}, 0, nil
		}
		logger.Errorf("审计日志 count 查询失败: %v", err)
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	dataSQL := `SELECT id, user_id, user_name, conn_id,
		COALESCE(conn_name, '') as conn_name,
		COALESCE(schema_name, '') as schema_name,
		COALESCE(session_id, '') as session_id,
		sql_text, sql_type, risk_level, status, source,
		COALESCE(tool_name, '') as tool_name,
		affected_rows, exec_time_ms, exec_time, COALESCE(error_msg, '') as error_msg,
		COALESCE(client_ip, '') as client_ip
		FROM t_audit_log` + whereClause + ` ORDER BY exec_time DESC LIMIT ? OFFSET ?`
	dataArgs := append(args, pageSize, offset)

	var logs []AuditLog
	err = db.Select(&logs, dataSQL, dataArgs...)
	if err != nil {
		if dberr.IsTableNotExist(err) {
			return []AuditLog{}, 0, nil
		}
		logger.Errorf("审计日志查询失败: %v", err)
		return nil, 0, err
	}

	for i := range logs {
		if logs[i].ExecTime != nil {
			logs[i].ExecTimeStr = logs[i].ExecTime.Format("2006-01-02 15:04:05")
		}
	}

	return logs, total, nil
}

// normalizeSQLiteTimeParam 将 "YYYY-MM-DD HH:MM:SS" 转为与 SQLite 存储一致的 "YYYY-MM-DDTHH:MM:SS"。
func normalizeSQLiteTimeParam(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.Contains(s, "T") {
		return s
	}
	return strings.Replace(s, " ", "T", 1)
}
