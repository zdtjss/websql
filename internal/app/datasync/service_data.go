package datasync

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/response"
	"websql/internal/pkg/sanitize"
	"websql/internal/pkg/sqlguard"

	"github.com/jmoiron/sqlx"
)

type DataDiffResult struct {
	TableName    string           `json:"tableName"`
	TotalSource  int              `json:"totalSource"`
	TotalTarget  int              `json:"totalTarget"`
	AddedRows    []map[string]any `json:"addedRows"`
	DeletedRows  []map[string]any `json:"deletedRows"`
	ModifiedRows []ModifiedRow    `json:"modifiedRows"`
	AddCount     int              `json:"addCount"`
	DeleteCount  int              `json:"deleteCount"`
	ModifyCount  int              `json:"modifyCount"`
	Columns      []DataDiffColumn `json:"columns"`
}

type ModifiedRow struct {
	Key       map[string]any `json:"key"`
	Changes   []FieldChange  `json:"changes"`
	SourceRow map[string]any `json:"sourceRow"`
	TargetRow map[string]any `json:"targetRow"`
}

type FieldChange struct {
	ColumnName string `json:"columnName"`
	OldValue   any    `json:"oldValue"`
	NewValue   any    `json:"newValue"`
}

type DataDiffColumn struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Comment string `json:"comment"`
}

const maxCompareRows = 100000

func applyPagination(result *DataDiffResult, pageStr, pageSizeStr string) map[string]any {
	pageNum := 1
	pageSize := 500
	if p, ok := parseStrToInt(pageStr); ok {
		pageNum = p
	}
	if ps, ok := parseStrToInt(pageSizeStr); ok {
		pageSize = ps
	}

	totalChanges := result.AddCount + result.DeleteCount + result.ModifyCount
	totalPages := (totalChanges + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}

	start := (pageNum - 1) * pageSize
	end := start + pageSize

	pagedAdded := createPagedSlice(result.AddedRows, &start, &end)
	pagedDeleted := createPagedSlice(result.DeletedRows, &start, &end)
	pagedModified := createPagedSliceForModified(result.ModifiedRows, &start, &end)

	remaining := end - start
	if remaining < 0 {
		remaining = 0
	}

	return map[string]any{
		"tableName":    result.TableName,
		"totalSource":  result.TotalSource,
		"totalTarget":  result.TotalTarget,
		"addedRows":    pagedAdded,
		"deletedRows":  pagedDeleted,
		"modifiedRows": pagedModified,
		"addCount":     result.AddCount,
		"deleteCount":  result.DeleteCount,
		"modifyCount":  result.ModifyCount,
		"columns":      result.Columns,
		"page":         pageNum,
		"pageSize":     pageSize,
		"totalPages":   totalPages,
		"totalChanges": totalChanges,
		"remaining":    remaining,
	}
}

func createPagedSlice(data []map[string]any, start, end *int) []map[string]any {
	if len(data) == 0 {
		return nil
	}
	if *start >= len(data) {
		*start -= len(data)
		*end -= len(data)
		return nil
	}
	sliceEnd := *end
	if sliceEnd > len(data) {
		sliceEnd = len(data)
	}
	result := data[*start:sliceEnd]
	*start = 0
	*end -= len(data)
	return result
}

func createPagedSliceForModified(data []ModifiedRow, start, end *int) []ModifiedRow {
	if len(data) == 0 {
		return nil
	}
	if *start >= len(data) {
		*start -= len(data)
		*end -= len(data)
		return nil
	}
	sliceEnd := *end
	if sliceEnd > len(data) {
		sliceEnd = len(data)
	}
	result := data[*start:sliceEnd]
	*start = 0
	*end -= len(data)
	return result
}

func parseStrToInt(s string) (int, bool) {
	var result int
	n, _ := fmt.Sscanf(s, "%d", &result)
	return result, n == 1
}

func buildRowMap(data []map[string]any, keyColumns []string) map[string]map[string]any {
	result := make(map[string]map[string]any)
	for _, row := range data {
		key := buildRowKey(row, keyColumns)
		result[key] = row
	}
	return result
}

func buildRowKey(row map[string]any, keyColumns []string) string {
	var parts []string
	for _, kc := range keyColumns {
		parts = append(parts, fmt.Sprintf("%v", row[kc]))
	}
	return strings.Join(parts, "\x00")
}

