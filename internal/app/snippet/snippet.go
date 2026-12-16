package snippet

import (
	"net/http"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

// List GET /api/snippet/list?keyword=&category=&tag=&schema=
// 返回当前用户的收藏列表，支持按关键字、分类、标签、来源 schema 过滤。
func List(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	keyword := httpx.Query(r, "keyword")
	category := httpx.Query(r, "category")
	tag := httpx.Query(r, "tag")
	schema := httpx.Query(r, "schema")
	// category=all 视为不过滤
	if category == "all" {
		category = ""
	}
	list, err := getDefaultSnippet().List(userId, keyword, category, tag, schema)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, map[string]any{
		"items": list,
		"total": len(list),
	})
}

// Save POST /api/snippet/save
// 新增或更新收藏，id 为空表示新增。
func Save(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	req := &SnippetSave{}
	if err := jsonutil.UnmarshalJson(r.Body, req); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	sn, err := getDefaultSnippet().Save(req, userId)
	if err != nil {
		switch err {
		case ErrTitleRequired, ErrSqlRequired:
			response.WriteErr(w, 200, 400, err.Error())
		case ErrSnippetNotFound:
			response.WriteErr(w, 200, 400, err.Error())
		default:
			response.WriteErr(w, 200, 500, "操作失败")
		}
		return
	}
	response.WriteOK(w, sn)
}

// Delete POST /api/snippet/delete?id=xxx
// 删除收藏，仅创建者可删。使用 POST 遵循 CSRF 防护规范。
func Delete(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	id := httpx.Query(r, "id")
	if id == "" {
		response.WriteErr(w, 200, 400, "缺少 id 参数")
		return
	}
	if err := getDefaultSnippet().Delete(id, userId); err != nil {
		response.WriteErr(w, 200, 400, err.Error())
		return
	}
	response.WriteOK(w, "删除成功")
}

// Export GET /api/snippet/export
// 导出当前用户全部收藏为 JSON。
func Export(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	data, err := getDefaultSnippet().Export(userId)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, data)
}

// Import POST /api/snippet/import
// 导入 JSON，body 结构为 { "items": [...] }。
func Import(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	req := &SnippetImportReq{}
	if err := jsonutil.UnmarshalJson(r.Body, req); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	count, err := getDefaultSnippet().Import(req.Items, userId)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, map[string]any{"count": count})
}

// Categories GET /api/snippet/categories
// 返回当前用户的分类统计，供前端分类树展示。
func Categories(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	cats, err := getDefaultSnippet().Categories(userId)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, cats)
}

// Tags GET /api/snippet/tags
// 返回当前用户全部标签，供前端标签过滤。
func Tags(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	tags, err := getDefaultSnippet().AllTags(userId)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, tags)
}

// Schemas GET /api/snippet/schemas
// 返回当前用户收藏中出现过的 schema 及各自条数，供前端 schema 过滤。
func Schemas(w http.ResponseWriter, r *http.Request) {
	userId := appctx.GetUserID(r)
	if userId == "" {
		response.WriteAuthErr(w, "")
		return
	}
	schemas, err := getDefaultSnippet().Schemas(userId)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, schemas)
}
