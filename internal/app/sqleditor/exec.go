package sqleditor

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/app/dbops"
	"websql/internal/app/permission"
	"websql/internal/audit"
	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/apperror"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
	"websql/internal/pkg/sqlguard"

	"github.com/jmoiron/sqlx"
)

type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Comment string `json:"comment"`
}

type TableDataList struct {
	Columns []Column         `json:"columns"`
	Data    []map[string]any `json:"data"`
	CanEdit bool             `json:"canEdit"`
	Keys    []string         `json:"keys"`
}

type SQLResultItem struct {
	SQL        string           `json:"sql"`
	Status     string           `json:"status"`
	Type       string           `json:"type"`
	Error      string           `json:"error,omitempty"`
	AuditError string           `json:"-"`
	Columns    []Column         `json:"columns,omitempty"`
	Data       []map[string]any `json:"data,omitempty"`
	CanEdit    bool             `json:"canEdit,omitempty"`
	Keys       []string         `json:"keys,omitempty"`
	Affected   int64            `json:"affected,omitempty"`
}

type BatchSQLResult struct {
	Results   []SQLResultItem `json:"results"`
	TotalTime int64           `json:"totalTime"`
}

func ExecSQL(w http.ResponseWriter, r *http.Request) {

	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	tableName := httpx.PostForm(r, "tableName")
	sqlStr := httpx.PostForm(r, "sql")
	maxLine := httpx.PostForm(r, "maxLine")
	sqlStr = strings.TrimSpace(sqlStr)
	startTime := time.Now()

	const maxSQLLength = 1024 * 1024
	const maxFileSQLLength = 50 * 1024 * 1024
	isFile := httpx.PostForm(r, "isFile") == "true"
	limit := maxSQLLength
	if isFile {
		limit = maxFileSQLLength
	}
	if len(sqlStr) > limit {
		response.WriteErr(w, 200, 500, "SQL 语句过长，请拆分执行")
		return
	}
	if sqlStr == "" {
		response.WriteErr(w, 200, 500, "SQL 语句不能为空")
		return
	}

	authorization := appctx.GetAuthorization(r)
	connDB, connErr := conn.GetConnWithReason(connId, authorization)
	if connErr != nil {
		conn.WriteConnError(w, r, connErr)
		return
	}
	conn := connDB
	userVal, _ := appctx.GetCurrentUser(r)
	user, _ := userVal.(*admin.User)

	if schema == "" {
		switch conn.DriverName() {
		case "mysql", "mariadb":
			conn.Get(&schema, "SELECT DATABASE()")
		case "oracle":
			conn.Get(&schema, "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL")
		case "sqlite":
			schema = "main"
		}
	}

	if strings.Contains(sqlStr, ";") {
		for _, singleSQL := range splitSQLRespectQuotes(sqlStr) {
			if singleSQL == "" {
				continue
			}
			subAnalysis := permission.AnalyzeSQL(singleSQL, schema)
			subResult := permission.CheckAnalysisPermission(subAnalysis, connId, authorization)
			if !subResult.Allowed {
				response.WriteErr(w, 200, 500, subResult.Message)
				return
			}
		}
	} else {
		analysis := permission.AnalyzeSQL(sqlStr, schema)
		permResult := permission.CheckAnalysisPermission(analysis, connId, authorization)
		if !permResult.Allowed {
			response.WriteErr(w, 200, 500, permResult.Message)
			return
		}
	}

	queryCtx, queryCancel := withQueryContext(w, r, connId, httpx.PostForm(r, "requestId"))
	defer queryCancel()

	// 只读连接：任何写语句直接拒绝（除非处于临时解锁窗口）。
	// 必须在执行前拦，避免多选语句时先执行了一部分才报错。
	if containsWriteStatement(sqlStr) {
		if allowed, reason := ensureConnWritable(connId); !allowed {
			response.WriteErr(w, http.StatusForbidden, http.StatusForbidden, reason)
			return
		}
	}

	batch := httpx.PostForm(r, "batch")
	if batch == "true" {
		execBatchSQL(queryCtx, w, r, sqlStr, conn, schema, tableName, maxLine, user, connId, authorization, startTime)
		return
	}

	// 写操作前同步取快照（不能放 goroutine：会与写入并发，快照可能变成改后数据）
	if sqlguard.WriteKind(sqlStr) == "UPDATE" || sqlguard.WriteKind(sqlStr) == "DELETE" {
		snapshotWriteBackup(queryCtx, conn, nil, sqlStr, user, connId)
	} else {
		asyncRecordHistory(sqlStr, user, connId)
	}

	// 写操作判定统一走 sqlguard 词级分类（覆盖 CTE 包裹写操作与注释变体），
	// 避免「关键字+空格」前缀匹配漏判导致写语句走查询分支执行
	if sqlguard.IsWriteStatement(sqlStr) {
		rspData := TableDataList{Columns: []Column{{Name: "受影响行数", Type: "VARCHAR(10)"}}}
		result, err := batchExec(queryCtx, sqlStr, conn)
		if err != nil {
			recordEditorAudit(w, r, user, connId, schema, sqlStr, "failed", 0, startTime, err.Error())
			writeSQLError(w, r, err)
			return
		}
		rspData.Data = result
		totalAffected := 0
		for _, row := range result {
			if v, ok := row["受影响行数"]; ok {
				switch n := v.(type) {
				case int:
					totalAffected += n
				case int64:
					totalAffected += int(n)
				}
			}
		}
		recordEditorAudit(w, r, user, connId, schema, sqlStr, "success", totalAffected, startTime, "")
		response.WriteOK(w, rspData)
	} else {
		params := make([]any, 0)
		if checkPrefx(sqlStr, []string{"select"}) && !sqlguard.HasTopLevelLimit(sqlStr) {
			maxLineI, _ := strconv.Atoi(maxLine)
			if maxLineI > 0 {
				sqlStr = page(conn.DriverName(), sqlStr)
				params = append(params, maxLineI)
			}
		}

		var rows *sqlx.Rows
		var err2 error

		if len(params) > 0 {
			rows, err2 = conn.QueryxContext(queryCtx, sqlStr, params...)
		} else {
			rows, err2 = conn.QueryxContext(queryCtx, sqlStr)
		}

		if err2 != nil {
			recordEditorAudit(w, r, user, connId, schema, sqlStr, "failed", 0, startTime, err2.Error())
			writeSQLError(w, r, err2)
			return
		}
		defer rows.Close()

		cts, err3 := rows.ColumnTypes()
		if err3 != nil {
			recordEditorAudit(w, r, user, connId, schema, sqlStr, "failed", 0, startTime, err3.Error())
			writeSQLError(w, r, err3)
			return
		}
		columnList := make([]Column, len(cts))
		columnNameList := make([]string, 0)

		var realTableName, realSchema = tableName, schema
		if strings.Contains(tableName, ".") {
			realTableName = string(tableName[strings.Index(tableName, ".")+1:])
			realSchema = string(tableName[0:strings.Index(tableName, ".")])
		}
		var keyIdx []int
		var keys []string
		columnMap := map[string]string{}

		if IsAlphaNumeric(realTableName) && isSimpleQuery(sqlStr) {
			keys = dbops.QueryPrimaryKeyCached(connId, schema, realTableName, conn)
			columnMap = dbops.ColumnMapFiltered(strings.ToLower(realTableName), strings.ToLower(realSchema), connId, authorization, conn)
		}

		for idx, val := range cts {
			columnNameList = append(columnNameList, val.Name())
			columnList[idx] = Column{Name: val.Name(), Type: val.DatabaseTypeName(), Comment: columnMap[val.Name()]}
		}

		if len(keys) != 0 {
			keyIdx = database.KeyIdx(keys, columnNameList)
		}

		data, dataErr := database.GetResultRows(conn.DriverName(), rows)
		if dataErr != nil {
			recordEditorAudit(w, r, user, connId, schema, sqlStr, "failed", 0, startTime, dataErr.Error())
			writeSQLError(w, r, dataErr)
			return
		}

		// 复合主键必须全部列都在结果中才允许内联编辑，否则 WHERE 不完整会误改多行
		rspData := &TableDataList{Columns: columnList, Data: data, CanEdit: len(keys) > 0 && len(keyIdx) == len(keys), Keys: keys}

		recordEditorAudit(w, r, user, connId, schema, sqlStr, "success", len(data), startTime, "")
		response.WriteOK(w, rspData)
	}
}

