// 规则文件注入标记测试：LoadInstructionFile 把文件标成 partial 视图。
package prompt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestLoadInstructionFileMarksPartialView(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte("be kind\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools.ForgetSeenFiles()
	t.Cleanup(tools.ForgetSeenFiles)
	LoadInstructionFile(path, dir)
	if !tools.IsPartialView(path) {
		t.Fatal("instruction file should be marked as a partial view")
	}
}
