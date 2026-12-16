package permission

import (
	"bytes"
	"database/sql"
	"log"
	"strings"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/config"
	"websql/internal/dialect"
)

// isLocalMode 本地/桌面模式判定，与 middleware 保持一致：
// IsDesktop 为权威判据，即使 IsRemote 误为 true 也走本地免权限。
func isLocalMode() bool {
	return config.IsLocalMode()
}

// noneParentCond 顶级连接判定：无父级，或父级目录已不存在（目录未落库/被删除后的历史脏数据）。
// 只按 parent_id 为空判定会让这些连接永久从经典视图消失，
// 而连接管理页与角色权限树（left join t_tree）仍把它们展示在「未指定」下。
const noneParentCond = " where (parent_id = '' or parent_id is null or parent_id not in (select id from t_tree))"

func FilterConnsWithPermission(parentId string, userPower *admin.UserPower) []*conn.Tree {
	// 本地/桌面模式：跳过权限过滤，返回所有连接
	if isLocalMode() {
		return filterConnsAll(parentId)
	}

	if userPower == nil || len(userPower.Power) == 0 {
		return []*conn.Tree{}
	}

	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select * from t_conn")
	if strings.EqualFold(parentId, "noneParent") {
		sql.WriteString(noneParentCond)
	} else if parentId != "" {
		param = append(param, parentId)
		sql.WriteString(" where parent_id = ?")
	}
	appendPmsnStrict(&sql, "id", &param, userPower)
	// 与连接管理页一致的拖动排序结果
	sql.WriteString(" order by sort_no, id")
	cfgList := []conn.ConnCfg{}
	err := dbaccess.Get().Select(&cfgList, sql.String(), param...)
	if err != nil {
		log.Printf("[FilterConnsWithPermission] 查询连接列表失败: %v", err)
		return nil
	}

	tree := make([]*conn.Tree, 0, len(cfgList))
	for _, cfg := range cfgList {
		label := ""
		if cfg.Name != nil {
			label = *cfg.Name
		}
		tree = append(tree, &conn.Tree{Label: label, Id: cfg.Id, Type: conn.TREE_NODE_TYPE_CONN, Data: map[string]any{"dbType": cfg.DbType}})
	}
	return tree
}

// filterConnsAll 无权限过滤，直接按 parentId 查询所有连接（本地/桌面模式使用）
func filterConnsAll(parentId string) []*conn.Tree {
	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select * from t_conn")
	if strings.EqualFold(parentId, "noneParent") {
		sql.WriteString(noneParentCond)
	} else if parentId != "" {
		param = append(param, parentId)
		sql.WriteString(" where parent_id = ?")
	}
	sql.WriteString(" order by sort_no, id")
	cfgList := []conn.ConnCfg{}
	err := dbaccess.Get().Select(&cfgList, sql.String(), param...)
	if err != nil {
		log.Printf("[filterConnsAll] 查询连接列表失败: %v", err)
		return nil
	}
	tree := make([]*conn.Tree, 0, len(cfgList))
	for _, cfg := range cfgList {
		label := ""
		if cfg.Name != nil {
			label = *cfg.Name
		}
		tree = append(tree, &conn.Tree{Label: label, Id: cfg.Id, Type: conn.TREE_NODE_TYPE_CONN, Data: map[string]any{"dbType": cfg.DbType}})
	}
	return tree
}

func appendPmsnStrict(sql *bytes.Buffer, col string, param *[]any, userPower *admin.UserPower) {
	powerCount := len(userPower.Power)
	sql.WriteString(" and ")
	if powerCount == 0 {
		sql.WriteString(" 1 = 2 ")
		return
	}
	sql.WriteString(col)
	sql.WriteString(" in ( ")
	sql.WriteString(strings.Repeat("?,", powerCount)[0 : powerCount*2-1])
	sql.WriteString(") ")
	for i := 0; i < powerCount; i++ {
		*param = append(*param, userPower.Power[i])
	}
}