func writeSQLError(w http.ResponseWriter, r *http.Request, err error) {
	// 分类后的描述会带上驱动原文，便于页面直接展示真实原因
	appErr := apperror.FromDatabase(err)
	logger.Errorf("SQL 执行失败 - code=%s, err=%v", appErr.Code, err)
	response.WriteAppErr(w, appErr)
}

func IsAlphaNumeric(str string) bool {
	if str == "" {
		return false
	}
	for _, ch := range str {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && ch != '_' {
			return false
		}
	}
	return true
}

func page(dbtype string, sql string) string {
	if dbtype == "oracle" {
		return "select a.* from (" + sql + ") a where rownum <= :1"
	} else if dbtype == "mysql" || dbtype == "mariadb" || dbtype == "sqlite" {
		return sql + " limit ?"
	}
	return sql
}

func batchExec(ctx context.Context, sql string, db *sqlx.DB) ([]map[string]any, error) {
	sqlArr := splitSQLRespectQuotes(sql)
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	resultData := []map[string]any{}
	for idx := range sqlArr {
		sqlStr := strings.TrimSpace(sqlArr[idx])
		if sqlStr == "" {
			continue
		}
		rs, err2 := tx.ExecContext(ctx, sqlStr)
		if err2 != nil {
			return nil, err2
		}
		affected, err := rs.RowsAffected()
		if err != nil {
			return nil, err
		}
		resultData = append(resultData, map[string]any{"受影响行数": affected})
	}
	err = tx.Commit()
	if err != nil {
		return nil, err
	}
	return resultData, nil
}

