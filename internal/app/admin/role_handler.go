package admin

import (
	"errors"
	"log"
	"net/http"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

func SaveRole(w http.ResponseWriter, r *http.Request) {
	if !CheckAdminPower(w, r) {
		return
	}
	role := &RoleSave{}
	if err := jsonutil.UnmarshalJson(r.Body, role); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	currentUser := GetUser(appctx.GetAuthorization(r))
	digest, err := getDefaultRole().SaveRole(role, currentUser.Id, currentUser.Name)
	if err != nil {
		writeRoleSaveError(w, r, err)
		return
	}
	response.WriteOK(w, map[string]any{
		"message":          "保存成功",
		"roleId":           role.Id,
		"permissionDigest": digest,
	})
}

func DelRole(w http.ResponseWriter, r *http.Request) {
	if !CheckAdminPower(w, r) {
		return
	}
	id := httpx.Query(r, "id")
	currentUser := GetUser(appctx.GetAuthorization(r))
	err := getDefaultRole().DeleteRole(id, currentUser.Id, currentUser.Name)
	if err != nil {
		switch {
		case errors.Is(err, ErrRoleNotFound):
			response.WriteErr(w, 200, 404, err.Error())
		case errors.Is(err, ErrBuiltinRoleDelete), errors.Is(err, ErrLastAdminRoleDelete):
			response.WriteErr(w, 200, 400, err.Error())
		default:
			log.Printf("删除角色失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
		}
		return
	}
	response.WriteOK(w, "")
}

func RoleList(w http.ResponseWriter, r *http.Request) {
	roleList, err := getDefaultRole().RoleList()
	if err != nil {
		log.Printf("查询角色列表失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, roleList)
}

func RoleBaseList(w http.ResponseWriter, r *http.Request) {
	roleList, err := getDefaultRole().RoleBaseList()
	if err != nil {
		log.Printf("查询角色列表失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, roleList)
}

func FindUserByRole(w http.ResponseWriter, r *http.Request) {
	roleId := httpx.Query(r, "roleId")
	if roleId == "" {
		roleId = httpx.PostForm(r, "roleId")
	}
	userList, err := getDefaultRole().FindUserByRole(roleId)
	if err != nil {
		log.Printf("查询用户失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, userList)
}

func SaveRolePermission(w http.ResponseWriter, r *http.Request) {
	if !CheckAdminPower(w, r) {
		return
	}
	role := &RoleSave{}
	if err := jsonutil.UnmarshalJson(r.Body, role); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	currentUser := GetUser(appctx.GetAuthorization(r))
	err := getDefaultRole().SaveRolePermission(role, currentUser.Id, currentUser.Name)
	if err != nil {
		writeRoleSaveError(w, r, err)
		return
	}
	digest, _ := getDefaultRole().RolePermissionDigest(role.Id)
	response.WriteOK(w, map[string]any{"message": "保存成功", "permissionDigest": digest})
}

// writeRoleSaveError 把角色保存错误映射为稳定契约：
//   - 参数非法：HTTP 200 + code 400（沿用前端按 code 判断的既有约定）
//   - 并发冲突：HTTP 409 + code 409（前端据此重新加载，禁止自动覆盖重试）
//   - 其他：HTTP 200 + code 500
func writeRoleSaveError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidRoleSave), errors.Is(err, ErrBuiltinRoleRename):
		log.Printf("[Role] 参数校验失败 - err=%v", err)
		response.WriteErr(w, 200, 400, err.Error())
	case errors.Is(err, ErrRolePermissionConflict):
		log.Printf("[Role] 权限摘要冲突，拒绝覆盖 - err=%v", err)
		response.WriteErr(w, http.StatusConflict, http.StatusConflict, ErrRolePermissionConflict.Error())
	default:
		log.Printf("[Role] 保存失败 - err=%v", err)
		response.WriteErr(w, 200, 500, "操作失败")
	}
}

// RoleCapabilityInfo 返回角色能力版本与 AI 策略开关，供前端决定是否展示 AI 开关。
type RoleCapabilityInfo struct {
	CapabilityVersion int  `json:"capabilityVersion"`
	AIPolicyEnforce   bool `json:"aiPolicyEnforce"`
}

// GetRoleCapability 查询角色能力配置。
func GetRoleCapability(w http.ResponseWriter, r *http.Request) {
	info := RoleCapabilityInfo{
		CapabilityVersion: RoleCapabilityVersion(),
		AIPolicyEnforce:   AIPolicyEnforced(),
	}
	response.WriteOK(w, info)
}
