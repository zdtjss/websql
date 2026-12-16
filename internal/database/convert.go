package database

import (
	"fmt"

	"websql/internal/dialect"

	"github.com/jmoiron/sqlx"
)

// QueryColType 查询表的列类型映射。
// 失败返回错误，且确保 stmt/rows 均被关闭，避免连接与游标泄漏。
func QueryColType(schema, table string, tx *sqlx.Tx) (map[string]string, error) {
	colTypeMap := make(map[string]string)
	querySQL, ok := dialect.Template(tx.DriverName(), "QueryColType")
	if !ok {
		return nil, fmt.Errorf("不支持的数据库类型: %s", tx.DriverName())
	}
	stmt, err := tx.Prepare(querySQL)
	if err != nil {
		return nil, fmt.Errorf("准备字段类型查询语句失败: %w", err)
	}
	defer stmt.Close()

	rs, err := stmt.Query(schema, table)
	if err != nil {
		return nil, fmt.Errorf("查询字段类型失败: %w", err)
	}
	defer rs.Close()

	var colName, colType string
	for rs.Next() {
		colType = ""
		if err := rs.Scan(&colName, &colType); err != nil {
			return colTypeMap, fmt.Errorf("扫描字段类型失败: %w", err)
		}
		colTypeMap[colName] = colType
	}
	if err := rs.Err(); err != nil {
		return colTypeMap, fmt.Errorf("读取字段类型失败: %w", err)
	}
	return colTypeMap, nil
}

// ConvertCol 按方言转换列值；未注册的方言安全降级为原值。
func ConvertCol(dbType, colType *string, val any, overSign bool) any {
	if dbType == nil || colType == nil {
		return val
	}
	fn, ok := dialect.ConvertColHandler[*dbType]
	if !ok || fn == nil {
		return val
	}
	return fn(colType, val, overSign)
}

// ParseVal 按方言解析输入值；未注册的方言安全降级为原值。
func ParseVal(dbType, colType *string, val string) any {
	if dbType == nil || colType == nil {
		return val
	}
	if fn, ok := dialect.ParseValHandler[*dbType]; ok && fn != nil {
		return fn(colType, val)
	}
	return val
}
