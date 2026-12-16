package export

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 把测试期间的 offload 数据目录重定向到临时目录，
// 避免在源码树内生成 data/reduction；导出根目录仍随测试 CWD 解析（部分用例依赖相对 exports 路径）。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "websql-export-test-*")
	if err == nil {
		_ = os.Setenv("REDUCTION_OFFLOAD_DIR", filepath.Join(dir, "reduction"))
		code := m.Run()
		_ = os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}
