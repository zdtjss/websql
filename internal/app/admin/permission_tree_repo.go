package admin

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"websql/internal/pkg/dbaccess"

	"websql/internal/database"
	"websql/internal/dialect"
	"websql/internal/logger"
	"websql/internal/pkg/crypto"
	"websql/internal/pkg/dbtype"

	"github.com/jmoiron/sqlx"
)

type connCfgLocal struct {
	Id         string         `json:"id"`
	DbType     string         `json:"dbType" db:"db_type"`
	ParentId   dbtype.NullStr `json:"parentId" db:"parent_id"`
	ParentName *string        `json:"parentName" db:"parent_name"`
	Name       *string        `json:"name"`
	Pwd        *string        `json:"pwd"`
	User       *string        `json:"user"`
	Url        *string        `json:"url"`
	DbSchema   *string        `json:"dbSchema" db:"db_schema"`
	DbVersion  *string        `json:"dbVersion" db:"db_version"`
	Charset    *string        `json:"charset" db:"charset"`
	// SortNo 同目录显示顺序：select c.* 会带出 sort_no，缺字段会导致整表扫描失败
	SortNo int `json:"sortNo" db:"sort_no"`
}

type PermissionNode struct {
	Id       string            `json:"id"`
	Label    string            `json:"label"`
	Type     string            `json:"type"`
	Level    string            `json:"level"`
	ParentId string            `json:"parentId,omitempty"`
	Checked  bool              `json:"checked,omitempty"`
	Data     map[string]any    `json:"data,omitempty"`
	Children []*PermissionNode `json:"children"`
}

func getConnTree(roleId string) []*PermissionNode {
	type ConnWithDir struct {
		connCfgLocal
		ParentName *string `db:"parent_name"`
	}

	connList := []*ConnWithDir{}
	err := dbaccess.Get().Select(&connList, "select c.*, t.label as parent_name from t_conn c left join t_tree t on c.parent_id = t.id order by t.label, c.sort_no, c.name")
	logger.PrintErr(err)

	var roleConnIds map[string]bool
	if roleId != "" {
		roleConnIds = getRoleConnPermissions(roleId)
	}

	dirMap := make(map[string][]*ConnWithDir)
	var noParentConns []*ConnWithDir

	for _, c := range connList {
		if c.ParentName != nil && *c.ParentName != "" {
			if dirMap[*c.ParentName] == nil {
				dirMap[*c.ParentName] = make([]*ConnWithDir, 0)
			}
			dirMap[*c.ParentName] = append(dirMap[*c.ParentName], c)
		} else {
			noParentConns = append(noParentConns, c)
		}
	}

	nodes := make([]*PermissionNode, 0)

	for dirName, conns := range dirMap {
		dirNode := &PermissionNode{
			Id:       fmt.Sprintf("dir::%s", dirName),
			Label:    dirName,
			Type:     "dir",
			Level:    "dir",
			ParentId: "",
			Checked:  false,
			Data: map[string]any{
				"type": "dir",
			},
			Children: make([]*PermissionNode, 0),
		}

		for _, c := range conns {
			checked := false
			if roleId != "" {
				checked = roleConnIds[c.Id]
			}

			name := ""
			if c.Name != nil {
				name = *c.Name
			}

			dirNode.Children = append(dirNode.Children, &PermissionNode{
				Id:       c.Id,
				Label:    name,
				Type:     "conn",
				Level:    "conn",
				ParentId: dirNode.Id,
				Checked:  checked,
				Data: map[string]any{
					"connId":     c.Id,
					"parentName": c.ParentName,
				},
				Children: nil,
			})
		}

		nodes = append(nodes, dirNode)
	}

	for _, c := range noParentConns {
		checked := false
		if roleId != "" {
			checked = roleConnIds[c.Id]
		}

		name := ""
		if c.Name != nil {
			name = *c.Name
		}

		nodes = append(nodes, &PermissionNode{
			Id:       c.Id,
			Label:    name,
			Type:     "conn",
			Level:    "conn",
			ParentId: c.ParentId.String(),
			Checked:  checked,
			Data: map[string]any{
				"connId":     c.Id,
				"parentName": c.ParentName,
			},
			Children: nil,
		})
	}

	return nodes
}

