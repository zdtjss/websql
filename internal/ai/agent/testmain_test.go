package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 把测试期间的工作区/数据集/offload 数据目录重定向到临时目录，
// 避免在源码树内生成 data/ 运行期目录。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "websql-agent-test-*")
	if err == nil {
		_ = os.Setenv("AGENT_WORKSPACE_DIR", filepath.Join(dir, "workspace"))
		_ = os.Setenv("REDUCTION_OFFLOAD_DIR", filepath.Join(dir, "reduction"))
		_ = os.Setenv("AGENT_DATASET_DIR", filepath.Join(dir, "datasets"))
		code := m.Run()
		_ = os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}