func diffRows(source, target map[string]any, keyColumns []string) []FieldChange {
	keySet := make(map[string]bool)
	for _, kc := range keyColumns {
		keySet[kc] = true
	}

	changes := make([]FieldChange, 0)
	for col, srcVal := range source {
		if keySet[col] {
			continue
		}
		tgtVal, ok := target[col]
		if !ok {
			continue
		}
		srcStr := fmt.Sprintf("%v", srcVal)
		tgtStr := fmt.Sprintf("%v", tgtVal)
		if srcStr != tgtStr {
			changes = append(changes, FieldChange{
				ColumnName: col,
				OldValue:   tgtVal,
				NewValue:   srcVal,
			})
		}
	}
	return changes
}

func getKeyColumns(conn *sqlx.DB, dbType, schema, table string, explicitKeys string) []string {
	if explicitKeys != "" {
		rawKeys := strings.Split(explicitKeys, ",")
		validated := make([]string, 0, len(rawKeys))
		for _, k := range rawKeys {
			k = strings.TrimSpace(k)
			if sanitize.IsValidIdentifier(k) {
				validated = append(validated, k)
			}
		}
		return validated
	}

	var rows *sqlx.Rows
	var err error
	switch dbType {
	case "oracle":
		rows, err = conn.Queryx("SELECT b.COLUMN_NAME FROM user_constraints a LEFT JOIN user_cons_columns b ON a.TABLE_NAME = b.TABLE_NAME WHERE a.TABLE_NAME = :1 AND CONSTRAINT_TYPE = 'P'", table)
	default:
		rows, err = conn.Queryx("SELECT column_name FROM information_schema.columns WHERE TABLE_SCHEMA = ? AND table_name = ? AND column_key = 'PRI'", schema, table)
	}
	if err != nil {
		logger.Errorf("获取主键失败: %v", err)
		return nil
	}
	defer rows.Close()

	keys := make([]string, 0)
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		keys = append(keys, strings.TrimSpace(col))
	}
	return keys
}