func getRoleConnPermissions(roleId string) map[string]bool {
	connIds := make(map[string]bool)
	powerList := []*PowerDetail{}
	err := dbaccess.Get().Select(&powerList, "select conn_id from t_power where role_id = ? and power_level = 'conn'", roleId)
	logger.PrintErr(err)
	for _, power := range powerList {
		connIds[power.ConnId] = true
	}
	schemaPowers := []*PowerDetail{}
	err2 := dbaccess.Get().Select(&schemaPowers, "select conn_id from t_power where role_id = ? and power_level in ('schema','table','column')", roleId)
	logger.PrintErr(err2)
	for _, power := range schemaPowers {
		connIds[power.ConnId] = true
	}
	return connIds
}

func getSchemaTree(connId, authorization string, roleId string) []*PermissionNode {
	dc := getConnNoCheckInternal(connId)
	if dc == nil {
		return []*PermissionNode{}
	}

	var roleSchemaMap map[string]bool
	if roleId != "" {
		roleSchemaMap = getRoleSchemaPermissions(roleId, connId)
	}

	schemaName := ""
	row, err := dc.Query(dialect.SQL_DIALECT[dc.DriverName()]["listSchema"])
	if err != nil {
		logger.PrintErr(err)
		return []*PermissionNode{}
	}
	defer row.Close()

	nodes := make([]*PermissionNode, 0)
	for row.Next() {
		if err := row.Scan(&schemaName); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		checked := false
		if roleId != "" {
			checked = roleSchemaMap[schemaName]
		}

		nodes = append(nodes, &PermissionNode{
			Id:       connId + "::" + schemaName,
			Label:    schemaName,
			Type:     "schema",
			Level:    "schema",
			ParentId: connId,
			Checked:  checked,
			Data: map[string]any{
				"connId":     connId,
				"schema":     schemaName,
				"schemaName": schemaName,
			},
		})
	}

	return nodes
}

func getRoleSchemaPermissions(roleId, connId string) map[string]bool {
	schemas := make(map[string]bool)
	powerList := []*PowerDetail{}
	err := dbaccess.Get().Select(&powerList,
		"select schema_name from t_power where role_id = ? and conn_id = ? and power_level = 'schema'", roleId, connId)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.SchemaName != nil {
			schemas[*power.SchemaName] = true
		}
	}
	subPowers := []*PowerDetail{}
	err2 := dbaccess.Get().Select(&subPowers,
		"select schema_name from t_power where role_id = ? and conn_id = ? and power_level in ('table','column')", roleId, connId)
	logger.PrintErr(err2)
	for _, power := range subPowers {
		if power.SchemaName != nil {
			schemas[*power.SchemaName] = true
		}
	}
	return schemas
}

