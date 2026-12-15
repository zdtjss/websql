package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/dialect"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/crypto"
	"websql/internal/pkg/dbtype"
	"websql/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
)

type connCfgLocal struct {
	Id         string  `json:"id"`
	DbType     string  `json:"dbType" db:"db_type"`
	ParentId   dbtype.NullStr `json:"parentId" db:"parent_id"`
	ParentName *string `json:"parentName" db:"parent_name"`
	Name       *string `json:"name"`
	Pwd        *string `json:"pwd"`
	User       *string `json:"user"`
	Url        *string `json:"url"`
	DbSchema   *string `json:"dbSchema" db:"db_schema"`
	DbVersion  *string `json:"dbVersion" db:"db_version"`
	Charset    *string `json:"charset" db:"charset"`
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

// ShowBackupData 查看某条执行历史的备份数据。
//
// 不再要求管理员：管理员可看任意记录，普通用户仅能看自己产生的记录；
// 两种身份都还要保留该记录所属连接的数据权限（授权被收回后不可再回看旧快照）。
func ShowBackupData(c *gin.Context) {
	user := GetUser(appctx.Ctx.GetAuthorization(c))
	if user == nil || user.Id == "" {
		response.WriteAuthErr(c, "登录已过期，请重新登录")
		return
	}

	backupId := c.Query("backupId")
	if backupId == "" {
		response.WriteErr(c, 200, 400, "缺少 backupId")
		return
	}

	query := "select conn_id, data from t_history where id = ?"
	args := []any{backupId}
	if !isUserAdmin(user.Id) {
		query += " and user = ?"
		args = append(args, user.LoginName)
	}

	var connId string
	var raw []byte
	err := getDB().QueryRowx(query, args...).Scan(&connId, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		// 统一的 403 提示：不区分“记录不存在”和“属他人记录”，避免探测他人历史。
		response.WriteErr(c, 200, 403, "备份记录不存在或无权查看")
		return
	}
	if err != nil {
		logger.PrintErr(err)
		response.WriteErr(c, 200, 500, "查询失败")
		return
	}
	if !CheckConnAccessByUserId(user.Id, connId) {
		response.WriteErr(c, 200, 403, "无权访问该连接")
		return
	}

	// 驱动返回的是字节，直接以 any 返回会被编码成 base64；这里原样透出 JSON。
	var backupData any
	if len(raw) > 0 && json.Valid(raw) {
		backupData = json.RawMessage(raw)
	}
	response.WriteOK(c, backupData)
}

// ListBackupData 分页查询所选连接下的 SQL 执行历史。
//
// 管理员可看该连接下全部用户的记录；普通用户只看自己的记录，
// 且必须仍拥有该连接的数据权限，避免授权被收回后仍能通过历史读取语句。
func ListBackupData(c *gin.Context) {
	user := GetUser(appctx.Ctx.GetAuthorization(c))
	if user == nil || user.Id == "" {
		response.WriteAuthErr(c, "登录已过期，请重新登录")
		return
	}
	connId := appctx.Ctx.GetConnID(c)
	if connId == "" {
		response.WriteOK(c, map[string]any{"data": []map[string]any{}, "total": 0})
		return
	}
	if !CheckConnAccessByUserId(user.Id, connId) {
		response.WriteErr(c, 200, 403, "无权访问该连接")
		return
	}
	admin := isUserAdmin(user.Id)

	var (
		countSQL  string
		querySQL  string
		countArgs []any
		queryArgs []any
	)

	baseWhere := "WHERE conn_id = ?"
	baseCountSQL := "SELECT COUNT(*) FROM t_history a " + baseWhere
	baseQuerySQL := "SELECT a.id, a.exec_sql, a.exec_time, a.operation_type FROM t_history a " + baseWhere +
		" ORDER BY a.exec_time DESC LIMIT ?, ?"

	if !admin {
		countSQL = "SELECT COUNT(*) FROM t_history a WHERE a.user = ? AND conn_id = ?"
		querySQL = "SELECT a.id, a.exec_sql, a.exec_time, a.operation_type FROM t_history a WHERE a.user = ? AND conn_id = ? ORDER BY exec_time DESC LIMIT ?,?"
		countArgs = []any{user.LoginName, connId}
	} else {
		countSQL = baseCountSQL
		querySQL = baseQuerySQL
		countArgs = []any{connId}
	}

	stmt, err := getDB().Preparex(countSQL)
	logger.PrintErr(err)
	defer stmt.Close()

	var total int
	err = stmt.QueryRow(countArgs...).Scan(&total)
	logger.PrintErr(err)

	if total == 0 {
		response.WriteOK(c, map[string]any{"data": []map[string]any{}, "total": 0})
		return
	}

	current, _ := strconv.Atoi(c.DefaultQuery("current", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "12"))
	if current < 1 {
		current = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 12
	}
	offset := (current - 1) * pageSize

	if !admin {
		queryArgs = []any{user.LoginName, connId, offset, pageSize}
	} else {
		queryArgs = []any{connId, offset, pageSize}
	}

	stmt2, err := getDB().Preparex(querySQL)
	logger.PrintErr(err)
	defer stmt2.Close()

	rows, err := stmt2.Queryx(queryArgs...)
	logger.PrintErr(err)
	defer rows.Close()

	data, err := database.GetResultRows(getDB().DriverName(), rows)
	if err != nil {
		logger.PrintErrf("查询操作日志失败", err)
		response.WriteErr(c, 200, 500, err.Error())
		return
	}
	response.WriteOK(c, map[string]any{"data": data, "total": total})
}

func GetPermissionTree(c *gin.Context) {
	if !config.IsLocalMode() {
		authorization := appctx.Ctx.GetAuthorization(c)
		user := GetUser(authorization)
		if user == nil || !isUserAdmin(user.Id) {
			logger.PrintErr(errors.New("无权访问"))
			response.WriteErr(c, 403, 403, "无权访问")
			return
		}
	}

	connId := appctx.Ctx.GetConnID(c)
	schemaName := c.Query("schema")
	tableName := c.Query("table")
	level := c.Query("level")
	roleId := c.Query("roleId")
	authorization := appctx.Ctx.GetAuthorization(c)

	if level == "" {
		level = "conn"
	}

	data := []*PermissionNode{}

	switch level {
	case "conn":
		data = getConnTree(roleId)
	case "schema":
		if connId == "" {
			response.WriteOK(c, data)
			return
		}
		data = getSchemaTree(connId, authorization, roleId)
	case "table":
		if connId == "" || schemaName == "" {
			response.WriteOK(c, data)
			return
		}
		data = getTableTree(connId, schemaName, authorization, roleId)
	case "column":
		if connId == "" || schemaName == "" || tableName == "" {
			response.WriteOK(c, data)
			return
		}
		data = getColumnTree(connId, schemaName, tableName, authorization, roleId)
	}

	if data == nil {
		data = []*PermissionNode{}
	}

	response.WriteOK(c, data)
}

func getConnTree(roleId string) []*PermissionNode {
	type ConnWithDir struct {
		connCfgLocal
		ParentName *string `db:"parent_name"`
	}

	connList := []*ConnWithDir{}
	err := getDB().Select(&connList, "select c.*, t.label as parent_name from t_conn c left join t_tree t on c.parent_id = t.id order by t.label, c.sort_no, c.name")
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
	err := getDB().Select(&powerList, "select conn_id from t_power where role_id = ? and power_level = 'conn'", roleId)
	logger.PrintErr(err)
	for _, power := range powerList {
		connIds[power.ConnId] = true
	}
	schemaPowers := []*PowerDetail{}
	err2 := getDB().Select(&schemaPowers, "select conn_id from t_power where role_id = ? and power_level in ('schema','table','column')", roleId)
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
	err := getDB().Select(&powerList,
		"select schema_name from t_power where role_id = ? and conn_id = ? and power_level = 'schema'", roleId, connId)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.SchemaName != nil {
			schemas[*power.SchemaName] = true
		}
	}
	subPowers := []*PowerDetail{}
	err2 := getDB().Select(&subPowers,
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
	err := getDB().Get(&connCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND power_level = 'conn'", roleId, connId)
	logger.PrintErr(err)
	if connCount > 0 {
		tables["__all__"] = true
		return tables
	}

	// 向下传播：schema级权限意味着该schema下所有表均可访问
	var schemaCount int
	err = getDB().Get(&schemaCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND schema_name = ? AND power_level = 'schema'",
		roleId, connId, schemaName)
	logger.PrintErr(err)
	if schemaCount > 0 {
		tables["__all__"] = true
		return tables
	}

	// table级权限：仅标记有权限的表
	powerList := []*PowerDetail{}
	err = getDB().Select(&powerList,
		"select table_name from t_power where role_id = ? and conn_id = ? and schema_name = ? and power_level = 'table'", roleId, connId, schemaName)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.TableName != nil {
			tables[*power.TableName] = true
		}
	}

	// column级权限也意味着对应表可访问（向上推断表可见性）
	subPowers := []*PowerDetail{}
	err2 := getDB().Select(&subPowers,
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
	err := getDB().Get(&parentCount,
		`SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND power_level IN ('conn', 'schema')
			AND (power_level = 'conn' OR schema_name = ?)`, roleId, connId, schemaName)
	logger.PrintErr(err)
	if parentCount > 0 {
		columns[tableName]["__all__"] = true
		return columns
	}

	// 向下传播：table级权限意味着该表所有列均可访问
	var tableCount int
	err = getDB().Get(&tableCount,
		"SELECT COUNT(*) FROM t_power WHERE role_id = ? AND conn_id = ? AND schema_name = ? AND table_name = ? AND power_level = 'table'",
		roleId, connId, schemaName, tableName)
	logger.PrintErr(err)
	if tableCount > 0 {
		columns[tableName]["__all__"] = true
		return columns
	}

	// column级权限：仅标记有权限的列
	powerList := []*PowerDetail{}
	err = getDB().Select(&powerList, "select column_name from t_power where role_id = ? and conn_id = ? and schema_name = ? and table_name = ? and power_level = 'column'", roleId, connId, schemaName, tableName)
	logger.PrintErr(err)
	for _, power := range powerList {
		if power.ColumnName != nil {
			columns[tableName][*power.ColumnName] = true
		}
	}
	return columns
}

func UserPermissions(c *gin.Context) {
	authorization := appctx.Ctx.GetAuthorization(c)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(c, []string{})
		return
	}

	powerList := findUserPowerDetails(user.Id)

	permissionKeys := make([]string, 0)
	for _, power := range powerList {
		key := power.ConnId
		if power.SchemaName != nil && *power.SchemaName != "" {
			key += "::" + *power.SchemaName
		}
		if power.TableName != nil && *power.TableName != "" {
			key += "::" + *power.TableName
		}
		if power.ColumnName != nil && *power.ColumnName != "" {
			key += "::" + *power.ColumnName
		}
		permissionKeys = append(permissionKeys, key)
	}

	response.WriteOK(c, permissionKeys)
}

func CanUseClassicView(c *gin.Context) {
	// 本地/桌面模式直接允许
	if config.IsLocalMode() {
		response.WriteOK(c, gin.H{"allowed": true})
		return
	}

	authorization := appctx.Ctx.GetAuthorization(c)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(c, gin.H{"allowed": false})
		return
	}

	allowed := false
	roles := []*Role{}
	err := getDB().Select(&roles,
		"select r.id, r.view_classic from t_role r inner join t_user_role ur on r.id = ur.role_id where ur.user_id = ?", user.Id)
	if err != nil {
		logger.PrintErr(err)
		response.WriteOK(c, gin.H{"allowed": false})
		return
	}
	for _, role := range roles {
		if role.ViewClassic > 0 {
			allowed = true
			break
		}
	}
	response.WriteOK(c, gin.H{"allowed": allowed})
}

