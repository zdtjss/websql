package sqleditor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"websql/internal/app/conn"
	"websql/internal/app/permission"
	"websql/internal/audit"
	"websql/internal/dialect"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/apperror"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/pkg/sqlguard"
)

// 文本格式导出（CSV / JSON / SQL）。
//
// 背景（计划 2.4）：原先 CSV/JSON/SQL 由前端一次拉取最多 10 万行（maxLine=100000）
// 再在浏览器里拼文件，大结果集会同时压垮内存与带宽。
// 这里改为服务端边读边写：逐行从数据库读、逐行写 ResponseWriter，
// 进程内存只保留一行数据。
//
// 安全：与 /exportXlsxBySql 一致——只读语句白名单 + 表/列权限校验 + 审计。

const exportTextFlushEvery = 200

// ExportText POST /api/exportText
func ExportText(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	sqlStr := strings.TrimSpace(httpx.PostForm(r, "sql"))
	format := strings.ToLower(strings.TrimSpace(httpx.PostForm(r, "format")))
	filename := strings.TrimSpace(httpx.PostForm(r, "filename"))
	if filename == "" {
		filename = "export"
	}
	if sqlStr == "" {
		response.WriteErr(w, 200, 400, "SQL 语句不能为空")
		return
	}
	switch format {
	case "csv", "json", "sql":
	default:
		response.WriteErr(w, 200, 400, "不支持的导出格式: "+format)
		return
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

	// 只读白名单：fail-closed，防止导出链路被用来执行写操作
	if !sqlguard.IsReadOnlyStatement(sqlStr) {
		response.WriteErr(w, 200, 500, "导出仅支持只读查询（SELECT/SHOW/DESCRIBE/EXPLAIN/WITH）")
		return
	}
	analysis := permission.AnalyzeSQL(sqlStr, schema)
	if permResult := permission.CheckAnalysisPermission(analysis, connId, authorization); !permResult.Allowed {
		response.WriteErr(w, 200, 500, permResult.Message)
		return
	}

	start := time.Now()
	written, exportErr := streamExport(w, r, connId, authorization, schema, sqlStr, format, filename)

	exportOp := audit.OpFromContext(r, "export", "exportText", "SELECT", "medium")
	exportOp.ConnID = connId
	exportOp.SchemaName = schema
	exportOp.Detail = fmt.Sprintf("format=%s, rows=%d, cost=%dms", format, written, time.Since(start).Milliseconds())
	if exportErr != nil {
		exportOp.Status = "failed"
		exportOp.ErrorMsg = exportErr.Error()
	}
	audit.GetAuditService().RecordOp(exportOp)

	if exportErr != nil {
		log.Printf("[ExportText] 导出失败 - connId=%s, format=%s, err=%v", connId, format, exportErr)
	}
}

// streamExport 逐行读取并直接写响应；返回成功写出的行数。
func streamExport(w http.ResponseWriter, r *http.Request, connId, authorization, schema, sqlStr, format, filename string) (int, error) {
	db, connErr := conn.GetConnWithReason(connId, authorization)
	if connErr != nil {
		conn.WriteConnError(w, r, connErr)
		return 0, connErr
	}

	queryCtx, queryCancel := withQueryContext(w, r, connId, httpx.PostForm(r, "requestId"))
	defer queryCancel()
	rows, err := db.QueryxContext(queryCtx, sqlStr)
	if err != nil {
		response.WriteAppErr(w, apperror.FromDatabase(err))
		return 0, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		response.WriteErr(w, 200, 500, "读取列信息失败")
		return 0, err
	}
	cts, err := rows.ColumnTypes()
	if err != nil {
		response.WriteErr(w, 200, 500, "读取列类型失败")
		return 0, err
	}
	colTypes := make([]string, len(cts))
	for i, ct := range cts {
		colTypes[i] = ct.DatabaseTypeName()
	}

	contentType, ext := exportContentType(format)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"."+ext+"\"")
	w.WriteHeader(http.StatusOK)

	bw := bufio.NewWriterSize(w, 64*1024)
	writer := io.Writer(bw)
	// CSV 表头
	if format == "csv" {
		header := make([]any, len(columns))
		for i, name := range columns {
			header[i] = name
		}
		if _, err := io.WriteString(writer, csvLine(header)+"\n"); err != nil {
			return 0, err
		}
	}
	if format == "json" {
		if _, err := io.WriteString(writer, "[\n"); err != nil {
			return 0, err
		}
	}
	if format == "sql" {
		// 表名不可靠（查询可能是 JOIN/子查询），用导出文件名做占位表名
		if _, err := io.WriteString(writer, sqlCommentHeader(columns, filename)+"\n"); err != nil {
			return 0, err
		}
	}

	driverName := db.DriverName()
	values := make([]any, len(columns))
	scanArgs := make([]any, len(values))
	for i := range values {
		scanArgs[i] = &values[i]
	}
	converted := make([]any, len(values))

	count := 0
	for rows.Next() {
		if err := rows.Scan(scanArgs...); err != nil {
			return count, err
		}
		for i := range values {
			colType := colTypes[i]
			converted[i] = dialect.ConvertValue(driverName, &colType, values[i], false)
		}
		switch format {
		case "csv":
			if _, err := io.WriteString(writer, csvLine(converted)+"\n"); err != nil {
				return count, err
			}
		case "json":
			obj := make(map[string]any, len(columns))
			for i, name := range columns {
				obj[name] = converted[i]
			}
			payload, marshalErr := json.Marshal(obj)
			if marshalErr != nil {
				return count, marshalErr
			}
			if count > 0 {
				if _, err := io.WriteString(writer, ",\n"); err != nil {
					return count, err
				}
			}
			if _, err := writer.Write(payload); err != nil {
				return count, err
			}
			if _, err := io.WriteString(writer, "\n"); err != nil {
				return count, err
			}
		case "sql":
			if _, err := io.WriteString(writer, sqlInsertLine(filename, columns, converted, driverName)+"\n"); err != nil {
				return count, err
			}
		}
		count++
		// 分批 flush，避免大结果集在缓冲里堆积
		if count%exportTextFlushEvery == 0 {
			if err := bw.Flush(); err != nil {
				return count, err
			}
			_ = httpx.Flush(w)
		}
	}
	if err := rows.Err(); err != nil {
		_ = bw.Flush()
		return count, err
	}

	if format == "json" {
		if _, err := io.WriteString(writer, "\n]\n"); err != nil {
			_ = bw.Flush()
			return count, err
		}
	}
	if err := bw.Flush(); err != nil {
		return count, err
	}
	_ = httpx.Flush(w)
	return count, nil
}

