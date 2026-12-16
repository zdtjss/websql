package app

import (
	"net/http"
	"strings"

	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
)

// ContextMiddleware 解析公共请求参数并写入请求上下文。
// 必须注册在 AuthMiddleware 之后（AuthMiddleware 写入当前用户信息）。
func ContextMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authorization := r.Header.Get("Authorization")
			if authorization == "" && (strings.HasPrefix(r.URL.Path, "/api/exports/") || strings.HasPrefix(r.URL.Path, "/exports/")) {
				// 仅导出下载路径允许通过 query 传 token，与 middleware/auth.go 口径保持一致
				authorization = httpx.Query(r, "token")
			}
			if authorization != "" {
				r = appctx.WithAuthorization(r, authorization)
			}
			if connID := httpx.Query(r, "connId"); connID != "" {
				r = appctx.WithConnID(r, connID)
			}
			next.ServeHTTP(w, r)
		})
	}
}
