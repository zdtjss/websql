package admin

import (
	"errors"
	"net/http"
	"websql/internal/config"
	"websql/internal/logger"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

func GetPermissionTree(w http.ResponseWriter, r *http.Request) {
	if !config.IsLocalMode() {
		authorization := appctx.GetAuthorization(r)
		user := GetUser(authorization)
		if user == nil || !isUserAdmin(user.Id) {
			logger.PrintErr(errors.New("无权访问"))
			response.WriteErr(w, 403, 403, "无权访问")
			return
		}
	}

	connId := appctx.GetConnID(r)
	schemaName := httpx.Query(r, "schema")
	tableName := httpx.Query(r, "table")
	level := httpx.Query(r, "level")
	roleId := httpx.Query(r, "roleId")
	authorization := appctx.GetAuthorization(r)

	if level == "" {
		level = "conn"
	}

	data := []*PermissionNode{}

	switch level {
	case "conn":
		data = getConnTree(roleId)
	case "schema":
		if connId == "" {
			response.WriteOK(w, data)
			return
		}
		data = getSchemaTree(connId, authorization, roleId)
	case "table":
		if connId == "" || schemaName == "" {
			response.WriteOK(w, data)
			return
		}
		data = getTableTree(connId, schemaName, authorization, roleId)
	case "column":
		if connId == "" || schemaName == "" || tableName == "" {
			response.WriteOK(w, data)
			return
		}
		data = getColumnTree(connId, schemaName, tableName, authorization, roleId)
	}

	if data == nil {
		data = []*PermissionNode{}
	}

	response.WriteOK(w, data)
}

func UserPermissions(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(w, []string{})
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

	response.WriteOK(w, permissionKeys)
}

func CanUseClassicView(w http.ResponseWriter, r *http.Request) {
	// 本地/桌面模式直接允许
	if config.IsLocalMode() {
		response.WriteOK(w, map[string]any{"allowed": true})
		return
	}

	authorization := appctx.GetAuthorization(r)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(w, map[string]any{"allowed": false})
		return
	}

	allowed := false
	roles := []*Role{}
	err := dbaccess.Get().Select(&roles,
		"select r.id, r.view_classic from t_role r inner join t_user_role ur on r.id = ur.role_id where ur.user_id = ?", user.Id)
	if err != nil {
		logger.PrintErr(err)
		response.WriteOK(w, map[string]any{"allowed": false})
		return
	}
	for _, role := range roles {
		if role.ViewClassic > 0 {
			allowed = true
			break
		}
	}
	response.WriteOK(w, map[string]any{"allowed": allowed})
}

func CanModifyData(w http.ResponseWriter, r *http.Request) {
	// 本地/桌面模式直接允许
	if config.IsLocalMode() {
		response.WriteOK(w, map[string]any{"allowed": true})
		return
	}

	authorization := appctx.GetAuthorization(r)
	user := GetUser(authorization)
	if user == nil {
		response.WriteOK(w, map[string]any{"allowed": false})
		return
	}

	allowed := false
	roles := []*Role{}
	err := dbaccess.Get().Select(&roles,
		"select r.id, r.name, r.allow_modify from t_role r inner join t_user_role ur on r.id = ur.role_id where ur.user_id = ?", user.Id)
	if err != nil {
		logger.PrintErr(err)
		response.WriteOK(w, map[string]any{"allowed": false})
		return
	}
	for _, role := range roles {
		if role.AllowModify > 0 {
			allowed = true
			break
		}
	}
	response.WriteOK(w, map[string]any{"allowed": allowed})
}