// backupSnapshotRowLimit 单次写操作历史备份的最大快照行数。
// 无上限时对大表执行 UPDATE/DELETE 会把整表读进内存；备份仅作回滚参考，截断可接受。
const backupSnapshotRowLimit = 5000

// backupSnapshotTimeout 快照查询超时，避免大表 / 锁等待拖住写操作。
const backupSnapshotTimeout = 10 * time.Second

// snapshotWriteBackup 在执行写语句之前取一次快照并写入历史。
// 关键点：必须与写入串行（原实现放在 goroutine 里，与写入并发，
// 快照可能变成“修改后”的数据，导致历史备份根本无法用于回滚）。
// tx 非空时在事务内取快照，保证与同批次先前的写入一致。
func snapshotWriteBackup(parentCtx context.Context, db *sqlx.DB, tx *sqlx.Tx, ddlSql string, user *admin.User, connId string) {
	// 多语句批次逐条解析备份 SQL，避免把后续语句拼进 select 的 where 后面导致快照失效
	parts := splitSQLRespectQuotes(ddlSql)
	if len(parts) == 0 {
		parts = []string{strings.TrimSpace(ddlSql)}
	}
	operationType := ""
	backupSQLs := make([]string, 0, len(parts))
	for _, part := range parts {
		opType, backupSQL := buildBackupSQL(strings.TrimSpace(part))
		if operationType == "" && opType != "" {
			operationType = opType
		}
		if backupSQL != "" {
			backupSQLs = append(backupSQLs, backupSQL)
		}
	}

	userName := ""
	if user != nil {
		userName = user.LoginName
	}
	record := &historyRecord{
		Id:            idgen.RandomStr(),
		User:          userName,
		ConnId:        connId,
		OperationType: operationType,
		ExecTime:      time.Now(),
		ExecSql:       ddlSql,
	}

	if len(backupSQLs) > 0 {
		merged := make([]map[string]any, 0)
		truncatedAny := false
		readFailed := false
		for _, backupSQL := range backupSQLs {
			remaining := backupSnapshotRowLimit - len(merged)
			if remaining <= 0 {
				truncatedAny = true
				break
			}
			data, truncated, dataErr := readBackupSnapshot(parentCtx, db, tx, backupSQL, remaining)
			if dataErr != nil {
				logger.Errorf("历史备份快照读取失败 - connId=%s, err=%v", connId, dataErr)
				readFailed = true
				continue
			}
			if truncated {
				truncatedAny = true
			}
			merged = append(merged, data...)
		}
		if truncatedAny {
			logger.Errorf("历史备份快照已截断 - connId=%s, limit=%d", connId, backupSnapshotRowLimit)
		}
		if !readFailed || len(merged) > 0 {
			record.Data = string(jsonutil.ToJsonString(merged))
		}
	}

	historyWriter.enqueue(record)
}

