// 文件用途：Hover 工具测试：参数契约、路径与一位位置校验、缺失文件、无服务器说明与悬停结果映射。
//
// 来源：extensions/cli/src/tools/hover.test.ts
package tools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247HoverTool(t *testing.T) {
	tool := tools.HoverTool

	file := func(t *testing.T, workDir string) string {
		return t247WriteLspFile(t, workDir, "sample.ts", "const value = 1\n")
	}

	t.Run("is read-only and needs a position", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("Hover should be read-only and built in")
		}
		want := []string{"file_path", "line", "character"}
		if len(tool.Parameters.Required) != len(want) {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
		for i, name := range want {
			if tool.Parameters.Required[i] != name {
				t.Fatalf("required = %v", tool.Parameters.Required)
			}
		}
	})

	t.Run("asks for a path when none is given", func(t *testing.T) {
		result := t247RunTool(t, tool, map[string]any{"file_path": "", "line": float64(1), "character": float64(1)})
		if !strings.Contains(result, "file_path") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("asks for a one-based position", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir), "line": float64(0), "character": float64(1)})
		if !strings.Contains(result, "counting from 1") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports a file that does not exist", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": filepath.Join(workDir, "ghost.ts"), "line": float64(1), "character": float64(1),
		})
		if !strings.Contains(result, "No such file") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir), "line": float64(1), "character": float64(1)})
		if !strings.Contains(result, "No language server is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("returns the signature and passes a zero-based position", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		target := file(t, workDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": target, "line": float64(5), "character": float64(3)})
		if !strings.Contains(result, target+":5:3") || !strings.Contains(result, "hover at 4:2") {
			t.Fatalf("result = %q", result)
		}
	})
}