func exportContentType(format string) (contentType, ext string) {
	switch format {
	case "csv":
		return "text/csv; charset=utf-8", "csv"
	case "json":
		return "application/json; charset=utf-8", "json"
	default:
		return "text/plain; charset=utf-8", "sql"
	}
}

// csvLine 生成一行 CSV（按 RFC4180 需要时加引号）。
func csvLine(values []any) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = csvEscape(cellText(v))
	}
	return strings.Join(parts, ",")
}

func csvEscape(s string) string {
	if strings.ContainsAny(s, ",\"\r\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// cellText 把单元格转成文本，NULL 输出空串。
func cellText(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case []byte:
		return string(t)
	case string:
		return t
	case time.Time:
		return t.Format(time.DateTime)
	default:
		return fmt.Sprint(v)
	}
}

func sqlCommentHeader(columns []string, table string) string {
	return "-- 导出结果集: " + table + "\n-- 列: " + strings.Join(columns, ", ")
}

// sqlInsertLine 生成单行 INSERT（值按方言转义）。
func sqlInsertLine(table string, columns []string, values []any, dbType string) string {
	quotedTable := quoteExportIdent(table, dbType)
	quotedCols := make([]string, len(columns))
	for i, c := range columns {
		quotedCols[i] = quoteExportIdent(c, dbType)
	}
	lits := make([]string, len(values))
	for i, v := range values {
		lits[i] = exportLiteral(v, dbType)
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);",
		quotedTable, strings.Join(quotedCols, ", "), strings.Join(lits, ", "))
}

// quoteExportIdent 导出用标识符引用：Oracle 双引号，其余反引号。
func quoteExportIdent(name, dbType string) string {
	if dbType == "oracle" {
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// exportLiteral 生成 SQL 字面量：NULL / 数字 / 布尔原样，字符串转义。
func exportLiteral(v any, dbType string) string {
	if v == nil {
		return "NULL"
	}
	switch t := v.(type) {
	case bool:
		if t {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(t)
	case int8:
		return strconv.FormatInt(int64(t), 10)
	case int16:
		return strconv.FormatInt(int64(t), 10)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint:
		return strconv.FormatUint(uint64(t), 10)
	case uint8:
		return strconv.FormatUint(uint64(t), 10)
	case uint16:
		return strconv.FormatUint(uint64(t), 10)
	case uint32:
		return strconv.FormatUint(uint64(t), 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case time.Time:
		return "'" + t.Format(time.DateTime) + "'"
	}
	raw := cellText(v)
	escaped := strings.ReplaceAll(raw, "'", "''")
	if dbType == "mysql" || dbType == "mariadb" || dbType == "" {
		escaped = strings.ReplaceAll(escaped, `\`, `\\`)
	}
	return "'" + escaped + "'"
}