// readBackupSnapshot 在事务（tx 非空）或连接上读取写操作前的快照。
// 必须在执行写语句之前调用；limit 用于防止大表快照把内存打爆，
// 超过 limit 时 truncated 为 true。
func readBackupSnapshot(parentCtx context.Context, db *sqlx.DB, tx *sqlx.Tx, query string, limit int) (rows []map[string]any, truncated bool, err error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, backupSnapshotTimeout)
	defer cancel()

	var result *sqlx.Rows
	if tx != nil {
		result, err = tx.QueryxContext(ctx, query)
	} else {
		result, err = db.QueryxContext(ctx, query)
	}
	if err != nil {
		return nil, false, err
	}
	defer result.Close()

	data, dataErr := database.GetResultRowsForExport(db.DriverName(), result, limit)
	if dataErr != nil {
		return nil, false, dataErr
	}
	return data, len(data) >= limit, nil
}

// buildBackupSQL 解析 update/delete 语句，返回操作类型与可用于备份的查询 SQL。
// 当无法可靠提取表名或 where 条件时，backupSQL 为空（历史照常记录，仅无备份数据）。
func buildBackupSQL(ddlSql string) (operationType, backupSQL string) {
	// 多语句时只解析第一条（调用方应按语句拆分后逐条调用）
	if parts := splitSQLRespectQuotes(ddlSql); len(parts) > 0 {
		ddlSql = parts[0]
	}
	lowerSql := strings.ToLower(ddlSql)
	buf := bytes.NewBufferString("select * from ")

	var prefixLen int
	switch {
	case strings.HasPrefix(lowerSql, "update "):
		operationType, prefixLen = "update", len("update ")
	case strings.HasPrefix(lowerSql, "delete "), strings.HasPrefix(lowerSql, "delete\n"), strings.HasPrefix(lowerSql, "delete\t"):
		operationType, prefixLen = "delete", len("delete ")
	default:
		// 多行等非常规写法（例如 update\nset ...），无法可靠解析备份目标，仅标记类型
		return detectWriteType(lowerSql), ""
	}

	tmp := strings.TrimSpace(ddlSql[prefixLen:])
	if operationType == "delete" {
		tmp = strings.TrimPrefix(tmp, "from ")
	}
	tableName := extractTableToken(tmp)
	if tableName == "" {
		return operationType, ""
	}
	buf.WriteString(tableName)

	whereIdx := findTopLevelWhere(ddlSql)
	if whereIdx == -1 {
		return operationType, ""
	}
	buf.WriteString(ddlSql[whereIdx:])
	return operationType, buf.String()
}

// findTopLevelWhere 查找第一个不在引号/注释内的 " where " 关键字位置，避免 SET 值里的
// 字面量 " where " 被误当成 WHERE 子句导致备份查询拼接错误。
func findTopLevelWhere(sql string) int {
	lower := strings.ToLower(sql)
	inSingle, inDouble, inBacktick := false, false, false
	inLineComment, inBlockComment := false, false
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if c == '*' && i+1 < len(lower) && lower[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				if i+1 < len(lower) && lower[i+1] == '\'' {
					i++
				} else {
					inSingle = false
				}
			} else if c == '\\' && i+1 < len(lower) {
				i++
			}
			continue
		}
		if inDouble {
			if c == '"' {
				if i+1 < len(lower) && lower[i+1] == '"' {
					i++
				} else {
					inDouble = false
				}
			}
			continue
		}
		if inBacktick {
			if c == '`' {
				inBacktick = false
			}
			continue
		}
		switch {
		case c == '\'':
			inSingle = true
		case c == '"':
			inDouble = true
		case c == '`':
			inBacktick = true
		case c == '-' && i+1 < len(lower) && lower[i+1] == '-':
			inLineComment = true
			i++
		case c == '#':
			inLineComment = true
		case c == '/' && i+1 < len(lower) && lower[i+1] == '*':
			inBlockComment = true
			i++
		case c == ' ' && strings.HasPrefix(lower[i:], " where "):
			return i
		}
	}
	return -1
}

