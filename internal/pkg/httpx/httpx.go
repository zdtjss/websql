// Package httpx 收口标准 net/http 的高频操作样板，替代原 Gin Context 的常用能力。
// 仅依赖标准库与 chi 官方中间件，不引入私有框架语义。
package httpx

import (
	"encoding/json"
	"mime/multipart"
	"net"
	"net/http"
	"strings"

	chimw "github.com/go-chi/chi/v5/middleware"
)

// maxMultipartMemory 等价替代原 gin.Engine.MaxMultipartMemory = 30MB。
const maxMultipartMemory = 30 << 20

// MaxJSONBodyBytes JSON 请求体默认大小上限（10MB），防止异常大请求占满内存。
const MaxJSONBodyBytes int64 = 10 << 20

// WriteJSON 写入 JSON 响应。
// 必须显式设置 Content-Type，否则 chi middleware.Compress 不会压缩 JSON 响应。
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	data, err := json.Marshal(v)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"code":500,"msg":"数据序列化失败"}`))
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// Flush 刷新响应缓冲，兼容 SSE 与流式响应。
// 通过 http.ResponseController 调用，可穿透 chi Compress 等包装器。
func Flush(w http.ResponseWriter) error {
	return http.NewResponseController(w).Flush()
}

// DecodeJSON 解析 JSON 请求体，对应原 gin.Context.ShouldBindJSON。
// 默认限制请求体大小，避免无界读取。
func DecodeJSON(r *http.Request, v any) error {
	if r.ContentLength > MaxJSONBodyBytes {
		return &http.MaxBytesError{Limit: MaxJSONBodyBytes}
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(nil, r.Body, MaxJSONBodyBytes)
	}
	return json.NewDecoder(r.Body).Decode(v)
}

// Query 获取 URL query 参数。
func Query(r *http.Request, key string) string {
	return r.URL.Query().Get(key)
}

// DefaultQuery 获取 URL query 参数，不存在时返回默认值。
func DefaultQuery(r *http.Request, key, def string) string {
	if values, ok := r.URL.Query()[key]; ok && len(values) > 0 {
		return values[0]
	}
	return def
}

func ensureForm(r *http.Request) {
	// urlencoded 请求 ParseForm 后 PostForm 已非 nil，直接复用，避免重复 ParseMultipartForm/mime.ParseMediaType
	if r.MultipartForm != nil || r.PostForm != nil {
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		_ = r.ParseMultipartForm(maxMultipartMemory)
		return
	}
	_ = r.ParseForm()
}

// PostForm 获取表单字段（支持 urlencoded 与 multipart）。
func PostForm(r *http.Request, key string) string {
	ensureForm(r)
	if vs := r.PostForm[key]; len(vs) > 0 {
		return vs[0]
	}
	return ""
}

// DefaultPostForm 获取表单字段，不存在时返回默认值。
func DefaultPostForm(r *http.Request, key, def string) string {
	ensureForm(r)
	if vs, ok := r.PostForm[key]; ok && len(vs) > 0 {
		return vs[0]
	}
	return def
}

// PostFormArray 获取表单字段的多个值，对应原 gin.Context.GetPostFormArray。
func PostFormArray(r *http.Request, key string) ([]string, bool) {
	ensureForm(r)
	vs, ok := r.PostForm[key]
	return vs, ok
}

// FormFile 获取上传文件头，对应原 gin.Context.FormFile（返回 FileHeader）。
// 调用方通过 FileHeader.Open() 读取内容；内部打开的文件句柄随即关闭，避免泄漏。
func FormFile(r *http.Request, field string) (*multipart.FileHeader, error) {
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		return nil, err
	}
	f, fh, err := r.FormFile(field)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	return fh, nil
}

// ClientIP 读取由 chi ClientIPFrom* 中间件注入的客户端 IP；未注入时回退解析 RemoteAddr。
func ClientIP(r *http.Request) string {
	if ip := chimw.GetClientIP(r.Context()); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
