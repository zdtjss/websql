package treehandler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/app/dbops"
	"websql/internal/app/permission"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/pkg/safego"
	"websql/internal/pkg/strutil"
)

// maxSchemaStreamConcurrency 树形流式接口同时查询元数据的连接数上限。
const maxSchemaStreamConcurrency = 4

func ShowTree(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	key := httpx.Query(r, "key")
	curType := httpx.Query(r, "type")
	level := httpx.Query(r, "level")
	schema := httpx.Query(r, "schema")
	authorization := appctx.GetAuthorization(r)
	userPower := admin.GetUserPower(authorization)

	nextType := getNextType(curType)

	var data = make([]*conn.Tree, 0)
	switch nextType {
	case conn.TREE_NODE_TYPE_DIR:
		if !strings.EqualFold(curType, conn.TREE_NODE_TYPE_COLUMN) {
			if level == "0" {
				data = permission.FilterDirTreeWithPermission(key, userPower)
				data = append(data, permission.FilterConnsWithPermission("noneParent", userPower)...)
			} else {
				data = permission.FilterDirTreeWithPermission(key, userPower)
				if len(data) == 0 || data[0] == nil {
					data = permission.FilterConnsWithPermission(key, userPower)
				}
			}
		}
	case conn.TREE_NODE_TYPE_CONN:
		data = permission.FilterConnsWithPermission(key, userPower)
	case conn.TREE_NODE_TYPE_SCHEMA:
		data = permission.FilterSchemasWithPermission(connId, authorization)
	case conn.TREE_NODE_TYPE_TABLE:
		data = permission.FilterTablesWithPermission(connId, key, authorization)
	case conn.TREE_NODE_TYPE_COLUMN:
		data = dbops.ListColumns(connId, key, schema, authorization)
	case conn.TREE_NODE_TYPE_ALLCOLUMN:
		data = dbops.ListAllColumns(connId, key, authorization)
	}
	response.WriteOK(w, data)
}

func ListTableColumns(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)

	param := conn.ColumnsQuery{}
	if err := httpx.DecodeJSON(r, &param); err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "请求参数解析失败")
		return
	}

	columns := dbops.ListTableColumns(param.ConnId, param.TableName, param.Schema, authorization)
	response.WriteOK(w, strutil.SnakeToCamel(columns))
}

func ListUserConnSchemasStream(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	userPower := admin.GetUserPower(authorization)

	type SchemaDTO struct {
		Name string `json:"name"`
	}

	type UserConnSchemaDTO struct {
		ConnId    string      `json:"connId"`
		Name      string      `json:"name"`
		DbSchema  *string     `json:"dbSchema"`
		DirName   *string     `json:"dirName"`
		DbType    string      `json:"dbType"`
		Schemas   []SchemaDTO `json:"schemas"`
		Available bool        `json:"available"`
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	httpx.Flush(w)

	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select c.id, c.name, c.db_schema, c.db_type, t.label as dir_name from t_conn c left join t_tree t on c.parent_id = t.id where 1 = 1 ")
	admin.AppendPmsn(&sql, "c.id", &param, userPower)
	sql.WriteString(" order by t.sort_no, t.label, c.sort_no, c.name ")

	type rawRow struct {
		ConnId   string  `db:"id"`
		Name     string  `db:"name"`
		DbSchema *string `db:"db_schema"`
		DbType   string  `db:"db_type"`
		DirName  *string `db:"dir_name"`
	}
	rows := []rawRow{}
	err := dbaccess.Get().Select(&rows, sql.String(), param...)
	if err != nil {
		return
	}

	if len(rows) == 0 {
		fmt.Fprintf(w, "event: done\ndata: \"empty\"\n\n")
		httpx.Flush(w)
		return
	}

	// 与请求上下文关联（客户端断开可及时取消），并叠加 60s 超时
	queryCtx, queryCancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer queryCancel()

	ch := make(chan json.RawMessage, len(rows))
	sem := make(chan struct{}, maxSchemaStreamConcurrency)
	launched := 0

launchLoop:
	for _, row := range rows {
		select {
		case sem <- struct{}{}:
		case <-queryCtx.Done():
			break launchLoop
		}
		row := row
		launched++
		safego.GoWithName("tree-schema-stream", func() {
			defer func() { <-sem }()
			defer func() {
				if rc := recover(); rc != nil {
					log.Printf("[ListUserConnSchemasStream] goroutine panic %s %s: %v", row.ConnId, row.Name, rc)
					data, _ := json.Marshal(UserConnSchemaDTO{
						ConnId:    row.ConnId,
						Name:      row.Name,
						DbSchema:  row.DbSchema,
						DirName:   row.DirName,
						DbType:    row.DbType,
						Schemas:   []SchemaDTO{},
						Available: false,
					})
					ch <- json.RawMessage(data)
				}
			}()

			schemas := []SchemaDTO{}
			// 与 ShowTree 保持一致：使用 permission.FilterSchemasWithPermission
			// 该方法在本地/桌面模式下跳过权限过滤，返回所有 schema；
			// 而 dbops.ListSchema 内部的 filterSchemasByPermission 未处理本地模式，
			// 会导致本地模式下 userPower 为空时返回空列表，schema 不完整。
			schemaTrees := permission.FilterSchemasWithPermission(row.ConnId, authorization)
			for _, st := range schemaTrees {
				schemas = append(schemas, SchemaDTO{Name: st.Label})
			}

			data, _ := json.Marshal(UserConnSchemaDTO{
				ConnId:    row.ConnId,
				Name:      row.Name,
				DbSchema:  row.DbSchema,
				DirName:   row.DirName,
				DbType:    row.DbType,
				Schemas:   schemas,
				Available: true,
			})
			ch <- json.RawMessage(data)
		})
	}

	timeout := func() {
		log.Printf("[ListUserConnSchemasStream] 查询超时或已取消")
		fmt.Fprintf(w, "event: schema\ndata: {\"err\":\"timeout\"}\n\n")
		httpx.Flush(w)
		fmt.Fprintf(w, "event: done\ndata: \"timeout\"\n\n")
		httpx.Flush(w)
	}

	if launched < len(rows) {
		timeout()
		return
	}
	for received := 0; received < launched; received++ {
		select {
		case data := <-ch:
			fmt.Fprintf(w, "event: schema\ndata: %s\n\n", string(data))
			httpx.Flush(w)
		case <-queryCtx.Done():
			// 写一次超时事件后立即结束，避免在已取消 context 上每轮都命中 Done
			timeout()
			return
		}
	}

	fmt.Fprintf(w, "event: done\ndata: \"ok\"\n\n")
	httpx.Flush(w)
}

type SchemaRef struct {
	ConnId string `json:"connId"`
	Schema string `json:"schema"`
}

type tableNameDTO struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
	Schema  string `json:"schema,omitempty"`
}

