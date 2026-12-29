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

type loginRequest struct {
	Name         string           `json:"name"`
	Password     string           `json:"password"`
	Key          string           `json:"key"`
	LoginType    string           `json:"loginType"`
	ClientType   string           `json:"clientType"`
	ChallengeId  string           `json:"challengeId"`
	BioAssertion *bioAssertionDTO `json:"bioAssertion"`
}

func Login(w http.ResponseWriter, r *http.Request) {
	req := loginRequest{}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			response.WriteErr(w, 200, 400, "请求参数解析失败")
			return
		}
	} else {
		req.Name = httpx.PostForm(r, "name")
		req.Password = httpx.PostForm(r, "password")
		req.Key = httpx.PostForm(r, "key")
		req.LoginType = httpx.PostForm(r, "loginType")
		req.ClientType = httpx.PostForm(r, "clientType")
		req.ChallengeId = httpx.PostForm(r, "challengeId")
	}
	loginName := req.Name
	pwd := req.Password
	key := req.Key
	loginType := req.LoginType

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
		credential, err := verifyBioLogin(r, bioLoginInput{
			Key:         key,
			ClientType:  req.ClientType,
			ChallengeId: req.ChallengeId,
			Assertion:   req.BioAssertion,
		})
		if err != nil {
			if biz, ok := asBioBizError(err); ok {
				response.WriteErr(w, 200, 400, biz.msg)
			} else {
				log.Printf("生物识别登录失败: %v", err)
				response.WriteErr(w, 200, 500, "操作失败")
			}
			return
		}
		u, err := findByID(credential.UserId)
		if err != nil {
			log.Printf("查询用户失败: %v", err)
			response.WriteErr(w, 200, 500, "操作失败")
			return
		}
		if u == nil {
			response.WriteErr(w, 200, 400, "无法获取用户信息")
			return
		}
		user = u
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
