package handlers

import (
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
)

// TestMain 在整包测试结束后关掉索引 sqlite 连接，
// 避免后台刷新留下的句柄让 Windows 上的临时目录删不掉。
func TestMain(m *testing.M) {
	code := m.Run()
	_ = indexing.SqliteDb.Close()
	os.Exit(code)
}
