// Package dbadmin 提供连接内数据库用户与库(schema)管理能力。
// 仅支持 MySQL/MariaDB 与 Oracle；本地/桌面模式无权限限制，
// 非本地模式（远程部署）仅管理员可操作（admin.CheckAdminPower）。
package dbadmin

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/audit"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/pkg/sanitize"

	"github.com/jmoiron/sqlx"
)

// recordDbAdminAudit 记录库账号/权限管理操作。
//
// 这些接口直接执行 CREATE/ALTER/DROP USER、GRANT/REVOKE、CREATE/DROP DATABASE，
// 此前既不经 sqlguard 也无审计记录，属最高危的不可追溯操作。
// 在 Exec 之后记录并携带真实终态（success/failed），detail 不含密码。
func recordDbAdminAudit(w http.ResponseWriter, r *http.Request, toolName, connID, detail string, execErr error) {
	op := audit.OpFromContext(r, "dbadmin", toolName, "DB_PRIVILEGE", "high")
	op.ConnID = connID
	op.Detail = detail
	if execErr != nil {
		op.Status = "failed"
		op.ErrorMsg = execErr.Error()
	}
	audit.GetAuditService().RecordOp(op)
}

// ===== 请求参数 =====

type DbUserParam struct {
	ConnId   string `json:"connId"`
	Username string `json:"username"`
	Host     string `json:"host"`
	Password string `json:"password"`
}

type SchemaParam struct {
	ConnId    string `json:"connId"`
	Schema    string `json:"schema"`
	Password  string `json:"password"`  // Oracle 创建 schema 即创建用户，需指定密码
	Charset   string `json:"charset"`   // MySQL 字符集，可空
	Collation string `json:"collation"` // MySQL 排序规则，可空
	// TableSpace Oracle 默认表空间，可空（默认 users）
	TableSpace string `json:"tableSpace"`
}

// ===== 安全校验 =====
// DDL（CREATE/DROP USER、CREATE/DROP DATABASE）不支持绑定参数，必须字符串拼接。
// 防注入策略：白名单正则校验 + 引号转义，双保险。

var (
	// hostPattern MySQL 主机模式：IP、主机名、通配符（%、_），禁止引号等特殊字符
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9._%-]{1,60}$`)
	// passwordPattern 密码：ASCII 可打印字符，长度 6-128；引号与反斜杠另行禁止（避免各数据库转义差异）
	passwordPattern = regexp.MustCompile(`^[!-~]{6,128}$`)
	// nameOptionPattern 字符集/排序规则/表空间名选项
	nameOptionPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,60}$`)
)

// quoteMySQLString 单引号字符串转义（' → ”，两种 sql_mode 下均安全）
func quoteMySQLString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// quoteOraclePassword 双引号密码转义（" → ""）
func quoteOraclePassword(s string) string {
	return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
}

func validatePassword(password string) error {
	if !passwordPattern.MatchString(password) || strings.ContainsAny(password, "\"'\\") {
		return errSafe("密码需 6-128 位，仅支持字母、数字与常见英文符号，不能包含引号和反斜杠")
	}
	return nil
}

func validateHost(host string) error {
	if !hostPattern.MatchString(host) {
		return errSafe("非法的主机名")
	}
	return nil
}

func validateNameOption(val, label string) error {
	if val == "" {
		return nil
	}
	if !nameOptionPattern.MatchString(val) {
		return errSafe("非法的" + label)
	}
	return nil
}

// errSafe 返回不携带原始 SQL/标识符的错误信息，避免泄露内部细节
type safeErr struct{ msg string }

func (e *safeErr) Error() string { return e.msg }

func errSafe(msg string) error { return &safeErr{msg: msg} }

