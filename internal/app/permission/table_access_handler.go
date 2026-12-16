package permission

import (
	"net/http"
	"sort"
	"strings"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

// GetTableAccess 返回当前登录用户对指定表的有效访问级别。
//
// level=full：表级/连接级放行；level=column：仅列级授权（经典视图会降级为表级放行，
// 列级限制只约束 AI 链路）；level=none：无权限。仅用于前端提示，不作为授权依据。
func GetTableAccess(w http.ResponseWriter, r *http.Request) {
	connId := strings.TrimSpace(httpx.Query(r, "connId"))
	schemaName := strings.TrimSpace(httpx.Query(r, "schema"))
	tableName := strings.TrimSpace(httpx.Query(r, "table"))
	if connId == "" || tableName == "" {
		response.WriteErr(w, 200, 400, "缺少连接或表名")
		return
	}

	access := GetTableColumnAccess(connId, schemaName, tableName, appctx.GetAuthorization(r))
	allowedColumns := make([]string, 0, len(access.AllowedColumns))
	for col := range access.AllowedColumns {
		allowedColumns = append(allowedColumns, col)
	}
	sort.Strings(allowedColumns)

	response.WriteOK(w, map[string]any{
		"level":          string(access.Level),
		"allowedColumns": allowedColumns,
	})
}
