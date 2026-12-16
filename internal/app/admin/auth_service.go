package admin

import (
	"fmt"
	"net/http"
	"strings"
	"websql/internal/config"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/response"
	"websql/internal/store"
)

func GetCachedUserAndPower(authorization string) (*User, *UserPower) {
	if user, power, ok := authCache.get(authorization); ok {
		return user, power
	}

	user := new(User)
	store.Get(formatStoreKey(authorization+"_user"), user)
	userPower := new(UserPower)
	store.Get(formatStoreKey(authorization), userPower)

	if user.Id != "" {
		authCache.set(authorization, user, userPower)
	}

	return user, userPower
}

func GetUserPower(authorization string) *UserPower {
	user, power := GetCachedUserAndPower(authorization)
	// 内置管理员的连接权限由当前 t_conn 动态生成：登录时写入的 UserPower 快照
	// 不包含之后新增的连接，这里每次按最新连接清单重算，避免管理员看不到新连接。
	if user != nil && user.Id != "" && isUserAdmin(user.Id) {
		return &UserPower{UserId: user.Id, Power: findUserPower(user.Id)}
	}
	return power
}

func GetUser(authorization string) *User {
	user, _ := GetCachedUserAndPower(authorization)
	return user
}

func CheckAdminPower(w http.ResponseWriter, r *http.Request) bool {
	if config.IsLocalMode() {
		return true
	}
	authorization := appctx.GetAuthorization(r)
	userPower := GetUserPower(authorization)
	// 支持多管理员：检查用户角色是否有管理员标记（role name 为 "admin" 或 "管理员"）
	if userPower != nil && isUserAdmin(userPower.UserId) {
		return true
	}
	// 已登录但权限不足使用 403：401 会让前端误判为会话过期并清空登录态。
	response.WriteErr(w, http.StatusForbidden, http.StatusForbidden, "无权访问")
	// 非标准 net/http 中间件无 Abort：调用方必须检查返回值并 return，
	// 路由组级守卫已按「返回 false 即终止」实现。
	return false
}

// isUserAdmin 检查用户是否拥有管理员角色。
//
// 管理员身份以 t_role.is_admin 显式标志为准；名称匹配仅作为尚未执行
// 角色标志迁移的存量库兜底，避免升级瞬间丢失管理入口。
func isUserAdmin(userId string) bool {
	roles := FindUserRoles(userId)
	for _, role := range roles {
		if role == nil {
			continue
		}
		if role.IsAdmin > 0 {
			return true
		}
		name := strings.ToLower(role.Name)
		if name == "admin" || name == "管理员" || name == "administrator" {
			return true
		}
	}
	return false
}

// IsUserAdmin 导出版本：供权限合并逻辑识别内置管理员的全量数据授权。
func IsUserAdmin(userId string) bool {
	return isUserAdmin(userId)
}

func formatStoreKey(key string) string {
	return fmt.Sprintf("USER:POWER:%s", key)
}

// FormatStoreKey 导出版本，供 app 包本地模式自动登录使用
func FormatStoreKey(key string) string {
	return formatStoreKey(key)
}

// EnsureLocalSession 重新查询 local 用户并把会话注入缓存（store）。
// 用于：
//   - 本地/桌面模式启动初始化（app.EnsureLocalUser 委托调用）
//   - 本地会话过期后的自愈（middleware 在 401 前调用）
//
// 返回 true 表示会话已成功注入。仅应在 !IsRemote 模式下调用。
func EnsureLocalSession() bool {
	db := dbaccess.Get()
	if db == nil {
		return false
	}

	var user User
	err := db.Get(&user, "SELECT id, login_name, name, pwd, bio FROM t_user WHERE login_name = 'local'")
	if err != nil || user.Id == "" {
		return false
	}

	power := findUserPower(user.Id)
	userPower := UserPower{UserId: user.Id, Power: power}
	store.Add(formatStoreKey(LocalAutoToken), userPower)
	user.Pwd = ""
	store.Add(formatStoreKey(LocalAutoToken+"_user"), user)
	return true
}
