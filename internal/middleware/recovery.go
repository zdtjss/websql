package middleware

import (
	"log"
	"net/http"
	"runtime/debug"

	"websql/internal/pkg/response"
)

// CustomRecovery 处理 panic：记录堆栈并返回项目既有契约 HTTP 200 + code 500 的 JSON 响应。
func CustomRecovery() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					stack := string(debug.Stack())
					log.Println("PANIC:", recovered)
					log.Println(stack)

					if err, ok := recovered.(error); ok {
						response.WriteErr(w, 200, 500, err.Error())
					} else if s, ok := recovered.(string); ok {
						response.WriteErr(w, 200, 500, s)
					} else {
						response.WriteInternalErr(w, "")
					}
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