// getDBOrErr 获取数据库连接。conn.GetConn 连接失败时会 panic（供 HTTP 中间件透传原始错误），
// 此处 recover 转为友好错误：管理界面直接展示驱动原因，且避免 gin recovery 打印长堆栈。
// recover 时将异常堆栈写入日志文件，便于定位连接失败的调用来源。
func getDBOrErr(connId, authorization string) (*sqlx.DB, error) {
	var panicVal any
	dc := func() (dc *sqlx.DB) {
		defer func() {
			if r := recover(); r != nil {
				panicVal = r
				dc = nil
				stack := debug.Stack()
				log.Printf("[dbadmin] 获取连接 panic 已恢复 - connId=%s, panic=%v\n%s", connId, r, string(stack))
			}
		}()
		return conn.GetConn(connId, authorization)
	}()
	if dc != nil {
		return dc, nil
	}
	if err, ok := panicVal.(error); ok {
		return nil, errSafe("数据库连接失败：" + err.Error())
	}
	// 非 panic 路径（无权访问/配置不存在等）conn.GetConn 内部已记录日志，此处补充关联信息
	if panicVal == nil {
		log.Printf("[dbadmin] 获取连接失败（无 panic，详见前述日志） - connId=%s", connId)
	}
	return nil, errSafe("数据库连接失败，请检查连接配置与网络")
}

// checkSupported 校验连接类型是否支持管理操作，返回数据库类型
func checkSupported(dc *sqlx.DB) (string, error) {
	dbType := dc.DriverName()
	switch dbType {
	case "mysql", "mariadb", "oracle":
		return dbType, nil
	}
	return "", errSafe("仅支持 MySQL/MariaDB 与 Oracle 连接")
}

// ===== HTTP Handlers =====

// ListDbUsers 列出连接内数据库用户。GET /api/db/admin/users?connId=xxx
// 返回 {users: [...], restricted: bool}：
// MySQL 普通账号无 mysql.user 系统表查询权限（Error 1142）时降级为仅显示当前连接账号，restricted=true。
func ListDbUsers(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	dc, err := getDBOrErr(connId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	users := make([]map[string]any, 0)
	restricted := false
	switch dbType {
	case "mysql", "mariadb":
		rows, qErr := dc.Queryx("SELECT user AS username, host FROM mysql.user ORDER BY user, host")
		if qErr != nil {
			// 普通业务账号通常无 mysql.user 查询权限，降级为仅显示当前连接账号
			currentUser, cErr := queryCurrentUser(dc)
			if cErr != nil {
				response.WriteErr(w, 200, 500, "查询数据库用户失败，当前连接账号无 mysql.user 系统表权限")
				return
			}
			users = append(users, currentUser)
			restricted = true
		} else {
			defer rows.Close()
			users = scanUserRows(rows)
		}
	case "oracle":
		rows, qErr := dc.Queryx("SELECT username, NULL AS host FROM all_users ORDER BY username")
		if qErr != nil {
			response.WriteErr(w, 200, 500, "查询数据库用户失败，请确认当前连接账号具有相应权限")
			return
		}
		defer rows.Close()
		users = scanUserRows(rows)
	}
	response.WriteOK(w, map[string]any{"users": users, "restricted": restricted})
}

// scanUserRows 统一扫描用户列表行
func scanUserRows(rows *sqlx.Rows) []map[string]any {
	users := make([]map[string]any, 0)
	for rows.Next() {
		var username, host *string
		if err := rows.Scan(&username, &host); err != nil {
			continue
		}
		item := map[string]any{"username": ""}
		if username != nil {
			item["username"] = *username
		}
		if host != nil {
			item["host"] = *host
		}
		users = append(users, item)
	}
	return users
}

// queryCurrentUser 查询 MySQL 当前连接账号（user@host），用于降级展示
func queryCurrentUser(dc *sqlx.DB) (map[string]any, error) {
	var currentUser string
	if err := dc.Get(&currentUser, "SELECT CURRENT_USER()"); err != nil {
		return nil, err
	}
	item := map[string]any{"username": currentUser}
	// CURRENT_USER() 返回 'user'@'host'，按最后一个 @ 拆分（host 部分不含 @）
	if idx := strings.LastIndex(currentUser, "@"); idx > 0 {
		item["username"] = currentUser[:idx]
		item["host"] = currentUser[idx+1:]
	}
	return item, nil
}

// SaveDbUser 创建数据库用户或重置密码。POST /api/db/admin/user/save
// mode=create 创建用户；mode=resetpwd 仅重置密码。
func SaveDbUser(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := DbUserParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	mode := httpx.DefaultQuery(r, "mode", "create")

	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Username, "用户名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := validatePassword(param.Password); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	var sqlStr string
	switch dbType {
	case "mysql", "mariadb":
		if err := validateHost(param.Host); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		if mode == "resetpwd" {
			sqlStr = "ALTER USER " + quoteMySQLString(param.Username) + "@" + quoteMySQLString(param.Host) + " IDENTIFIED BY " + quoteMySQLString(param.Password)
		} else {
			sqlStr = "CREATE USER " + quoteMySQLString(param.Username) + "@" + quoteMySQLString(param.Host) + " IDENTIFIED BY " + quoteMySQLString(param.Password)
		}
	case "oracle":
		if mode == "resetpwd" {
			sqlStr = "ALTER USER " + sanitize.QuoteIdentifier(param.Username, "oracle") + " IDENTIFIED BY " + quoteOraclePassword(param.Password)
		} else {
			sqlStr = "CREATE USER " + sanitize.QuoteIdentifier(param.Username, "oracle") + " IDENTIFIED BY " + quoteOraclePassword(param.Password)
		}
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "saveDbUser", param.ConnId,
		fmt.Sprintf("mode=%s user=%s host=%s", mode, param.Username, param.Host), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, friendlyExecErr(mode, execErr))
		return
	}
	response.WriteOK(w, nil)
}

