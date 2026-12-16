package datasync

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/app/permission"
	"websql/internal/audit"
	"websql/internal/config"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"

	"github.com/jmoiron/sqlx"
)

func CompareData(w http.ResponseWriter, r *http.Request) {
	connId1 := httpx.PostForm(r, "sourceConnId")
	connId2 := httpx.PostForm(r, "targetConnId")
	schema1 := httpx.PostForm(r, "sourceSchema")
	schema2 := httpx.PostForm(r, "targetSchema")
	table := httpx.PostForm(r, "table")
	keyColumnsStr := httpx.PostForm(r, "keyColumns")
	page := httpx.DefaultPostForm(r, "page", "1")
	pageSize := httpx.DefaultPostForm(r, "pageSize", "500")

	authorization := appctx.GetAuthorization(r)
	conn1 := conn.GetConn(connId1, authorization)
	conn2 := conn.GetConn(connId2, authorization)

	if conn1 == nil {
		response.WriteOK(w, map[string]any{
			"error": "源数据库连接不可用，请检查连接配置或权限",
		})
		return
	}
	if conn2 == nil {
		response.WriteOK(w, map[string]any{
			"error": "目标数据库连接不可用，请检查连接配置或权限",
		})
		return
	}

	dbType1 := conn1.DriverName()
	dbType2 := conn2.DriverName()
	if dbType1 != dbType2 {
		response.WriteOK(w, map[string]any{
			"error": fmt.Sprintf("不允许跨数据库类型比较数据: 源=%s, 目标=%s", dbType1, dbType2),
		})
		return
	}
	dbType := dbType1

	if table == "" {
		response.WriteOK(w, map[string]any{
			"error": "表名不能为空",
		})
		return
	}

	if !isValidIdentifier(table) {
		response.WriteOK(w, map[string]any{
			"error": "表名包含非法字符",
		})
		return
	}

	// 权限校验：检查用户对源表和目标表的读权限
	if !config.IsLocalMode() {
		if err := permission.CheckTablePermission(connId1, schema1, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
		if err := permission.CheckTablePermission(connId2, schema2, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
	}

	sourceCount := getRowCount(conn1, dbType, schema1, table)
	targetCount := getRowCount(conn2, dbType, schema2, table)
	if sourceCount > maxCompareRows || targetCount > maxCompareRows {
		response.WriteOK(w, map[string]any{
			"error": fmt.Sprintf("数据量过大，源表%d行，目标%d行，上限%d行，请使用数据导出功能", sourceCount, targetCount, maxCompareRows),
		})
		return
	}

	keyColumns := getKeyColumns(conn1, dbType, schema1, table, keyColumnsStr)

	columns := getTableColumnsDetail(conn1, dbType, schema1, table)

	sourceSQL := buildSelectSQL(dbType, schema1, table)
	targetSQL := buildSelectSQL(dbType, schema2, table)

	sourceData := queryAllData(conn1, dbType, sourceSQL)
	targetData := queryAllData(conn2, dbType, targetSQL)

	if len(keyColumns) == 0 {
		keyColumns = findCommonColumns(sourceData, targetData)
		if len(keyColumns) == 0 {
			response.WriteOK(w, map[string]any{
				"error": "无法确定比较键列，请确保表有主键",
			})
			return
		}
	}

	sourceMap := buildRowMap(sourceData, keyColumns)
	targetMap := buildRowMap(targetData, keyColumns)

	result := &DataDiffResult{
		TableName:    table,
		TotalSource:  len(sourceData),
		TotalTarget:  len(targetData),
		AddedRows:    make([]map[string]any, 0),
		DeletedRows:  make([]map[string]any, 0),
		ModifiedRows: make([]ModifiedRow, 0),
		Columns:      columns,
	}

	for key, srcRow := range sourceMap {
		if tgtRow, ok := targetMap[key]; ok {
			changes := diffRows(srcRow, tgtRow, keyColumns)
			if len(changes) > 0 {
				keyMap := make(map[string]any)
				for _, kc := range keyColumns {
					keyMap[kc] = srcRow[kc]
				}
				result.ModifiedRows = append(result.ModifiedRows, ModifiedRow{
					Key:       keyMap,
					Changes:   changes,
					SourceRow: srcRow,
					TargetRow: tgtRow,
				})
			}
		} else {
			result.AddedRows = append(result.AddedRows, srcRow)
		}
	}

	for key, tgtRow := range targetMap {
		if _, ok := sourceMap[key]; !ok {
			result.DeletedRows = append(result.DeletedRows, tgtRow)
		}
	}

	result.AddCount = len(result.AddedRows)
	result.DeleteCount = len(result.DeletedRows)
	result.ModifyCount = len(result.ModifiedRows)

	sort.Slice(result.ModifiedRows, func(i, j int) bool {
		ki := ""
		for _, kc := range keyColumns {
			if v, ok := result.ModifiedRows[i].Key[kc]; ok {
				ki += fmt.Sprintf("%v", v)
			}
		}
		kj := ""
		for _, kc := range keyColumns {
			if v, ok := result.ModifiedRows[j].Key[kc]; ok {
				kj += fmt.Sprintf("%v", v)
			}
		}
		return ki < kj
	})

	pagedResult := applyPagination(result, page, pageSize)

	response.WriteOK(w, pagedResult)
}

func ApplyDataSync(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	sqlStr := httpx.PostForm(r, "sql")
	// 同步会话 ID（前端生成），用于关联回滚日志。为空则不记录回滚信息。
	syncSessionId := httpx.PostForm(r, "syncSessionId")

	authorization := appctx.GetAuthorization(r)
	dbConn := conn.GetConn(connId, authorization)

	if dbConn == nil {
		response.WriteOK(w, map[string]any{"success": false, "message": "数据库连接不可用，请检查连接配置或权限"})
		return
	}
	dbType := dbConn.DriverName()

	if strings.TrimSpace(sqlStr) == "" {
		response.WriteOK(w, map[string]any{"success": false, "message": "SQL不能为空"})
		return
	}

	// 获取当前用户信息用于审计
	userVal, _ := appctx.GetCurrentUser(r)
	user, _ := userVal.(*admin.User)

	// 引号感知切分：避免数据值中的分号（如 'a;b'）导致语句被误切
	validatedSQLs := make([]string, 0, 32)
	for _, s := range splitSQLStatements(sqlStr) {
		if err := validateDataSQL(s); err != nil {
			response.WriteOK(w, map[string]any{"success": false, "message": err.Error()})
			return
		}
		validatedSQLs = append(validatedSQLs, s)
	}
	if len(validatedSQLs) == 0 {
		response.WriteOK(w, map[string]any{"success": true, "message": "没有有效的SQL语句"})
		return
	}

	// 权限校验：对每条 SQL 做表级/列级权限检查（含可写角色的写范围）
	if !config.IsLocalMode() {
		for _, s := range validatedSQLs {
			analysis := permission.AnalyzeSQL(s, schema)
			permResult := permission.CheckAnalysisPermission(analysis, connId, authorization)
			if !permResult.Allowed {
				response.WriteOK(w, map[string]any{"success": false, "message": permResult.Message})
				return
			}
		}
	}

	// 执行上下文：携带客户端取消信号，并提供整体超时保护
	ctx, cancel := context.WithTimeout(r.Context(), syncBatchTimeout)
	defer cancel()

	startTime := time.Now()

	// 仅在提供 syncSessionId 时记录回滚日志（避免无谓的 SELECT 开销）
	recordUndo := syncSessionId != ""

	// ---- 快速路径：整批在一个事务中执行（性能最优，全成功或全回滚）----
	results, errors, cancelled := execDataBatchInTx(ctx, dbConn, dbType, validatedSQLs, recordUndo)
	fallbackUsed := false

	// ---- 批次失败自动降级为逐条执行 ----
	// 快速路径的事务已整体回滚（无数据提交），逐条重放可以精确定位坏语句，
	// 其余语句各自独立提交，避免单条坏数据拖垮整批导致数据缺失
	if !cancelled && len(errors) > 0 {
		log.Printf("[ApplyDataSync] 批次事务执行存在 %d 个错误，降级为逐条执行 connId=%s", len(errors), connId)
		fallbackUsed = true
		results, errors, cancelled = execDataStatementsIndividually(ctx, dbConn, dbType, validatedSQLs, recordUndo)
	}

	insertCount := 0
	updateCount := 0
	deleteCount := 0
	executedOriginals := make([]string, 0, len(results))
	undoSQLs := make([]string, 0, len(results))
	for _, r := range results {
		switch r.kind {
		case "INSERT":
			insertCount += r.affected
		case "UPDATE":
			updateCount += r.affected
		case "DELETE":
			deleteCount += r.affected
		}
		if recordUndo && r.undo != "" {
			executedOriginals = append(executedOriginals, r.sql)
			undoSQLs = append(undoSQLs, r.undo)
		}
	}

	// 已提交语句的撤销 SQL 追加到会话回滚日志（30 分钟后自动清理）
	if recordUndo && len(executedOriginals) > 0 {
		rollbackLog := getOrCreateRollbackLog(syncSessionId, connId, schema, dbType)
		appendRollbackEntries(rollbackLog, executedOriginals, undoSQLs)
	}

	totalAffected := insertCount + updateCount + deleteCount
	execTimeMs := int(time.Since(startTime).Milliseconds())

	// 审计日志
	auditStatus := "success"
	auditError := ""
	if len(errors) > 0 {
		auditStatus = "failed"
		auditError = strings.Join(errors, "; ")
		if len(auditError) > 500 {
			auditError = auditError[:500] + "..."
		}
	}
	if user != nil {
		connName, _ := conn.GetConnInfo(connId)
		audit.GetAuditService().Record(&audit.AuditEntry{
			Source:       "datasync",
			SQLText:      fmt.Sprintf("[DataSync] %d statements (INSERT:%d UPDATE:%d DELETE:%d)", len(validatedSQLs), insertCount, updateCount, deleteCount),
			SQLType:      "SYNC",
			RiskLevel:    "medium",
			Status:       auditStatus,
			ConnID:       connId,
			ConnName:     connName,
			SchemaName:   schema,
			UserID:       user.Id,
			UserName:     user.Name,
			ClientIP:     httpx.ClientIP(r),
			AffectedRows: totalAffected,
			ExecTimeMs:   execTimeMs,
			ErrorMsg:     auditError,
		})
	}

	log.Printf("[SyncAudit] ApplyDataSync connId=%s schema=%s sqlCount=%d insert=%d update=%d delete=%d success=%v fallback=%v user=%s",
		connId, schema, len(validatedSQLs), insertCount, updateCount, deleteCount, len(errors) == 0, fallbackUsed, authorization)

	response.WriteOK(w, map[string]any{
		"success":     len(errors) == 0 && !cancelled,
		"sessionId":   syncSessionId,
		"insertCount": insertCount,
		"updateCount": updateCount,
		"deleteCount": deleteCount,
		"errorCount":  len(errors),
		"errors":      errors,
		// fallback=true 表示批次事务失败后已降级为逐条执行，errors 为逐条定位到的具体失败语句
		"fallback": fallbackUsed,
		// cancelled=true 表示客户端取消或超时，剩余语句未执行
		"cancelled": cancelled,
	})
}

func GenerateSyncSQL(w http.ResponseWriter, r *http.Request) {
	connId1 := httpx.PostForm(r, "sourceConnId")
	schema1 := httpx.PostForm(r, "sourceSchema")
	connId2 := httpx.PostForm(r, "targetConnId")
	schema2 := httpx.PostForm(r, "targetSchema")
	table := httpx.PostForm(r, "table")
	syncDirection := httpx.DefaultPostForm(r, "direction", "source_to_target")
	// 冲突处理策略（默认 update）。详见 handler.go 中的策略常量。
	conflictStrategy := httpx.DefaultPostForm(r, "conflictStrategy", StrategyUpdate)

	authorization := appctx.GetAuthorization(r)
	conn1 := conn.GetConn(connId1, authorization)
	conn2 := conn.GetConn(connId2, authorization)

	if conn1 == nil {
		response.WriteOK(w, map[string]any{"error": "源数据库连接不可用，请检查连接配置或权限"})
		return
	}
	if conn2 == nil {
		response.WriteOK(w, map[string]any{"error": "目标数据库连接不可用，请检查连接配置或权限"})
		return
	}

	dbType := conn1.DriverName()

	if !isValidIdentifier(table) {
		response.WriteOK(w, map[string]any{
			"error": "表名包含非法字符",
		})
		return
	}

	// 权限校验
	if !config.IsLocalMode() {
		if err := permission.CheckTablePermission(connId1, schema1, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
		if err := permission.CheckTablePermission(connId2, schema2, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
	}

	sourceCount := getRowCount(conn1, dbType, schema1, table)
	targetCount := getRowCount(conn2, dbType, schema2, table)
	if sourceCount > maxCompareRows || targetCount > maxCompareRows {
		response.WriteOK(w, map[string]any{
			"error": fmt.Sprintf("数据量过大，源表%d行，目标%d行，上限%d行", sourceCount, targetCount, maxCompareRows),
		})
		return
	}

	sourceMap, targetMap, keyColumns := buildSyncData(conn1, conn2, dbType, schema1, schema2, table, syncDirection)

	sqlBuf := new(bytes.Buffer)
	qi := newQuoteInfo(dbType)

	// 统一处理两个方向：fromMap 为"数据源（真相来源）"，toMap 为"被对齐的一端"，
	// writeSchema 为实际写入目标 schema。
	var fromMap, toMap map[string]map[string]any
	var writeSchema string
	if syncDirection == "source_to_target" {
		fromMap, toMap, writeSchema = sourceMap, targetMap, schema2
	} else {
		fromMap, toMap, writeSchema = targetMap, sourceMap, schema1
	}

	// 新增/修改：遍历数据源行
	for key, fromRow := range fromMap {
		if toRow, ok := toMap[key]; ok {
			// 目标已存在：比对差异，skip 策略下不生成 UPDATE
			changes := diffRows(fromRow, toRow, keyColumns)
			if len(changes) > 0 && conflictStrategy != StrategySkip {
				sqlBuf.WriteString(buildUpdateStmt(dbType, writeSchema, table, changes, keyColumns, fromRow, qi))
				sqlBuf.WriteString("\n")
			}
		} else {
			// 目标不存在：按冲突策略生成 INSERT
			sqlBuf.WriteString(buildInsertStmt(conflictStrategy, dbType, writeSchema, table, fromRow, keyColumns, qi))
			sqlBuf.WriteString("\n")
		}
	}
	// 删除：目标多余行（不属于冲突，所有策略都生成 DELETE）
	for key, toRow := range toMap {
		if _, ok := fromMap[key]; !ok {
			sqlBuf.WriteString(buildDeleteStmt(dbType, writeSchema, table, toRow, keyColumns, qi))
			sqlBuf.WriteString("\n")
		}
	}

	response.WriteOK(w, map[string]any{
		"sql": sqlBuf.String(),
	})
}

func CompareDataChunked(w http.ResponseWriter, r *http.Request) {
	connId1 := httpx.PostForm(r, "sourceConnId")
	connId2 := httpx.PostForm(r, "targetConnId")
	schema1 := httpx.PostForm(r, "sourceSchema")
	schema2 := httpx.PostForm(r, "targetSchema")
	table := httpx.PostForm(r, "table")
	keyColumnsStr := httpx.PostForm(r, "keyColumns")
	chunkSizeStr := httpx.DefaultPostForm(r, "chunkSize", "5000")
	chunkIndexStr := httpx.DefaultPostForm(r, "chunkIndex", "0")
	direction := httpx.DefaultPostForm(r, "direction", "source_to_target")
	generateSQLFlag := httpx.DefaultPostForm(r, "generateSQL", "false")
	phase := httpx.DefaultPostForm(r, "phase", "compare")
	// 冲突处理策略（默认 update）。生成 SQL 时按此策略产出 INSERT 语句。
	conflictStrategy := httpx.DefaultPostForm(r, "conflictStrategy", StrategyUpdate)

	authorization := appctx.GetAuthorization(r)
	conn1 := conn.GetConn(connId1, authorization)
	conn2 := conn.GetConn(connId2, authorization)

	if conn1 == nil {
		response.WriteOK(w, map[string]any{"error": "源数据库连接不可用，请检查连接配置或权限"})
		return
	}
	if conn2 == nil {
		response.WriteOK(w, map[string]any{"error": "目标数据库连接不可用，请检查连接配置或权限"})
		return
	}

	dbType := conn1.DriverName()

	if table == "" {
		response.WriteOK(w, map[string]any{"error": "表名不能为空"})
		return
	}
	if !isValidIdentifier(table) {
		response.WriteOK(w, map[string]any{"error": "表名包含非法字符"})
		return
	}

	keyColumns := getKeyColumns(conn1, dbType, schema1, table, keyColumnsStr)
	if len(keyColumns) == 0 {
		response.WriteOK(w, map[string]any{"error": "无法确定比较键列，请确保表有主键或指定keyColumns参数"})
		return
	}

	columns := getTableColumnsDetail(conn1, dbType, schema1, table)
	sourceCount := getRowCount(conn1, dbType, schema1, table)
	targetCount := getRowCount(conn2, dbType, schema2, table)

	chunkSize := 5000
	if cs, ok := parseStrToInt(chunkSizeStr); ok && cs > 0 {
		chunkSize = cs
	}
	chunkIndex := 0
	if ci, ok := parseStrToInt(chunkIndexStr); ok && ci >= 0 {
		chunkIndex = ci
	}

	qi := newQuoteInfo(dbType)

	var srcConn, tgtConn *sqlx.DB
	var srcSchema, tgtSchema string
	if direction == "target_to_source" {
		srcConn = conn2
		tgtConn = conn1
		srcSchema = schema2
		tgtSchema = schema1
	} else {
		srcConn = conn1
		tgtConn = conn2
		srcSchema = schema1
		tgtSchema = schema2
	}

	if phase == "out_of_range" {
		handleOutOfRangeDeletions(w, r, srcConn, tgtConn, dbType, srcSchema, tgtSchema, table, keyColumns, qi, direction, generateSQLFlag, conflictStrategy, chunkSize, chunkIndex, sourceCount, targetCount, columns)
		return
	}

	totalChunks := (sourceCount + chunkSize - 1) / chunkSize
	if totalChunks == 0 {
		totalChunks = 1
	}

	startKey := getChunkStartKey(srcConn, dbType, srcSchema, table, keyColumns, chunkIndex*chunkSize, qi)
	endKey := getChunkStartKey(srcConn, dbType, srcSchema, table, keyColumns, (chunkIndex+1)*chunkSize, qi)

	sourceData := queryKeyRangeData(srcConn, dbType, srcSchema, table, keyColumns, startKey, endKey, qi)
	targetData := queryKeyRangeData(tgtConn, dbType, tgtSchema, table, keyColumns, startKey, endKey, qi)

	sourceMap := buildRowMap(sourceData, keyColumns)
	targetMap := buildRowMap(targetData, keyColumns)

	addedRows := make([]map[string]any, 0)
	deletedRows := make([]map[string]any, 0)
	modifiedRows := make([]ModifiedRow, 0)

	for key, srcRow := range sourceMap {
		if tgtRow, ok := targetMap[key]; ok {
			changes := diffRows(srcRow, tgtRow, keyColumns)
			if len(changes) > 0 {
				keyMap := make(map[string]any)
				for _, kc := range keyColumns {
					keyMap[kc] = srcRow[kc]
				}
				modifiedRows = append(modifiedRows, ModifiedRow{
					Key:       keyMap,
					Changes:   changes,
					SourceRow: srcRow,
					TargetRow: tgtRow,
				})
			}
		} else {
			addedRows = append(addedRows, srcRow)
		}
	}

	for key, tgtRow := range targetMap {
		if _, ok := sourceMap[key]; !ok {
			deletedRows = append(deletedRows, tgtRow)
		}
	}

	var sqlStr string
	if generateSQLFlag == "true" {
		sqlStr = generateChunkSQLWithStrategy(addedRows, deletedRows, modifiedRows, keyColumns, tgtSchema, table, qi, conflictStrategy, dbType)
	}

	hasMore := chunkIndex < totalChunks-1

	response.WriteOK(w, map[string]any{
		"tableName":    table,
		"totalSource":  sourceCount,
		"totalTarget":  targetCount,
		"keyColumns":   keyColumns,
		"chunkIndex":   chunkIndex,
		"chunkSize":    chunkSize,
		"totalChunks":  totalChunks,
		"hasMore":      hasMore,
		"addedRows":    addedRows,
		"deletedRows":  deletedRows,
		"modifiedRows": modifiedRows,
		"addCount":     len(addedRows),
		"deleteCount":  len(deletedRows),
		"modifyCount":  len(modifiedRows),
		"columns":      columns,
		"sql":          sqlStr,
	})
}

func CompareSchema(w http.ResponseWriter, r *http.Request) {
	connId1 := httpx.PostForm(r, "sourceConnId")
	connId2 := httpx.PostForm(r, "targetConnId")
	schema1 := httpx.PostForm(r, "sourceSchema")
	schema2 := httpx.PostForm(r, "targetSchema")
	tableFilter := httpx.PostForm(r, "tables")

	authorization := appctx.GetAuthorization(r)
	conn1 := conn.GetConn(connId1, authorization)
	conn2 := conn.GetConn(connId2, authorization)

	if conn1 == nil {
		response.WriteOK(w, map[string]any{
			"diffs": []SchemaDiffItem{},
			"error": "源数据库连接不可用，请检查连接配置或权限",
		})
		return
	}
	if conn2 == nil {
		response.WriteOK(w, map[string]any{
			"diffs": []SchemaDiffItem{},
			"error": "目标数据库连接不可用，请检查连接配置或权限",
		})
		return
	}

	dbType1 := conn1.DriverName()
	dbType2 := conn2.DriverName()

	if dbType1 != dbType2 {
		response.WriteOK(w, map[string]any{
			"diffs": []SchemaDiffItem{},
			"error": fmt.Sprintf("不允许跨数据库类型比较: 源=%s, 目标=%s", dbType1, dbType2),
		})
		return
	}

	tables1, err1 := getTableList(conn1, dbType1, schema1)
	tables2, err2 := getTableList(conn2, dbType2, schema2)

	if err1 != nil || err2 != nil {
		errMsg := ""
		if err1 != nil {
			errMsg += fmt.Sprintf("源库: %v", err1)
		}
		if err2 != nil {
			if errMsg != "" {
				errMsg += "; "
			}
			errMsg += fmt.Sprintf("目标库: %v", err2)
		}
		response.WriteOK(w, map[string]any{
			"diffs": []SchemaDiffItem{},
			"error": errMsg,
		})
		return
	}

	filterSet := make(map[string]bool)
	if tableFilter != "" {
		for _, t := range strings.Split(tableFilter, ",") {
			filterSet[strings.TrimSpace(t)] = true
		}
	}

	diffs := make([]SchemaDiffItem, 0)

	tableMap1 := make(map[string]bool)
	for _, t := range tables1 {
		tableMap1[t] = true
	}
	tableMap2 := make(map[string]bool)
	for _, t := range tables2 {
		tableMap2[t] = true
	}

	for _, table := range tables1 {
		if len(filterSet) > 0 && !filterSet[table] {
			continue
		}
		if !tableMap2[table] {
			schema, err := getTableSchema(conn1, dbType1, schema1, table)
			if err != nil {
				diffs = append(diffs, SchemaDiffItem{TableName: table, DiffType: "ADD"})
				continue
			}
			diffs = append(diffs, SchemaDiffItem{
				TableName: table,
				DiffType:  "ADD",
				SourceDDL: schema.DDL,
				TargetDDL: "",
			})
		}
	}

	for _, table := range tables2 {
		if len(filterSet) > 0 && !filterSet[table] {
			continue
		}
		if !tableMap1[table] {
			schema, err := getTableSchema(conn2, dbType2, schema2, table)
			if err != nil {
				diffs = append(diffs, SchemaDiffItem{TableName: table, DiffType: "DROP"})
				continue
			}
			diffs = append(diffs, SchemaDiffItem{
				TableName: table,
				DiffType:  "DROP",
				SourceDDL: "",
				TargetDDL: schema.DDL,
			})
		} else {
			diff := compareTable(conn1, conn2, dbType1, schema1, schema2, table)
			if diff != nil {
				diffs = append(diffs, *diff)
			}
		}
	}

	sort.Slice(diffs, func(i, j int) bool {
		return diffs[i].TableName < diffs[j].TableName
	})

	response.WriteOK(w, map[string]any{
		"diffs":       diffs,
		"totalCount":  len(diffs),
		"addCount":    countByType(diffs, "ADD"),
		"dropCount":   countByType(diffs, "DROP"),
		"modifyCount": countByType(diffs, "MODIFY"),
	})
}

func ApplySchemaDiff(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	sqlStr := httpx.PostForm(r, "sql")

	authorization := appctx.GetAuthorization(r)
	dbConn := conn.GetConn(connId, authorization)

	if dbConn == nil {
		response.WriteOK(w, map[string]any{"success": false, "message": "数据库连接不可用，请检查连接配置或权限"})
		return
	}

	if strings.TrimSpace(sqlStr) == "" {
		response.WriteOK(w, map[string]any{"success": false, "message": "SQL不能为空"})
		return
	}

	// 获取当前用户信息用于审计
	userVal, _ := appctx.GetCurrentUser(r)
	user, _ := userVal.(*admin.User)

	// 引号感知切分，与数据同步保持一致
	validatedSQLs := make([]string, 0, 16)
	for _, s := range splitSQLStatements(sqlStr) {
		if err := validateSchemaSQL(s); err != nil {
			response.WriteOK(w, map[string]any{"success": false, "message": err.Error()})
			return
		}
		validatedSQLs = append(validatedSQLs, s)
	}
	if len(validatedSQLs) == 0 {
		response.WriteOK(w, map[string]any{"success": true, "message": "没有有效的SQL语句"})
		return
	}

	// 权限校验：逐条按「可写角色自身的数据范围」校验，避免只读角色的连接级授权
	// 被另一个角色的写开关放大（与经典 SQL/AI 写路径同一口径）。
	if !config.IsLocalMode() {
		for _, s := range validatedSQLs {
			permResult := permission.CheckAnalysisPermission(permission.AnalyzeSQL(s, schema), connId, authorization)
			if !permResult.Allowed {
				response.WriteOK(w, map[string]any{"success": false, "message": permResult.Message})
				return
			}
		}
	}

	// 执行上下文：携带客户端取消信号，并提供整体超时保护
	ctx, cancel := context.WithTimeout(r.Context(), syncBatchTimeout)
	defer cancel()

	startTime := time.Now()

	// DDL 在 MySQL/Oracle 上会隐式提交，事务无法真正回滚，因此逐条独立执行并逐条返回结果，
	// 避免给用户造成"失败可整体回滚"的误导
	executedCount := 0
	errors := make([]string, 0)
	details := make([]map[string]any, 0, len(validatedSQLs))
	cancelled := false

	for _, s := range validatedSQLs {
		if ctx.Err() != nil {
			cancelled = true
			errors = append(errors, "同步已取消或超时，剩余语句未执行")
			break
		}
		_, err := dbConn.ExecContext(ctx, s)
		if err != nil {
			errors = append(errors, fmt.Sprintf("执行失败: %s - %s", truncate(s, 120), err.Error()))
			details = append(details, map[string]any{"sql": truncate(s, 200), "success": false, "error": err.Error()})
		} else {
			executedCount++
			details = append(details, map[string]any{"sql": truncate(s, 200), "success": true})
		}
	}

	execTimeMs := int(time.Since(startTime).Milliseconds())

	// 审计日志
	auditStatus := "success"
	auditError := ""
	if len(errors) > 0 {
		auditStatus = "failed"
		auditError = strings.Join(errors, "; ")
		if len(auditError) > 500 {
			auditError = auditError[:500] + "..."
		}
	}
	if user != nil {
		connName, _ := conn.GetConnInfo(connId)
		audit.GetAuditService().Record(&audit.AuditEntry{
			Source:       "schemasync",
			SQLText:      fmt.Sprintf("[SchemaDiff] %d statements, executed=%d", len(validatedSQLs), executedCount),
			SQLType:      "DDL",
			RiskLevel:    "high",
			Status:       auditStatus,
			ConnID:       connId,
			ConnName:     connName,
			SchemaName:   schema,
			UserID:       user.Id,
			UserName:     user.Name,
			ClientIP:     httpx.ClientIP(r),
			AffectedRows: executedCount,
			ExecTimeMs:   execTimeMs,
			ErrorMsg:     auditError,
		})
	}

	log.Printf("[SyncAudit] ApplySchemaDiff connId=%s schema=%s sqlCount=%d success=%v user=%s",
		connId, schema, len(validatedSQLs), len(errors) == 0, authorization)

	response.WriteOK(w, map[string]any{
		"success":       len(errors) == 0 && !cancelled,
		"executedCount": executedCount,
		"errorCount":    len(errors),
		"errors":        errors,
		// details: 每条 DDL 的执行结果明细，前端可逐条展示成功/失败
		"details":   details,
		"cancelled": cancelled,
		// DDL 不支持事务回滚的提示（MySQL/Oracle 隐式提交），已执行语句会保留
		"ddlNote": "DDL 语句不支持事务回滚，已成功执行的变更会保留，请根据下方明细人工确认",
	})
}

func GetSyncTargets(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")

	dbConn := conn.GetConn(connId, authorization)
	if dbConn == nil {
		response.WriteOK(w, map[string]any{
			"tables":  []string{},
			"schemas": []string{},
			"error":   "数据库连接不可用，请检查连接配置或权限",
		})
		return
	}
	dbType := dbConn.DriverName()

	if schema == "" {
		switch dbType {
		case "mysql", "mariadb":
			dbConn.Get(&schema, "SELECT DATABASE()")
		case "oracle":
			dbConn.Get(&schema, "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL")
		case "sqlite":
			schema = "main"
		}
	}

	tables, _ := getTableList(dbConn, dbType, schema)
	schemas := getSchemaList(dbConn, dbType)

	response.WriteOK(w, map[string]any{
		"tables":  tables,
		"schemas": schemas,
	})
}

// DryRunSync 处理 Dry-Run 请求。参数与 CompareDataChunked 一致。
func DryRunSync(w http.ResponseWriter, r *http.Request) {
	connId1 := httpx.PostForm(r, "sourceConnId")
	connId2 := httpx.PostForm(r, "targetConnId")
	schema1 := httpx.PostForm(r, "sourceSchema")
	schema2 := httpx.PostForm(r, "targetSchema")
	table := httpx.PostForm(r, "table")
	direction := httpx.DefaultPostForm(r, "direction", "source_to_target")
	strategy := httpx.DefaultPostForm(r, "conflictStrategy", StrategyUpdate)

	authorization := appctx.GetAuthorization(r)
	srcConn := conn.GetConn(connId1, authorization)
	tgtConn := conn.GetConn(connId2, authorization)
	if srcConn == nil || tgtConn == nil {
		response.WriteOK(w, map[string]any{"error": "源或目标数据库连接不可用，请检查连接配置或权限"})
		return
	}
	dbType := srcConn.DriverName()

	if table == "" || !isValidIdentifier(table) {
		response.WriteOK(w, map[string]any{"error": "表名无效"})
		return
	}

	// 权限校验
	if !config.IsLocalMode() {
		if err := permission.CheckTablePermission(connId1, schema1, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
		if err := permission.CheckTablePermission(connId2, schema2, table, authorization); err != nil {
			response.WriteOK(w, map[string]any{"error": err.Error()})
			return
		}
	}

	srcCount := getRowCount(srcConn, dbType, schema1, table)
	tgtCount := getRowCount(tgtConn, dbType, schema2, table)
	if srcCount > maxCompareRows || tgtCount > maxCompareRows {
		response.WriteOK(w, map[string]any{"error": fmt.Sprintf("数据量过大，源表%d行，目标%d行，上限%d行", srcCount, tgtCount, maxCompareRows)})
		return
	}

	// 根据方向确定实际写入的目标 schema（用于生成示例 SQL）
	tgtSchema := schema2
	if direction == "target_to_source" {
		tgtSchema = schema1
	}

	// 复用现有数据构建逻辑（已包含主键探测、行映射）
	sourceMap, targetMap, keyCols := buildSyncData(srcConn, tgtConn, dbType, schema1, schema2, table, direction)
	if len(keyCols) == 0 {
		response.WriteOK(w, map[string]any{"error": "无法确定比较键列，请确保表有主键"})
		return
	}

	qi := newQuoteInfo(dbType)

	addedRows := make([]map[string]any, 0)
	deletedRows := make([]map[string]any, 0)
	modifiedRows := make([]ModifiedRow, 0)

	for key, srcRow := range sourceMap {
		if tgtRow, ok := targetMap[key]; ok {
			changes := diffRows(srcRow, tgtRow, keyCols)
			if len(changes) > 0 {
				keyMap := make(map[string]any)
				for _, kc := range keyCols {
					keyMap[kc] = srcRow[kc]
				}
				modifiedRows = append(modifiedRows, ModifiedRow{Key: keyMap, Changes: changes, SourceRow: srcRow, TargetRow: tgtRow})
			}
		} else {
			addedRows = append(addedRows, srcRow)
		}
	}
	for key, tgtRow := range targetMap {
		if _, ok := sourceMap[key]; !ok {
			deletedRows = append(deletedRows, tgtRow)
		}
	}

	// skip 策略下修改行不生成 UPDATE，故 UPDATE 预估为 0
	updateCount := len(modifiedRows)
	if strategy == StrategySkip {
		updateCount = 0
	}

	report := DryRunTableReport{
		TableName:   table,
		TotalSource: srcCount,
		TotalTarget: tgtCount,
		OperationCounts: map[string]int{
			"INSERT":   len(addedRows),
			"UPDATE":   updateCount,
			"DELETE":   len(deletedRows),
			"CONFLICT": len(modifiedRows), // 潜在冲突 = 目标已存在且存在差异
		},
		Samples:   make([]DryRunSample, 0, 3),
		Conflicts: takeModified(modifiedRows, 10),
	}

	// 生成示例 SQL（每种操作最多 5 条）
	report.Samples = append(report.Samples, DryRunSample{
		Operation:  "INSERT",
		Estimate:   len(addedRows),
		SqlPreview: previewInserts(addedRows, strategy, dbType, tgtSchema, table, keyCols, qi, 5),
	})
	report.Samples = append(report.Samples, DryRunSample{
		Operation:  "UPDATE",
		Estimate:   updateCount,
		SqlPreview: previewUpdates(modifiedRows, dbType, tgtSchema, table, keyCols, qi, 5, strategy),
	})
	report.Samples = append(report.Samples, DryRunSample{
		Operation:  "DELETE",
		Estimate:   len(deletedRows),
		SqlPreview: previewDeletes(deletedRows, dbType, tgtSchema, table, keyCols, qi, 5),
	})

	response.WriteOK(w, report)
}

// GetRollbackLog 返回指定会话的回滚日志（用于前端确认对话框预览）。
func GetRollbackLog(w http.ResponseWriter, r *http.Request) {
	sessionId := httpx.Query(r, "sessionId")
	if sessionId == "" {
		response.WriteOK(w, map[string]any{"error": "sessionId 不能为空"})
		return
	}
	v, ok := rollbackStore.Load(sessionId)
	if !ok {
		response.WriteOK(w, map[string]any{"error": "回滚日志不存在或已过期（保留 30 分钟）"})
		return
	}
	log := v.(*RollbackLog)
	log.mu.Lock()
	defer log.mu.Unlock()
	response.WriteOK(w, map[string]any{
		"sessionId":    log.SessionId,
		"connId":       log.ConnId,
		"schema":       log.Schema,
		"undoCount":    len(log.UndoSQLs),
		"undoSQLs":     log.UndoSQLs,
		"originalSQLs": log.OriginalSQLs,
		"createdAt":    log.CreatedAt.Format("2006-01-02 15:04:05"),
		"expiresIn":    int((rollbackLogTTL - time.Since(log.CreatedAt)).Seconds()),
	})
}

// RollbackSync 执行指定会话的回滚：按逆序执行撤销 SQL。
// 需要对目标连接有写权限。
func RollbackSync(w http.ResponseWriter, r *http.Request) {
	sessionId := httpx.PostForm(r, "sessionId")
	if sessionId == "" {
		response.WriteOK(w, map[string]any{"success": false, "message": "sessionId 不能为空"})
		return
	}
	v, ok := rollbackStore.Load(sessionId)
	if !ok {
		response.WriteOK(w, map[string]any{"success": false, "message": "回滚日志不存在或已过期"})
		return
	}
	log := v.(*RollbackLog)

	authorization := appctx.GetAuthorization(r)
	dbConn := conn.GetConn(log.ConnId, authorization)
	if dbConn == nil {
		response.WriteOK(w, map[string]any{"success": false, "message": "目标数据库连接不可用"})
		return
	}

	log.mu.Lock()
	undoSQLs := make([]string, len(log.UndoSQLs))
	copy(undoSQLs, log.UndoSQLs)
	log.mu.Unlock()

	// 权限校验：回滚等同于写操作，逐条按「可写角色自身的数据范围」校验，
	// 防止只读角色的连接级授权被另一个角色的写开关放大。
	if !config.IsLocalMode() {
		for _, stmt := range undoSQLs {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" || strings.HasPrefix(stmt, "--") {
				continue
			}
			permResult := permission.CheckAnalysisPermission(permission.AnalyzeSQL(stmt, log.Schema), log.ConnId, authorization)
			if !permResult.Allowed {
				response.WriteOK(w, map[string]any{"success": false, "message": permResult.Message})
				return
			}
		}
	}

	// 逆序执行撤销 SQL
	tx, err := dbConn.Beginx()
	if err != nil {
		response.WriteOK(w, map[string]any{"success": false, "message": fmt.Sprintf("开启事务失败: %v", err)})
		return
	}

	executed := 0
	errors := make([]string, 0)
	for i := len(undoSQLs) - 1; i >= 0; i-- {
		stmt := strings.TrimSpace(undoSQLs[i])
		if stmt == "" || strings.HasPrefix(stmt, "--") {
			// 跳过注释/空行
			continue
		}
		// 撤销 SQL 为 INSERT/DELETE/UPDATE，通过 sqlguard 校验
		if err := validateDataSQL(stmt); err != nil {
			errors = append(errors, fmt.Sprintf("校验失败: %s - %s", truncate(stmt, 60), err.Error()))
			continue
		}
		if _, err := tx.Exec(stmt); err != nil {
			errors = append(errors, fmt.Sprintf("执行失败: %s - %s", truncate(stmt, 60), err.Error()))
		} else {
			executed++
		}
	}

	if len(errors) > 0 {
		if rbErr := tx.Rollback(); rbErr != nil {
			logger.Errorf("[UndoSync] 事务回滚失败: %v", rbErr)
		}
	} else {
		if err := tx.Commit(); err != nil {
			logger.Errorf("[UndoSync] 事务提交失败: %v", err)
			response.WriteOK(w, map[string]any{"success": false, "message": fmt.Sprintf("事务提交失败: %v", err)})
			return
		}
	}

	// 审计
	userVal, _ := appctx.GetCurrentUser(r)
	user, _ := userVal.(*admin.User)
	if user != nil {
		recordRollbackAudit(w, r, sessionId, log, executed, len(errors), user)
	}

	if len(errors) > 0 {
		response.WriteOK(w, map[string]any{
			"success":    false,
			"message":    fmt.Sprintf("回滚完成但存在 %d 条错误", len(errors)),
			"executed":   executed,
			"errorCount": len(errors),
			"errors":     errors,
		})
		return
	}

	// 回滚成功后清理日志
	rollbackStore.Delete(sessionId)
	response.WriteOK(w, map[string]any{
		"success":  true,
		"message":  fmt.Sprintf("回滚成功，执行 %d 条撤销语句", executed),
		"executed": executed,
	})
}

// ExportSyncReport 处理报告导出请求。
func ExportSyncReport(w http.ResponseWriter, r *http.Request) {
	var input SyncReportInput
	if err := httpx.DecodeJSON(r, &input); err != nil {
		response.WriteOK(w, map[string]any{"error": "请求参数解析失败: " + err.Error()})
		return
	}
	if input.Format == "" {
		input.Format = "html"
	}

	// 确保 exports 目录存在
	if err := os.MkdirAll("exports", 0755); err != nil {
		response.WriteOK(w, map[string]any{"error": "创建导出目录失败: " + err.Error()})
		return
	}

	stamp := time.Now().Format("20060102_150405")
	var filename, content string
	var err error
	if input.Format == "csv" {
		filename = fmt.Sprintf("syncreport_%s.csv", stamp)
		content, err = renderReportCSV(&input)
	} else {
		filename = fmt.Sprintf("syncreport_%s.html", stamp)
		content = renderReportHTML(&input)
	}
	if err != nil {
		response.WriteOK(w, map[string]any{"error": "生成报告失败: " + err.Error()})
		return
	}

	filePath := filepath.Join("exports", filename)
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		response.WriteOK(w, map[string]any{"error": "写入报告文件失败: " + err.Error()})
		return
	}

	// 返回可经 /exports/<filename> 下载的链接
	response.WriteOK(w, map[string]any{
		"filename": filename,
		"url":      "/exports/" + filename,
		"format":   input.Format,
	})
}
