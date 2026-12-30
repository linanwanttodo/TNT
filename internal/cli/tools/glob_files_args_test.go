// 文件用途：Glob 工具按其路径参数锚定模式的行为（对应 TS 的 spawn 契约）：
// 含斜杠的 glob 以给定目录为根匹配，未给 path 时以当前工作目录为根。
//
// 来源：extensions/cli/src/tools/globFiles.args.test.ts
package tools_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247GlobFilesArgs(t *testing.T) {
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep is not installed; the spawn contract case needs the rg backend")
	}

	t.Run("asks for the pattern against the directory it was given", func(t *testing.T) {
		t.Setenv("TNT_SEARCH_BACKEND", "rg")
		parent := t.TempDir()
		target := filepath.Join(parent, "target")
		if err := os.MkdirAll(filepath.Join(target, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "src", "a.ts"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := tools.GlobFilesTool.Run(map[string]any{"pattern": "src/**/*.ts", "path": target}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := tools.ToolResultContent(result)
		if !strings.Contains(text, filepath.Join("src", "a.ts")) {
			t.Fatalf("result %q does not contain the file under the given path", text)
		}
	})

	t.Run("lists the workspace when no path is named", func(t *testing.T) {
		t.Setenv("TNT_SEARCH_BACKEND", "rg")
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		result, err := tools.GlobFilesTool.Run(map[string]any{"pattern": "**/*.md"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if text := tools.ToolResultContent(result); !strings.Contains(text, "notes.md") {
			t.Fatalf("result %q does not contain notes.md", text)
		}
	})
}