func FilterSchemasWithPermission(connId, authorization string) []*conn.Tree {
	schemaName := ""
	dc := conn.GetConn(connId, authorization)
	if dc == nil {
		// 连接配置缺失/不可用时返回空列表。以前直接解引用 nil 会 panic，
		// 被上层 recover 后只记为 available:false，界面表现为“该连接没有 Schema”，掩盖了真实原因。
		log.Printf("[FilterSchemasWithPermission] 连接不可用，跳过 schema 列举 - connId=%s\n", connId)
		return []*conn.Tree{}
	}
	dialectCfg := dialect.SQL_DIALECT[dc.DriverName()]
	listSchemaSQL := ""
	if dialectCfg != nil {
		listSchemaSQL = dialectCfg["listSchema"]
	}
	if listSchemaSQL == "" {
		log.Printf("[FilterSchemasWithPermission] 驱动 %s 缺少 listSchema 语句，跳过列举 - connId=%s\n", dc.DriverName(), connId)
		return []*conn.Tree{}
	}
	row, err := dc.Query(listSchemaSQL)
	if err != nil {
		log.Printf("[FilterSchemasWithPermission] 查询schema列表失败: %v", err)
		return nil
	}
	defer row.Close()
	allSchemas := make([]*conn.Tree, 0)
	for row.Next() {
		if err := row.Scan(&schemaName); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		allSchemas = append(allSchemas, &conn.Tree{Label: schemaName, Type: conn.TREE_NODE_TYPE_SCHEMA, Data: map[string]any{"dbType": dc.DriverName()}})
	}

	// 本地/桌面模式：跳过权限过滤，返回所有 schema
	if isLocalMode() {
		return allSchemas
	}

	userPower := admin.GetUserPower(authorization)
	if userPower == nil {
		return []*conn.Tree{}
	}

	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		return []*conn.Tree{}
	}

	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)

	allowedSchemas := make(map[string]bool)
	for _, roleDetails := range byRole {
		r := admin.ResolveRolePermissions(roleDetails)
		if r.HasConnLevel {
			return allSchemas
		}
		for schema := range r.BySchema {
			allowedSchemas[schema] = true
		}
	}

	filtered := make([]*conn.Tree, 0, len(allSchemas))
	for _, schema := range allSchemas {
		if allowedSchemas[schema.Label] {
			filtered = append(filtered, schema)
		}
	}
	return filtered
}

func FilterTablesWithPermission(connId, schema, authorization string) []*conn.Tree {
	dc := conn.GetConn(connId, authorization)
	if dc == nil {
		// 连接不可用（无权限/配置不存在/库连不上）时返回空列表。
		// 以前直接解引用 nil 会 panic，被恢复中间件转成 500，
		// 前端刷新表结构只能看到 “runtime error: invalid memory address or nil pointer dereference”。
		log.Printf("[FilterTablesWithPermission] 连接不可用，跳过表列举 - connId=%s, schema=%s\n", connId, schema)
		return []*conn.Tree{}
	}
	tmpl := dialect.SQL_DIALECT[dc.DriverName()]

	tableName, tableType := "", ""
	var tableComment sql.NullString

	tableName2, columnName := "", ""
	var columnComment sql.NullString
	row, err := dc.Query(tmpl["listAllColumns"], schema)
	if err != nil {
		log.Printf("[FilterTablesWithPermission] 查询列信息失败: %v\n", err)
		return []*conn.Tree{}
	}
	tableColumns := make([]map[string]string, 0)
	for row.Next() {
		if err := row.Scan(&tableName2, &columnName, &columnComment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		cc := ""
		if columnComment.Valid {
			cc = columnComment.String
		}
		tableColumns = append(tableColumns, map[string]string{"tableName": tableName2, "columnName": columnName, "columnComment": cc})
	}
	_ = row.Close()

	grouped := make(map[string][]conn.Column)

	for _, col := range tableColumns {
		tn := col["tableName"]
		if grouped[tn] == nil {
			grouped[tn] = make([]conn.Column, 0)
		}
		fieldInfo := conn.Column{
			Name:    col["columnName"],
			Comment: col["columnComment"],
		}
		grouped[tn] = append(grouped[tn], fieldInfo)
	}

	row, err = dc.Query(tmpl["listTable"], schema)
	if err != nil {
		// 查询失败时 row 为 nil，继续调用 row.Next() 会触发空指针 panic
		log.Printf("[FilterTablesWithPermission] 查询表信息失败: %v\n", err)
		return []*conn.Tree{}
	}
	defer row.Close()
	allTables := make([]*conn.Tree, 0)
	for row.Next() {
		if err := row.Scan(&tableName, &tableType, &tableComment); err != nil {
			log.Printf("扫描行失败: %v", err)
			continue
		}
		tc := ""
		if tableComment.Valid {
			tc = tableComment.String
		}
		treeNode := &conn.Tree{Label: tableName, Data: map[string]any{"text": tc, "columns": grouped[tableName]}, Type: conn.TREE_NODE_TYPE_TABLE}
		if dc.DriverName() == "mysql" || dc.DriverName() == "mariadb" {
			switch tableType {
			case "VIEW":
				treeNode.Type = "view"
			case "BASE TABLE":
				treeNode.Type = "table"
			}
		} else if dc.DriverName() == "oracle" || dc.DriverName() == "sqlite" {
			// Oracle/SQLite 的 listTable 模板返回 type 字段(table/view),统一转为小写作为节点 type
			treeNode.Type = strings.ToLower(tableType)
		}
		allTables = append(allTables, treeNode)
	}

	// 本地/桌面模式：跳过权限过滤，返回所有表
	if isLocalMode() {
		return allTables
	}

	userPower := admin.GetUserPower(authorization)
	if userPower == nil || len(userPower.Power) == 0 {
		return []*conn.Tree{}
	}

	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		return []*conn.Tree{}
	}

	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)

	allowedTables := make(map[string]bool)
	for _, roleDetails := range byRole {
		r := admin.ResolveRolePermissions(roleDetails)
		if r.CanAccessAllTablesInSchema(schema) {
			return allTables
		}
		sp := r.BySchema[schema]
		if sp != nil {
			for tableName := range sp.ByTable {
				allowedTables[tableName] = true
			}
		}
	}

	filtered := make([]*conn.Tree, 0, len(allTables))
	for _, table := range allTables {
		if allowedTables[table.Label] {
			filtered = append(filtered, table)
		}
	}

	return filtered
}

