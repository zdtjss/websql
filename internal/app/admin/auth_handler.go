package admin

import (
	"log"
	"net/http"
	"strings"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/response"
	"websql/internal/store"
)

func Login(w http.ResponseWriter, r *http.Request) {
	loginName := httpx.PostForm(r, "name")
	pwd := httpx.PostForm(r, "password")
	key := httpx.PostForm(r, "key")
	loginType := httpx.PostForm(r, "loginType")

	var user *User
	switch loginType {
	case "pwd":
		loginName = strings.TrimSpace(loginName)
		// 空白凭证必须直接拒绝：否则会命中 login_name='' 的空白账号，
		// 且空明文可能匹配 bcrypt('')，形成未认证登录。
		if loginName == "" || strings.TrimSpace(pwd) == "" {
			response.WriteErr(w, 200, 400, "用户名或密码不正确")
			return
		}
		u, err := findByLoginName(loginName)
		if err != nil {
			log.Printf("查询用户失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
		user = u
		if user == nil || !CheckPassword(pwd, user.Pwd) {
			response.WriteErr(w, 200, 400, "用户名或密码不正确")
			return
		}
		user.LoginName = loginName
	case "bio":
		u, err := findByBio(key)
		if err != nil {
			log.Printf("查询用户失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
		user = u
		if user == nil {
			response.WriteErr(w, 200, 400, "无效的指纹/面容信息")
			return
		}
	case "token":
		u, err := findByToken(key)
		if err != nil {
			log.Printf("token登录失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
		user = u
		if user == nil {
			response.WriteErr(w, 200, 400, "传入的登录信息无效")
			return
		}
	default:
		response.WriteErr(w, 200, 400, "不支持的登录方式")
		return
	}
	power := findUserPower(user.Id)
	token := idgen.SecureRandomToken()
	w.Header().Set("Authentication", token)
	userPowerVal := UserPower{UserId: user.Id, Power: power}
	store.Add(formatStoreKey(token), userPowerVal)
	user.Pwd = ""
	store.Add(formatStoreKey(token+"_user"), user)
	authCache.set(token, user, &userPowerVal)
	response.WriteOK(w, map[string]any{"id": user.Id, "name": user.Name, "isAdmin": isUserAdmin(user.Id), "authentication": token})
}

func Logout(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Authentication")
	store.Remove(formatStoreKey(key))
	authCache.remove(key)
	response.WriteOK(w, "退出成功")
}