func CanModifyData(c *gin.Context) {
	// 本地/桌面模式直接允许
	if config.IsLocalMode() {
		response.WriteOK(c, gin.H{"allowed": true})
		return
	}

	authorization := appctx.Ctx.GetAuthorization(c)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(c, gin.H{"allowed": false})
		return
	}

	allowed := false
	roles := []*Role{}
	err := getDB().Select(&roles,
		"select r.id, r.name, r.allow_modify from t_role r inner join t_user_role ur on r.id = ur.role_id where ur.user_id = ?", user.Id)
	if err != nil {
		logger.PrintErr(err)
		response.WriteOK(c, gin.H{"allowed": false})
		return
	}
	for _, role := range roles {
		if role.AllowModify > 0 {
			allowed = true
			break
		}
	}
	response.WriteOK(c, gin.H{"allowed": allowed})
}

func getConnNoCheckInternal(connId string) *sqlx.DB {
	if connId == "" {
		return nil
	}

	cfgList := []connCfgLocal{}
	err := getDB().Select(&cfgList, "select * from t_conn where id = ?", connId)
	if err != nil || len(cfgList) == 0 {
		logger.PrintErr(err)
		return nil
	}

	pwd := ""
	if cfgList[0].Pwd != nil {
		decoded, decErr := crypto.AESDecode(*cfgList[0].Pwd)
		if decErr != nil {
			logger.PrintErrf("连接密码解密失败: %s", decErr, connId)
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

	return database.GetConn(&database.DBParam{
		Id: cfgList[0].Id, Name: name, DbType: cfgList[0].DbType,
		User: user, Pwd: pwd, Url: url,
	})
}
