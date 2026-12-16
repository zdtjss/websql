package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	chimw "github.com/go-chi/chi/v5/middleware"
)

func TestDecodeJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"websql","count":2}`))
	var v struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	if err := DecodeJSON(req, &v); err != nil {
		t.Fatalf("DecodeJSON 失败：%v", err)
	}
	if v.Name != "websql" || v.Count != 2 {
		t.Fatalf("解析结果错误：%+v", v)
	}

	bad := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{`))
	if err := DecodeJSON(bad, &v); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}

func TestQueryHelpers(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x?a=1&empty=", nil)
	if got := Query(req, "a"); got != "1" {
		t.Errorf("Query a = %q, want 1", got)
	}
	if got := Query(req, "missing"); got != "" {
		t.Errorf("Query missing = %q, want empty", got)
	}
	if got := DefaultQuery(req, "missing", "def"); got != "def" {
		t.Errorf("DefaultQuery missing = %q, want def", got)
	}
	// 键存在但值为空时保持原 gin 语义：返回空串而不是默认值
	if got := DefaultQuery(req, "empty", "def"); got != "" {
		t.Errorf("DefaultQuery empty = %q, want empty", got)
	}
}

func TestPostFormHelpers(t *testing.T) {
	form := "schema=main&multi=a&multi=b&empty="
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	if got := PostForm(req, "schema"); got != "main" {
		t.Errorf("PostForm schema = %q, want main", got)
	}
	if got := PostForm(req, "missing"); got != "" {
		t.Errorf("PostForm missing = %q, want empty", got)
	}
	if got := DefaultPostForm(req, "missing", "def"); got != "def" {
		t.Errorf("DefaultPostForm missing = %q, want def", got)
	}
	if got := DefaultPostForm(req, "empty", "def"); got != "" {
		t.Errorf("DefaultPostForm empty = %q, want empty", got)
	}
	values, ok := PostFormArray(req, "multi")
	if !ok || len(values) != 2 || values[0] != "a" || values[1] != "b" {
		t.Errorf("PostFormArray multi = %v/%v, want [a b]/true", values, ok)
	}
}

func TestPostFormMultipart(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("modelId", "m1")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if got := PostForm(req, "modelId"); got != "m1" {
		t.Errorf("multipart PostForm modelId = %q, want m1", got)
	}
}

func TestFormFile(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("modelId", "m1")
	fw, err := mw.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatalf("构造 multipart 失败：%v", err)
	}
	_, _ = fw.Write([]byte("hello"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	fh, err := FormFile(req, "file")
	if err != nil {
		t.Fatalf("FormFile 失败：%v", err)
	}
	if fh.Filename != "note.txt" {
		t.Errorf("Filename = %q, want note.txt", fh.Filename)
	}
	f, err := fh.Open()
	if err != nil {
		t.Fatalf("Open 失败：%v", err)
	}
	defer f.Close()
	content, _ := io.ReadAll(f)
	if string(content) != "hello" {
		t.Errorf("文件内容 = %q, want hello", string(content))
	}

	if _, err := FormFile(req, "missing"); err == nil {
		t.Error("缺失文件字段应返回错误")
	}
}

func TestClientIPFallbackAndMiddleware(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.10:54321"
	if got := ClientIP(req); got != "192.0.2.10" {
		t.Errorf("ClientIP 回退 = %q, want 192.0.2.10", got)
	}

	var got string
	h := chimw.ClientIPFromRemoteAddr(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = ClientIP(r)
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != "192.0.2.10" {
		t.Errorf("ClientIPFromRemoteAddr 后 ClientIP = %q, want 192.0.2.10", got)
	}

	// XFF 仅当对端是受信代理时才采用
	xffReq := httptest.NewRequest(http.MethodGet, "/", nil)
	xffReq.RemoteAddr = "10.0.0.2:1234"
	xffReq.Header.Set("X-Forwarded-For", "203.0.113.9")
	h2 := chimw.ClientIPFromXFF("10.0.0.0/8")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = ClientIP(r)
	}))
	h2.ServeHTTP(httptest.NewRecorder(), xffReq)
	if got != "203.0.113.9" {
		t.Errorf("受信代理 XFF 解析 = %q, want 203.0.113.9", got)
	}
}

func TestWriteJSONSetsContentType(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusBadRequest, map[string]any{"ok": false})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("状态码 = %d, want 400", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("响应不是合法 JSON：%v", err)
	}
	if payload["ok"] != false {
		t.Errorf("响应体错误：%v", payload)
	}
}