// detectWriteType 识别非常规换行/制表符写法下的 update/delete 类型，无法识别时返回空串。
func detectWriteType(lowerSql string) string {
	switch {
	case strings.HasPrefix(lowerSql, "update\n"), strings.HasPrefix(lowerSql, "update\t"):
		return "update"
	case strings.HasPrefix(lowerSql, "delete\n"), strings.HasPrefix(lowerSql, "delete\t"):
		return "delete"
	default:
		return ""
	}
}

// extractTableToken 从 SQL 片段中提取表名 token，支持反引号包裹的 schema.table 格式
func extractTableToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var result strings.Builder
	i := 0
	for i < len(s) {
		ch := s[i]
		if ch == '`' {
			// 读取反引号包裹的标识符
			result.WriteByte(ch)
			i++
			for i < len(s) && s[i] != '`' {
				result.WriteByte(s[i])
				i++
			}
			if i < len(s) {
				result.WriteByte(s[i]) // closing backtick
				i++
			}
		} else if ch == '.' {
			result.WriteByte(ch)
			i++
		} else if ch == ' ' || ch == '\n' || ch == '\t' || ch == '\r' {
			break
		} else {
			result.WriteByte(ch)
			i++
		}
	}
	return result.String()
}

func asyncRecordHistory(ddlSql string, user *admin.User, connId string) {
	userName := ""
	if user != nil {
		userName = user.LoginName
	}
	upper := strings.ToUpper(strings.TrimSpace(ddlSql))
	operationType := "select"
	for _, prefix := range []string{"SELECT", "SHOW", "DESCRIBE", "EXPLAIN", "WITH",
		"INSERT", "UPDATE", "DELETE", "DROP", "TRUNCATE", "ALTER", "CREATE", "REPLACE", "MERGE"} {
		if strings.HasPrefix(upper, prefix+" ") || strings.HasPrefix(upper, prefix+"\n") || strings.HasPrefix(upper, prefix+"\t") {
			operationType = strings.ToLower(prefix)
			break
		}
	}
	historyWriter.enqueue(&historyRecord{
		Id:            idgen.RandomStr(),
		User:          userName,
		ConnId:        connId,
		OperationType: operationType,
		ExecTime:      time.Now(),
		ExecSql:       ddlSql,
		Data:          "",
	})
}

func checkPrefx(src string, prefix []string) bool {
	src = strings.ToUpper(src)
	for _, p := range prefix {
		p = strings.ToUpper(p)
		if strings.HasPrefix(src, p+" ") || strings.HasPrefix(src, p+"\n") {
			return true
		}
	}
	return false
}

func isSimpleQuery(sqlStr string) bool {
	sqlUpper := strings.ToUpper(sqlStr)
	complexKeywords := []string{" JOIN ", " UNION ", " INTERSECT ", " EXCEPT ", " WITH "}
	for _, keyword := range complexKeywords {
		if strings.Contains(sqlUpper, keyword) {
			return false
		}
	}
	fromCount := strings.Count(sqlUpper, " FROM ")
	if fromCount != 1 {
		return false
	}
	selectCount := strings.Count(sqlUpper, " SELECT ")
	if selectCount > 1 {
		return false
	}
	return true
}

func recordEditorAudit(w http.ResponseWriter, r *http.Request, user *admin.User, connID, schema, sqlStr, status string, affectedRows int, startTime time.Time, errorMsg string) {
	if user == nil {
		return
	}
	execTimeMs := int(time.Since(startTime).Milliseconds())
	sqlType := detectSQLTypeForEditor(sqlStr)
	riskLevel := detectRiskLevelForEditor(sqlStr)

	connName, _ := conn.GetConnInfo(connID)
	audit.GetAuditService().Record(&audit.AuditEntry{
		Source:       "sqleditor",
		SQLText:      sqlStr,
		SQLType:      sqlType,
		RiskLevel:    riskLevel,
		Status:       status,
		ConnID:       connID,
		ConnName:     connName,
		SchemaName:   schema,
		UserID:       user.Id,
		UserName:     user.Name,
		ClientIP:     httpx.ClientIP(r),
		AffectedRows: affectedRows,
		ExecTimeMs:   execTimeMs,
		ErrorMsg:     errorMsg,
	})
}

