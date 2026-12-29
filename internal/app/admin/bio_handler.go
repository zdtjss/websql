package admin

import (
	"log"
	"net/http"
	"strings"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

// currentBioUser 读取当前登录用户：优先使用 AuthMiddleware 注入的上下文对象（兼容本地模式无请求头场景）。
func currentBioUser(r *http.Request) *User {
	if value, ok := appctx.GetCurrentUser(r); ok {
		if user, ok := value.(*User); ok && user != nil && user.Id != "" {
			return user
		}
	}
	return GetUser(appctx.GetAuthorization(r))
}

func writeBioResult(w http.ResponseWriter, data any, err error) {
	if err != nil {
		if biz, ok := asBioBizError(err); ok {
			response.WriteErr(w, 200, 400, biz.msg)
			return
		}
		log.Printf("生物识别操作失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, data)
}

// BioLoginChallenge 生物识别登录：签发一次性 challenge（匿名接口）。
func BioLoginChallenge(w http.ResponseWriter, r *http.Request) {
	req := struct {
		ClientType   string `json:"clientType"`
		CredentialId string `json:"credentialId"`
	}{}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	data, err := createBioLoginChallenge(r, req.ClientType, req.CredentialId)
	writeBioResult(w, data, err)
}

// BioRegisterChallenge 生物识别注册：签发一次性 challenge（需登录）。
func BioRegisterChallenge(w http.ResponseWriter, r *http.Request) {
	req := struct {
		ClientType string `json:"clientType"`
	}{}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	user := currentBioUser(r)
	if user == nil || strings.TrimSpace(user.Id) == "" {
		response.WriteAuthErr(w, "请先登录")
		return
	}
	data, err := createBioRegisterChallenge(r, user, req.ClientType)
	writeBioResult(w, data, err)
}

// BioRegister 生物识别注册：校验注册响应并保存公钥（需登录）。
func BioRegister(w http.ResponseWriter, r *http.Request) {
	req := bioRegistrationRequest{}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	user := currentBioUser(r)
	if user == nil || strings.TrimSpace(user.Id) == "" {
		response.WriteAuthErr(w, "请先登录")
		return
	}
	writeBioResult(w, "", registerBio(r, user.Id, req))
}

// BioUnbind 解绑当前用户指定终端的生物识别凭证（需登录）。
func BioUnbind(w http.ResponseWriter, r *http.Request) {
	clientType := ""
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		req := struct {
			ClientType string `json:"clientType"`
		}{}
		if err := httpx.DecodeJSON(r, &req); err != nil {
			response.WriteErr(w, 200, 400, "请求参数解析失败")
			return
		}
		clientType = req.ClientType
	} else {
		clientType = httpx.PostForm(r, "clientType")
	}
	user := currentBioUser(r)
	if user == nil || strings.TrimSpace(user.Id) == "" {
		response.WriteAuthErr(w, "请先登录")
		return
	}
	writeBioResult(w, "", unbindBio(user.Id, clientType))
}

// BioStatus 查询当前用户指定终端是否已绑定生物识别凭证（需登录）。
func BioStatus(w http.ResponseWriter, r *http.Request) {
	clientType := httpx.DefaultQuery(r, "clientType", "pc")
	user := currentBioUser(r)
	if user == nil || strings.TrimSpace(user.Id) == "" {
		response.WriteAuthErr(w, "请先登录")
		return
	}
	bound, err := isBioBound(user.Id, clientType)
	if err != nil {
		log.Printf("查询生物识别绑定状态失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	response.WriteOK(w, map[string]any{"bound": bound})
}
