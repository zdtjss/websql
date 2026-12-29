package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"websql/internal/config"
)

func withConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	old := config.Get()
	config.SetActive(cfg)
	t.Cleanup(func() { config.SetActive(old) })
}

func TestCustomRecovery(t *testing.T) {
	h := CustomRecovery()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("panic 恢复应保持 HTTP 200，实际 %d", rec.Code)
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应体不是合法 JSON：%v body=%q", err, rec.Body.String())
	}
	if resp.Code != 500 || resp.Msg != "boom" {
		t.Errorf("panic 响应 = %+v, want code=500 msg=boom", resp)
	}
}

func TestAuthMiddlewareRemoteMode(t *testing.T) {
	withConfig(t, &config.Config{IsRemote: true})
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	h := AuthMiddleware()(next)

	// 非 API 与跳过路径直接放行
	for _, path := range []string{"/index.html", "/api/login", "/api/login/bio/challenge", "/api/healthCheck", "/api/system/config/public"} {
		called = false
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if !called || rec.Code != http.StatusNoContent {
			t.Errorf("%s 应放行，called=%v code=%d", path, called, rec.Code)
		}
	}

	// 未携带 token 的 API 请求返回 401
	called = false
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/listTable", nil))
	if called {
		t.Error("未授权请求不应进入后续 handler")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("未授权状态码 = %d, want 401", rec.Code)
	}
	var resp struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 401 {
		t.Errorf("响应 code = %d, want 401", resp.Code)
	}
}

func TestHostCheckAllowedIP(t *testing.T) {
	withConfig(t, &config.Config{AllowedIP: []string{"192.0.2.1"}})
	called := false
	h := HostCheck()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	// 非白名单 IP 拒绝
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.9:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if called {
		t.Error("非法 IP 不应进入后续 handler")
	}
	if !strings.Contains(rec.Body.String(), "非法 IP") {
		t.Errorf("拒绝响应应包含非法 IP 提示，实际 %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("拒绝响应 Content-Type = %q, want text/html", ct)
	}

	// 白名单 IP 放行
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Errorf("白名单 IP 应放行，called=%v code=%d", called, rec.Code)
	}
}

func TestCORSMiddlewareLocalMode(t *testing.T) {
	withConfig(t, &config.Config{})
	h := CORSMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 预检：同源 OPTIONS 返回 204 且不进入后续 handler
	req := httptest.NewRequest(http.MethodOptions, "/api/listTable", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("OPTIONS 状态码 = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:8080" {
		t.Errorf("ACAO = %q, want trusted origin", got)
	}

	// 跨站请求拒绝
	req = httptest.NewRequest(http.MethodGet, "/api/listTable", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("跨站请求状态码 = %d, want 403", rec.Code)
	}

	// 可疑 Host（疑似 DNS 重绑定）拒绝
	req = httptest.NewRequest(http.MethodGet, "/api/listTable", nil)
	req.Host = "evil.example.com"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "非法的访问主机") {
		t.Errorf("可疑 Host 应返回 403，实际 code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestCORSMiddlewareRemoteModeAllowsCrossOriginWithoutReflect(t *testing.T) {
	withConfig(t, &config.Config{IsRemote: true})
	called := false
	h := CORSMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/listTable", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Errorf("远程模式非预检请求应放行，called=%v code=%d", called, rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("不可信 Origin 不应回显 ACAO，实际 %q", got)
	}
}

func TestCORSMiddlewareRemoteCrossOriginProtection(t *testing.T) {
	withConfig(t, &config.Config{IsRemote: true})
	called := false
	h := CORSMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	// 远程模式非安全方法跨站请求由 http.CrossOriginProtection 拦截
	req := httptest.NewRequest(http.MethodPost, "/api/execSQL", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if called || rec.Code != http.StatusForbidden {
		t.Errorf("跨站 POST 应被拒绝，called=%v code=%d", called, rec.Code)
	}

	// 同源 POST 正常放行
	req = httptest.NewRequest(http.MethodPost, "/api/execSQL", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "http://api.example.com")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Errorf("同源 POST 应放行，called=%v code=%d", called, rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	withConfig(t, &config.Config{IsRemote: true})
	h := LoginRateLimitMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	const ip = "198.51.100.77"
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("第 %d 次登录请求应放行，实际 %d", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = ip + ":1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超过阈值应返回 429，实际 %d", rec.Code)
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("429 响应不是合法 JSON：%v", err)
	}
	if resp.Code != 429 || resp.Msg == "" {
		t.Errorf("429 响应体异常：%+v", resp)
	}
}
