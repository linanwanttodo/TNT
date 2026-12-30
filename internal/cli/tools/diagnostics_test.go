// 文件用途：Diagnostics 工具测试：参数校验、无服务器说明、按文件返回服务器诊断与干净说明。
//
// 来源：extensions/cli/src/tools/diagnostics.test.ts
package tools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247DiagnosticsTool(t *testing.T) {
	tool := tools.DiagnosticsTool

	file := func(t *testing.T, content string) string {
		return t247WriteLspFile(t, t.TempDir(), "sample.ts", content)
	}

	t.Run("is read-only and built in", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("Diagnostics should be read-only and built in")
		}
		if len(tool.Parameters.Required) != 1 || tool.Parameters.Required[0] != "file_path" {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
	})

	t.Run("asks for a path when none is given", func(t *testing.T) {
		if result := t247RunTool(t, tool, map[string]any{"file_path": ""}); !strings.Contains(result, "file_path") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports a file that does not exist", func(t *testing.T) {
		workDir := t.TempDir()
		result := t247RunTool(t, tool, map[string]any{"file_path": filepath.Join(workDir, "ghost.ts")})
		if !strings.Contains(result, "No such file") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, "const a = 1\n")})
		if !strings.Contains(result, "No language server is configured") || !strings.Contains(result, "lspServers") {
			t.Fatalf("result = %q", result)
		}
		_ = workDir
	})

	t.Run("returns the server diagnostics with a location", func(t *testing.T) {
		pluginsDir, _ := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		target := file(t, "const BAD = 1\n")
		result := t247RunTool(t, tool, map[string]any{"file_path": target})
		for _, want := range []string{"1 diagnostic(s)", target + ":1:1", "error", "fake diagnostic"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("says so when the file is clean", func(t *testing.T) {
		pluginsDir, _ := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		target := file(t, "const fine = 1\n")
		result := t247RunTool(t, tool, map[string]any{"file_path": target})
		if !strings.Contains(result, "No diagnostics for") {
			t.Fatalf("result = %q", result)
		}
	})
}
