package fileparse

import (
	"os"
	"path/filepath"
	"testing"

	"websql/internal/ai/agent/export"
)

// TestMain 把文件解析测试期间的导出根目录重定向到临时目录，
// 避免隔离探测在源码树内生成 exports/.codegen。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "websql-fileparse-test-*")
	if err == nil {
		export.SetRoot(filepath.Join(dir, "exports"))
		code := m.Run()
		_ = os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}