func ListTableNames(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")
	schemasJSON := httpx.Query(r, "schemas")

	if schemasJSON != "" {
		var refs []SchemaRef
		if err := json.Unmarshal([]byte(schemasJSON), &refs); err != nil || len(refs) == 0 {
			response.WriteOK(w, []any{})
			return
		}
		userPower := admin.GetUserPower(authorization)
		seen := make(map[string]bool)
		result := []tableNameDTO{}
		for _, ref := range refs {
			if ref.ConnId == "" || ref.Schema == "" {
				continue
			}
			key := ref.ConnId + "::" + ref.Schema
			if seen[key] {
				continue
			}
			seen[key] = true
			tables := dbops.QueryTableInfo(ref.ConnId, ref.Schema, authorization)
			filteredTables := conn.FilterTablesByPermission(tables, ref.ConnId, ref.Schema, userPower)
			for _, table := range filteredTables {
				result = append(result, tableNameDTO{
					Name:    table.Name,
					Comment: table.Comment,
					Schema:  ref.Schema,
				})
			}
		}
		response.WriteOK(w, result)
		return
	}

	if connId == "" {
		response.WriteOK(w, []any{})
		return
	}

	if schema == "" {
		dc := conn.GetConn(connId, authorization)
		if dc != nil {
			switch dc.DriverName() {
			case "mysql", "mariadb":
				dc.Get(&schema, "SELECT DATABASE()")
			case "oracle":
				dc.Get(&schema, "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL")
			case "sqlite":
				schema = "main"
			}
		}
	}

	userPower := admin.GetUserPower(authorization)
	tables := dbops.QueryTableInfo(connId, schema, authorization)
	filteredTables := conn.FilterTablesByPermission(tables, connId, schema, userPower)

	result := make([]tableNameDTO, len(filteredTables))
	for i, table := range filteredTables {
		result[i] = tableNameDTO{Name: table.Name, Comment: table.Comment}
	}

	response.WriteOK(w, result)
}

func getNextType(curType string) string {
	t := conn.TREE_NODE_TYPE_DIR
	switch curType {
	case conn.TREE_NODE_TYPE_DIR:
		t = conn.TREE_NODE_TYPE_DIR
	case conn.TREE_NODE_TYPE_CONN:
		t = conn.TREE_NODE_TYPE_SCHEMA
	case conn.TREE_NODE_TYPE_SCHEMA:
		t = conn.TREE_NODE_TYPE_TABLE
	case conn.TREE_NODE_TYPE_TABLE:
		t = conn.TREE_NODE_TYPE_COLUMN
	case conn.TREE_NODE_TYPE_ALLCOLUMN:
		t = conn.TREE_NODE_TYPE_ALLCOLUMN
	}
	return t
}