func detectSQLTypeForEditor(sql string) string {
	upper := strings.ToUpper(strings.TrimSpace(sql))
	prefixes := []string{"SELECT", "SHOW", "DESCRIBE", "EXPLAIN", "WITH",
		"INSERT", "UPDATE", "DELETE", "DROP", "TRUNCATE", "ALTER", "CREATE", "REPLACE", "MERGE"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(upper, prefix) {
			return prefix
		}
	}
	return "OTHER"
}

func detectRiskLevelForEditor(sql string) string {
	upper := strings.ToUpper(strings.TrimSpace(sql))
	if strings.HasPrefix(upper, "DROP") || strings.HasPrefix(upper, "TRUNCATE") {
		return "high"
	}
	if strings.HasPrefix(upper, "DELETE") || strings.HasPrefix(upper, "ALTER") {
		if !strings.Contains(upper, "WHERE") {
			return "high"
		}
		return "medium"
	}
	if strings.HasPrefix(upper, "SELECT") || strings.HasPrefix(upper, "SHOW") ||
		strings.HasPrefix(upper, "DESCRIBE") || strings.HasPrefix(upper, "EXPLAIN") {
		return "low"
	}
	return "medium"
}

func splitSQL(sql string) []string {
	return splitSQLRespectQuotes(sql)
}

// splitSQLRespectQuotes 感知引号和注释的 SQL 分割器
// 正确处理字符串常量中的分号、注释中的分号
func splitSQLRespectQuotes(sql string) []string {
	var results []string
	var current strings.Builder
	inSingleQuote := false
	inDoubleQuote := false
	inLineComment := false
	inBlockComment := false

	for i := 0; i < len(sql); i++ {
		c := sql[i]

		// 处理行注释
		if inLineComment {
			current.WriteByte(c)
			if c == '\n' {
				inLineComment = false
			}
			continue
		}

		// 处理块注释
		if inBlockComment {
			current.WriteByte(c)
			if c == '*' && i+1 < len(sql) && sql[i+1] == '/' {
				current.WriteByte('/')
				i++
				inBlockComment = false
			}
			continue
		}

		// 处理单引号字符串
		if inSingleQuote {
			current.WriteByte(c)
			if c == '\'' {
				// 检查转义的引号 ''
				if i+1 < len(sql) && sql[i+1] == '\'' {
					current.WriteByte('\'')
					i++
				} else {
					inSingleQuote = false
				}
			} else if c == '\\' && i+1 < len(sql) {
				// MySQL 风格的反斜杠转义
				current.WriteByte(sql[i+1])
				i++
			}
			continue
		}

		// 处理双引号标识符
		if inDoubleQuote {
			current.WriteByte(c)
			if c == '"' {
				if i+1 < len(sql) && sql[i+1] == '"' {
					current.WriteByte('"')
					i++
				} else {
					inDoubleQuote = false
				}
			}
			continue
		}

		// 正常模式
		switch {
		case c == ';':
			s := strings.TrimSpace(current.String())
			if s != "" {
				results = append(results, s)
			}
			current.Reset()
		case c == '\'':
			inSingleQuote = true
			current.WriteByte(c)
		case c == '"':
			inDoubleQuote = true
			current.WriteByte(c)
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			inLineComment = true
			current.WriteByte(c)
		case c == '#':
			inLineComment = true
			current.WriteByte(c)
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			inBlockComment = true
			current.WriteByte(c)
			current.WriteByte('*')
			i++
		default:
			current.WriteByte(c)
		}
	}

	s := strings.TrimSpace(current.String())
	if s != "" {
		results = append(results, s)
	}
	return results
}

func extractTableNameFromSQL(sqlStr string) string {
	lowerSql := strings.ToLower(strings.TrimSpace(sqlStr))
	if !strings.HasPrefix(lowerSql, "select ") && !strings.HasPrefix(lowerSql, "select\n") {
		return ""
	}
	fromIdx := strings.Index(lowerSql, " from ")
	if fromIdx == -1 {
		fromIdx = strings.Index(lowerSql, "\nfrom\n")
		if fromIdx == -1 {
			return ""
		}
		fromIdx += 6
	} else {
		fromIdx += 6
	}
	tableNameArr := strings.Builder{}
	for i := fromIdx; i < len(sqlStr); i++ {
		ch := sqlStr[i]
		if ch != ' ' && ch != '\n' {
			tableNameArr.WriteByte(ch)
		} else if tableNameArr.Len() > 0 {
			break
		}
	}
	return tableNameArr.String()
}

