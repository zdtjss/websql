package dbops

import (
	"net/http"

	"websql/internal/app/conn"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

func ListTableFat(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connIdVal := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")
	filteredTables := getDefaultOperate().ListTableFat(connIdVal, schema, authorization)
	response.WriteOK(w, filteredTables)
}

func TableOptions(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	param := conn.ColumnsQuery{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "请求参数解析失败")
		return
	}
	data, err := getDefaultOperate().GetTableOptions(param.ConnId, param.Schema, param.TableName, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, data)
}

func TableStatistics(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	param := conn.ColumnsQuery{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "请求参数解析失败")
		return
	}
	data, err := getDefaultOperate().GetTableStatistics(param.ConnId, param.Schema, param.TableName, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, data)
}

func ListIndexes(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	param := conn.ColumnsQuery{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "请求参数解析失败")
		return
	}
	data, err := getDefaultOperate().ListIndexes(param.ConnId, param.Schema, param.TableName, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, data)
}

// ListObjects 列出指定类型的数据库对象。
// 对应 GET /api/db/objects?connId=xxx&schema=xxx&type=view|procedure|function|trigger|event|table
func ListObjects(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")
	objType := httpx.DefaultQuery(r, "type", "view")
	data, err := getDefaultOperate().ListObjects(connId, schema, objType, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, data)
}

// GetObjectDDL 获取指定对象的 DDL 定义文本。
// 对应 GET /api/db/object/ddl?connId=xxx&schema=xxx&type=xxx&name=xxx
func GetObjectDDL(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")
	name := httpx.Query(r, "name")
	objType := httpx.DefaultQuery(r, "type", "view")
	ddl, err := getDefaultOperate().GetObjectDDL(connId, schema, name, objType, authorization)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	response.WriteOK(w, ddl)
}
