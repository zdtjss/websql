package conn

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"websql/internal/app/admin"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

// WriteConnError 把连接获取失败原因映射为稳定的 HTTP 语义：
// 无权访问 403、连接不存在 404、其余连接/隧道故障 500。
func WriteConnError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrConnNoPermission):
		response.WriteErr(w, http.StatusForbidden, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrConnNotFound):
		response.WriteErr(w, http.StatusNotFound, http.StatusNotFound, err.Error())
	case err != nil:
		response.WriteErr(w, 200, 500, err.Error())
	default:
		response.WriteErr(w, 200, 500, "连接不可用")
	}
}

func SaveConn(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := &ConnCfg{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}

	saved, err := getDefaultConn().SaveConn(cfg)
	if err != nil {
		switch {
		case errors.Is(err, ErrConnNameEmpty), errors.Is(err, ErrConnNameDuplicate), errors.Is(err, ErrConnParentNotFound), errors.Is(err, ErrConnMaxOpenInvalid):
			response.WriteErr(w, 200, 400, err.Error())
		case errors.Is(err, ErrConnOpenFailed):
			response.WriteErr(w, 200, 500, err.Error())
		default:
			log.Printf("[SaveConn] 保存失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
		}
		return
	}
	if saved != nil {
		response.WriteOK(w, *saved)
	} else {
		response.WriteOK(w, "")
	}
}

func TestDbConn(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := &ConnCfg{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}

	dbSchema, dbVersion, dbType, err := getDefaultConn().TestDbConn(cfg)
	if err != nil {
		response.WriteErr(w, 200, 500, err.Error())
		return
	}

	response.WriteOK(w, map[string]any{
		"msg":       "连接成功",
		"dbSchema":  dbSchema,
		"dbVersion": dbVersion,
		"dbType":    dbType,
	})
}

func DelConn(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	getDefaultConn().DeleteConn(httpx.Query(r, "id"))
	response.WriteOK(w, "")
}

func ListConn2(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}

	name := httpx.Query(r, "name")
	parentId := httpx.Query(r, "parentId")
	page, _ := strconv.Atoi(httpx.DefaultQuery(r, "page", "1"))
	pageSize, _ := strconv.Atoi(httpx.DefaultQuery(r, "pageSize", "20"))

	cfgList, total, err := getDefaultConn().ListConn2(name, parentId, page, pageSize)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	for idx := range cfgList {
		cfgList[idx].Pwd = nil
	}
	response.WriteOK(w, map[string]any{
		"data":     cfgList,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func ListConnBase(w http.ResponseWriter, r *http.Request) {
	cfgList, err := getDefaultConn().ListConnBase()
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, cfgList)
}

func ListUserConn(w http.ResponseWriter, r *http.Request) {
	authorization := appctx.GetAuthorization(r)
	userPower := admin.GetUserPower(authorization)

	dtoList, err := getDefaultConn().ListUserConn(userPower)
	if err != nil {
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	response.WriteOK(w, dtoList)
}
