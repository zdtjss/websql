package app

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"websql/internal/app/system"
	"websql/internal/config"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"

	"github.com/go-chi/chi/v5"
	"github.com/jmoiron/sqlx"
)

func withConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	old := config.Get()
	config.SetActive(cfg)
	t.Cleanup(func() { config.SetActive(old) })
}

func withEmbeddedIndex(t *testing.T, content []byte) {
	t.Helper()
	old := embeddedIndexHTML
	oldFS := embeddedAssetsFS
	embeddedIndexHTML = content
	t.Cleanup(func() {
		embeddedIndexHTML = old
		embeddedAssetsFS = oldFS
	})
}

func TestSpaFallbackUsesEmbeddedIndexHTML(t *testing.T) {
	withEmbeddedIndex(t, []byte("<html><body>SPA</body></html>"))
	rec := httptest.NewRecorder()
	spaFallback(rec, httptest.NewRequest(http.MethodGet, "/some/deep/link", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("SPA 回退状态码 = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "SPA") {
		t.Errorf("SPA 回退响应体错误：%q", rec.Body.String())
	}
}

func TestExportDownloadWildcardAndValidation(t *testing.T) {
	r := chi.NewRouter()
	r.Get("/exports/*", handleExportDownload)

	// 通配参数包含 .. → 非法文件名
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/exports/a..b.txt", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "非法文件名") {
		t.Errorf("非法路径应返回 400 非法文件名，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 合法相对路径但文件不存在 → 404（说明通配参数已完整解析）
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/exports/not-exist-report.pdf", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "文件不存在") {
		t.Errorf("不存在文件应返回 404 文件不存在，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestNotFoundAndMethodNotAllowedPropagateToSPA(t *testing.T) {
	withEmbeddedIndex(t, []byte("<html>SPA</html>"))

	r := chi.NewRouter()
	r.NotFound(spaFallback)
	r.MethodNotAllowed(spaFallback)
	r.Route("/api", func(r chi.Router) {
		r.Get("/only-get", func(w http.ResponseWriter, r *http.Request) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		})
	})

	// 未匹配路径 → SPA 回退
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/not-found", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SPA") {
		t.Errorf("未匹配路径应走 SPA 回退，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 路径存在但方法不匹配 → 迁移期与现状对齐，同样走 SPA 回退
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/only-get", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SPA") {
		t.Errorf("方法不匹配应走 SPA 回退，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 正常路由不受影响
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/only-get", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("正常路由响应异常，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestAdminOverviewRequiresAdminInRemoteMode 远程模式下非管理员访问 /api/admin/overview 返回 403。
func TestAdminOverviewRequiresAdminInRemoteMode(t *testing.T) {
	cfg, err := config.ParseFromBytes([]byte(`{"isRemote":true}`))
	if err != nil {
		t.Fatalf("解析测试配置失败：%v", err)
	}
	withConfig(t, cfg)

	// 管理员校验会查询角色表，需先注入最小管理库避免 Get() panic
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if _, err := db.Exec(`CREATE TABLE t_role (id TEXT PRIMARY KEY, name TEXT, allow_modify INTEGER, ai_allow_modify INTEGER, is_builtin INTEGER, is_admin INTEGER)`); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	if _, err := db.Exec(`CREATE TABLE t_user_role (id TEXT PRIMARY KEY, user_id TEXT, role_id TEXT)`); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/api/admin/overview", system.GetAdminOverviewHandler)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非管理员访问应返回 403，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestClientIPMiddlewareTrustedProxies(t *testing.T) {
	// 远程模式 + 受信代理：采用 XFF 中最右侧非受信地址
	cfg, err := config.ParseFromBytes([]byte(`{"isRemote":true,"security":{"trustedProxies":["10.0.0.0/8"]}}`))
	if err != nil {
		t.Fatalf("解析测试配置失败：%v", err)
	}
	withConfig(t, cfg)

	r := chi.NewRouter()
	r.Use(clientIPMiddleware())
	r.Get("/ip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(httpx.ClientIP(r)))
	})

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "10.1.1.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Body.String(); got != "203.0.113.5" {
		t.Errorf("受信代理场景客户端 IP = %q, want 203.0.113.5", got)
	}

	// 对端不是受信代理：忽略伪造的 XFF，使用 TCP 对端地址
	req = httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "192.0.2.9:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Body.String(); got != "192.0.2.9" {
		t.Errorf("非受信对端场景客户端 IP = %q, want 192.0.2.9", got)
	}
}

func TestClientIPMiddlewareLocalIgnoresXFF(t *testing.T) {
	withConfig(t, &config.Config{})

	r := chi.NewRouter()
	r.Use(clientIPMiddleware())
	r.Get("/ip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(httpx.ClientIP(r)))
	})

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Body.String(); got != "127.0.0.1" {
		t.Errorf("本地模式客户端 IP = %q, want 127.0.0.1", got)
	}
}

func TestCompressionMiddlewareSSEFlushTimely(t *testing.T) {
	release := make(chan struct{})

	h := compressionMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: first\n\n")
		_ = httpx.Flush(w)
		<-release
		_, _ = io.WriteString(w, "data: second\n\n")
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	// defer 为 LIFO：先唤醒 handler，再 srv.Close 等待其退出
	defer releaseNow()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/sse", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("请求 SSE 失败：%v", err)
	}

	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Errorf("SSE 不应被压缩，Content-Encoding = %q", enc)
	}

	first := make([]byte, len("data: first\n\n"))
	readDone := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(resp.Body, first)
		readDone <- err
	}()

	select {
	case err := <-readDone:
		if err != nil {
			t.Fatalf("读取首个 SSE 事件失败：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SSE 首个事件未在 handler 返回前送达客户端（可能被压缩中间件缓冲）")
	}
	if string(first) != "data: first\n\n" {
		t.Errorf("首个 SSE 事件内容错误：%q", string(first))
	}

	releaseNow()
	tail, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(tail), "data: second") {
		t.Errorf("后续 SSE 事件缺失：%q", string(tail))
	}
}

func TestCompressionMiddlewareCompressesJSON(t *testing.T) {
	h := compressionMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/json", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("请求 JSON 失败：%v", err)
	}
	defer resp.Body.Close()

	if enc := resp.Header.Get("Content-Encoding"); enc != "gzip" {
		t.Errorf("JSON 响应应被 gzip 压缩，Content-Encoding = %q", enc)
	}

	// 手动验证解压后的响应体是合法 JSON
	var body io.Reader = resp.Body
	if enc := resp.Header.Get("Content-Encoding"); enc == "gzip" {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatalf("读取 gzip 响应失败：%v", err)
		}
		defer gz.Close()
		body = gz
	}
	var payload map[string]any
	if err := json.NewDecoder(body).Decode(&payload); err != nil {
		t.Fatalf("响应体解析失败：%v", err)
	}
	if payload["ok"] != true {
		t.Errorf("响应体错误：%v", payload)
	}
}