// setSQLError 统一填充 SQL 执行错误结果：分类、脱敏、审计。
func setSQLError(result *SQLResultItem, err error) {
	result.Status = "error"
	result.AuditError = audit.FormatErrorWithStack(err)
	appErr := apperror.FromDatabase(err)
	msg := appErr.Msg
	if appErr.Hint != "" {
		msg += "（" + appErr.Hint + "）"
	}
	result.Error = msg
}

// execModifySQL 执行 DML/DDL 语句（update/delete/insert/alter 等），填充受影响行数。
func execModifySQL(result *SQLResultItem, sqlStr string, conn *sqlx.DB, tx *sqlx.Tx, queryCtx context.Context) {
	result.Type = "modify"
	var affected int64
	if tx != nil {
		rs, err := tx.ExecContext(queryCtx, sqlStr)
		if err != nil {
			setSQLError(result, err)
			return
		}
		affected, _ = rs.RowsAffected()
	} else {
		rs, err := conn.ExecContext(queryCtx, sqlStr)
		if err != nil {
			setSQLError(result, err)
			return
		}
		affected, _ = rs.RowsAffected()
	}
	result.Status = "success"
	result.Affected = affected
	result.Columns = []Column{{Name: "受影响行数", Type: "VARCHAR(10)"}}
	result.Data = []map[string]any{{"受影响行数": affected}}
}

// execQuerySQL 执行查询语句，填充列信息、数据行和主键（用于可编辑判断）。
func execQuerySQL(result *SQLResultItem, sqlStr string, conn *sqlx.DB, tx *sqlx.Tx, schema, tableName, maxLine, connId, authorization string, queryCtx context.Context) {
	result.Type = "query"
	params := make([]any, 0)
	execSQL := sqlStr
	if checkPrefx(sqlStr, []string{"select"}) && !sqlguard.HasTopLevelLimit(sqlStr) {
		maxLineI, _ := strconv.Atoi(maxLine)
		if maxLineI > 0 {
			execSQL = page(conn.DriverName(), sqlStr)
			params = append(params, maxLineI)
		}
	}

	var rows *sqlx.Rows
	var err error
	if tx != nil {
		rows, err = tx.QueryxContext(queryCtx, execSQL, params...)
	} else {
		rows, err = conn.QueryxContext(queryCtx, execSQL, params...)
	}
	if err != nil {
		setSQLError(result, err)
		return
	}
	defer rows.Close()

	cts, err := rows.ColumnTypes()
	if err != nil {
		setSQLError(result, err)
		return
	}

	columnList := make([]Column, len(cts))
	columnNameList := make([]string, 0)

	stmtTableName := extractTableNameFromSQL(sqlStr)
	if stmtTableName == "" {
		stmtTableName = tableName
	}
	realTableName, realSchema := stmtTableName, schema
	if strings.Contains(stmtTableName, ".") {
		realTableName = string(stmtTableName[strings.Index(stmtTableName, ".")+1:])
		realSchema = string(stmtTableName[0:strings.Index(stmtTableName, ".")])
	}

	var keyIdx []int
	var keys []string
	columnMap := map[string]string{}

	if IsAlphaNumeric(realTableName) && isSimpleQuery(sqlStr) {
		keys = dbops.QueryPrimaryKeyCached(connId, schema, realTableName, conn)
		columnMap = dbops.ColumnMapFiltered(strings.ToLower(realTableName), strings.ToLower(realSchema), connId, authorization, conn)
	}

	for idx, val := range cts {
		columnNameList = append(columnNameList, val.Name())
		columnList[idx] = Column{Name: val.Name(), Type: val.DatabaseTypeName(), Comment: columnMap[val.Name()]}
	}

	if len(keys) != 0 {
		keyIdx = database.KeyIdx(keys, columnNameList)
	}

	data, dataErr := database.GetResultRows(conn.DriverName(), rows)
	if dataErr != nil {
		setSQLError(result, dataErr)
		return
	}

	result.Status = "success"
	result.Columns = columnList
	result.Data = data
	// 复合主键必须全部列都在结果中才允许内联编辑
	result.CanEdit = len(keys) > 0 && len(keyIdx) == len(keys)
	result.Keys = keys
}

