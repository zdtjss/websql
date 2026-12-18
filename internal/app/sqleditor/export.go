package sqleditor

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"websql/internal/app/conn"
	"websql/internal/app/dbops"
	"websql/internal/app/permission"
	"websql/internal/audit"
	"websql/internal/database"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/pkg/sanitize"
	"websql/internal/pkg/sqlguard"

	"github.com/xuri/excelize/v2"
)

func ExportXlsx(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	table := httpx.Query(r, "table")
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")

	if err := permission.CheckTablePermission(connId, schema, table, authorization); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	// 响应头延迟到数据准备完成后再写，避免校验/查询失败时把 JSON 错误写入 xlsx 流
	queryAndWrite(w, r, schema+"."+table, schema, connId, authorization)
}
func queryAndWrite(w http.ResponseWriter, r *http.Request, table, schema string, connId string, authorization string) {
	log.Println("正在导出: ", table)

	// 标识符白名单校验，防止 SQL 注入
	parts := strings.SplitN(table, ".", 2)
	var safeTable string
	if len(parts) == 2 {
		if !sanitize.IsValidIdentifier(parts[0]) || !sanitize.IsValidIdentifier(parts[1]) {
			response.WriteErr(w, 200, 400, "非法的表名")
			return
		}
		safeTable = fmt.Sprintf("`%s`.`%s`", parts[0], parts[1])
	} else {
		if !sanitize.IsValidIdentifier(table) {
			response.WriteErr(w, 200, 400, "非法的表名")
			return
		}
		safeTable = fmt.Sprintf("`%s`", table)
	}

	connCtx, connErr := conn.GetConnWithReason(connId, authorization)
	if connErr != nil {
		conn.WriteConnError(w, r, connErr)
		return
	}
	queryCtx, queryCancel := withQueryContext(w, r, connId, httpx.PostForm(r, "requestId"))
	defer queryCancel()
	rows, err := connCtx.QueryxContext(queryCtx, "SELECT * from "+safeTable)
	if err != nil {
		log.Printf("查询失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	defer rows.Close()

	allColumns, err := rows.Columns()
	if err != nil {
		log.Printf("获取字段失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	columnComment := make([]string, 0)
	columnMap := dbops.ColumnMapFiltered(table, schema, connId, authorization, connCtx)

	for i := range allColumns {
		columnComment = append(columnComment, columnMap[allColumns[i]])
	}

	cts, err := rows.ColumnTypes()
	if err != nil {
		log.Printf("获取字段类型失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	colTypeMap := map[string]string{}
	for _, ct := range cts {
		colTypeMap[ct.Name()] = ct.DatabaseTypeName()
	}

	excel := excelize.NewFile()

	defer func() {
		if err := excel.Close(); err != nil {
			log.Println(err)
		}
	}()

	streamWriter, err := excel.NewStreamWriter("Sheet1")
	if err != nil {
		log.Printf("创建流写入器失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	var columns2 = make([]any, len(allColumns))
	for idx := range allColumns {
		columns2[idx] = allColumns[idx]
	}
	var columnComment2 = make([]any, len(columnComment))
	for idx := range columnComment {
		columnComment2[idx] = columnComment[idx]
	}
	if err := streamWriter.SetRow("A1", columns2); err != nil {
		log.Printf("写入表头失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	if err := streamWriter.SetRow("A2", columnComment2); err != nil {
		log.Printf("写入注释行失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	values := make([]any, len(allColumns))
	scanArgs := make([]any, len(values))
	for i := range values {
		scanArgs[i] = &values[i]
	}

	driverName := connCtx.DriverName()
	count := 2
	for rows.Next() {
		err = rows.Scan(scanArgs...)
		if err != nil {
			log.Printf("扫描行失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}

		row := make([]any, len(allColumns))
		for i := range allColumns {
			colType := colTypeMap[allColumns[i]]
			row[i] = database.ConvertCol(&driverName, &colType, values[i], false)
		}
		count++
		cell, cellErr := excelize.CoordinatesToCellName(1, count)
		if cellErr != nil {
			log.Printf("计算单元格坐标失败: %v", cellErr)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
		if err := streamWriter.SetRow(cell, row); err != nil {
			log.Printf("写入数据行失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
	}

	if err = rows.Err(); err != nil {
		log.Printf("遍历行失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	if err := streamWriter.Flush(); err != nil {
		log.Printf("导出excel失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	current := time.Now().Format(time.DateOnly)
	w.Header().Set("content-type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("content-disposition", "attachment;filename="+table+current+".xlsx")
	if err := excel.Write(w); err != nil {
		log.Printf("写入excel响应失败: %v", err)
		return
	}
	// 整表导出会落盘全量数据，必须留痕（谁在何时导出了哪张表）
	exportOp := audit.OpFromContext(r, "export", "exportXlsxTable", "EXPORT", "medium")
	exportOp.ConnID = connId
	exportOp.SchemaName = schema
	exportOp.Detail = "table=" + table
	audit.GetAuditService().RecordOp(exportOp)
	log.Println("导出完成: ", table)

}

func ExportXlsxBySql(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	filename := httpx.PostForm(r, "filename")
	sqlStr := httpx.PostForm(r, "sql")
	if filename == "" {
		filename = "export"
	}

	if schema == "" && connId != "" {
		dc, connErr := conn.GetConnWithReason(connId, authorization)
		if connErr != nil {
			conn.WriteConnError(w, r, connErr)
			return
		}
		switch dc.DriverName() {
		case "mysql", "mariadb":
			dc.Get(&schema, "SELECT DATABASE()")
		case "oracle":
			dc.Get(&schema, "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL")
		case "sqlite":
			schema = "main"
		}
	}

	// 导出接口只允许只读查询：fail-closed 白名单判定（词级，剥离注释），
	// 防止 CTE 包裹写操作（WITH ... DELETE/UPDATE）或注释变体在导出链路被执行
	if !sqlguard.IsReadOnlyStatement(sqlStr) {
		response.WriteErr(w, 200, 500, "导出仅支持只读查询（SELECT/SHOW/DESCRIBE/EXPLAIN/WITH），不允许写操作")
		return
	}

	analysis := permission.AnalyzeSQL(sqlStr, schema)
	permResult := permission.CheckAnalysisPermission(analysis, connId, authorization)
	if !permResult.Allowed {
		response.WriteErr(w, 200, 500, permResult.Message)
		return
	}

	// 响应头由 queryAndWriteBySql 在数据就绪后写入，避免失败时污染 xlsx 流
	// 按 SQL 导出会落盘任意查询结果集：按真实终态记录（SQL 文本落库前统一脱敏）
	exportOp := audit.OpFromContext(r, "export", "exportXlsxBySql", "EXPORT", "medium")
	exportOp.ConnID = connId
	exportOp.SchemaName = schema
	exportOp.Detail = sqlStr
	if err := queryAndWriteBySql(w, r, sqlStr, schema, filename, connId, authorization); err != nil {
		exportOp.Status = "failed"
		exportOp.ErrorMsg = err.Error()
	}
	audit.GetAuditService().RecordOp(exportOp)
}

func queryAndWriteBySql(w http.ResponseWriter, r *http.Request, sqlStr string, schema string, tableName string, connId string, authorization string) error {
	log.Println("正在导出SQL: ", sqlStr)

	connCtx, connErr := conn.GetConnWithReason(connId, authorization)
	if connErr != nil {
		conn.WriteConnError(w, r, connErr)
		return connErr
	}
	queryCtx, queryCancel := withQueryContext(w, r, connId, httpx.PostForm(r, "requestId"))
	defer queryCancel()
	rows, err := connCtx.QueryxContext(queryCtx, sqlStr)
	if err != nil {
		log.Printf("查询失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		log.Printf("获取字段失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}

	cts, err := rows.ColumnTypes()
	if err != nil {
		log.Printf("获取字段类型失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}

	colTypeMap := map[string]string{}
	for _, ct := range cts {
		colTypeMap[ct.Name()] = ct.DatabaseTypeName()
	}

	excel := excelize.NewFile()
	defer func() {
		if err := excel.Close(); err != nil {
			log.Println(err)
		}
	}()

	streamWriter, err := excel.NewStreamWriter("Sheet1")
	if err != nil {
		log.Printf("创建流写入器失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}

	var columns2 = make([]any, len(columns))
	for idx := range columns {
		columns2[idx] = columns[idx]
	}
	if err := streamWriter.SetRow("A1", columns2); err != nil {
		log.Printf("写入表头失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}

	// 写入字段注释行（第二行）
	columnComment := make([]string, 0)
	if tableName != "" {
		columnMap := dbops.ColumnMapFiltered(tableName, schema, connId, authorization, connCtx)
		for _, col := range columns {
			columnComment = append(columnComment, columnMap[col])
		}
	}
	var columnCommentRow = make([]any, len(columnComment))
	for idx := range columnComment {
		columnCommentRow[idx] = columnComment[idx]
	}
	if len(columnCommentRow) > 0 {
		if err := streamWriter.SetRow("A2", columnCommentRow); err != nil {
			log.Printf("写入注释行失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return err
		}
	}

	values := make([]any, len(columns))
	scanArgs := make([]any, len(values))
	for i := range values {
		scanArgs[i] = &values[i]
	}

	driverName := connCtx.DriverName()
	count := 2
	for rows.Next() {
		err = rows.Scan(scanArgs...)
		if err != nil {
			log.Printf("扫描行失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return err
		}

		row := make([]any, len(columns))
		for i, col := range columns {
			colType := colTypeMap[col]
			row[i] = database.ConvertCol(&driverName, &colType, values[i], false)
		}
		count++
		cell, cellErr := excelize.CoordinatesToCellName(1, count)
		if cellErr != nil {
			log.Printf("计算单元格坐标失败: %v", cellErr)
			response.WriteErr(w, 200, 500, "操作失败")
			return cellErr
		}
		if err := streamWriter.SetRow(cell, row); err != nil {
			log.Printf("写入数据行失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return err
		}
	}

	if err = rows.Err(); err != nil {
		log.Printf("遍历行失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}
	if err := streamWriter.Flush(); err != nil {
		log.Printf("导出 excel 失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return err
	}

	current := time.Now().Format(time.DateOnly)
	w.Header().Set("content-type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("content-disposition", "attachment;filename="+tableName+"-"+current+".xlsx")
	if err := excel.Write(w); err != nil {
		log.Printf("写入excel响应失败: %v", err)
		return err
	}
	log.Println("导出完成")
	return nil
}
