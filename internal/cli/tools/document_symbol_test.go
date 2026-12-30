// 文件用途：DocumentSymbol 工具测试：参数契约、无服务器说明、缺文件与大纲渲染。
//
// 来源：extensions/cli/src/tools/documentSymbol.test.ts
package tools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247DocumentSymbolTool(t *testing.T) {
	tool := tools.DocumentSymbolTool

	file := func(t *testing.T, workDir string) string {
		return t247WriteLspFile(t, workDir, "sample.ts", "class Greeter {\n  greet() {}\n}\n")
	}

	t.Run("is read-only and needs a file", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("DocumentSymbol should be read-only and built in")
		}
		if len(tool.Parameters.Required) != 1 || tool.Parameters.Required[0] != "file_path" {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir)})
		if !strings.Contains(result, "No language server is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports a missing file", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": filepath.Join(workDir, "absent.ts")})
		if !strings.Contains(result, "No such file") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("renders the outline with nesting and 1-based positions", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"file_path": file(t, workDir)})
		for _, want := range []string{"2 symbol(s)", "class Greeter 1:7", "  method greet 2:3"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})
}