func execSingleSQLCore(sqlStr string, conn *sqlx.DB, tx *sqlx.Tx, schema, tableName, maxLine string, user *admin.User, connId, authorization string, queryCtx context.Context) *SQLResultItem {
	result := &SQLResultItem{SQL: sqlStr}

	// 写操作前同步取快照（不能放 goroutine：会与写入并发，快照可能变成改后数据）；
	// 批量执行时 tx 非空，快照在事务内取，与同批次先前的写入保持一致。
	if sqlguard.WriteKind(sqlStr) == "UPDATE" || sqlguard.WriteKind(sqlStr) == "DELETE" {
		snapshotWriteBackup(queryCtx, conn, tx, sqlStr, user, connId)
	} else {
		asyncRecordHistory(sqlStr, user, connId)
	}

	// 写操作判定统一走 sqlguard 词级分类（覆盖 CTE 包裹写操作与注释变体）
	if sqlguard.IsWriteStatement(sqlStr) {
		execModifySQL(result, sqlStr, conn, tx, queryCtx)
	} else {
		execQuerySQL(result, sqlStr, conn, tx, schema, tableName, maxLine, connId, authorization, queryCtx)
	}

	return result
}

func execBatchSQL(queryCtx context.Context, w http.ResponseWriter, r *http.Request, sqlStr string, conn *sqlx.DB, schema, tableName, maxLine string, user *admin.User, connId, authorization string, startTime time.Time) {
	sqlArr := splitSQL(sqlStr)
	if len(sqlArr) == 0 {
		response.WriteErr(w, 200, 500, "SQL 语句不能为空")
		return
	}

	// 使用批量权限检查，避免重复查询用户权限数据
	permResult := permission.CheckBatchSQLPermission(sqlArr, connId, schema, authorization)
	if permResult != nil {
		response.WriteErr(w, 200, 500, permResult.Message)
		return
	}

	hasWrite := false
	for _, singleSQL := range sqlArr {
		if sqlguard.IsWriteStatement(singleSQL) {
			hasWrite = true
			break
		}
	}

	var tx *sqlx.Tx
	if hasWrite {
		var err error
		tx, err = conn.BeginTxx(queryCtx, nil)
		if err != nil {
			writeSQLError(w, r, err)
			return
		}
		defer tx.Rollback()
	}

	results := make([]SQLResultItem, 0, len(sqlArr))
	hasError := false

	for _, singleSQL := range sqlArr {
		item := execSingleSQLCore(singleSQL, conn, tx, schema, tableName, maxLine, user, connId, authorization, queryCtx)
		results = append(results, *item)
		if item.Status == "error" {
			hasError = true
			if hasWrite {
				break
			}
		}
	}

	if hasWrite && hasError {
		for i := range results {
			if results[i].Status == "success" && results[i].Type == "modify" {
				results[i].Status = "rolled_back"
			}
		}
	}

	if hasWrite && !hasError {
		err := tx.Commit()
		if err != nil {
			writeSQLError(w, r, err)
			return
		}
	}

	totalTime := time.Since(startTime).Milliseconds()
	batchResult := BatchSQLResult{
		Results:   results,
		TotalTime: totalTime,
	}

	auditStatus := "success"
	auditAffectedRows := 0
	auditErrorMsg := ""
	if hasError {
		auditStatus = "failed"
		for i := range results {
			if results[i].Status == "error" {
				if results[i].AuditError != "" {
					auditErrorMsg = results[i].AuditError
				} else {
					auditErrorMsg = results[i].Error
				}
				break
			}
		}
	}
	for i := range results {
		if results[i].Status == "success" && results[i].Type == "modify" {
			auditAffectedRows += int(results[i].Affected)
		}
	}
	recordEditorAudit(w, r, user, connId, schema, sqlStr, auditStatus, auditAffectedRows, startTime, auditErrorMsg)

	response.WriteOK(w, batchResult)
}