func getTableColumnsDetail(conn *sqlx.DB, dbType, schema, table string) []DataDiffColumn {
	var rows *sqlx.Rows
	var err error
	switch dbType {
	case "oracle":
		rows, err = conn.Queryx("SELECT COLUMN_NAME, DATA_TYPE, '' AS COLUMN_COMMENT FROM USER_TAB_COLUMNS WHERE TABLE_NAME = :1 ORDER BY COLUMN_ID", table)
	default:
		rows, err = conn.Queryx("SELECT column_name, data_type, column_comment FROM information_schema.COLUMNS WHERE table_schema = ? AND table_name = ? ORDER BY ORDINAL_POSITION", schema, table)
	}
	if err != nil {
		return nil
	}
	defer rows.Close()

	columns := make([]DataDiffColumn, 0)
	for rows.Next() {
		var col DataDiffColumn
		var comment sql.NullString
		if err := rows.Scan(&col.Name, &col.Type, &comment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		if comment.Valid {
			col.Comment = comment.String
		}
		columns = append(columns, col)
	}
	return columns
}

func queryAllData(conn *sqlx.DB, dbType string, sql string) []map[string]any {
	return queryAllDataWithArgs(conn, dbType, sql)
}

func queryAllDataWithArgs(conn *sqlx.DB, dbType string, sql string, args ...any) []map[string]any {
	rows, err := conn.Queryx(sql, args...)
	if err != nil {
		logger.Errorf("数据查询失败: %v", err)
		return nil
	}
	defer rows.Close()
	data, err := database.GetResultRows(dbType, rows)
	if err != nil {
		logger.Errorf("数据查询失败: %v", err)
		return nil
	}
	return data
}

func findCommonColumns(data1, data2 []map[string]any) []string {
	colSet1 := make(map[string]bool)
	colSet2 := make(map[string]bool)

	if len(data1) > 0 {
		for k := range data1[0] {
			colSet1[k] = true
		}
	}
	if len(data2) > 0 {
		for k := range data2[0] {
			colSet2[k] = true
		}
	}

	common := make([]string, 0)
	for col := range colSet1 {
		if colSet2[col] {
			common = append(common, col)
		}
	}
	sort.Strings(common)
	return common
}

// escapeSQLValue 手动转义 SQL 值，仅用于 generateChunkSQL 生成展示给用户的 SQL 文本。
// Deprecated: 服务端查询应使用参数化查询（? 占位符 + args），不要用于构造执行的 SQL。
func escapeSQLValue(v any) string {
	if v == nil {
		return "NULL"
	}
	s := fmt.Sprintf("%v", v)
	if s == "<nil>" {
		return "NULL"
	}
	// 转义单引号（SQL 标准）
	s = strings.ReplaceAll(s, "'", "''")
	// 转义反斜杠（MySQL 兼容）
	s = strings.ReplaceAll(s, "\\", "\\\\")
	// 转义换行和制表符
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\t", "\\t")
	// 转义 NULL 字节
	s = strings.ReplaceAll(s, "\x00", "")
	return s
}

// syncBatchTimeout 单批同步请求的整体超时保护
const syncBatchTimeout = 10 * time.Minute

// dataStmtResult 单条语句的执行结果
type dataStmtResult struct {
	sql      string
	kind     string // INSERT/UPDATE/DELETE
	affected int
	undo     string
}

// classifyStmtKind 识别语句类型（REPLACE 归入 INSERT）
func classifyStmtKind(s string) string {
	upper := strings.ToUpper(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(upper, "INSERT"), strings.HasPrefix(upper, "REPLACE"):
		return "INSERT"
	case strings.HasPrefix(upper, "UPDATE"):
		return "UPDATE"
	case strings.HasPrefix(upper, "DELETE"):
		return "DELETE"
	}
	return ""
}

// execDataBatchInTx 快速路径：整批在一个事务中执行。
// 任一语句失败/取消即中止并整体回滚，返回错误列表由调用方决定是否降级逐条执行。
func execDataBatchInTx(ctx context.Context, dbConn *sqlx.DB, dbType string, sqls []string, recordUndo bool) ([]dataStmtResult, []string, bool) {
	errors := make([]string, 0)
	results := make([]dataStmtResult, 0, len(sqls))

	tx, err := dbConn.Beginx()
	if err != nil {
		return nil, []string{fmt.Sprintf("开启事务失败: %v", err)}, false
	}

	cancelled := false
	for _, s := range sqls {
		if ctx.Err() != nil {
			cancelled = true
			errors = append(errors, "同步已取消或超时，未提交语句已回滚")
			break
		}
		var undo string
		if recordUndo {
			u, undoErr := generateUndoSQL(s, dbConn, dbType)
			if undoErr != nil {
				errors = append(errors, fmt.Sprintf("回滚SQL生成失败: %s - %s", truncate(s, 120), undoErr.Error()))
				break
			}
			undo = u
		}
		res, execErr := tx.ExecContext(ctx, s)
		if execErr != nil {
			errors = append(errors, fmt.Sprintf("执行失败: %s - %s", truncate(s, 120), execErr.Error()))
			break
		}
		affected, _ := res.RowsAffected()
		results = append(results, dataStmtResult{sql: s, kind: classifyStmtKind(s), affected: int(affected), undo: undo})
	}

	if cancelled || len(errors) > 0 {
		if rbErr := tx.Rollback(); rbErr != nil {
			log.Printf("[ApplyDataSync] 事务回滚失败: %v", rbErr)
		}
		return nil, errors, cancelled
	}
	if commitErr := tx.Commit(); commitErr != nil {
		log.Printf("[ApplyDataSync] 事务提交失败: %v", commitErr)
		return nil, []string{fmt.Sprintf("事务提交失败: %v", commitErr)}, false
	}
	return results, nil, false
}

// execDataStatementsIndividually 降级路径：逐条执行，每条独立事务。
// 成功语句单独提交、失败语句被隔离并记录具体错误，避免单条坏语句拖垮整批。
func execDataStatementsIndividually(ctx context.Context, dbConn *sqlx.DB, dbType string, sqls []string, recordUndo bool) ([]dataStmtResult, []string, bool) {
	errors := make([]string, 0)
	results := make([]dataStmtResult, 0, len(sqls))
	cancelled := false

	for _, s := range sqls {
		if ctx.Err() != nil {
			cancelled = true
			errors = append(errors, "同步已取消或超时，剩余语句未执行")
			break
		}
		var undo string
		if recordUndo {
			u, undoErr := generateUndoSQL(s, dbConn, dbType)
			if undoErr != nil {
				errors = append(errors, fmt.Sprintf("回滚SQL生成失败，已跳过: %s - %s", truncate(s, 120), undoErr.Error()))
				continue
			}
			undo = u
		}
		tx, txErr := dbConn.Beginx()
		if txErr != nil {
			errors = append(errors, fmt.Sprintf("开启事务失败: %s - %v", truncate(s, 120), txErr))
			continue
		}
		res, execErr := tx.ExecContext(ctx, s)
		if execErr != nil {
			if rbErr := tx.Rollback(); rbErr != nil {
				log.Printf("[ApplyDataSync] 事务回滚失败: %v", rbErr)
			}
			errors = append(errors, fmt.Sprintf("执行失败: %s - %s", truncate(s, 120), execErr.Error()))
			continue
		}
		if commitErr := tx.Commit(); commitErr != nil {
			errors = append(errors, fmt.Sprintf("提交失败: %s - %v", truncate(s, 120), commitErr))
			continue
		}
		affected, _ := res.RowsAffected()
		results = append(results, dataStmtResult{sql: s, kind: classifyStmtKind(s), affected: int(affected), undo: undo})
	}
	return results, errors, cancelled
}

func validateDataSQL(sql string) error {
	return sqlguard.ValidateDataSQL(sql)
}

func buildSyncData(conn1, conn2 *sqlx.DB, dbType, schema1, schema2, table, direction string) (map[string]map[string]any, map[string]map[string]any, []string) {
	keyColumns := getKeyColumns(conn1, dbType, schema1, table, "")

	sourceSQL := buildSelectSQL(dbType, schema1, table)
	targetSQL := buildSelectSQL(dbType, schema2, table)

	sourceData := queryAllData(conn1, dbType, sourceSQL)
	targetData := queryAllData(conn2, dbType, targetSQL)

	if len(keyColumns) == 0 {
		keyColumns = findCommonColumns(sourceData, targetData)
	}

	sourceMap := buildRowMap(sourceData, keyColumns)
	targetMap := buildRowMap(targetData, keyColumns)

	return sourceMap, targetMap, keyColumns
}

type quoteInfo struct {
	col  string
	colR string
}

func newQuoteInfo(dbType string) *quoteInfo {
	switch dbType {
	case "oracle":
		return &quoteInfo{col: `"`, colR: `"`}
	default:
		return &quoteInfo{col: "`", colR: "`"}
	}
}

func buildSelectSQL(dbType, schema, table string) string {
	switch dbType {
	case "oracle":
		return fmt.Sprintf("SELECT * FROM \"%s\"", table)
	default:
		return fmt.Sprintf("SELECT * FROM `%s`.`%s`", schema, table)
	}
}

func getRowCount(conn *sqlx.DB, dbType, schema, table string) int {
	if !sanitize.IsValidIdentifier(table) {
		return 0
	}
	var count int
	switch dbType {
	case "oracle":
		conn.Get(&count, fmt.Sprintf("SELECT COUNT(*) FROM \"%s\"", table))
	default:
		if !sanitize.IsValidIdentifier(schema) {
			return 0
		}
		conn.Get(&count, fmt.Sprintf("SELECT COUNT(*) FROM `%s`.`%s`", schema, table))
	}
	return count
}

func handleOutOfRangeDeletions(w http.ResponseWriter, r *http.Request, srcConn, tgtConn *sqlx.DB, dbType, srcSchema, tgtSchema, table string, keyColumns []string, qi *quoteInfo, direction, generateSQLFlag, conflictStrategy string, chunkSize, chunkIndex, sourceCount, targetCount int, columns []DataDiffColumn) {
	if sourceCount == 0 {
		offset := chunkIndex * chunkSize
		var pagedSQL string
		switch dbType {
		case "oracle":
			pagedSQL = fmt.Sprintf("SELECT * FROM (SELECT a.*, ROWNUM rn FROM (SELECT * FROM \"%s\" ORDER BY %s) a WHERE ROWNUM <= %d) WHERE rn > %d", table, buildKeyOrderBy(keyColumns, qi), offset+chunkSize, offset)
		default:
			pagedSQL = fmt.Sprintf("SELECT * FROM `%s`.`%s` ORDER BY %s LIMIT %d OFFSET %d", tgtSchema, table, buildKeyOrderBy(keyColumns, qi), chunkSize, offset)
		}
		allData := queryAllData(tgtConn, dbType, pagedSQL)
		hasMore := offset+chunkSize < targetCount
		var sqlStr string
		if generateSQLFlag == "true" && len(allData) > 0 {
			sqlStr = generateChunkSQLWithStrategy(nil, allData, nil, keyColumns, tgtSchema, table, qi, conflictStrategy, dbType)
		}
		response.WriteOK(w, map[string]any{
			"tableName":    table,
			"totalSource":  sourceCount,
			"totalTarget":  targetCount,
			"keyColumns":   keyColumns,
			"chunkIndex":   chunkIndex,
			"chunkSize":    chunkSize,
			"hasMore":      hasMore,
			"addedRows":    []map[string]any{},
			"deletedRows":  allData,
			"modifiedRows": []ModifiedRow{},
			"addCount":     0,
			"deleteCount":  len(allData),
			"modifyCount":  0,
			"columns":      columns,
			"sql":          sqlStr,
		})
		return
	}

	minKey := getChunkStartKey(srcConn, dbType, srcSchema, table, keyColumns, 0, qi)
	maxKey := getLastKey(srcConn, dbType, srcSchema, table, keyColumns, qi)

	var whereParts []string
	var whereArgs []any
	if minKey != nil {
		placeholders := make([]string, len(keyColumns))
		for i, col := range keyColumns {
			placeholders[i] = "?"
			whereArgs = append(whereArgs, minKey[col])
		}
		whereParts = append(whereParts, fmt.Sprintf("(%s) < (%s)", buildKeyColsTuple(keyColumns, qi), strings.Join(placeholders, ", ")))
	}
	if maxKey != nil {
		placeholders := make([]string, len(keyColumns))
		for i, col := range keyColumns {
			placeholders[i] = "?"
			whereArgs = append(whereArgs, maxKey[col])
		}
		whereParts = append(whereParts, fmt.Sprintf("(%s) > (%s)", buildKeyColsTuple(keyColumns, qi), strings.Join(placeholders, ", ")))
	}

	if len(whereParts) == 0 {
		response.WriteOK(w, map[string]any{
			"tableName":    table,
			"totalSource":  sourceCount,
			"totalTarget":  targetCount,
			"keyColumns":   keyColumns,
			"chunkIndex":   chunkIndex,
			"chunkSize":    chunkSize,
			"hasMore":      false,
			"addedRows":    []map[string]any{},
			"deletedRows":  []map[string]any{},
			"modifiedRows": []ModifiedRow{},
			"addCount":     0,
			"deleteCount":  0,
			"modifyCount":  0,
			"columns":      columns,
			"sql":          "",
		})
		return
	}

	whereClause := strings.Join(whereParts, " OR ")
	offset := chunkIndex * chunkSize

	var pagedSQL string
	switch dbType {
	case "oracle":
		pagedSQL = fmt.Sprintf("SELECT * FROM (SELECT a.*, ROWNUM rn FROM (SELECT * FROM \"%s\" WHERE %s ORDER BY %s) a WHERE ROWNUM <= %d) WHERE rn > %d", table, whereClause, buildKeyOrderBy(keyColumns, qi), offset+chunkSize, offset)
	default:
		pagedSQL = fmt.Sprintf("SELECT * FROM `%s`.`%s` WHERE %s ORDER BY %s LIMIT %d OFFSET %d", tgtSchema, table, whereClause, buildKeyOrderBy(keyColumns, qi), chunkSize, offset)
	}

	outOfRangeData := queryAllDataWithArgs(tgtConn, dbType, pagedSQL, whereArgs...)

	var outOfRangeCount int
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM `%s`.`%s` WHERE %s", tgtSchema, table, whereClause)
	if dbType == "oracle" {
		countSQL = fmt.Sprintf("SELECT COUNT(*) FROM \"%s\" WHERE %s", table, whereClause)
	}
	tgtConn.Get(&outOfRangeCount, countSQL, whereArgs...)

	hasMore := offset+chunkSize < outOfRangeCount

	var sqlStr string
	if generateSQLFlag == "true" && len(outOfRangeData) > 0 {
		sqlStr = generateChunkSQLWithStrategy(nil, outOfRangeData, nil, keyColumns, tgtSchema, table, qi, conflictStrategy, dbType)
	}

	response.WriteOK(w, map[string]any{
		"tableName":    table,
		"totalSource":  sourceCount,
		"totalTarget":  targetCount,
		"keyColumns":   keyColumns,
		"chunkIndex":   chunkIndex,
		"chunkSize":    chunkSize,
		"hasMore":      hasMore,
		"addedRows":    []map[string]any{},
		"deletedRows":  outOfRangeData,
		"modifiedRows": []ModifiedRow{},
		"addCount":     0,
		"deleteCount":  len(outOfRangeData),
		"modifyCount":  0,
		"columns":      columns,
		"sql":          sqlStr,
	})
}

func getChunkStartKey(conn *sqlx.DB, dbType, schema, table string, keyColumns []string, offset int, qi *quoteInfo) map[string]any {
	if offset <= 0 {
		return nil
	}
	orderBy := buildKeyOrderBy(keyColumns, qi)
	selectCols := buildKeySelectCols(keyColumns, qi)
	var sql string
	switch dbType {
	case "oracle":
		sql = fmt.Sprintf("SELECT %s FROM \"%s\" ORDER BY %s OFFSET %d ROWS FETCH NEXT 1 ROWS ONLY", selectCols, table, orderBy, offset)
	default:
		sql = fmt.Sprintf("SELECT %s FROM `%s`.`%s` ORDER BY %s LIMIT 1 OFFSET %d", selectCols, schema, table, orderBy, offset)
	}
	rows, err := conn.Queryx(sql)
	if err != nil {
		return nil
	}
	defer rows.Close()
	if rows.Next() {
		result := make(map[string]any)
		if err := rows.MapScan(result); err != nil {
			return nil
		}
		return result
	}
	return nil
}

func getLastKey(conn *sqlx.DB, dbType, schema, table string, keyColumns []string, qi *quoteInfo) map[string]any {
	orderBy := buildKeyOrderBy(keyColumns, qi)
	selectCols := buildKeySelectCols(keyColumns, qi)
	var sql string
	switch dbType {
	case "oracle":
		// 用 ROWNUM 包装而不是 OFFSET/FETCH：后者是 Oracle 12c+ 语法，
		// 11g 上会直接报 ORA-00933；ROWNUM 写法在所有版本都可用，且内层 ORDER BY 先生效。
		sql = fmt.Sprintf("SELECT * FROM (SELECT %s FROM \"%s\" ORDER BY %s DESC) WHERE ROWNUM <= 1", selectCols, table, orderBy)
	default:
		sql = fmt.Sprintf("SELECT %s FROM `%s`.`%s` ORDER BY %s DESC LIMIT 1", selectCols, schema, table, orderBy)
	}
	rows, err := conn.Queryx(sql)
	if err != nil {
		return nil
	}
	defer rows.Close()
	if rows.Next() {
		result := make(map[string]any)
		if err := rows.MapScan(result); err != nil {
			return nil
		}
		return result
	}
	return nil
}

func queryKeyRangeData(conn *sqlx.DB, dbType, schema, table string, keyColumns []string, startKey, endKey map[string]any, qi *quoteInfo) []map[string]any {
	whereClause, args := buildKeyRangeWhere(keyColumns, startKey, endKey, qi)
	orderBy := buildKeyOrderBy(keyColumns, qi)
	var sql string
	switch dbType {
	case "oracle":
		if whereClause != "" {
			sql = fmt.Sprintf("SELECT * FROM \"%s\" WHERE %s ORDER BY %s", table, whereClause, orderBy)
		} else {
			sql = fmt.Sprintf("SELECT * FROM \"%s\" ORDER BY %s", table, orderBy)
		}
	default:
		if whereClause != "" {
			sql = fmt.Sprintf("SELECT * FROM `%s`.`%s` WHERE %s ORDER BY %s", schema, table, whereClause, orderBy)
		} else {
			sql = fmt.Sprintf("SELECT * FROM `%s`.`%s` ORDER BY %s", schema, table, orderBy)
		}
	}
	return queryAllDataWithArgs(conn, dbType, sql, args...)
}

func buildKeyRangeWhere(keyColumns []string, startKey, endKey map[string]any, qi *quoteInfo) (string, []any) {
	if startKey == nil && endKey == nil {
		return "", nil
	}
	var conditions []string
	var args []any
	if startKey != nil {
		if len(keyColumns) == 1 {
			col := keyColumns[0]
			conditions = append(conditions, fmt.Sprintf("%s%s%s >= ?", qi.col, col, qi.colR))
			args = append(args, startKey[col])
		} else {
			placeholders := make([]string, len(keyColumns))
			for i, col := range keyColumns {
				placeholders[i] = "?"
				args = append(args, startKey[col])
			}
			conditions = append(conditions, fmt.Sprintf("(%s) >= (%s)", buildKeyColsTuple(keyColumns, qi), strings.Join(placeholders, ", ")))
		}
	}
	if endKey != nil {
		if len(keyColumns) == 1 {
			col := keyColumns[0]
			conditions = append(conditions, fmt.Sprintf("%s%s%s < ?", qi.col, col, qi.colR))
			args = append(args, endKey[col])
		} else {
			placeholders := make([]string, len(keyColumns))
			for i, col := range keyColumns {
				placeholders[i] = "?"
				args = append(args, endKey[col])
			}
			conditions = append(conditions, fmt.Sprintf("(%s) < (%s)", buildKeyColsTuple(keyColumns, qi), strings.Join(placeholders, ", ")))
		}
	}
	return strings.Join(conditions, " AND "), args
}

func buildKeyOrderBy(keyColumns []string, qi *quoteInfo) string {
	parts := make([]string, len(keyColumns))
	for i, col := range keyColumns {
		parts[i] = fmt.Sprintf("%s%s%s", qi.col, col, qi.colR)
	}
	return strings.Join(parts, ", ")
}

func buildKeySelectCols(keyColumns []string, qi *quoteInfo) string {
	parts := make([]string, len(keyColumns))
	for i, col := range keyColumns {
		parts[i] = fmt.Sprintf("%s%s%s", qi.col, col, qi.colR)
	}
	return strings.Join(parts, ", ")
}

func buildKeyColsTuple(keyColumns []string, qi *quoteInfo) string {
	parts := make([]string, len(keyColumns))
	for i, col := range keyColumns {
		parts[i] = fmt.Sprintf("%s%s%s", qi.col, col, qi.colR)
	}
	return strings.Join(parts, ", ")
}

func generateChunkSQL(addedRows []map[string]any, deletedRows []map[string]any, modifiedRows []ModifiedRow, keyColumns []string, tgtSchema, table string, qi *quoteInfo) string {
	sqlBuf := new(bytes.Buffer)
	for _, row := range addedRows {
		cols := make([]string, 0)
		vals := make([]string, 0)
		for k, v := range row {
			cols = append(cols, fmt.Sprintf("%s%s%s", qi.col, k, qi.colR))
			vals = append(vals, fmt.Sprintf("'%s'", escapeSQLValue(v)))
		}
		sqlBuf.WriteString(fmt.Sprintf("INSERT INTO %s%s%s.%s%s%s (%s) VALUES (%s);\n",
			qi.col, tgtSchema, qi.colR, qi.col, table, qi.colR, strings.Join(cols, ", "), strings.Join(vals, ", ")))
	}
	for _, mr := range modifiedRows {
		setParts := make([]string, 0)
		for _, ch := range mr.Changes {
			setParts = append(setParts, fmt.Sprintf("%s%s%s = '%s'", qi.col, ch.ColumnName, qi.colR, escapeSQLValue(ch.NewValue)))
		}
		whereParts := make([]string, 0)
		for _, kc := range keyColumns {
			whereParts = append(whereParts, fmt.Sprintf("%s%s%s = '%s'", qi.col, kc, qi.colR, escapeSQLValue(mr.SourceRow[kc])))
		}
		sqlBuf.WriteString(fmt.Sprintf("UPDATE %s%s%s.%s%s%s SET %s WHERE %s;\n",
			qi.col, tgtSchema, qi.colR, qi.col, table, qi.colR, strings.Join(setParts, ", "), strings.Join(whereParts, " AND ")))
	}
	for _, row := range deletedRows {
		whereParts := make([]string, 0)
		for _, kc := range keyColumns {
			whereParts = append(whereParts, fmt.Sprintf("%s%s%s = '%s'", qi.col, kc, qi.colR, escapeSQLValue(row[kc])))
		}
		sqlBuf.WriteString(fmt.Sprintf("DELETE FROM %s%s%s.%s%s%s WHERE %s;\n",
			qi.col, tgtSchema, qi.colR, qi.col, table, qi.colR, strings.Join(whereParts, " AND ")))
	}
	return sqlBuf.String()
}