func FilterDirTreeWithPermission(parentId string, userPower *admin.UserPower) []*conn.Tree {

	allDirs := findByParent(parentId, userPower)
	if len(allDirs) == 0 {
		return allDirs
	}

	// 本地/桌面模式：跳过权限过滤，返回所有目录
	if isLocalMode() {
		return allDirs
	}

	if userPower == nil || len(userPower.Power) == 0 {
		return []*conn.Tree{}
	}

	connParam := []any{}
	connSQL := bytes.Buffer{}
	connSQL.WriteString("select id, parent_id from t_conn where 1 = 1 ")
	appendPmsnStrict(&connSQL, "id", &connParam, userPower)

	type connParent struct {
		Id       string       `db:"id"`
		ParentId conn.NullStr `db:"parent_id"`
	}
	connList := []connParent{}
	err := dbaccess.Get().Select(&connList, connSQL.String(), connParam...)
	if err != nil {
		log.Printf("[FilterDirTreeWithPermission] 查询连接列表失败: %v", err)
		return nil
	}

	dirsWithConn := make(map[string]bool)
	for _, c := range connList {
		if c.ParentId != "" {
			dirsWithConn[c.ParentId.String()] = true
		}
	}

	allTreeNodes := []*DirTree{}
	dbaccess.Get().Select(&allTreeNodes, "select * from t_tree")
	parentMap := make(map[string]string)
	for _, node := range allTreeNodes {
		parentMap[node.Id] = node.Parent
	}
	toPropagate := make([]string, 0, len(dirsWithConn))
	for dirId := range dirsWithConn {
		toPropagate = append(toPropagate, dirId)
	}
	for len(toPropagate) > 0 {
		var next []string
		for _, dirId := range toPropagate {
			if pid, ok := parentMap[dirId]; ok && pid != "" && !dirsWithConn[pid] {
				dirsWithConn[pid] = true
				next = append(next, pid)
			}
		}
		toPropagate = next
	}

	filtered := make([]*conn.Tree, 0, len(allDirs))
	for _, dir := range allDirs {
		if dirsWithConn[dir.Id] {
			filtered = append(filtered, dir)
		}
	}
	return filtered
}

type DirTree struct {
	Id       string     `json:"id" db:"id"`
	Label    string     `json:"label" db:"label"`
	Parent   string     `json:"parent" db:"parent"`
	Children []*DirTree `json:"children"`
	// SortNo 同级显示顺序，由保存时的数组下标决定，不接受前端直接赋值
	SortNo int `json:"-" db:"sort_no"`
}

func findByParent(parentId string, userPower *admin.UserPower) []*conn.Tree {
	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select * from t_tree where ")
	if parentId == "" {
		sql.WriteString(" (parent is null or parent = '')")
	} else {
		param = append(param, parentId)
		sql.WriteString(" parent = ?")
	}
	// 拖动排序结果落 sort_no；未保存过顺序时按 id 保证稳定输出
	sql.WriteString(" order by sort_no, id")
	treeList := []*DirTree{}
	err := dbaccess.Get().Select(&treeList, sql.String(), param...)
	if err != nil {
		log.Printf("[findByParent] 查询目录树失败: %v", err)
		return nil
	}
	tree := make([]*conn.Tree, len(treeList))
	for i, cfg := range treeList {
		tree[i] = &conn.Tree{Label: cfg.Label, Parent: cfg.Parent, Id: cfg.Id, Type: conn.TREE_NODE_TYPE_DIR}
	}
	return tree
}