// DropDbUser 删除数据库用户。POST /api/db/admin/user/drop
// Oracle 使用 CASCADE 连同用户对象一并删除（前端已有明确二次确认）。
func DropDbUser(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := DbUserParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Username, "用户名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	var sqlStr string
	switch dbType {
	case "mysql", "mariadb":
		if err := validateHost(param.Host); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		sqlStr = "DROP USER " + quoteMySQLString(param.Username) + "@" + quoteMySQLString(param.Host)
	case "oracle":
		sqlStr = "DROP USER " + sanitize.QuoteIdentifier(param.Username, "oracle") + " CASCADE"
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "dropDbUser", param.ConnId,
		fmt.Sprintf("user=%s host=%s", param.Username, param.Host), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, friendlyExecErr("drop-user", execErr))
		return
	}
	response.WriteOK(w, nil)
}

// ListAdminSchemas 列出连接内所有库/schema（管理员视角，不做权限过滤）。
// GET /api/db/admin/schemas?connId=xxx
func ListAdminSchemas(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	dc, err := getDBOrErr(connId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	var sqlStr string
	switch dbType {
	case "mysql", "mariadb":
		sqlStr = "SELECT schema_name FROM information_schema.schemata ORDER BY schema_name"
	case "oracle":
		sqlStr = "SELECT username FROM all_users ORDER BY username"
	}
	rows, err := dc.Queryx(sqlStr)
	if err != nil {
		response.WriteErr(w, 200, 500, "查询库列表失败")
		return
	}
	defer rows.Close()

	schemas := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		schemas = append(schemas, name)
	}
	response.WriteOK(w, schemas)
}

// CreateSchema 创建库（MySQL/MariaDB）或 schema（Oracle，等价于创建用户）。
// POST /api/db/admin/schema/create
func CreateSchema(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := SchemaParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Schema, "库名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	var sqlStr string
	switch dbType {
	case "mysql", "mariadb":
		if err := validateNameOption(param.Charset, "字符集"); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		if err := validateNameOption(param.Collation, "排序规则"); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		sqlStr = "CREATE DATABASE " + sanitize.QuoteIdentifier(param.Schema, "mysql")
		if param.Charset != "" {
			sqlStr += " DEFAULT CHARACTER SET " + param.Charset
		}
		if param.Collation != "" {
			sqlStr += " COLLATE " + param.Collation
		}
	case "oracle":
		if err := validatePassword(param.Password); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		tableSpace := param.TableSpace
		if tableSpace == "" {
			tableSpace = "users"
		}
		if err := validateNameOption(tableSpace, "表空间名"); err != nil {
			response.WriteErr(w, 200, 500, err.Error())
			return
		}
		sqlStr = "CREATE USER " + sanitize.QuoteIdentifier(param.Schema, "oracle") +
			" IDENTIFIED BY " + quoteOraclePassword(param.Password) +
			" DEFAULT TABLESPACE " + tableSpace
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "createSchema", param.ConnId,
		fmt.Sprintf("schema/user=%s charset=%s collation=%s", param.Schema, param.Charset, param.Collation), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, friendlyExecErr("create-schema", execErr))
		return
	}
	response.WriteOK(w, nil)
}