func getTableTree(connId, schema, authorization string, roleId string) []*PermissionNode {
	dc := getConnNoCheckInternal(connId)
	if dc == nil {
		return []*PermissionNode{}
	}

	schemaName := schema
	if strings.Contains(schema, "::") {
		parts := strings.Split(schema, "::")
		if len(parts) >= 2 {
			schemaName = parts[1]
		}
	}

	var roleTableMap map[string]bool
	if roleId != "" {
		roleTableMap = getRoleTablePermissions(roleId, connId, schemaName)
	}

	tableName, columnName := "", ""
	var columnComment sql.NullString

	row, err := dc.Query(dialect.SQL_DIALECT[dc.DriverName()]["listAllColumns"], schemaName)
	if err != nil {
		logger.PrintErr(err)
		return []*PermissionNode{}
	}
	defer row.Close()

	tableColumns := make([]map[string]string, 0)
	for row.Next() {
		if err := row.Scan(&tableName, &columnName, &columnComment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		commentStr := ""
		if columnComment.Valid {
			commentStr = columnComment.String
		}
		tableColumns = append(tableColumns, map[string]string{"tableName": tableName, "columnName": columnName, "columnComment": commentStr})
	}

	grouped := make(map[string][]map[string]string)
	for _, col := range tableColumns {
		tableName := col["tableName"]
		if grouped[tableName] == nil {
			grouped[tableName] = make([]map[string]string, 0)
		}
		grouped[tableName] = append(grouped[tableName], col)
	}

	tableType := ""
	var tableComment sql.NullString
	row, err = dc.Query(dialect.SQL_DIALECT[dc.DriverName()]["listTable"], schemaName)
	if err != nil {
		logger.PrintErr(err)
		return []*PermissionNode{}
	}
	defer row.Close()

	nodes := make([]*PermissionNode, 0)
	for row.Next() {
		if err := row.Scan(&tableName, &tableType, &tableComment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		commentStr := ""
		if tableComment.Valid {
			commentStr = tableComment.String
		}
		nodeType := "table"
		if dc.DriverName() == "mysql" || dc.DriverName() == "mariadb" {
			switch tableType {
			case "VIEW":
				nodeType = "view"
			case "BASE TABLE":
				nodeType = "table"
			}
		} else if dc.DriverName() == "oracle" {
			nodeType = strings.ToLower(tableType)
		}

		checked := false
		if roleId != "" {
			checked = roleTableMap["__all__"] || roleTableMap[tableName]
		}

		nodes = append(nodes, &PermissionNode{
			Id:       connId + "::" + schemaName + "::" + tableName,
			Label:    tableName,
			Type:     nodeType,
			Level:    "table",
			ParentId: connId + "::" + schemaName,
			Checked:  checked,
			Data: map[string]any{
				"connId":     connId,
				"schema":     schemaName,
				"schemaName": schemaName,
				"table":      tableName,
				"tableName":  tableName,
				"comment":    commentStr,
			},
		})
	}

	return nodes
}

func getRoleTablePermissions(roleId, connId, schemaName string) map[string]bool {
	tables := make(map[string]bool)

	// 向下传播：conn级权限意味着该连接下所有schema的所有表均可访问
	var connCount int
	err := dbaccess.Get().Get(&connCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND power_level = 'conn'", roleId, connId)
	logger.PrintErr(err)
	if connCount > 0 {
		tables["__all__"] = true
		return tables
	}

	// 向下传播：schema级权限意味着该schema下所有表均可访问
	var schemaCount int
	err = dbaccess.Get().Get(&schemaCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND schema_name = ? AND power_level = 'schema'",
		roleId, connId, schemaName)
	logger.PrintErr(err)
	if schemaCount > 0 {
		tables["__all__"] = true
		return tables
	}

	// table级权限：仅标记有权限的表
	powerList := []*PowerDetail{}
	err = dbaccess.Get().Select(&powerList,
		"select table_name from t_power where role_id = ? and conn_id = ? and schema_name = ? and power_level = 'table'", roleId, connId, schemaName)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.TableName != nil {
			tables[*power.TableName] = true
		}
	}

	// column级权限也意味着对应表可访问（向上推断表可见性）
	subPowers := []*PowerDetail{}
	err2 := dbaccess.Get().Select(&subPowers,
		"select table_name from t_power where role_id = ? and conn_id = ? and schema_name = ? and power_level = 'column'", roleId, connId, schemaName)
	logger.PrintErr(err2)
	for _, power := range subPowers {
		if power.TableName != nil {
			tables[*power.TableName] = true
		}
	}
	return tables
}

func getColumnTree(connId, schema, table, authorization string, roleId string) []*PermissionNode {
	dc := getConnNoCheckInternal(connId)
	if dc == nil {
		return []*PermissionNode{}
	}

	schemaName := schema
	if strings.Contains(schema, "::") {
		parts := strings.Split(schema, "::")
		if len(parts) >= 2 {
			schemaName = parts[1]
		}
	}

	tableName := table
	if strings.Contains(table, "::") {
		parts := strings.Split(table, "::")
		if len(parts) >= 3 {
			tableName = parts[2]
		}
	}

	var roleColumnMap map[string]map[string]bool
	if roleId != "" {
		roleColumnMap = getRoleColumnPermissions(roleId, connId, schemaName, tableName)
	}

	var columnName, columnType string
	var columnComment sql.NullString
	row, err := dc.Query(dialect.SQL_DIALECT[dc.DriverName()]["listColumns"], tableName)
	if err != nil {
		logger.PrintErr(err)
		return []*PermissionNode{}
	}
	defer row.Close()

	nodes := make([]*PermissionNode, 0)
	for row.Next() {
		if err := row.Scan(&columnName, &columnType, &columnComment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		commentStr := ""
		if columnComment.Valid {
			commentStr = columnComment.String
		}
		checked := false
		if roleId != "" && roleColumnMap != nil {
			checked = roleColumnMap[tableName]["__all__"] || roleColumnMap[tableName][columnName]
		}

		nodes = append(nodes, &PermissionNode{
			Id:       connId + "::" + schemaName + "::" + tableName + "::" + columnName,
			Label:    columnName,
			Type:     "column",
			Level:    "column",
			ParentId: connId + "::" + schemaName + "::" + tableName,
			Checked:  checked,
			Data: map[string]any{
				"connId":     connId,
				"schema":     schemaName,
				"schemaName": schemaName,
				"table":      tableName,
				"tableName":  tableName,
				"column":     columnName,
				"columnName": columnName,
				"columnType": columnType,
				"comment":    commentStr,
			},
		})
	}

	return nodes
}

func getRoleColumnPermissions(roleId, connId, schemaName, tableName string) map[string]map[string]bool {
	columns := make(map[string]map[string]bool)
	columns[tableName] = make(map[string]bool)

	// 向下传播：conn级或schema级权限意味着该表所有列均可访问
	var parentCount int
	err := dbaccess.Get().Get(&parentCount,
		`SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND power_level IN ('conn', 'schema')
			AND (power_level = 'conn' OR schema_name = ?)`, roleId, connId, schemaName)
	logger.PrintErr(err)
	if parentCount > 0 {
		columns[tableName]["__all__"] = true
		return columns
	}

	// 向下传播：table级权限意味着该表所有列均可访问
	var tableCount int
	err = dbaccess.Get().Get(&tableCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND schema_name = ? AND table_name = ? AND power_level = 'table'",
		roleId, connId, schemaName, tableName)
	logger.PrintErr(err)
	if tableCount > 0 {
		columns[tableName]["__all__"] = true
		return columns
	}

	// column级权限：仅标记有权限的列
	powerList := []*PowerDetail{}
	err = dbaccess.Get().Select(&powerList, "select column_name from t_power where role_id = ? and conn_id = ? and schema_name = ? and table_name = ? and power_level = 'column'", roleId, connId, schemaName, tableName)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.ColumnName != nil {
			columns[tableName][*power.ColumnName] = true
		}
	}
	return columns
}

func getConnNoCheckInternal(connId string) *sqlx.DB {
	if connId == "" {
		return nil
	}

	cfgList := []connCfgLocal{}
	err := dbaccess.Get().Select(&cfgList, "select * from t_conn where id = ?", connId)
	if err != nil || len(cfgList) == 0 {
		logger.PrintErr(err)
		return nil
	}

	pwd := ""
	if cfgList[0].Pwd != nil {
		decoded, decErr := crypto.AESDecode(*cfgList[0].Pwd)
		if decErr != nil {
			logger.Errorf("连接密码解密失败: connId=%s, err=%v", connId, decErr)
		} else {
			pwd = decoded
		}
	}

	name := ""
	if cfgList[0].Name != nil {
		name = *cfgList[0].Name
	}
	user := ""
	if cfgList[0].User != nil {
		user = *cfgList[0].User
	}
	url := ""
	if cfgList[0].Url != nil {
		url = *cfgList[0].Url
	}

	db, err := database.GetConn(&database.DBParam{
		Id: cfgList[0].Id, Name: name, DbType: cfgList[0].DbType,
		User: user, Pwd: pwd, Url: url,
	})
	if err != nil {
		logger.Errorf("数据库连接创建失败: %s: %v", connId, err)
		return nil
	}
	return db
}
