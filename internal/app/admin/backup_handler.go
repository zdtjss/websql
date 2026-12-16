package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

// ShowBackupData 查看某条执行历史的备份数据。
//
// 不再要求管理员：管理员可看任意记录，普通用户仅能看自己产生的记录；
// 两种身份都还要保留该记录所属连接的数据权限（授权被收回后不可再回看旧快照）。
func ShowBackupData(w http.ResponseWriter, r *http.Request) {
	user := GetUser(appctx.GetAuthorization(r))
	if user == nil || user.Id == "" {
		response.WriteAuthErr(w, "登录已过期，请重新登录")
		return
	}

	backupId := httpx.Query(r, "backupId")
	if backupId == "" {
		response.WriteErr(w, 200, 400, "缺少 backupId")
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
	err := dbaccess.Get().QueryRowx(query, args...).Scan(&connId, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		// 统一的 403 提示：不区分“记录不存在”和“属他人记录”，避免探测他人历史。
		response.WriteErr(w, 200, 403, "备份记录不存在或无权查看")
		return
	}
	if err != nil {
		logger.PrintErr(err)
		response.WriteErr(w, 200, 500, "查询失败")
		return
	}
	if !CheckConnAccessByUserId(user.Id, connId) {
		response.WriteErr(w, 200, 403, "无权访问该连接")
		return
	}

	// 驱动返回的是字节，直接以 any 返回会被编码成 base64；这里原样透出 JSON。
	var backupData any
	if len(raw) > 0 && json.Valid(raw) {
		backupData = json.RawMessage(raw)
	}
	response.WriteOK(w, backupData)
}

// ListBackupData 分页查询所选连接下的 SQL 执行历史。
//
// 管理员可看该连接下全部用户的记录；普通用户只看自己的记录，
// 且必须仍拥有该连接的数据权限，避免授权被收回后仍能通过历史读取语句。
func ListBackupData(w http.ResponseWriter, r *http.Request) {
	user := GetUser(appctx.GetAuthorization(r))
	if user == nil || user.Id == "" {
		response.WriteAuthErr(w, "登录已过期，请重新登录")
		return
	}
	connId := appctx.GetConnID(r)
	if connId == "" {
		response.WriteOK(w, map[string]any{"data": []map[string]any{}, "total": 0})
		return
	}
	if !CheckConnAccessByUserId(user.Id, connId) {
		response.WriteErr(w, 200, 403, "无权访问该连接")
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

	stmt, err := dbaccess.Get().Preparex(countSQL)
	logger.PrintErr(err)
	defer stmt.Close()

	var total int
	err = stmt.QueryRow(countArgs...).Scan(&total)
	logger.PrintErr(err)

	if total == 0 {
		response.WriteOK(w, map[string]any{"data": []map[string]any{}, "total": 0})
		return
	}

	current, _ := strconv.Atoi(httpx.DefaultQuery(r, "current", "1"))
	pageSize, _ := strconv.Atoi(httpx.DefaultQuery(r, "pageSize", "12"))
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

	stmt2, err := dbaccess.Get().Preparex(querySQL)
	logger.PrintErr(err)
	defer stmt2.Close()

	rows, err := stmt2.Queryx(queryArgs...)
	logger.PrintErr(err)
	defer rows.Close()

	data, err := database.GetResultRows(dbaccess.Get().DriverName(), rows)
	if err != nil {
		logger.Errorf("查询操作日志失败: %v", err)
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, map[string]any{"data": data, "total": total})
}
