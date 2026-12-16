package appctx

import (
	"context"
	"net/http"

	"websql/internal/pkg/httpx"
)

// 请求上下文键（私有强类型，替代原 gin.Context 的字符串键）。
type ctxKey int

const (
	keyAuthorization ctxKey = iota + 1
	keyConnID
	keyUserID
	keyUserName
	keyUserPower
	keyCurrentUser
)

// WithAuthorization 将 Authorization token 注入请求上下文。
func WithAuthorization(r *http.Request, authorization string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), keyAuthorization, authorization))
}

// WithConnID 将连接 ID 注入请求上下文。
func WithConnID(r *http.Request, connID string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), keyConnID, connID))
}

// WithUser 注入当前登录用户信息（由 AuthMiddleware 调用）。
// gin 的 c.Set 允许 nil，而 context.WithValue 不允许 nil，故此处做空值保护。
func WithUser(r *http.Request, currentUser any, userID, userName string, userPower any) *http.Request {
	ctx := r.Context()
	if currentUser != nil {
		ctx = context.WithValue(ctx, keyCurrentUser, currentUser)
	}
	if userPower != nil {
		ctx = context.WithValue(ctx, keyUserPower, userPower)
	}
	ctx = context.WithValue(ctx, keyUserID, userID)
	ctx = context.WithValue(ctx, keyUserName, userName)
	return r.WithContext(ctx)
}

// GetAuthorization 从上下文获取 Authorization token，缺失时回退请求头。
func GetAuthorization(r *http.Request) string {
	if r == nil {
		return ""
	}
	if s, ok := r.Context().Value(keyAuthorization).(string); ok && s != "" {
		return s
	}
	return r.Header.Get("Authorization")
}

// GetConnID 从上下文获取连接 ID。优先上下文，兜底 query 参数与 PostForm。
func GetConnID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if s, ok := r.Context().Value(keyConnID).(string); ok && s != "" {
		return s
	}
	connID := httpx.Query(r, "connId")
	if connID == "" {
		connID = httpx.PostForm(r, "connId")
	}
	return connID
}

// GetUserID 从上下文获取当前用户 ID（由 AuthMiddleware 注入）。
func GetUserID(r *http.Request) string {
	if r == nil {
		return ""
	}
	s, _ := r.Context().Value(keyUserID).(string)
	return s
}

// GetUserName 从上下文获取当前用户名（由 AuthMiddleware 注入）。
func GetUserName(r *http.Request) string {
	if r == nil {
		return ""
	}
	s, _ := r.Context().Value(keyUserName).(string)
	return s
}

// GetCurrentUser 从上下文获取当前用户对象（类型由注入方决定）。
func GetCurrentUser(r *http.Request) (any, bool) {
	if r == nil {
		return nil, false
	}
	v := r.Context().Value(keyCurrentUser)
	return v, v != nil
}

// GetUserPower 从上下文获取当前用户权限快照。
func GetUserPower(r *http.Request) (any, bool) {
	if r == nil {
		return nil, false
	}
	v := r.Context().Value(keyUserPower)
	return v, v != nil
}
