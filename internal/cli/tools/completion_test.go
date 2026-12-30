// 文件用途：Completion 工具测试：参数校验、无服务器说明、候选格式与 limit 处理。
//
// 来源：extensions/cli/src/tools/completion.test.ts
package tools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247CompletionTool(t *testing.T) {
	tool := tools.CompletionTool

	file := func(t *testing.T, workDir string) string {
		return t247WriteLspFile(t, workDir, "sample.ts", "const value = obj.\n")
	}

	t.Run("is read-only and needs a position", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("Completion should be read-only and built in")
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

	t.Run("asks for a path and a one-based position", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		if result := t247RunTool(t, tool, map[string]any{"file_path": "", "line": float64(1), "character": float64(1)}); !strings.Contains(result, "file_path") {
			t.Fatalf("result = %q", result)
		}
		if result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir), "line": float64(0), "character": float64(1)}); !strings.Contains(result, "counting from 1") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports a file that does not exist", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": filepath.Join(workDir, "ghost.ts"),
			"line":      float64(1),
			"character": float64(1),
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

	t.Run("returns the candidates with their kind and detail", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		target := file(t, workDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": target, "line": float64(5), "character": float64(3)})
		for _, want := range []string{"3 candidate(s)", "candidate at 4:2", "(method)", "- fake signature", "secondCandidate (variable)", "thirdCandidate (function)"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("honours a limit and says how many were left out", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir), "line": float64(1), "character": float64(1), "limit": float64(2)})
		if !strings.Contains(result, "3 candidate(s)") || !strings.Contains(result, "secondCandidate") {
			t.Fatalf("result = %q", result)
		}
		if strings.Contains(result, "thirdCandidate") || !strings.Contains(result, "1 more not shown") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("falls back to the default limit when given an unusable one", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir), "line": float64(1), "character": float64(1), "limit": float64(0)})
		if !strings.Contains(result, "thirdCandidate") || strings.Contains(result, "more not shown") {
			t.Fatalf("result = %q", result)
		}
	})
}