// DropSchema 删除库（MySQL DROP DATABASE）或 schema（Oracle DROP USER CASCADE）。
// POST /api/db/admin/schema/drop
func DropSchema(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := SchemaParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Schema, "库名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	// 防止删除连接当前正在使用的库
	var sqlStr string
	switch dbType {
	case "mysql", "mariadb":
		var current string
		if err := dc.Get(&current, "SELECT DATABASE()"); err == nil && strings.EqualFold(current, param.Schema) {
			response.WriteErr(w, 200, 500, "不能删除连接当前正在使用的库")
			return
		}
		sqlStr = "DROP DATABASE " + sanitize.QuoteIdentifier(param.Schema, "mysql")
	case "oracle":
		var current string
		if err := dc.Get(&current, "SELECT SYS_CONTEXT('USERENV','CURRENT_SCHEMA') FROM DUAL"); err == nil && strings.EqualFold(current, param.Schema) {
			response.WriteErr(w, 200, 500, "不能删除连接当前正在使用的 schema")
			return
		}
		sqlStr = "DROP USER " + sanitize.QuoteIdentifier(param.Schema, "oracle") + " CASCADE"
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "dropSchema", param.ConnId, fmt.Sprintf("schema/user=%s", param.Schema), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, friendlyExecErr("drop-schema", execErr))
		return
	}
	response.WriteOK(w, nil)
}

// ===== 用户权限管理 =====

// PrivilegeParam 权限授予/撤销请求参数
type PrivilegeParam struct {
	ConnId      string `json:"connId"`
	Username    string `json:"username"`
	Host        string `json:"host"`        // MySQL 主机
	Privileges  string `json:"privileges"`  // 逗号分隔的权限列表，如 "SELECT,INSERT,UPDATE"
	Object      string `json:"object"`      // 权限对象：*.* / db.* / db.table
	GrantOption bool   `json:"grantOption"` // WITH GRANT OPTION
}

// privilegeItem 用户权限条目
type privilegeItem struct {
	Privilege   string `json:"privilege"`
	Object      string `json:"object"`
	GrantOption bool   `json:"grantOption"`
}

