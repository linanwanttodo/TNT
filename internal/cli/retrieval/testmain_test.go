package retrieval_test

import (
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
)

// TestMain 在整包测试结束后关掉索引 sqlite 连接，避免 Windows 临时目录句柄占用。
func TestMain(m *testing.M) {
	code := m.Run()
	_ = indexing.SqliteDb.Close()
	os.Exit(code)
}
