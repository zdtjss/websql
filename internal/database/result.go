package database

import (
	"fmt"
	"reflect"

	"websql/internal/dialect"
	"websql/internal/logger"

	"slices"

	"github.com/jmoiron/sqlx"
)

func dereferenceValue(v any) any {
	if v == nil {
		return v
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		return rv.Elem().Interface()
	}
	return v
}

// scanResultRows 统一的行扫描逻辑：
//   - limit > 0 时最多读取 limit 行，发现还有额外行时 truncated=true；
//   - 复用 values/scanArgs 切片，避免每行重复分配；
//   - 循环结束后检查 rows.Err()，驱动/连接错误不会静默丢失。
func scanResultRows(dbtype string, rows *sqlx.Rows, limit int, overSign bool) ([]map[string]any, bool, error) {
	cts, err := rows.ColumnTypes()
	if err != nil {
		logger.Errorf("获取字段类型失败: %v", err)
		return nil, false, fmt.Errorf("获取字段类型失败: %w", err)
	}

	columns, err := rows.Columns()
	if err != nil {
		logger.Errorf("获取字段名失败: %v", err)
		return nil, false, fmt.Errorf("获取字段名失败: %w", err)
	}

	count := len(columns)
	colTypes := make([]string, count)
	for i := 0; i < count && i < len(cts); i++ {
		colTypes[i] = cts[i].DatabaseTypeName()
	}

	dataMaps := make([]map[string]any, 0, 256)
	values := make([]any, count)
	valuesPoints := make([]any, count)
	for i := range count {
		valuesPoints[i] = &values[i]
	}
	truncated := false

	for rows.Next() {
		if limit > 0 && len(dataMaps) >= limit {
			truncated = true
			break
		}
		if err := rows.Scan(valuesPoints...); err != nil {
			logger.Errorf("数据行扫描失败: %v", err)
			return dataMaps, truncated, fmt.Errorf("数据行扫描失败: %w", err)
		}

		row := make(map[string]any, count)
		for i := 0; i < count; i++ {
			key := columns[i]
			colType := colTypes[i]
			actualVal := dereferenceValue(values[i])
			// 统一走 dialect 注册表：方言未注册时安全降级，不会因 nil 函数 panic
			row[key] = dialect.ConvertValue(dbtype, &colType, actualVal, overSign)
		}
		dataMaps = append(dataMaps, row)
	}
	if err := rows.Err(); err != nil {
		logger.Errorf("读取结果行失败: %v", err)
		return dataMaps, truncated, fmt.Errorf("读取结果行失败: %w", err)
	}
	return dataMaps, truncated, nil
}

func GetResultRows(dbtype string, rows *sqlx.Rows) ([]map[string]any, error) {
	data, _, err := scanResultRows(dbtype, rows, 0, true)
	return data, err
}

// GetResultRowsForExport 读取全部结果行并转换为 map 列表。
// limit > 0 时最多读取 limit 行（用于导出场景的行数上限保护，防止大表导出打爆内存）。
func GetResultRowsForExport(dbtype string, rows *sqlx.Rows, limit int) ([]map[string]any, error) {
	data, _, err := scanResultRows(dbtype, rows, limit, false)
	return data, err
}

// GetResultRowsLimited 读取最多 limit 行，并返回是否存在更多行。
// 用于查询工具的服务端安全上限：即使 SQL 自带 LIMIT，也最多读取 limit+1 行，
// 避免把超大结果集整体读入内存。
func GetResultRowsLimited(dbtype string, rows *sqlx.Rows, limit int) ([]map[string]any, bool, error) {
	return scanResultRows(dbtype, rows, limit, true)
}

func KeyIdx(keys, columns []string) []int {
	keyIdx := make([]int, 0)
	for i := range columns {
		if slices.Contains(keys, columns[i]) {
			keyIdx = append(keyIdx, i)
		}
	}
	return keyIdx
}