// ListUserPrivileges 列出用户权限。GET /api/db/admin/user/privileges?connId=xxx&username=xxx&host=xxx
func ListUserPrivileges(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	username := httpx.Query(r, "username")
	host := httpx.Query(r, "host")
	if username == "" {
		response.WriteErr(w, 200, 500, "缺少用户名参数")
		return
	}
	if err := sanitize.ValidateIdentifier(username, "用户名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	dc, err := getDBOrErr(connId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	privs := make([]privilegeItem, 0)

	switch dbType {
	case "mysql", "mariadb":
		if host != "" {
			if err := validateHost(host); err != nil {
				response.WriteErr(w, 200, 500, err.Error())
				return
			}
		}
		grantee := "'" + username + "'@'" + host + "'"
		// 全局权限
		privs = appendGlobalPrivs(dc, grantee, privs)
		// 库级权限
		privs = appendSchemaPrivs(dc, grantee, privs)
		// 表级权限
		privs = appendTablePrivs(dc, grantee, privs)
	case "oracle":
		privs = appendOraclePrivs(dc, username, privs)
	}

	response.WriteOK(w, map[string]any{"privileges": privs})
}

func appendGlobalPrivs(dc *sqlx.DB, grantee string, privs []privilegeItem) []privilegeItem {
	rows, err := dc.Queryx("SELECT privilege_type, is_grantable FROM information_schema.user_privileges WHERE grantee = ?", grantee)
	if err != nil {
		return privs
	}
	defer rows.Close()
	for rows.Next() {
		var privType, isGrantable string
		if err := rows.Scan(&privType, &isGrantable); err != nil {
			continue
		}
		privs = append(privs, privilegeItem{Privilege: privType, Object: "*.*", GrantOption: isGrantable == "YES"})
	}
	return privs
}

func appendSchemaPrivs(dc *sqlx.DB, grantee string, privs []privilegeItem) []privilegeItem {
	rows, err := dc.Queryx("SELECT privilege_type, table_schema, is_grantable FROM information_schema.schema_privileges WHERE grantee = ?", grantee)
	if err != nil {
		return privs
	}
	defer rows.Close()
	for rows.Next() {
		var privType, schema, isGrantable string
		if err := rows.Scan(&privType, &schema, &isGrantable); err != nil {
			continue
		}
		privs = append(privs, privilegeItem{Privilege: privType, Object: schema + ".*", GrantOption: isGrantable == "YES"})
	}
	return privs
}

func appendTablePrivs(dc *sqlx.DB, grantee string, privs []privilegeItem) []privilegeItem {
	rows, err := dc.Queryx("SELECT privilege_type, table_schema, table_name, is_grantable FROM information_schema.table_privileges WHERE grantee = ?", grantee)
	if err != nil {
		return privs
	}
	defer rows.Close()
	for rows.Next() {
		var privType, schema, table, isGrantable string
		if err := rows.Scan(&privType, &schema, &table, &isGrantable); err != nil {
			continue
		}
		privs = append(privs, privilegeItem{Privilege: privType, Object: schema + "." + table, GrantOption: isGrantable == "YES"})
	}
	return privs
}

func appendOraclePrivs(dc *sqlx.DB, username string, privs []privilegeItem) []privilegeItem {
	// 系统权限
	rows, err := dc.Queryx("SELECT privilege, admin_option FROM dba_sys_privs WHERE grantee = ?", username)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var priv, adminOption string
			if err := rows.Scan(&priv, &adminOption); err != nil {
				continue
			}
			privs = append(privs, privilegeItem{Privilege: priv, Object: "", GrantOption: adminOption == "YES"})
		}
	}
	// 对象权限
	rows2, err2 := dc.Queryx("SELECT owner, table_name, privilege, grantable FROM dba_tab_privs WHERE grantee = ?", username)
	if err2 == nil {
		defer rows2.Close()
		for rows2.Next() {
			var owner, table, priv, grantable string
			if err := rows2.Scan(&owner, &table, &priv, &grantable); err != nil {
				continue
			}
			privs = append(privs, privilegeItem{Privilege: priv, Object: owner + "." + table, GrantOption: grantable == "YES"})
		}
	}
	// 角色权限
	rows3, err3 := dc.Queryx("SELECT granted_role, admin_option FROM dba_role_privs WHERE grantee = ?", username)
	if err3 == nil {
		defer rows3.Close()
		for rows3.Next() {
			var role, adminOption string
			if err := rows3.Scan(&role, &adminOption); err != nil {
				continue
			}
			privs = append(privs, privilegeItem{Privilege: role, Object: "[ROLE]", GrantOption: adminOption == "YES"})
		}
	}
	return privs
}

// GrantPrivilege 授予用户权限。POST /api/db/admin/user/privilege/grant
func GrantPrivilege(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := PrivilegeParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Username, "用户名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := validatePrivilegeParam(param.Privileges, param.Object); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	sqlStr := buildGrantSQL(dbType, param)
	if sqlStr == "" {
		response.WriteErr(w, 200, 500, "无法构建授权语句")
		return
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "grantPrivilege", param.ConnId,
		fmt.Sprintf("user=%s privileges=%v object=%s", param.Username, param.Privileges, param.Object), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, "授权失败，请检查权限与对象是否存在")
		return
	}
	response.WriteOK(w, nil)
}

