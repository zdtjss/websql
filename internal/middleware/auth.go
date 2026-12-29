package middleware

import (
	"log"
	"net/http"
	"slices"
	"strings"

	"websql/internal/app/admin"
	"websql/internal/config"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

func getTokenFromRequest(r *http.Request) string {
	authorization := r.Header.Get("Authorization")
	if authorization == "" && (strings.HasPrefix(r.URL.Path, "/api/exports/") || strings.HasPrefix(r.URL.Path, "/exports/")) {
		authorization = httpx.Query(r, "token")
	}
	return authorization
}

// isLocalMode 本地/桌面模式判定：IsDesktop 为权威判据，即使 IsRemote 误为 true，
// 桌面模式也强制走本地免登录。避免配置覆盖类 bug 再次导致弹登录框。
func isLocalMode() bool {
	return config.IsLocalMode()
}

func AuthMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path

			// 非 API 路径直接放行（静态资源、SPA 前端路由等由 NotFound 处理）
			// 但 /exports/ 路径需要鉴权（导出文件下载）
			if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/exports/") {
				next.ServeHTTP(w, r)
				return
			}

			// 白名单必须精确匹配：使用 HasPrefix 会让 /api/loginXYZ、/api/sysModeAnything 绕过鉴权
			switch path {
			case "/api/login", "/api/logout", "/api/login/bio/challenge", "/api/healthCheck", "/api/sysMode",
				// 仅包含 defaultHomepage 等非敏感字段，登录前路由守卫也需要读取
				"/api/system/config/public":
				next.ServeHTTP(w, r)
				return
			}

			authorization := getTokenFromRequest(r)

			// 本地/桌面模式：如果请求没有携带 token，自动使用本地固定 token（兜底初始化时序竞争）
			if authorization == "" && isLocalMode() {
				authorization = admin.LocalAutoToken
			}

			if authorization == "" {
				response.WriteAuthErr(w, "未授权访问，请先登录")
				return
			}

			user, userPower := admin.GetCachedUserAndPower(authorization)
			// 本地/桌面模式自愈：本地会话可能因长时间空闲超过 store TTL 而失效，
			// 此时重新注入 local 会话后再取一次，避免桌面模式偶发 401。
			if (user == nil || user.Id == "") && isLocalMode() && authorization == admin.LocalAutoToken {
				if admin.EnsureLocalSession() {
					user, userPower = admin.GetCachedUserAndPower(authorization)
				}
			}
			if user == nil || user.Id == "" {
				response.WriteAuthErr(w, "登录已过期，请重新登录")
				return
			}

			r = appctx.WithUser(r, user, user.Id, user.Name, userPower)
			next.ServeHTTP(w, r)
		})
	}
}

func HostCheck() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cfg := config.Get()
			// 本地模式（IsRemote=false）时检查 IP 白名单：
			// 本系统基于浏览器访问，局域网内任何人可通过网络访问，需要 IP 校验防止未授权使用
			if !cfg.IsRemote {
				clientIP := httpx.ClientIP(r)
				if len(cfg.AllowedIP) > 0 && !slices.Contains(cfg.AllowedIP, clientIP) {
					log.Println("非法 IP:" + clientIP)
					// 先设置 Content-Type 再写 body（修复原实现先写 body 后设头的顺序问题）
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write([]byte("<div style=\"text-align: center;font-size: xxx-large;\">非法 IP</div>"))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