// RevokePrivilege 撤销用户权限。POST /api/db/admin/user/privilege/revoke
func RevokePrivilege(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	authorization := appctx.GetAuthorization(r)
	param := PrivilegeParam{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, 200, 500, "参数错误")
		return
	}
	dc, err := getDBOrErr(param.ConnId, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	dbType, err := checkSupported(dc)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := sanitize.ValidateIdentifier(param.Username, "用户名"); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	if err := validatePrivilegeParam(param.Privileges, param.Object); err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	sqlStr := buildRevokeSQL(dbType, param)
	if sqlStr == "" {
		response.WriteErr(w, 200, 500, "无法构建撤销语句")
		return
	}
	_, execErr := dc.Exec(sqlStr)
	recordDbAdminAudit(w, r, "revokePrivilege", param.ConnId,
		fmt.Sprintf("user=%s privileges=%v object=%s", param.Username, param.Privileges, param.Object), execErr)
	if execErr != nil {
		response.WriteErr(w, 200, 500, "撤销权限失败，请检查权限是否存在")
		return
	}
	response.WriteOK(w, nil)
}

// privilegePattern 权限名白名单（字母、数字、空格，1-30 字符）
var privilegePattern = regexp.MustCompile(`^[A-Za-z0-9 ]{1,30}$`)

// objectPattern 对象标识白名单：*、数据库名、表名、schema 名，支持 . 分隔
var objectPattern = regexp.MustCompile(`^[A-Za-z0-9_*.-]{1,128}$`)

func validatePrivilegeParam(privileges, object string) error {
	// 校验每个权限名
	for _, p := range strings.Split(privileges, ",") {
		p = strings.TrimSpace(p)
		if p == "" || !privilegePattern.MatchString(p) {
			return errSafe("非法的权限名")
		}
	}
	if object != "" {
		// 角色权限（Oracle）object 为 [ROLE]，跳过 object 校验
		if object == "[ROLE]" {
			return nil
		}
		if !objectPattern.MatchString(object) {
			return errSafe("非法的权限对象")
		}
	}
	return nil
}

func buildGrantSQL(dbType string, param PrivilegeParam) string {
	privs := strings.TrimSpace(param.Privileges)
	obj := strings.TrimSpace(param.Object)

	switch dbType {
	case "mysql", "mariadb":
		grantee := quoteMySQLString(param.Username) + "@" + quoteMySQLString(param.Host)
		sql := "GRANT " + privs + " ON " + obj + " TO " + grantee
		if param.GrantOption {
			sql += " WITH GRANT OPTION"
		}
		return sql
	case "oracle":
		user := sanitize.QuoteIdentifier(param.Username, "oracle")
		if obj == "" || obj == "[ROLE]" {
			// 系统权限或角色
			return "GRANT " + privs + " TO " + user
		}
		// 对象权限：GRANT SELECT ON owner.table TO user
		return "GRANT " + privs + " ON " + obj + " TO " + user
	}
	return ""
}

func buildRevokeSQL(dbType string, param PrivilegeParam) string {
	privs := strings.TrimSpace(param.Privileges)
	obj := strings.TrimSpace(param.Object)

	switch dbType {
	case "mysql", "mariadb":
		grantee := quoteMySQLString(param.Username) + "@" + quoteMySQLString(param.Host)
		return "REVOKE " + privs + " ON " + obj + " FROM " + grantee
	case "oracle":
		user := sanitize.QuoteIdentifier(param.Username, "oracle")
		if obj == "" || obj == "[ROLE]" {
			return "REVOKE " + privs + " FROM " + user
		}
		return "REVOKE " + privs + " ON " + obj + " FROM " + user
	}
	return ""
}

// friendlyExecErr 将执行错误转换为用户友好的提示（不透出原始 SQL 细节）
func friendlyExecErr(op string, err error) string {
	msg := "操作失败，请检查名称是否已存在或当前账号是否有权限"
	switch op {
	case "create":
		return msg
	case "resetpwd":
		return "重置密码失败，请检查用户是否存在或当前账号是否有权限"
	case "drop-user":
		return "删除用户失败，请检查用户是否存在或当前账号是否有权限"
	case "create-schema":
		return "创建失败，请检查名称是否已存在或当前账号是否有权限"
	case "drop-schema":
		return "删除失败，请检查名称是否存在或当前账号是否有权限"
	}
	return msg
}
